package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/check"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/render"
)

// checkConns opens the connections `termetry check` reads through; tests
// replace it.
var checkConns = func([]connect.Connector) map[string]connect.Connection { return nil }

// checkNow is the clock the window ends at; tests replace it.
var checkNow = time.Now

const checkUsage = `usage: termetry check [-range <range>] [-param name=value] [-json] [-strict] <name or path>

Runs every pane's queries the way the dashboard would and reports what each
pane would show. Exit 1 on errors (a bad file, a query error, data a pane
can't show); warnings (no data, a row cap, slow, not run) exit 0 unless -strict.
`

// checkCommand runs `termetry check` (#167).
func checkCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("termetry check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rng := fs.String("range", "", "time range: "+strings.Join(config.Ranges, ", ")+" (default: the file's)")
	var params paramFlag
	fs.Var(&params, "param", "a parameter's value, name=value (repeatable; default: its default)")
	asJSON := fs.Bool("json", false, "write the report as JSON")
	strict := fs.Bool("strict", false, "exit 1 on warnings too")
	fs.Usage = func() {
		fmt.Fprint(stderr, checkUsage)
		fs.PrintDefaults()
	}
	names, err := parseAnywhere(fs, args)
	if err != nil {
		return 2
	}
	if len(names) != 1 {
		fs.Usage()
		return 2
	}
	if *rng != "" && indexOf(config.Ranges, *rng) < 0 {
		fmt.Fprintf(stderr, "-range %q: use one of %s\n", *rng, strings.Join(config.Ranges, ", "))
		return 2
	}
	if _, err := config.LoadSettings(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	path, _, d, err := load(names[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	sel, err := startParams(d, params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	res, err := d.Resolve(sel)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	r := *rng
	if r == "" {
		r = d.Range
	}
	w := data.PresetWindow(data.Presets[data.PresetIndex(r)].Label, checkNow())
	cs := catalog.Connectors()
	rep := check.Run(context.Background(), res, check.Options{
		File: filepath.Base(path), Window: w, Connectors: cs, Connections: checkConns(cs),
	})
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(rep)
	} else {
		printReport(stdout, rep)
	}
	if rep.Status == check.Error || *strict && rep.Status == check.Warn {
		return 1
	}
	return 0
}

// parseAnywhere parses fs's flags before and after the names (agents
// often write `termetry check mydash -json`), returning the names.
func parseAnywhere(fs *flag.FlagSet, args []string) ([]string, error) {
	var names []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return names, nil
		}
		names = append(names, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// printReport writes the report for people: a line per pane, its problems
// indented under it, then the totals. Control characters in titles and
// server messages are replaced, as on screen (#259).
func printReport(w io.Writer, r check.Report) {
	out := safeWriter{w}
	fmt.Fprintf(out, "%s · %s (%s to %s, %s grain) · %s\n", r.File, r.Range,
		r.Start.Local().Format("Jan 2 15:04"), r.End.Local().Format("Jan 2 15:04"), short(r.Grain), plural(len(r.Panes), "pane", "panes"))
	for _, p := range r.Panes {
		title := p.Title
		if title == "" {
			title = "(untitled)"
		}
		what := "no queries"
		if len(p.Queries) > 0 {
			what = fmt.Sprintf("%s · %s · %s", plural(len(p.Queries), "query", "queries"), plural(p.Series, "series", "series"), plural(p.Rows, "row", "rows"))
			if p.Took > 0 {
				what += " · " + seconds(p.Took)
			}
		}
		fmt.Fprintf(out, "%-5s %2d %-28s %-8s %s\n", p.Status, p.Index, clip(title, 28), p.Type, what)
		for _, q := range p.Queries {
			if len(p.Queries) < 2 && q.Error == "" {
				continue // the pane's line says it all
			}
			line := q.Connection
			if q.Caption != "" {
				line += ": " + q.Caption
			}
			if q.Error == "" {
				line += fmt.Sprintf(" · %s · %s", plural(q.Rows, "row", "rows"), seconds(q.Took))
			}
			fmt.Fprintf(out, "         %s\n", line)
		}
		for _, pr := range p.Problems {
			fmt.Fprintf(out, "         %s\n", pr)
		}
	}
	fmt.Fprintf(out, "%s, %s, %s\n", plural(r.OK, "ok", "ok"), plural(r.Warnings, "warning", "warnings"), plural(r.Errors, "error", "errors"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func seconds(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

// short drops a duration's zero units: 5m0s → 5m.
func short(s string) string {
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// safeWriter writes text with its control characters replaced (render.Safe),
// so a server's error message can't write an escape sequence (#259).
type safeWriter struct{ w io.Writer }

func (s safeWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(s.w, render.Safe(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
