package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestReadmeCommands: every command and flag in azdash -h is in the README.
func TestReadmeCommands(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	var out, errb bytes.Buffer
	run([]string{"-h"}, &out, &errb)
	help := out.String() + errb.String()
	for _, m := range regexp.MustCompile(`(?m)^  azdash (\w+) `).FindAllStringSubmatch(usage, -1) {
		if !strings.Contains(readme, "`azdash "+m[1]) {
			t.Errorf("README doesn't list azdash %s", m[1])
		}
	}
	flags := regexp.MustCompile(`(?m)^  (-\w+)`).FindAllStringSubmatch(help, -1)
	if len(flags) < 4 {
		t.Fatalf("flags not found in -h:\n%s", help)
	}
	for _, m := range flags {
		if !strings.Contains(readme, "`"+m[1]+"`") {
			t.Errorf("README doesn't list the %s flag", m[1])
		}
	}
}
