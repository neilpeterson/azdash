package chat

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/agent/fake"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

const reply = "The first pane now spans the full width of the dashboard, and the other two panes share the row below it.\nNothing else changed."

// place draws the panel the way the app does: a 160x40 screen, the side
// panel resting at x 112 below a 2-row header.
func place(p *Panel) (*render.Canvas, render.Rect) {
	c := render.NewCanvas(160, 40)
	return c, p.Place(c, render.Rect{X: 112, Y: 2, W: 48, H: 38}, theme.Default)
}

func settle(p *Panel) {
	for i := 0; i < 30; i++ {
		p.Step()
	}
}

// screenAt is the screen cell of a transcript line and column.
func screenAt(p *Panel, l, col int) (int, int) {
	v := p.view
	return p.screen.X + v.hist.X + col, p.screen.Y + v.hist.Y + l - v.start
}

func mouse(p *Panel, x, y int, a tea.MouseAction) tea.Cmd {
	cmd, _ := p.Mouse(tea.MouseMsg{X: x, Y: y, Action: a, Button: tea.MouseButtonLeft})
	return cmd
}

func TestFlyInAndFullScreen(t *testing.T) {
	p, _, _ := panel(t, nil)
	if _, r := place(p); !r.Empty() {
		t.Fatalf("closed panel drawn: %+v", r)
	}
	p.Open()
	p.Step()
	_, mid := place(p)
	settle(p)
	_, end := place(p)
	if mid.X <= end.X || end != (render.Rect{X: 112, Y: 2, W: 48, H: 38}) {
		t.Fatalf("fly-in: mid %+v settled %+v", mid, end)
	}
	p.Key(tea.KeyMsg{Type: tea.KeyCtrlF})
	if !p.Animating() {
		t.Fatal("full screen should animate")
	}
	settle(p)
	c, full := place(p)
	if full != (render.Rect{X: 0, Y: 2, W: 160, H: 38}) || !strings.Contains(c.Plain(), "full screen · ctrl+f side panel") {
		t.Fatalf("full screen: %+v", full)
	}
	p.Key(tea.KeyMsg{Type: tea.KeyCtrlF})
	settle(p)
	if _, r := place(p); r.X != 112 {
		t.Fatalf("ctrl+f back to the side panel: %+v", r)
	}
	p.Key(tea.KeyMsg{Type: tea.KeyCtrlF})
	p.Key(tea.KeyMsg{Type: tea.KeyEsc})
	if p.IsOpen() || p.Full() || !p.Visible() {
		t.Fatal("esc should close, reset full screen, and slide out")
	}
	settle(p)
	if _, r := place(p); !r.Empty() || p.Visible() {
		t.Fatalf("slid out: %+v", r)
	}
	p.Open()
	if p.Full() {
		t.Fatal("reopens as the side panel")
	}
}

func TestDragSelectsAndCopies(t *testing.T) {
	var got []string
	old := NativeCopy
	NativeCopy = func(s string) { got = append(got, s) }
	defer func() { NativeCopy = old }()

	p, _, _ := panel(t, [][]fake.Step{{{Text: reply}}})
	p.now = time.Now
	p.Open()
	typeText(p, "widen the first pane")
	run(t, p, p.Key(tea.KeyMsg{Type: tea.KeyEnter}))
	settle(p)
	place(p)

	// the reply's lines: from the first character of its first line to the
	// end of its last
	first, last := -1, -1
	for i, l := range p.view.lines {
		if strings.HasPrefix(l.text, "The first pane") {
			first = i
		}
		if strings.HasPrefix(l.text, "Nothing else") {
			last = i
		}
	}
	if first < 0 || last <= first+1 {
		t.Fatalf("reply should wrap over several lines: %d %d", first, last)
	}
	x0, y0 := screenAt(p, first, 2)
	x1, y1 := screenAt(p, last, p.view.hist.W)
	mouse(p, x0, y0, tea.MouseActionPress)
	mouse(p, x1, y1, tea.MouseActionMotion)
	c, _ := place(p)
	if c.At(x0+3, y0).BG == render.Bg {
		t.Fatal("selection not highlighted")
	}
	cmd := mouse(p, x1, y1, tea.MouseActionRelease)
	if cmd == nil {
		t.Fatal("release should copy")
	}
	cmd()
	if len(got) != 1 || got[0] != reply {
		t.Fatalf("copied %q", got)
	}
	osc := p.TakeOSC()
	if osc != "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(reply))+"\x07" || p.TakeOSC() != "" {
		t.Fatalf("OSC 52: %q", osc)
	}
	c, _ = place(p)
	if !strings.Contains(c.Plain(), "✓ copied "+itoa(len([]rune(reply)))+" chars") {
		t.Fatal("no copied note")
	}

	// a click without a drag clears the selection; esc drops one before closing
	mouse(p, x0, y0, tea.MouseActionPress)
	mouse(p, x0, y0, tea.MouseActionRelease)
	if p.sel.on {
		t.Fatal("click should clear")
	}
	mouse(p, x0, y0, tea.MouseActionPress)
	mouse(p, x1, y1, tea.MouseActionMotion)
	p.Key(tea.KeyMsg{Type: tea.KeyEsc})
	if p.sel.on || !p.IsOpen() {
		t.Fatal("first esc drops the selection only")
	}

	// ctrl+y copies the last reply whole
	got = nil
	if cmd := p.Key(tea.KeyMsg{Type: tea.KeyCtrlY}); cmd != nil {
		cmd()
	}
	if len(got) != 1 || got[0] != reply {
		t.Fatalf("ctrl+y copied %q", got)
	}
}

func TestDragPastTheEdgeScrolls(t *testing.T) {
	long := strings.Repeat("line of the reply that keeps going\n", 60)
	p, _, _ := panel(t, [][]fake.Step{{{Text: long}}})
	p.Open()
	typeText(p, "go")
	run(t, p, p.Key(tea.KeyMsg{Type: tea.KeyEnter}))
	settle(p)
	place(p)
	x, y := screenAt(p, p.view.start+2, 4)
	mouse(p, x, y, tea.MouseActionPress)
	mouse(p, x, p.screen.Y, tea.MouseActionMotion) // above the transcript
	if p.scroll != 1 {
		t.Fatalf("scroll %d", p.scroll)
	}
}
