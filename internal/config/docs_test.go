package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/config"
)

// yamlBlock is a ```yaml code block in a markdown file.
var yamlBlock = regexp.MustCompile("(?s)```yaml\n(.*?)```")

// realID catches a subscription GUID where a <placeholder> belongs.
var realID = regexp.MustCompile(`(?i)/subscriptions/[0-9a-f]{8}-`)

// TestDocExamples: every dashboard example in the README and the user
// guides is valid, and none holds a real subscription ID.
func TestDocExamples(t *testing.T) {
	files := []string{filepath.Join(root(t), "README.md")}
	guides, _ := filepath.Glob(filepath.Join(root(t), "docs", "*.md"))
	for _, g := range guides {
		if b := filepath.Base(g); b != "spec.md" && b != "design.md" && b != "architecture.md" && b != "workflow.md" {
			files = append(files, g)
		}
	}
	n := 0
	for _, f := range files {
		// A Windows checkout may have CRLF line endings.
		src := strings.ReplaceAll(string(mustRead(t, f)), "\r\n", "\n")
		if realID.MatchString(src) {
			t.Errorf("%s: a real subscription ID; use <placeholders>", filepath.Base(f))
		}
		for _, m := range yamlBlock.FindAllStringSubmatch(src, -1) {
			if !strings.Contains(m[1], "panes:") {
				continue // not a dashboard (a settings file)
			}
			n++
			if _, err := config.Parse([]byte(m[1])); err != nil {
				t.Errorf("%s: example %q doesn't validate: %v", filepath.Base(f), firstLine(m[1]), err)
			}
		}
	}
	if n < 7 {
		t.Errorf("found %d dashboard examples; expected the README's and docs/dashboards.md's", n)
	}
	if _, err := os.Stat(filepath.Join(root(t), "docs", "dashboards.md")); err != nil {
		t.Error(err)
	}
}

func firstLine(s string) string { return strings.SplitN(s, "\n", 2)[0] }
