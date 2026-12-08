package widgets

import (
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

// MaxCategories is how many categories (a value split's lines, bars, pie
// slices) get their own color; the rest are summed into "other".
const MaxCategories = 5

// Categorical colors n categories ordered largest first, so line, bar and
// pie color the same way: the first takes the theme's gradient, the rest
// are spread along it from its top color down to a third of the way up, so
// the next-largest is furthest from the first one's base color.
func Categorical(t theme.Theme, n int) []render.Gradient {
	out := make([]render.Gradient, n)
	for i := range out {
		if i == 0 {
			out[i] = t.G
			continue
		}
		f := 1.0
		if n > 2 {
			f = 1 - float64(i-1)/float64(n-2)*0.65
		}
		out[i] = render.Flat(t.G.At(f))
	}
	return out
}

// Other is the muted color of the "other" category.
func Other(t theme.Theme) render.RGB {
	return render.Lerp(t.G.At(0.5), render.Dim, 0.6)
}
