package widgets

import (
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

// MaxCategories is how many categories (a value split's lines, bars, pie
// slices) get their own color; the rest are summed into "other".
const MaxCategories = 5

// Palette is the shared categorical palette (#111): one ordered set for
// every theme, built for distinctness on termetry's dark background and
// never near the warn or error hue, so a split's series can't be mistaken
// for a status. Value splits and several queries in line and pie charts
// take it; single-series panes keep the theme's gradient. A test checks the
// distances, also under simulated deuteranopia and protanopia for the first
// MaxCategories.
var Palette = []render.RGB{
	render.Hex("#4f9dff"), // blue
	render.Hex("#2dd4bf"), // teal
	render.Hex("#d4b8ff"), // violet
	render.Hex("#e05aa8"), // pink
	render.Hex("#c5e86c"), // lime
	render.Hex("#7dd3fc"), // sky
	render.Hex("#a970ff"), // purple
	render.Hex("#e8e3d3"), // sand
}

// Colors keeps each category's palette color for the session (#111): the
// first time a key is seen it takes the next color, and it keeps that color
// when the ranking changes on a later refresh. Keys are seen largest first,
// so on first draw the largest takes the first color. The zero value is
// ready to use; each pane has its own.
type Colors struct{ of map[string]int }

// For is key's color.
func (c *Colors) For(key string) render.Gradient {
	if c.of == nil {
		c.of = map[string]int{}
	}
	i, ok := c.of[key]
	if !ok {
		i = len(c.of)
		c.of[key] = i
	}
	return render.Flat(Palette[i%len(Palette)])
}

// Other is the muted color of the "other" category: slate, the same in
// every theme (#111).
func Other(theme.Theme) render.RGB { return render.Other }

// NamedColor is a field's color: config.Colors names the palette's colors
// in order, then ok, info, warn and error (#205).
func NamedColor(name string) (render.RGB, bool) {
	switch name {
	case "ok":
		return render.StatusOK, true
	case "info":
		return render.StatusInfo, true
	case "warn":
		return render.StatusWarn, true
	case "error":
		return render.StatusError, true
	}
	for i, n := range config.Colors[:len(Palette)] {
		if n == name {
			return Palette[i], true
		}
	}
	return render.RGB{}, false
}
