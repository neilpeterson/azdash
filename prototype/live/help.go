package main

// Command fly-out (?): slides in from the right over the dashboard.

import "math"

type helpState struct {
	open bool
	t    float64 // slide progress 0..1
}

func (m *model) helpAnimating() bool {
	return (m.help.open && m.help.t < 1) || (!m.help.open && m.help.t > 0)
}

func (m *model) stepHelp() {
	if m.help.open {
		m.help.t = math.Min(1, m.help.t+0.2)
	} else {
		m.help.t = math.Max(0, m.help.t-0.25)
	}
}

func (m *model) toggleHelp() {
	m.help.open = !m.help.open
}

var helpSections = []struct {
	title string
	keys  [][2]string
}{
	{"time", [][2]string{{"1-5", "1h 4h 1d 7d 30d"}, {"← → h l", "previous / next range"}, {"drag", "zoom all panes"}, {"esc z", "back out one zoom"}}},
	{"move", [][2]string{{"↑ ↓ j k", "scroll"}, {"wheel", "scroll"}, {"pgup pgdn", "page"}, {"g G", "top / bottom"}, {"wheel, ↑ ↓", "table rows (selected)"}}},
	{"table", [][2]string{{"o", "sort by next column"}, {"O", "reverse the sort"}, {"click header", "sort / reverse"}}},
	{"panes", [][2]string{{"click [ ]", "select a pane"}, {"enter f", "full screen"}, {"2× click", "full screen"}, {"esc", "back to dashboard"}}},
	{"inspect", [][2]string{{"hover", "crosshair and values"}, {"i", "inspect on / off"}, {"r", "refresh now"}}},
	{"agent", [][2]string{{"/", "open chat"}, {"ctrl+f", "chat full screen"}, {"drag", "select and copy"}, {"ctrl+y", "copy last reply"}, {"y n", "apply / discard change"}, {"u", "undo last change"}, {"esc", "stop agent, leave chat"}}},
	{"style", [][2]string{{"s", "cycle: mixed, then each"}}},
	{"colors", [][2]string{{"c", "random themes"}, {"C", "next theme candidate"}, {"d", "disco: new colors every 0.6s"}}},
	{"app", [][2]string{{"?", "this panel"}, {"q ctrl+c", "quit"}}},
}

// drawHelp renders the fly-out at its current slide position.
func (m *model) drawHelp(c *canvas, top int) {
	if m.help.t <= 0 {
		return
	}
	hw := 44
	e := 1 - math.Pow(1-m.help.t, 3) // ease out
	x0 := m.w - int(math.Round(e*float64(hw)))
	r := rect{x0, top, hw, m.h - top}
	m.helpRect = r
	for y := r.y; y < r.y+r.h; y++ {
		for x := r.x; x < r.x+r.w; x++ {
			c.set(x, y, ' ', colText, false)
			c.paint(x, y, colTipBg)
		}
	}
	c.frame(r, lerp(colBorder, gTheme[1], 0.7))
	tx := c.text(r.x+2, r.y, " ", colTitle, false)
	tx = c.text(tx, r.y, "?", colAccent, true)
	c.text(tx, r.y, " commands ", colTitle, true)

	y := r.y + 2
	for _, s := range helpSections {
		if y >= r.y+r.h-3 {
			break
		}
		c.text(r.x+3, y, s.title, gTheme[1], true)
		y++
		for _, k := range s.keys {
			c.text(r.x+5, y, k[0], colAccent, true)
			c.text(r.x+17, y, k[1], colText, false)
			y++
		}
		y++
	}
	c.text(r.x+3, r.y+r.h-2, "? or esc to close", colDim, false)
}
