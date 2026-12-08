package chat

import (
	"encoding/base64"
	"math"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

// The fly-in, full screen, text selection and copy (spec component 15).

const copiedFor = 1500 * time.Millisecond

// view is what the last frame drew: the transcript's rect inside the panel,
// the first line shown, and every line, so the mouse maps to text.
type view struct {
	hist  render.Rect
	start int
	lines []line
}

type pos struct{ line, col int }

type selection struct {
	on, drag bool
	a, b     pos
}

// Step advances the slide animations one tick (about 150ms end to end).
func (p *Panel) Step() {
	step := func(v *float64, on bool) {
		if on {
			*v = math.Min(1, *v+0.2)
		} else {
			*v = math.Max(0, *v-0.25)
		}
	}
	step(&p.t, p.open)
	step(&p.ft, p.full)
}

// Visible is true while any of the panel is on screen (open, or sliding out).
func (p *Panel) Visible() bool { return p.open || p.t > 0 }

func easeOut(t float64) float64 { return 1 - math.Pow(1-t, 3) }

// Place draws the panel at its fly-in and full-screen position over c. side
// is where the side panel rests (it ends at c's right edge); full screen
// widens it to the whole width. It returns the rect the panel covers.
func (p *Panel) Place(c *render.Canvas, side render.Rect, t theme.Theme) render.Rect {
	if !p.Visible() {
		p.screen = render.Rect{}
		return p.screen
	}
	x0 := int(math.Round(float64(side.X) * (1 - easeOut(p.ft)))) // side panel → full width
	pw := c.W - x0
	off := int(math.Round((1 - easeOut(p.t)) * float64(pw))) // slides in from the right
	sub := render.NewCanvas(pw, side.H)
	p.Draw(sub, render.Rect{W: pw, H: side.H}, t)
	for y := 0; y < side.H && side.Y+y < c.H; y++ {
		copy(c.Cells[(side.Y+y)*c.W+x0+off:(side.Y+y+1)*c.W], sub.Cells[y*pw:y*pw+pw-off])
	}
	p.screen = render.Rect{X: x0 + off, Y: side.Y, W: pw - off, H: side.H}
	return p.screen
}

// Rect is where the panel was drawn on screen in the last frame.
func (p *Panel) Rect() render.Rect { return p.screen }

// TakeOSC returns a pending OSC 52 clipboard write, once.
func (p *Panel) TakeOSC() string {
	s := p.osc
	p.osc = ""
	return s
}

// at maps a screen point to a transcript position; ok is false outside the
// transcript unless clamp, which pins points above or below it to the first
// or last line shown.
func (p *Panel) at(x, y int, clamp bool) (pos, bool) {
	v := p.view
	lx, ly := x-p.screen.X-v.hist.X, y-p.screen.Y-v.hist.Y
	inside := lx >= 0 && lx < v.hist.W && ly >= 0 && ly < v.hist.H
	if len(v.lines) == 0 || (!inside && !clamp) {
		return pos{}, false
	}
	lx = max(0, min(v.hist.W, lx))
	ly = max(0, min(v.hist.H-1, ly))
	l := v.start + ly
	if l >= len(v.lines) {
		l, lx = len(v.lines)-1, v.hist.W
	}
	return pos{l, lx}, true
}

// Mouse handles the mouse over the panel, or a drag that started in it: the
// wheel scrolls the transcript, a drag selects and release copies.
// handled is false when the event belongs to the dashboard.
func (p *Panel) Mouse(msg tea.MouseMsg) (cmd tea.Cmd, handled bool) {
	if !p.Visible() || (!p.sel.drag && !p.screen.Contains(msg.X, msg.Y)) {
		return nil, false
	}
	v := p.view
	switch {
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonWheelUp:
		p.Scroll(3)
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonWheelDown:
		p.Scroll(-3)
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		p.focus = p.open
		p.sel = selection{}
		if at, ok := p.at(msg.X, msg.Y, false); ok {
			p.sel = selection{on: true, drag: true, a: at, b: at}
		}
	case p.sel.drag && msg.Action == tea.MouseActionMotion:
		if at, ok := p.at(msg.X, msg.Y, true); ok {
			p.sel.b = at
		}
		if top := p.screen.Y + v.hist.Y; msg.Y < top { // past the edge scrolls
			p.scroll = min(p.maxScroll, p.scroll+1)
		} else if msg.Y >= top+v.hist.H && p.scroll > 0 {
			p.scroll--
		}
	case p.sel.drag && msg.Action == tea.MouseActionRelease:
		p.sel.drag = false
		if p.sel.a == p.sel.b { // a click, not a drag
			p.sel = selection{}
			return nil, true
		}
		return p.copyText(p.selText()), true
	}
	return nil, true
}

// selRange orders the selection's ends.
func (p *Panel) selRange() (pos, pos) {
	a, b := p.sel.a, p.sel.b
	if b.line < a.line || (b.line == a.line && b.col < a.col) {
		a, b = b, a
	}
	return a, b
}

// selCols is the selected column span of a line, if any.
func (p *Panel) selCols(l, w int) (int, int, bool) {
	if !p.sel.on || p.sel.a == p.sel.b {
		return 0, 0, false
	}
	a, b := p.selRange()
	if l < a.line || l > b.line {
		return 0, 0, false
	}
	x0, x1 := 0, w
	if l == a.line {
		x0 = a.col
	}
	if l == b.line {
		x1 = b.col
	}
	return x0, x1, x1 > x0
}

// selText is the selected text: line markers dropped, wrapped lines joined
// back with a space, line breaks kept.
func (p *Panel) selText() string {
	a, b := p.selRange()
	var out strings.Builder
	ls := p.view.lines
	for i := a.line; i <= b.line && i < len(ls); i++ {
		l := ls[i]
		full := []rune(l.prefix + l.text)
		plen := len([]rune(l.prefix))
		x0, x1, ok := p.selCols(i, len(full))
		if i > a.line {
			if l.soft {
				out.WriteString(" ")
			} else {
				out.WriteString("\n")
			}
		}
		if !ok {
			continue
		}
		x0, x1 = max(x0, plen), min(x1, len(full))
		if x1 > x0 {
			out.WriteString(strings.TrimRight(strings.TrimSuffix(string(full[x0:x1]), "▌"), " "))
		}
	}
	return strings.TrimSpace(out.String())
}

// copyText puts s on the clipboard: through the OS clipboard tool when there
// is one, and always through OSC 52 (written with the next frame), so it also
// works over SSH.
func (p *Panel) copyText(s string) tea.Cmd {
	if s == "" {
		return nil
	}
	p.copied, p.copiedAt = len([]rune(s)), p.now()
	p.osc = "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x07"
	return func() tea.Msg {
		NativeCopy(s)
		return nil
	}
}

// NativeCopy writes s with the OS clipboard tool (pbcopy, clip, wl-copy or
// xclip), if there is one. Tests replace it.
var NativeCopy = func(s string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "windows":
		cmd = exec.Command("clip")
	default:
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.Command("wl-copy")
		} else if _, err := exec.LookPath("xclip"); err == nil {
			cmd = exec.Command("xclip", "-selection", "clipboard")
		} else {
			return
		}
	}
	cmd.Stdin = strings.NewReader(s)
	_ = cmd.Run()
}

// wrapSoft wraps like Wrap and marks the lines that continue the one above.
func wrapSoft(s string, w int) ([]string, []bool) {
	var out []string
	var soft []bool
	for _, para := range strings.Split(s, "\n") {
		for i, l := range Wrap(para, w) {
			out = append(out, l)
			soft = append(soft, i > 0)
		}
	}
	return out, soft
}
