package connect

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestOnlyConnectorsImportAzure: the core knows nothing about Azure. Only
// the azure connector (and its own subpackages, such as its eval world),
// the Azure clients themselves and the binary's wiring may import
// internal/azure (tests included).
func TestOnlyConnectorsImportAzure(t *testing.T) {
	const azure = "github.com/neilpeterson/termetry/internal/azure"
	allowed := map[string]bool{"internal/azure": true, "internal/connect/azure": true, "cmd/termetry": true}
	root := filepath.Join("..", "..")
	checked := 0
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			rel, _ := filepath.Rel(root, filepath.Dir(path))
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			checked++
			for _, imp := range f.Imports {
				if p, _ := strconv.Unquote(imp.Path.Value); p == azure && !allowed[rel] && !strings.HasPrefix(rel, "internal/connect/azure/") {
					t.Errorf("%s imports internal/azure: go through a connection (internal/connect)", filepath.ToSlash(path[len(root)+1:]))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 50 {
		t.Fatalf("only %d files checked: wrong root?", checked)
	}
}
