// Command termetry renders Azure dashboards in the terminal.
//
//	termetry <name or path>      open a dashboard
//	termetry list                dashboards in this folder and the config folder
//	termetry validate <name>     check a file; non-zero exit on errors
//	termetry new [-from <sample>] <name>  write a starter dashboard here
//	termetry edit <name>         open the file in $EDITOR
//	termetry audit               print the audit log's path
//	termetry login               sign the Copilot agent in
//	termetry mcp <name>          serve the config tools over MCP on stdio
//	termetry demo [sample]       open the demo dashboard on built-in data
//	termetry version             print the version (also -version)
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/examples"
	"github.com/neilpeterson/termetry/internal/agent/copilot"
	"github.com/neilpeterson/termetry/internal/app"
	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/guard"
	"github.com/neilpeterson/termetry/internal/history"
	"github.com/neilpeterson/termetry/internal/render/chart"
	"github.com/neilpeterson/termetry/internal/render/pixels"
)

func main() {
	moveOldFolders(os.Stderr)
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// moveOldFolders moves an existing user's folders from the product's old
// name on first run (spec, Direction: The name). It's here, not in run, so
// tests that call run never touch the real folders.
func moveOldFolders(stderr io.Writer) {
	notice, err := config.MoveOldFolders()
	if notice != "" {
		fmt.Fprintln(stderr, notice)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
}

const usage = `usage:
  termetry [flags] <name or path>   open a dashboard
  termetry list                     show the dashboards termetry can find
  termetry validate <name or path>  check a dashboard file (non-zero exit on errors)
  termetry new [-from <sample>] <name>  write a starter dashboard in this folder
  termetry edit <name or path>      open a dashboard file in $EDITOR
  termetry audit                    print the path of the request audit log
  termetry login                     sign termetry's Copilot agent in (its own Copilot home)
  termetry mcp <name or path>       serve the dashboard's config tools over MCP on stdio
  termetry demo [sample]            open the demo dashboard on built-in data (no Azure, nothing saved)
  termetry version                  print the version, commit and build date (also -version)

flags (when opening):
`

type flags struct {
	style, pixels, rng, model string
	params                    paramFlag
	version                   bool
}

// paramFlag is -param name=value, repeatable.
type paramFlag []string

func (p *paramFlag) String() string { return strings.Join(*p, ",") }
func (p *paramFlag) Set(v string) error {
	if !strings.Contains(v, "=") {
		return fmt.Errorf("use name=value")
	}
	*p = append(*p, v)
	return nil
}

// startParams checks -param values against d's parameters: each names a
// parameter once, passes the value rule and, for a choice parameter, is
// one of its choices.
func startParams(d *config.Dashboard, ps paramFlag) (map[string]string, error) {
	out := map[string]string{}
	for _, kv := range ps {
		name, v, _ := strings.Cut(kv, "=")
		if _, ok := d.Param(name); !ok {
			var names []string
			for _, p := range d.Parameters {
				names = append(names, p.Name)
			}
			if len(names) == 0 {
				return nil, fmt.Errorf("-param %s: this dashboard has no parameters", name)
			}
			return nil, fmt.Errorf("-param %s: no parameter named %s (parameters: %s)", name, name, strings.Join(names, ", "))
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("-param %s is given twice", name)
		}
		out[name] = v
	}
	if _, err := d.ResolveParams(out); err != nil {
		return nil, fmt.Errorf("-param %s", strings.TrimPrefix(err.Error(), "parameter "))
	}
	return out, nil
}

func run(args []string, stdout, stderr io.Writer) int {
	catalog.Use() // validation knows the widgets and connectors
	if s, err := config.LoadSettings(); err == nil {
		config.SetShared(s.Connections) // settings.yaml's connections; commands that need settings report a bad file
	}
	fs := flag.NewFlagSet(config.Name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var f flags
	fs.StringVar(&f.style, "style", "", "chart style: "+strings.Join(chart.Names, ", ")+" (default pixels where supported, else blocks)")
	fs.StringVar(&f.pixels, "pixels", "auto", "Kitty graphics for the pixels style: auto, on or off")
	fs.StringVar(&f.rng, "range", "", "time range: "+strings.Join(config.Ranges, ", ")+" (default: the file's)")
	fs.StringVar(&f.model, "model", "", "agent model (default: settings file, else Copilot's default)")
	fs.Var(&f.params, "param", "a dashboard parameter's starting value, name=value (repeatable)")
	fs.BoolVar(&f.version, "version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if f.version || len(rest) == 1 && rest[0] == "version" {
		fmt.Fprintln(stdout, buildInfo())
		return 0
	}
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}
	switch rest[0] {
	case "list":
		return list(stdout)
	case "validate":
		return need(rest, stderr, func(n string) int { return validate(n, stdout, stderr) })
	case "new":
		return newCommand(rest[1:], stdout, stderr)
	case "edit":
		return need(rest, stderr, func(n string) int { return edit(n, stderr) })
	case "login":
		if err := copilot.Login(os.Stdin, stdout, stderr); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "mcp":
		return need(rest, stderr, func(n string) int { return serveMCP(n, stderr) })
	case "audit":
		fmt.Fprintln(stdout, guard.AuditPath())
		return 0
	case "demo":
		if len(rest) > 2 {
			fmt.Fprintln(stderr, "usage: termetry demo [sample]")
			return 2
		}
		if code := checkFlags(f, stderr); code != 0 {
			return code
		}
		name := examples.DefaultDemo
		if len(rest) == 2 {
			name = rest[1]
		}
		return openDemo(name, f, stderr)
	}
	if len(rest) > 1 {
		fs.Usage()
		return 2
	}
	if code := checkFlags(f, stderr); code != 0 {
		return code
	}
	return open(rest[0], f, stderr)
}

// checkFlags checks the flags for opening a dashboard.
func checkFlags(f flags, stderr io.Writer) int {
	if f.style != "" && !chart.Valid(f.style) {
		fmt.Fprintf(stderr, "-style %q: use one of %s\n", f.style, strings.Join(chart.Names, ", "))
		return 2
	}
	if f.rng != "" && indexOf(config.Ranges, f.rng) < 0 {
		fmt.Fprintf(stderr, "-range %q: use one of %s\n", f.rng, strings.Join(config.Ranges, ", "))
		return 2
	}
	if f.pixels != "auto" && f.pixels != "on" && f.pixels != "off" {
		fmt.Fprintln(stderr, "-pixels: use auto, on or off")
		return 2
	}
	return 0
}

func indexOf(set []string, v string) int {
	for i, s := range set {
		if s == v {
			return i
		}
	}
	return -1
}

func need(rest []string, stderr io.Writer, fn func(string) int) int {
	if len(rest) != 2 {
		fmt.Fprintf(stderr, "usage: termetry %s <name>\n", rest[0])
		return 2
	}
	return fn(rest[1])
}

func list(stdout io.Writer) int {
	es := config.List()
	if len(es) == 0 {
		fmt.Fprintf(stdout, "no dashboards in this folder or %s\nstart one with: termetry new <name>\n", config.DashboardDir())
		return 0
	}
	wd, _ := os.Getwd()
	for _, e := range es {
		where := e.Path
		if rel, err := filepath.Rel(wd, e.Path); err == nil && !strings.HasPrefix(rel, "..") {
			where = rel
		}
		fmt.Fprintf(stdout, "%-24s %s\n", e.Name, where)
	}
	return 0
}

func validate(name string, stdout, stderr io.Writer) int {
	path, err := config.Find(name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if _, err := config.LoadSettings(); err != nil { // its connections are part of every dashboard
		fmt.Fprintln(stderr, err)
		return 1
	}
	d, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if ph := config.Placeholders(d); len(ph) > 0 {
		fmt.Fprintf(stdout, "%s: valid; fill in the <placeholders> for: %s\n", filepath.Base(path), strings.Join(ph, ", "))
		return 0
	}
	fmt.Fprintf(stdout, "%s: valid (%d panes)\n", filepath.Base(path), len(d.Panes))
	return 0
}

// newFlags are `termetry new`'s flags.
func newFlags(stderr io.Writer) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet("termetry new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", examples.DefaultNew, "the sample to start from: "+strings.Join(examples.Names(), ", "))
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: termetry new [-from <sample>] <name>")
		fs.PrintDefaults()
	}
	return fs, from
}

// newCommand runs `termetry new [-from <sample>] <name>`.
func newCommand(args []string, stdout, stderr io.Writer) int {
	fs, from := newFlags(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	s, ok := findSample(*from, stderr)
	if !ok {
		return 1
	}
	return newDashboard(fs.Arg(0), s, stdout, stderr)
}

// topName is the dashboard's name line (panes' keys are indented).
var topName = regexp.MustCompile(`(?m)^name: [^\r\n]*`)

// newDashboard writes sample s as <name>.yaml in the current folder.
func newDashboard(name string, s examples.Named, stdout, stderr io.Writer) int {
	base := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(name), ".yaml"), ".yml")
	path := base + ".yaml"
	if _, err := os.Stat(path); err == nil {
		fmt.Fprintf(stderr, "%s already exists\n", path)
		return 1
	}
	src := topName.ReplaceAll(s.YAML, []byte("name: "+base))
	src = bytes.Replace(src, []byte("termetry examples/"+s.File), []byte("termetry "+base), 1)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s: fill in the <placeholders> with your resource IDs, then run: termetry %s\n", path, base)
	return 0
}

func edit(name string, stderr io.Writer) int {
	path, err := config.Find(name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
		if runtime.GOOS == "windows" {
			ed = "notepad"
		}
	}
	parts := strings.Fields(ed)
	cmd := exec.Command(parts[0], append(parts[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func open(name string, f flags, stderr io.Writer) int {
	path, err := config.Find(name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	d, err := config.Parse(raw)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", filepath.Base(path), err)
		return 1
	}
	params, err := startParams(d, f.params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	settings, err := config.LoadSettings()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if f.model != "" {
		settings.Agent.Model = f.model
	}

	cs := catalog.Connectors()
	conns := openDefault(cs) // on failure panes show the error; the dashboard still opens
	hist := history.Default()
	hist.SaveBytes(path, raw, history.ByStart, "opened")

	comp := compositor(f)
	live := &liveParams{vals: params}
	chatPanel, bindChat := newChat(path, hist, settings, conns, live)
	m := app.New(app.Options{
		Path:        path,
		Dashboard:   d,
		Connectors:  cs,
		Connections: conns,
		Loader:      data.NewLoader(filepath.Join(config.CacheDir(), "data")),
		Style:       f.style,
		Range:       f.rng,
		Pixels:      comp,
		History:     hist,
		Chat:        chatPanel,
		Params:      params,
		OnParams:    live.set,
	})
	prog := program(m, comp, bindChat)

	prev := d
	stop, err := config.Watch(path, func(nd *config.Dashboard, raw []byte, err error) {
		if err != nil {
			prog.Send(app.ReloadMsg{Err: err})
			return
		}
		hist.SaveBytes(path, raw, history.ByFile, history.Summarize(prev, nd))
		prev = nd
		prog.Send(app.ReloadMsg{Dashboard: nd})
	})
	if err == nil {
		defer stop()
	}
	return runProgram(prog, comp, stderr)
}

// compositor is the pixels compositor the -pixels flag asks for.
func compositor(f flags) *pixels.Compositor {
	on := f.pixels == "on" || (f.pixels == "auto" && pixels.Detect(os.Getenv))
	cw, ch := pixels.CellSize()
	return pixels.New(on, cw, ch)
}

// program is the full-screen program for m, wired to the compositor and
// the chat.
func program(m tea.Model, comp *pixels.Compositor, bindChat func(*tea.Program)) *tea.Program {
	prog := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion())
	comp.Send = prog.Send
	bindChat(prog)
	return prog
}

func runProgram(prog *tea.Program, comp *pixels.Compositor, stderr io.Writer) int {
	_, err := prog.Run()
	if comp.Enabled {
		fmt.Print(pixels.Cleanup)
	}
	if err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
