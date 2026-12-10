package widgets

import (
	"testing"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/render"
)

// TestNamedColor: every config.Colors name has a color, and the ink on it
// reads (#205).
func TestNamedColor(t *testing.T) {
	for _, n := range config.Colors {
		col, ok := NamedColor(n)
		if !ok {
			t.Errorf("%s has no color", n)
			continue
		}
		if c := render.Contrast(render.Ink(col), col); c < 4.5 {
			t.Errorf("%s: ink contrast %.1f, want at least 4.5", n, c)
		}
	}
	if _, ok := NamedColor("red"); ok {
		t.Error("red is not a color name")
	}
}
