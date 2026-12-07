// Package panes defines the contract every pane type implements, plus the
// helpers they share (states, selection border, error text). New pane types
// are packages under internal/panes that implement Pane.
package panes

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/render/pixels"
	"github.com/neilpeterson/azdash/internal/theme"
)

// Pane is one box on the dashboard.
type Pane interface {
	Spec() config.Pane
	Sources() []data.Source
	// SetResult stores a fetch outcome for a window. An error with no frames
	// keeps the last good frames for that window and marks them stale.
	SetResult(w data.Window, fs []frame.Frame, err error)
	Draw(c *render.Canvas, r render.Rect, ctx DrawContext)
	// Key handles a key while the pane is selected; false = not handled.
	Key(k string) bool
	// Mouse handles a mouse event in the pane's own coordinates (the same
	// space it was drawn in); false = not handled (passes to the page).
	Mouse(m tea.MouseMsg) bool
	// Hints are shown in the header while the pane is selected.
	Hints() []Hint
}

// Chart is implemented by panes with a time axis: the app uses it for the
// shared crosshair and drag-to-zoom.
type Chart interface {
	// Graph is the plot area from the last Draw (zero when none).
	Graph() render.Rect
	// TimeAt maps a 0..1 position across the plot to a time.
	TimeAt(frac float64) (time.Time, bool)
}

// Hint is a header hint: key and what it does.
type Hint struct{ Key, Desc string }

// DrawContext is everything a pane needs from the app to draw.
type DrawContext struct {
	Window data.Window
	// Parent is the window under a zoom, whose data can stand in (sliced)
	// until the zoom's own fetch lands. Nil when not zoomed.
	Parent *data.Window
	Theme  theme.Theme
	// Style is the chart style name, already resolved (pane, dashboard, flag,
	// `s` cycling, default).
	Style string
	// Pixels draws the pixels style; nil or disabled = fall back to blocks.
	Pixels *pixels.Compositor
	// OnScreen false skips image work for panes scrolled out of view.
	OnScreen bool
	// Occlude reports text drawn over a pixels chart (the tooltip), in the
	// canvas's coordinates, so the image gets a hole there.
	Occlude func(render.Rect)

	Selected, Full bool
	Hover          float64 // shared crosshair position across the plot; < 0 = none
	Inspect        bool    // crosshair, markers and tooltip on
	Drag           *[2]float64
	Hotkey         int
	ID             int       // stable pane index, for image ids
	Now            time.Time // for the draw-in animation
	Flash          float64   // 0..1 border flash after a change
}

// Entry is a stored result.
type Entry struct {
	Frames []frame.Frame // nil = none yet
	Err    error
}

// Results keeps per-window results with the keep-last-good rule.
type Results map[string]Entry

// Set stores an outcome for window key k.
func (rs Results) Set(k string, fs []frame.Frame, err error) {
	if fs == nil && err != nil {
		if old, ok := rs[k]; ok && old.Frames != nil {
			old.Err = err
			rs[k] = old
			return
		}
	}
	rs[k] = Entry{fs, err}
}

// Border lights the box when selected and fades a flash after a change.
func Border(c *render.Canvas, r render.Rect, ctx DrawContext) {
	if ctx.Selected && !ctx.Full {
		c.Recolor(r, ctx.Theme.G[1])
	}
	if ctx.Flash > 0 {
		c.Recolor(r, render.Lerp(render.Border, ctx.Theme.G[1], ctx.Flash))
	}
}

// Center writes a dim message in the middle of in.
func Center(c *render.Canvas, in render.Rect, msg string, col render.RGB) {
	msg = render.Clip(msg, in.W-2)
	c.Text(in.X+max(1, (in.W-render.Width(msg))/2), in.Y+in.H/2, msg, col, false)
}

// Status colors a numeric HTTP status by class.
func Status(code float64, t theme.Theme) render.RGB {
	switch {
	case code >= 500:
		return t.C5
	case code >= 400:
		return t.C4
	case code >= 300:
		return render.C3xx
	case code >= 200:
		return t.G[0]
	}
	return render.Other
}
