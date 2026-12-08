// Package theme holds termetry's named color themes and the disco generator.
package theme

import (
	"math/rand"
	"strings"

	"github.com/neilpeterson/termetry/internal/render"
)

// Theme colors a pane: the main series gradient (bottom → top), the 4xx
// and 5xx series colors, and the warn and critical threshold colors.
type Theme struct {
	Name   string
	G      render.Gradient
	C4, C5 render.RGB
	// Warn and Crit color values at a threshold level, in every widget.
	Warn, Crit render.RGB
}

// th builds a theme whose warn and critical colors are its 4xx and 5xx.
func th(name, a, b, c, c4, c5 string) Theme {
	return Theme{
		Name: name,
		G:    render.Gradient{render.Hex(a), render.Hex(b), render.Hex(c)},
		C4:   render.Hex(c4), C5: render.Hex(c5),
		Warn: render.Hex(c4), Crit: render.Hex(c5),
	}
}

// warn sets a theme's warn color, for themes whose 4xx isn't a warning hue.
func (t Theme) warn(hex string) Theme {
	t.Warn = render.Hex(hex)
	return t
}

// Named are the shipped themes, in the order C cycles them. Ember is the default.
var Named = []Theme{
	th("ember", "#3d7eff", "#b04dff", "#ff2a4d", "#e063ff", "#ff2a4d").warn("#ffb020"),
	th("tide", "#0fb5a6", "#3fd9e0", "#d6fbff", "#ffb347", "#ff4d6d"),
	th("dusk", "#5b6cff", "#e05aa8", "#ffb38a", "#ffd166", "#ff3b3b"),
	th("lagoon", "#2563eb", "#14b8a6", "#a3e635", "#f59e0b", "#ef4444"),
	th("neon", "#22ff88", "#00d4ff", "#a855f7", "#ffcc00", "#ff2e63"),
	th("steel", "#4a6fa5", "#7fa7d9", "#e6eefa", "#f2b134", "#ff5c5c"),
	th("copper", "#b4532a", "#e08d3c", "#ffd6a0", "#c084fc", "#ff4d4d").warn("#ffc857"),
	th("orchid", "#7c3aed", "#d946ef", "#f9a8d4", "#fbbf24", "#f43f5e"),
	th("azure", "#0078d4", "#50e6ff", "#e3f6ff", "#ffb900", "#e81123"),
}

// Default is the theme used when a dashboard doesn't name one.
var Default = Named[0]

// Index returns the position of a named theme (case-insensitive), or -1.
func Index(name string) int {
	for i, t := range Named {
		if strings.EqualFold(t.Name, name) {
			return i
		}
	}
	return -1
}

// ByName returns a named theme, or Default when the name is unknown or empty.
func ByName(name string) Theme {
	if i := Index(name); i >= 0 {
		return Named[i]
	}
	return Default
}

// Names lists the named themes.
func Names() []string {
	out := make([]string, len(Named))
	for i, t := range Named {
		out[i] = t.Name
	}
	return out
}

// Random returns n random vivid themes (disco mode).
func Random(n int, rng *rand.Rand) []Theme {
	if rng == nil {
		rng = rand.New(rand.NewSource(rand.Int63()))
	}
	out := make([]Theme, n)
	for i := range out {
		h := rng.Float64() * 360
		step := (30 + rng.Float64()*60) * float64(1-2*rng.Intn(2))
		s := 0.75 + rng.Float64()*0.25
		g := render.Gradient{render.HSL(h, s, 0.50), render.HSL(h+step, s, 0.58), render.HSL(h+2*step, s, 0.66)}
		c4, c5 := render.HSL(h+180, 0.9, 0.65), render.HSL(355, 1, 0.58)
		out[i] = Theme{
			Name: g[0].String() + "→" + g[2].String(),
			G:    g,
			C4:   c4, C5: c5,
			Warn: c4, Crit: c5, // derived as 4xx and 5xx are
		}
	}
	return out
}
