package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/catalog"
)

// TestReadmeCommands: every command and flag in termetry -h and termetry new
// -h is in the README.
func TestReadmeCommands(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	var out, errb bytes.Buffer
	run([]string{"-h"}, &out, &errb)
	run([]string{"new", "-h"}, &out, &errb)               // the subcommand's own flags (-from)
	run([]string{"check", "-h"}, &out, &errb)             // -json, -strict
	run([]string{"skills", "install", "-h"}, &out, &errb) // -dir
	help := out.String() + errb.String()
	for _, m := range regexp.MustCompile(`(?m)^  termetry (\w+) `).FindAllStringSubmatch(usage, -1) {
		if !strings.Contains(readme, "`termetry "+m[1]) {
			t.Errorf("README doesn't list termetry %s", m[1])
		}
	}
	flags := regexp.MustCompile(`(?m)^  (-\w+)`).FindAllStringSubmatch(help, -1)
	if len(flags) < 5 || !strings.Contains(help, "  -from") {
		t.Fatalf("flags not found in -h:\n%s", help)
	}
	for _, m := range flags {
		if !strings.Contains(readme, "`"+m[1]+"`") {
			t.Errorf("README doesn't list the %s flag", m[1])
		}
	}
}

// TestWidgetTypeDocs: every widget type in the catalog has a section in
// docs/dashboards.md (a ## `<name>` panes heading) with a whole-dashboard
// example (type: <name>).
func TestWidgetTypeDocs(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "dashboards.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(b), "\r\n", "\n")
	for _, k := range catalog.Types() {
		heading := "\n## `" + k.Name + "` panes\n"
		_, body, ok := strings.Cut(doc, heading)
		if !ok {
			t.Errorf("docs/dashboards.md has no section for %s (a ## `%s` panes heading)", k.Name, k.Name)
			continue
		}
		if i := strings.Index(body, "\n## "); i >= 0 {
			body = body[:i]
		}
		if !strings.Contains(body, "```yaml\n") || !strings.Contains(body, "type: "+k.Name+"\n") {
			t.Errorf("docs/dashboards.md's %s section has no whole-dashboard example (type: %s)", k.Name, k.Name)
		}
	}
}
