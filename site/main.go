// Command site builds the documentation site (spec, component 17). Run it
// from the repo root:
//
//	go run ./site          # build into site/public
//	go run ./site -serve   # preview on http://localhost:1313, rebuilding on save
//
// It draws the pictures and writes the theme colors, both from termetry's
// own code, then runs a pinned Hugo. Hugo is Go, so Go is all it needs.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// hugo is the generator, at the version the site is built with.
const hugo = "github.com/gohugoio/hugo@v0.172.0"

func main() {
	serve := flag.Bool("serve", false, "preview the site on localhost, rebuilding as files change")
	base := flag.String("base", "", "the site's address, such as https://example.com/docs/ (default: any, for a local build)")
	flag.Parse()
	if err := run(*serve, *base); err != nil {
		fmt.Fprintln(os.Stderr, "site:", err)
		os.Exit(1)
	}
}

func run(serve bool, base string) error {
	if _, err := os.Stat(filepath.Join("site", "hugo.yaml")); err != nil {
		return fmt.Errorf("run it from the repo root: go run ./site")
	}
	if err := generate("."); err != nil {
		return err
	}
	args := []string{"run", hugo}
	if serve {
		args = append(args, "server", "--source", "site")
	} else {
		args = append(args, "build", "--source", "site", "--cleanDestinationDir", "--panicOnWarning")
	}
	if base != "" {
		args = append(args, "--baseURL", base)
	}
	cmd := exec.Command("go", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
