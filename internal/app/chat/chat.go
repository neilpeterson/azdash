// Package chat is the agent panel (UI only): a transcript of user messages,
// tool lines, the streamed reply and the applied diff, over an input line.
// The model runs behind an agent.Provider; events arrive as Bubble Tea
// messages, so the UI never blocks (spec component 15).
package chat

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/tools"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

// Examples are what tab cycles through in the input.
var Examples = []string{
	"set the range to 7 days",
	"use the lagoon theme",
	"make the first pane full width",
	"move the last pane to the top",
	"add a table of the slowest requests",
}

var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

type role int

const (
	roleUser role = iota
	roleText
	roleTool
	roleDiff
	roleNote
	roleError
)

type entry struct {
	role role
	text string
	tool string
	done bool
	err  error
	diff []string
}

// Panel implements app.Chat.
type Panel struct {
	prov  agent.Provider
	tools []tools.Tool
	now   func() time.Time

	sess     agent.Session
	starting bool
	pending  string // the message waiting for the session to start
	events   <-chan agent.Event
	busy     bool

	open, focus bool
	input       []rune
	msgs        []*entry
	sug         int
	scroll      int // lines up from the bottom
	maxScroll   int

	t, ft    float64 // fly-in and full-screen progress, 0..1
	full     bool    // full screen (ctrl+f)
	sel      selection
	view     view        // what the last frame drew, for mouse mapping
	screen   render.Rect // where the panel is on screen this frame
	copied   int
	copiedAt time.Time
	osc      string // pending OSC 52 clipboard write
}

// New makes a panel; the session starts on the first message.
func New(p agent.Provider, ts []tools.Tool) *Panel {
	return &Panel{prov: p, tools: ts, now: time.Now}
}

// messages the panel sends itself
type startedMsg struct {
	p    *Panel
	sess agent.Session
	err  error
}

type eventMsg struct {
	p  *Panel
	ch <-chan agent.Event
	ev agent.Event
	ok bool
}

func (p *Panel) Init() tea.Cmd { return nil }
func (p *Panel) IsOpen() bool  { return p.open }
func (p *Panel) Focused() bool { return p.open && p.focus }
func (p *Panel) Open()         { p.open, p.focus = true, true }
func (p *Panel) Full() bool    { return p.full }

// Close starts the fly-out; full screen and any selection reset, so the next
// open is the side panel again.
func (p *Panel) Close()        { p.open, p.focus, p.full, p.sel = false, false, false, selection{} }
func (p *Panel) Focus(on bool) { p.focus = on }
func (p *Panel) Busy() bool    { return p.busy || p.starting }

// Animating is true while a turn runs (the spinner moves), the panel slides,
// or the copied note shows.
func (p *Panel) Animating() bool {
	return (p.open && p.Busy()) ||
		(p.open && p.t < 1) || (!p.open && p.t > 0) ||
		(p.full && p.ft < 1) || (!p.full && p.ft > 0) ||
		p.now().Sub(p.copiedAt) < copiedFor+100*time.Millisecond
}

func (p *Panel) Scroll(d int) { p.scroll = max(0, min(p.maxScroll, p.scroll-d)) }

func (p *Panel) add(e *entry) *entry {
	p.msgs = append(p.msgs, e)
	p.scroll = 0
	return e
}

// Key handles a key while the panel is focused.
func (p *Panel) Key(k tea.KeyMsg) tea.Cmd {
	switch k.Type {
	case tea.KeyCtrlF:
		p.full = !p.full
	case tea.KeyCtrlY:
		for i := len(p.msgs) - 1; i >= 0; i-- {
			if e := p.msgs[i]; e.role == roleText {
				return p.copyText(strings.TrimSpace(e.text))
			}
		}
	case tea.KeyEsc:
		if p.sel.on { // the first esc drops a selection
			p.sel = selection{}
			return nil
		}
		if p.Busy() {
			p.stop()
			return nil
		}
		p.Close()
	case tea.KeyEnter:
		text := strings.TrimSpace(string(p.input))
		if text == "" || p.Busy() {
			return nil
		}
		p.input = nil
		return p.send(text)
	case tea.KeyBackspace:
		if n := len(p.input); n > 0 {
			p.input = p.input[:n-1]
		}
	case tea.KeyCtrlU:
		p.input = nil
	case tea.KeyTab:
		p.input = []rune(Examples[p.sug%len(Examples)])
		p.sug++
	case tea.KeyShiftTab:
		p.sug = (p.sug + len(Examples) - 2) % len(Examples)
		p.input = []rune(Examples[p.sug])
		p.sug++
	case tea.KeySpace:
		p.input = append(p.input, ' ')
	case tea.KeyUp, tea.KeyPgUp:
		p.Scroll(3)
	case tea.KeyDown, tea.KeyPgDown:
		p.Scroll(-3)
	case tea.KeyRunes:
		p.input = append(p.input, k.Runes...)
	}
	return nil
}

func (p *Panel) stop() {
	if p.sess != nil && p.busy {
		p.sess.Stop()
	}
	p.busy, p.starting, p.pending, p.events = false, false, "", nil
	p.finishTools(false)
	p.add(&entry{role: roleNote, text: "■ stopped"})
}

// finishTools marks open tool lines done (a turn ended).
func (p *Panel) finishTools(ok bool) {
	for _, e := range p.msgs {
		if e.role == roleTool && !e.done {
			e.done = true
			if !ok && e.err == nil {
				e.err = context.Canceled
			}
		}
	}
}

func (p *Panel) send(text string) tea.Cmd {
	p.add(&entry{role: roleUser, text: text})
	if p.sess == nil {
		p.starting, p.pending = true, text
		prov, ts := p.prov, p.tools
		return func() tea.Msg {
			s, err := prov.Start(context.Background(), ts)
			return startedMsg{p: p, sess: s, err: err}
		}
	}
	return p.turn(text)
}

func (p *Panel) turn(text string) tea.Cmd {
	ch, err := p.sess.Send(context.Background(), text)
	if err != nil {
		p.add(&entry{role: roleError, text: err.Error()})
		return nil
	}
	p.busy, p.events = true, ch
	return p.wait(ch)
}

func (p *Panel) wait(ch <-chan agent.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		return eventMsg{p: p, ch: ch, ev: ev, ok: ok}
	}
}

// Update handles the panel's own messages.
func (p *Panel) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case startedMsg:
		if msg.p != p {
			return nil, false
		}
		if !p.starting { // stopped while starting
			if msg.sess != nil {
				p.sess = msg.sess
			}
			return nil, true
		}
		p.starting = false
		if msg.err != nil {
			p.add(&entry{role: roleError, text: msg.err.Error()})
			p.pending = ""
			return nil, true
		}
		p.sess = msg.sess
		text := p.pending
		p.pending = ""
		return p.turn(text), true
	case eventMsg:
		if msg.p != p {
			return nil, false
		}
		if msg.ch != p.events { // a stopped turn's leftovers
			return nil, true
		}
		if !msg.ok {
			p.busy, p.events = false, nil
			p.finishTools(true)
			return nil, true
		}
		p.on(msg.ev)
		if !p.busy {
			return nil, true
		}
		return p.wait(msg.ch), true
	}
	return nil, false
}

func (p *Panel) on(ev agent.Event) {
	last := func() *entry {
		if n := len(p.msgs); n > 0 {
			return p.msgs[n-1]
		}
		return nil
	}
	switch ev.Kind {
	case agent.Text:
		if l := last(); l != nil && l.role == roleText {
			l.text += ev.Text
		} else {
			p.add(&entry{role: roleText, text: strings.TrimLeft(ev.Text, "\n")})
		}
		p.scroll = 0
	case agent.ToolStart:
		p.add(&entry{role: roleTool, tool: ev.Tool})
	case agent.ToolDone:
		for i := len(p.msgs) - 1; i >= 0; i-- {
			if e := p.msgs[i]; e.role == roleTool && e.tool == ev.Tool && !e.done {
				e.done, e.err = true, ev.Err
				break
			}
		}
	case agent.Change:
		p.add(&entry{role: roleDiff, diff: ev.Diff})
	case agent.Error:
		p.busy, p.events = false, nil
		p.finishTools(false)
		p.add(&entry{role: roleError, text: ev.Err.Error()})
	case agent.Done:
		p.busy, p.events = false, nil
		p.finishTools(true)
	}
}

// ---------- drawing ----------

var toolLabels = map[string]string{
	"get_dashboard": "reading the dashboard",
	"add_pane":      "adding a pane",
	"update_pane":   "changing a pane",
	"remove_pane":   "removing a pane",
	"move_pane":     "moving a pane",
	"set_range":     "setting the range",
	"set_theme":     "setting the theme",
}

func toolLabel(n string) string {
	if l, ok := toolLabels[n]; ok {
		return l
	}
	return n
}

type line struct {
	soft     bool // continues the line above (a wrap, not a line break)
	prefix   string
	prefixFg render.RGB
	text     string
	fg       render.RGB
	bold     bool
	bg       *render.RGB
}

// Wrap breaks s into lines of at most w runes on word boundaries.
func Wrap(s string, w int) []string {
	if w < 4 {
		return []string{s}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		cur := ""
		for _, word := range strings.Fields(para) {
			for render.Width(word) > w { // break very long words (resource IDs)
				if cur != "" {
					out = append(out, cur)
					cur = ""
				}
				r := []rune(word)
				out = append(out, string(r[:w]))
				word = string(r[w:])
			}
			if cur != "" && render.Width(cur)+1+render.Width(word) > w {
				out = append(out, cur)
				cur = ""
			}
			if cur != "" {
				cur += " "
			}
			cur += word
		}
		out = append(out, cur)
	}
	return out
}

func (p *Panel) spin() string {
	return string(spinner[int(p.now().UnixMilli()/80)%len(spinner)])
}

func (p *Panel) lines(w int, t theme.Theme) []line {
	var out []line
	g0, g1 := t.G.At(0), t.G.At(0.5)
	userBg := render.Lerp(render.Bg, g0, 0.12)
	header := false
	agentHeader := func() {
		if !header {
			out = append(out, line{}, line{prefix: "◆ ", prefixFg: g1, text: config.Name, fg: render.Title, bold: true})
			header = true
		}
	}
	for _, e := range p.msgs {
		switch e.role {
		case roleUser:
			out = append(out, line{})
			ls, soft := wrapSoft(e.text, w-3)
			for i, l := range ls {
				out = append(out, line{soft: soft[i], prefix: "▍ ", prefixFg: g0, text: l, fg: render.Title, bg: &userBg})
			}
			header = false
		case roleTool:
			agentHeader()
			mark, col := p.spin(), render.Dim
			switch {
			case e.done && e.err != nil && e.err != context.Canceled:
				mark, col = "✗", t.C5
			case e.done && e.err != nil:
				mark, col = "■", render.Dim
			case e.done:
				mark, col = "✓", g0
			}
			out = append(out, line{prefix: "  " + mark + " ", prefixFg: col, text: toolLabel(e.tool), fg: render.Dim})
			if e.err != nil && e.err != context.Canceled {
				for _, l := range Wrap(e.err.Error(), w-6) {
					out = append(out, line{prefix: "    ", text: l, fg: render.Dim})
				}
			}
		case roleText:
			agentHeader()
			ls, soft := wrapSoft(strings.TrimSpace(e.text), w-2)
			for i, l := range ls {
				if i == len(ls)-1 && p.busy && e == p.msgs[len(p.msgs)-1] {
					l += "▌"
				}
				out = append(out, line{soft: soft[i], prefix: "  ", text: l, fg: render.Text})
			}
		case roleDiff:
			agentHeader()
			out = append(out, p.diffLines(e, w, t)...)
		case roleNote:
			out = append(out, line{prefix: "  ", text: e.text, fg: render.Dim})
		case roleError:
			agentHeader()
			ls, soft := wrapSoft(e.text, w-4)
			for i, l := range ls {
				pre := "    "
				if i == 0 {
					pre = "  ✗ "
				}
				out = append(out, line{soft: soft[i], prefix: pre, prefixFg: t.C5, text: l, fg: render.Text})
			}
		}
	}
	if p.Busy() {
		last := p.msgs[len(p.msgs)-1]
		if last.role != roleText && !(last.role == roleTool && !last.done) {
			agentHeader()
			out = append(out, line{prefix: "  " + p.spin() + " ", prefixFg: g1, text: "thinking", fg: render.Dim})
		}
	}
	return out
}

func (p *Panel) diffLines(e *entry, w int, t theme.Theme) []line {
	bw := w - 2
	g0 := t.G.At(0)
	title := "─ applied "
	top := "╭" + title + strings.Repeat("─", max(0, bw-2-render.Width(title))) + "╮"
	bot := "╰" + strings.Repeat("─", max(0, bw-2)) + "╯"
	out := []line{{}, {prefix: "  ", text: top, fg: render.Border}}
	row := func(prefix string, pfg render.RGB, text string, fg render.RGB) {
		inner := bw - 4 - render.Width(prefix)
		text = render.Clip(text, inner)
		pad := strings.Repeat(" ", max(0, inner-render.Width(text)))
		out = append(out, line{prefix: "  │ " + prefix, prefixFg: pfg, text: text + pad + " │", fg: fg})
	}
	const maxRows = 14
	for i, d := range e.diff {
		if i == maxRows {
			row("  ", render.Dim, "… "+itoa(len(e.diff)-maxRows)+" more lines", render.Dim)
			break
		}
		op, rest := " ", strings.TrimPrefix(d, "  ")
		if len(d) >= 2 && d[1] == ' ' {
			op, rest = d[:1], d[2:]
		}
		col := render.Dim
		switch op {
		case "+":
			col = g0
		case "-":
			col = t.C5
		}
		fg := render.Text
		if op == " " {
			fg = render.Dim
		}
		row(op+" ", col, rest, fg)
	}
	row("", render.Dim, "", render.Dim)
	row("✓ ", g0, "saved · u undoes it (outside the chat)", g0)
	return append(out, line{prefix: "  ", text: bot, fg: render.Border})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// Draw renders the panel into r.
func (p *Panel) Draw(c *render.Canvas, r render.Rect, t theme.Theme) {
	g0, g1 := t.G.At(0), t.G.At(0.5)
	c.Fill(r, render.Bg)
	border := render.Border
	if p.focus {
		border = render.Lerp(render.Border, g0, 0.6)
	}
	c.Frame(r, border)
	x := c.Text(r.X+2, r.Y, " ◆ ", g1, true)
	c.Text(x, r.Y, "agent ", render.Title, true)
	switch {
	case p.now().Sub(p.copiedAt) < copiedFor:
		c.RightText(r.X+r.W-2, r.Y, " ✓ copied "+itoa(p.copied)+" chars ", g0, true)
	case p.full:
		c.RightText(r.X+r.W-2, r.Y, " full screen · ctrl+f side panel ", render.Dim, false)
	case p.prov != nil:
		c.RightText(r.X+r.W-2, r.Y, " "+p.prov.Name()+" ", render.Dim, false)
	}

	in := render.Rect{X: r.X + 2, Y: r.Y + 1, W: r.W - 4, H: r.H - 2}
	const inputH = 3
	hist := render.Rect{X: in.X, Y: in.Y, W: in.W, H: in.H - inputH - 1}
	p.view = view{hist: hist}

	if len(p.msgs) == 0 {
		y := hist.Y + 1
		c.Text(hist.X, y, "Describe a change to this dashboard.", render.Title, true)
		y++
		for _, l := range Wrap("Changes apply at once and are saved as versions: u undoes, H shows the history.", hist.W) {
			y++
			c.Text(hist.X, y, l, render.Dim, false)
		}
		y += 3
		c.Text(hist.X, y, "try", render.Dim, false)
		for i, s := range Examples {
			col, mark := render.Text, "  › "
			if p.focus && i == p.sug%len(Examples) {
				col, mark = render.Title, "  ▸ "
			}
			c.Text(hist.X, y+1+i, render.Clip(mark+s, hist.W), col, false)
		}
	} else {
		ls := p.lines(hist.W, t)
		p.maxScroll = max(0, len(ls)-hist.H)
		p.scroll = min(p.scroll, p.maxScroll)
		start := max(0, len(ls)-hist.H-p.scroll)
		end := min(len(ls), start+hist.H)
		p.view = view{hist: hist, start: start, lines: ls}
		selBg := render.Lerp(render.Bg, g1, 0.4)
		for i, l := range ls[start:end] {
			y := hist.Y + i
			if l.bg != nil {
				for x := hist.X - 1; x < hist.X+hist.W+1; x++ {
					c.Paint(x, y, *l.bg)
				}
			}
			x := c.Text(hist.X, y, l.prefix, l.prefixFg, true)
			c.Text(x, y, render.Clip(l.text, hist.X+hist.W-x), l.fg, l.bold)
			if a, b, ok := p.selCols(start+i, hist.W); ok {
				for cx := a; cx < b; cx++ {
					c.Paint(hist.X+cx, y, selBg)
				}
			}
		}
		if p.scroll > 0 {
			c.RightText(hist.X+hist.W, hist.Y+hist.H-1, " ↓ "+itoa(p.scroll)+" more ", render.Dim, false)
		}
	}

	// input box
	ib := render.Rect{X: in.X - 1, Y: in.Y + in.H - inputH, W: in.W + 2, H: inputH}
	ibc := render.Border
	if p.focus {
		ibc = g0
	}
	c.Frame(ib, ibc)
	y := ib.Y + 1
	x = c.Text(ib.X+2, y, "› ", g0, true)
	avail := ib.W - 6
	switch {
	case p.Busy():
		x = c.Text(x, y, p.spin()+" working", render.Dim, false)
		c.Text(x+3, y, "esc stop", render.Dim, false)
	case len(p.input) == 0:
		if p.focus {
			c.Set(x, y, '▏', render.Title, false)
			c.Text(x+1, y, render.Clip("ask for a change…   tab for ideas", avail-1), render.Dim, false)
		} else {
			c.Text(x, y, "press / to chat", render.Dim, false)
		}
	default:
		in := p.input
		if len(in) > avail-1 {
			in = in[len(in)-(avail-1):]
		}
		x = c.Text(x, y, string(in), render.Title, false)
		if p.focus {
			c.Set(x, y, '▏', render.Title, false)
		}
	}
}
