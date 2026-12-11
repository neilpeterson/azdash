package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/config"
)

// TestFolderArg (#224): a folder opens the picker on it, unless a dashboard
// has the name; a slash at the end always means the folder.
func TestFolderArg(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("APPDATA", filepath.Join(dir, "cfg"))
	t.Chdir(dir)
	defer config.SetFolders(nil)
	defer config.SetShared(nil)
	const pane = "panes:\n  - {title: notes, type: text, options: {content: hi}}\n"
	for _, d := range []string{"team", "edge", "empty"} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join("team", "checkout.yaml"), []byte("name: checkout\n"+pane), 0o644)
	os.WriteFile("edge.yaml", []byte("name: edge\n"+pane), 0o644)

	for name, want := range map[string]bool{"team": true, "team/": true, ".": true, "edge": false, "edge/": true, "nope": false, "edge.yaml": false, "": false} {
		if _, got := folderArg(name); got != want {
			t.Errorf("folderArg(%q) = %v, want %v", name, got, want)
		}
	}
	if cs := choices("team"); len(cs) != 1 || cs[0].Name != "checkout" || cs[0].Err != nil {
		t.Errorf("choices(team) = %v", cs)
	}

	for _, c := range []struct {
		args     []string
		code     int
		out, err string
	}{
		{[]string{"team"}, 2, "", "team is a folder: name a dashboard in it"}, // not a terminal
		{[]string{"list", "team"}, 0, "checkout", ""},
		{[]string{"list", "empty"}, 0, "no dashboards in empty", ""},
		{[]string{"list", "nope"}, 1, "", "nope isn't a folder"},
		{[]string{"list", "a", "b"}, 2, "", "usage: termetry list [folder]"},
		{[]string{"validate", "team/checkout"}, 0, "valid", ""},
	} {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != c.code || !strings.Contains(out.String(), c.out) || !strings.Contains(errb.String(), c.err) {
			t.Errorf("%v: exit %d\n%s%s", c.args, code, &out, &errb)
		}
	}

	// settings.yaml's folders: found by name, a missing one reported
	if err := os.MkdirAll(config.ConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	team, _ := filepath.Abs("team")
	os.WriteFile(config.SettingsPath(), []byte("dashboards: ['"+team+"', '"+filepath.Join(dir, "gone")+"']\n"), 0o644)
	var out, errb bytes.Buffer
	if run([]string{"validate", "checkout"}, &out, &errb) != 0 {
		t.Errorf("checkout isn't found by name: %s", &errb)
	}
	if run([]string{"list"}, &out, &errb) != 0 || !strings.Contains(out.String(), "checkout") || !strings.Contains(errb.String(), "no folder") {
		t.Errorf("list: %s%s", &out, &errb)
	}
	os.WriteFile(config.SettingsPath(), []byte("dashboards: [team]\n"), 0o644)
	errb.Reset()
	if run([]string{"validate", "checkout"}, &out, &errb) != 1 || !strings.Contains(errb.String(), "use a full path") {
		t.Errorf("a relative folder: %s", &errb)
	}
}
