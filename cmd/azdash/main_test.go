package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("APPDATA", filepath.Join(dir, "cfg")) // Windows reads %APPDATA%
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"new", "edge"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "wrote edge.yaml") {
		t.Fatalf("new: %d %s %s", code, out.String(), errb.String())
	}
	if code := run([]string{"new", "edge"}, &out, &errb); code == 0 {
		t.Error("new should refuse to overwrite")
	}
	b, _ := os.ReadFile("edge.yaml")
	if !strings.Contains(string(b), "name: edge") || !strings.Contains(string(b), "<subscription-id>") {
		t.Errorf("starter file:\n%s", b)
	}
	out.Reset()
	if code := run([]string{"validate", "edge"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "fill in the resource IDs for: front door, apim, apim requests") {
		t.Errorf("validate: %d %s", code, out.String())
	}
	os.WriteFile("bad.yaml", []byte("name: bad\npanes:\n- {title: a, type: pie}\n"), 0o644)
	errb.Reset()
	if code := run([]string{"validate", "bad"}, &out, &errb); code == 0 || !strings.Contains(errb.String(), `type "pie"`) {
		t.Errorf("validate bad: %d %s", code, errb.String())
	}
	out.Reset()
	run([]string{"list"}, &out, &errb)
	if !strings.Contains(out.String(), "edge") || !strings.Contains(out.String(), "bad") {
		t.Errorf("list: %s", out.String())
	}
	if code := run([]string{"-style", "nope", "edge"}, &out, &errb); code != 2 {
		t.Error("bad style flag")
	}
	if code := run([]string{"-range", "2h", "edge"}, &out, &errb); code != 2 {
		t.Error("bad range flag")
	}
	if code := run([]string{"missing"}, &out, &errb); code != 1 {
		t.Error("missing dashboard")
	}
}
