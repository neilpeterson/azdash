package theme

import (
	"math/rand"
	"testing"

	"github.com/neilpeterson/termetry/internal/render"
)

// TestWarnCrit: every theme's warn and critical colors are its 4xx and 5xx,
// except ember's and copper's warn (their 4xx is purple).
func TestWarnCrit(t *testing.T) {
	warn := map[string]string{"ember": "#ffb020", "copper": "#ffc857"}
	for _, th := range Named {
		w := th.C4
		if h, ok := warn[th.Name]; ok {
			w = render.Hex(h)
		}
		if th.Warn != w || th.Crit != th.C5 {
			t.Errorf("%s: warn %v crit %v", th.Name, th.Warn, th.Crit)
		}
	}
	for _, th := range Random(5, rand.New(rand.NewSource(1))) {
		if th.Warn != th.C4 || th.Crit != th.C5 {
			t.Errorf("disco %s: warn and crit derive as 4xx and 5xx", th.Name)
		}
	}
}
