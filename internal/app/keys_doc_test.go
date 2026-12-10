package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestKeysDocumented: every key in the ? panel is in docs/guide/keys.md, so the
// guide can't fall behind the app.
func TestKeysDocumented(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "guide", "keys.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	words := map[string]string{"click": "click", "header": "header", "drag": "drag", "wheel": "wheel", "hover": "hover", "2×": "double-click", "1-6": "`1`–`6`"}
	for _, s := range helpSections {
		for _, k := range s.keys {
			for _, tok := range strings.Fields(k[0]) {
				want, ok := words[tok]
				if !ok {
					want = "`" + tok + "`"
				}
				if !strings.Contains(doc, want) {
					t.Errorf("? lists %q (%s), but docs/guide/keys.md has no %s", k[0], k[1], want)
				}
			}
		}
	}
}
