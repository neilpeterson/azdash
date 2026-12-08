package azure

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/neilpeterson/termetry/internal/connect"
)

var update = flag.Bool("update", false, "rewrite testdata/lookup-schemas.json")

// TestLookupSchemas: the lookups' argument schemas match
// testdata/lookup-schemas.json (-update rewrites it).
func TestLookupSchemas(t *testing.T) {
	out := map[string]json.RawMessage{}
	for _, send := range []bool{false, true} {
		for _, l := range (&Connection{}).Lookups(connect.LookupOptions{SendData: send}) {
			out[l.Name] = l.Schema
		}
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", "lookup-schemas.json")
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(path, b, 0o644)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), b) {
		t.Errorf("lookup schemas changed; if that's intended, run go test ./internal/connect/azure -update and review the diff")
	}
}
