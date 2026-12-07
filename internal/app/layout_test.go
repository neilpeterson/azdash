package app

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/neilpeterson/azdash/internal/catalog"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/widgets"
)

var update = flag.Bool("update", false, "rewrite golden files")

// panesOf builds panes from a short form: "type[ width][ hN]" per pane,
// separated by commas (for example "line 1/3, table full h20").
func panesOf(s string) []config.Pane {
	var ps []config.Pane
	for i, f := range strings.Split(s, ",") {
		w := strings.Fields(f)
		p := config.Pane{Title: fmt.Sprintf("p%d", i+1), Type: w[0]}
		for _, a := range w[1:] {
			if a[0] == 'h' {
				p.Height, _ = strconv.Atoi(a[1:])
			} else {
				p.Width = a
			}
		}
		ps = append(ps, p)
	}
	return ps
}

// existingLayouts are files written before fractional widths (no width or
// width: full); they must lay out exactly as they did.
var existingLayouts = []struct{ name, panes string }{
	{"sample", "line, line, table full"},
	{"demo", "line, line, line, line, line, line, table full, table, table"},
	{"one", "table"},
	{"three", "line, line, line"},
	{"fulls", "line full, line, table full, line, line, line"},
	{"heights", "line h20, line, line full h30, line, line"},
	{"tall", "line h40, table h16"},
	{"many", "line, line, line, line, line, line, line, line, line, line"},
}

// TestLayoutExistingGolden: existing files lay out as before at 100, 140
// and 200 columns, with the chat open and closed, on a short and a tall
// screen. The golden file was written by the two-column layout.
func TestLayoutExistingGolden(t *testing.T) {
	var b strings.Builder
	for _, f := range existingLayouts {
		for _, w := range []int{100, 140, 200} {
			for _, h := range []int{24, 50} {
				for _, chat := range []bool{false, true} {
					dw := w
					if chat {
						dw -= chatWidth(w)
					}
					rects, total := layoutPanes(panesOf(f.panes), catalog.Kind, dw, h-2)
					fmt.Fprintf(&b, "%s %dx%d chat=%v dw=%d total=%d\n", f.name, w, h, chat, dw, total)
					for _, r := range rects {
						fmt.Fprintf(&b, "  x=%d y=%d w=%d h=%d\n", r.X, r.Y, r.W, r.H)
					}
				}
			}
		}
	}
	golden(t, "layout_existing.txt", b.String())
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if w := strings.ReplaceAll(string(want), "\r\n", "\n"); w != got {
		t.Errorf("%s differs (go test ./internal/app -update rewrites it)\n%s", name, firstDiff(w, got))
	}
}

func firstDiff(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range max(len(al), len(bl)) {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return fmt.Sprintf("line %d:\n want %q\n  got %q", i+1, x, y)
		}
	}
	return ""
}

var _ = render.Rect{}
var _ widgets.Kind
