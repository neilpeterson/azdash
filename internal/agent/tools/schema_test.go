package tools

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/schemas.json")

// TestSchemas: the argument schemas the model sees match
// testdata/schemas.json (-update rewrites it), so a change to one shows up
// in review.
func TestSchemas(t *testing.T) {
	_, m, _ := setup(t)
	out := map[string]json.RawMessage{}
	for n, tl := range m {
		out[n] = tl.Schema
	}
	golden(t, out)
}

func golden(t *testing.T, v any) {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", "schemas.json")
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), b) {
		t.Errorf("tool schemas changed; if that's intended, run go test ./internal/agent/tools -update and review the diff")
	}
}
