package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/render"
)

// cacheData is where the disk cache's entries are, under config.CacheDir.
func cacheData() string { return filepath.Join(config.CacheDir(), "data") }

// cacheCommand runs `termetry cache` (the disk cache's folder, entries and
// size) and `termetry cache clear` (#225).
func cacheCommand(args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 0:
		n, size, err := data.CacheUsage(cacheData())
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "folder   %s\nentries  %d\nsize     %s\n", config.CacheDir(), n, render.Bytes(float64(size)))
		return 0
	case len(args) == 1 && args[0] == "clear":
		n, size, err := data.ClearCache(cacheData())
		for _, k := range catalog.Connectors() { // each connector's own files (#268)
			if cf, ok := k.(connect.CacheFiler); ok {
				for _, f := range cf.CacheFiles() {
					if rerr := os.Remove(f); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
						err = errors.Join(err, rerr)
					}
				}
			}
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		entries := "entries"
		if n == 1 {
			entries = "entry"
		}
		fmt.Fprintf(stdout, "deleted %d %s (%s)\n", n, entries, render.Bytes(float64(size)))
		return 0
	}
	fmt.Fprintln(stderr, "usage: termetry cache [clear]")
	return 2
}
