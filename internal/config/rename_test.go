package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolate points every folder lookup at a temp dir.
func isolate(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(d, "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	t.Setenv("APPDATA", filepath.Join(d, "appdata"))
	t.Setenv("LOCALAPPDATA", filepath.Join(d, "localappdata"))
}

func write(t *testing.T, path, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// TestMoveOldFolders: config and state move to the new name, the old cache
// is deleted, and the notice names where they went.
func TestMoveOldFolders(t *testing.T) {
	isolate(t)
	write(t, filepath.Join(configDir(OldName), "settings.yaml"), "agent: {model: m}\n")
	write(t, filepath.Join(configDir(OldName), "dashboards", "d.yaml"), "name: d\n")
	write(t, filepath.Join(stateDir(OldName), "audit.log"), "log\n")
	write(t, filepath.Join(cacheDir(OldName), "data", "x.json"), "{}")

	notice, err := MoveOldFolders()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notice, "moved your "+OldName+" settings and history to "+ConfigDir()) || !strings.Contains(notice, StateDir()) {
		t.Errorf("notice: %q", notice)
	}
	if read(filepath.Join(ConfigDir(), "settings.yaml")) == "" || read(filepath.Join(DashboardDir(), "d.yaml")) == "" || read(filepath.Join(StateDir(), "audit.log")) == "" {
		t.Error("config or state didn't move")
	}
	for _, old := range []string{configDir(OldName), stateDir(OldName), cacheDir(OldName)} {
		if exists(old) {
			t.Errorf("%s still exists", old)
		}
	}
	// Second run: nothing left to move.
	if notice, err := MoveOldFolders(); notice != "" || err != nil {
		t.Errorf("second run: %q, %v", notice, err)
	}
}

// TestMoveOldFoldersKeepsNew: when the new folder already exists, neither
// it nor the old one is touched.
func TestMoveOldFoldersKeepsNew(t *testing.T) {
	isolate(t)
	write(t, filepath.Join(configDir(OldName), "settings.yaml"), "old\n")
	write(t, filepath.Join(ConfigDir(), "settings.yaml"), "new\n")
	notice, err := MoveOldFolders()
	if err != nil || notice != "" {
		t.Fatalf("%q, %v", notice, err)
	}
	if read(filepath.Join(ConfigDir(), "settings.yaml")) != "new\n" || read(filepath.Join(configDir(OldName), "settings.yaml")) != "old\n" {
		t.Error("an existing folder was changed")
	}
}

// TestMoveOldFoldersStateOnly: the notice names only what moved.
func TestMoveOldFoldersStateOnly(t *testing.T) {
	isolate(t)
	write(t, filepath.Join(stateDir(OldName), "audit.log"), "log\n")
	notice, err := MoveOldFolders()
	if err != nil || notice != "moved your "+OldName+" settings and history to "+StateDir() {
		t.Fatalf("%q, %v", notice, err)
	}
}

// TestMoveOldFoldersNothing: a new user has nothing to move and sees no
// notice.
func TestMoveOldFoldersNothing(t *testing.T) {
	isolate(t)
	if notice, err := MoveOldFolders(); notice != "" || err != nil {
		t.Fatalf("%q, %v", notice, err)
	}
}
