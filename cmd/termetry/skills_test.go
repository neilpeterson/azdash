package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSkills (#168): show, install, update, and never clobber a folder
// that isn't the skill.
func TestSkills(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := run([]string{"skills"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "termetry/SKILL.md") || !strings.Contains(out.String(), "termetry/references/azure.md") || !strings.Contains(out.String(), "-dir .claude/skills") {
		t.Fatalf("skills: %d\n%s%s", code, out.String(), errb.String())
	}
	out.Reset()
	if code := run([]string{"skills", "install", "-dir", dir}, &out, &errb); code != 0 || !strings.Contains(out.String(), "installed the termetry skill") {
		t.Fatalf("install: %d %s %s", code, out.String(), errb.String())
	}
	skill, err := os.ReadFile(filepath.Join(dir, "termetry", "SKILL.md"))
	if err != nil || !bytes.HasPrefix(skill, []byte("---\nname: termetry\n")) || !bytes.Contains(skill, []byte("\nmetadata:\n  termetry-version: \"")) || !bytes.Contains(skill, []byte("\n---\n\n# termetry dashboards")) {
		t.Fatalf("SKILL.md: %v\n%s", err, skill)
	}
	if _, err := os.Stat(filepath.Join(dir, "termetry", "references", "panes.md")); err != nil {
		t.Error(err)
	}
	// an update replaces the old copy, stale files included
	os.WriteFile(filepath.Join(dir, "termetry", "stale.md"), []byte("old"), 0o644)
	out.Reset()
	if code := run([]string{"skills", "install", "-dir", dir}, &out, &errb); code != 0 || !strings.Contains(out.String(), "updated") {
		t.Fatalf("update: %d %s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "termetry", "stale.md")); err == nil {
		t.Error("an update keeps a stale file")
	}
	// someone else's folder named termetry is left alone
	other := t.TempDir()
	os.MkdirAll(filepath.Join(other, "termetry"), 0o755)
	os.WriteFile(filepath.Join(other, "termetry", "notes.md"), []byte("mine"), 0o644)
	errb.Reset()
	if code := run([]string{"skills", "install", "-dir", other}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "isn't the termetry skill") {
		t.Errorf("foreign folder: %d %s", code, errb.String())
	}
	if b, _ := os.ReadFile(filepath.Join(other, "termetry", "notes.md")); string(b) != "mine" {
		t.Error("a foreign folder was changed")
	}
	// the default folder and ~
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(t.TempDir())
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	out.Reset()
	if code := run([]string{"skills", "install"}, &out, &errb); code != 0 || !strings.Contains(out.String(), filepath.Join(".agents", "skills", "termetry")) || !strings.Contains(out.String(), "Claude Code reads .claude/skills") {
		t.Errorf("default dir: %d %s", code, out.String())
	}
	if code := run([]string{"skills", "install", "-dir", "~/agent"}, &out, &errb); code != 0 {
		t.Errorf("~: %d %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "agent", "termetry", "SKILL.md")); err != nil {
		t.Errorf("~ isn't the home folder: %v", err)
	}
	if code := run([]string{"skills", "remove"}, &out, &errb); code != 2 {
		t.Error("unknown subcommand")
	}
}

func TestStampVersion(t *testing.T) {
	got := string(stampVersion([]byte("---\nname: x\ndescription: y\n---\n\n# x\n"), "0.4.0"))
	if got != "---\nname: x\ndescription: y\nmetadata:\n  termetry-version: \"0.4.0\"\n---\n\n# x\n" {
		t.Errorf("%q", got)
	}
}
