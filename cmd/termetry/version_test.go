package main

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

func TestVersionCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"-version"}, {"--version"}} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "termetry ") || errb.Len() != 0 {
			t.Errorf("%v: code %d, out %q, err %q", args, code, out.String(), errb.String())
		}
	}
}

func TestBuildInfo(t *testing.T) {
	stamped := build{Version: "v0.1.0", Commit: "abc1234def", Date: "2026-12-08T10:00:00Z"}
	bi := &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "fff0000"}}}
	fillBuild(&stamped, bi)
	if stamped.Version != "v0.1.0" || stamped.Commit != "abc1234def" {
		t.Errorf("stamped values lost: %+v", stamped)
	}

	installed := build{Version: "dev"}
	fillBuild(&installed, &debug.BuildInfo{Main: debug.Module{Version: "v0.2.0"}})
	if installed.Version != "v0.2.0" {
		t.Errorf("go install version: %+v", installed)
	}

	local := build{Version: "dev"}
	fillBuild(&local, &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "0123456789"}, {Key: "vcs.time", Value: "2026-12-01T00:00:00Z"}, {Key: "vcs.modified", Value: "true"}}})
	if local.Version != "dev" || !local.Dirty {
		t.Errorf("local build: %+v", local)
	}

	for _, c := range []struct {
		b    build
		want string
	}{
		{build{Version: "0.1.0", Commit: "abc1234", Date: "2026-12-08"}, "termetry 0.1.0 (commit abc1234, built 2026-12-08)"},
		{build{Version: "dev", Commit: "0123456", Date: "2026-12-01", Dirty: true}, "termetry dev (commit 0123456, modified, built 2026-12-01)"},
		{build{Version: "0.2.0"}, "termetry 0.2.0"},
	} {
		if got := c.b.String(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
