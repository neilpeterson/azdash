package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// OldName is the product's name before its first release. It appears only
// here, in the migration that moves an existing user's folders (spec,
// Direction: The name).
const OldName = "azdash"

// MoveOldFolders moves the config and state folders of OldName to Name's
// paths when Name's don't exist yet, and deletes OldName's cache (it
// rebuilds). A new folder that already exists is never touched, and its old
// one is left alone. It returns the one-line notice to print when anything
// moved ("" when nothing did), and any error, reported once: termetry then
// starts with empty folders.
func MoveOldFolders() (string, error) {
	return moveFolders(OldName, Name)
}

func moveFolders(oldName, name string) (string, error) {
	var errs []error
	var moved []string
	for _, dir := range []func(string) string{configDir, stateDir} {
		from, to := dir(oldName), dir(name)
		if from == to || !exists(from) || exists(to) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.Rename(from, to); err != nil {
			errs = append(errs, fmt.Errorf("couldn't move %s to %s: %w", from, to, err))
			continue
		}
		moved = append(moved, to)
		removeEmptyParent(from, oldName)
	}
	if old := cacheDir(oldName); old != cacheDir(name) && exists(old) {
		if err := os.RemoveAll(old); err != nil {
			errs = append(errs, fmt.Errorf("couldn't delete the old cache %s: %w", old, err))
		} else {
			removeEmptyParent(old, oldName)
		}
	}
	notice := ""
	if len(moved) > 0 {
		notice = fmt.Sprintf("moved your %s settings and history to %s", oldName, strings.Join(moved, " and "))
	}
	return notice, errors.Join(errs...)
}

// RemoveAgentFolder deletes the state folder's copilot/ folder, left by the
// agent removed in v0.3.0 (#161): nothing uses it, and it may hold old chat
// text (#203). It returns the one-line notice to print when there was one,
// and any error.
func RemoveAgentFolder() (string, error) {
	dir := filepath.Join(StateDir(), "copilot")
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err == nil && !fi.IsDir() {
		return "", nil // not the agent's: it made a folder
	}
	if err == nil {
		err = os.RemoveAll(dir)
	}
	if err != nil {
		return "", fmt.Errorf("couldn't remove %s (left by the agent removed in v0.3.0): %w", dir, err)
	}
	return fmt.Sprintf("removed %s (left by the agent removed in v0.3.0)", dir), nil
}

// exists reports whether path exists (any error but "not there" counts as
// existing, so nothing is overwritten on a permissions problem).
func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// removeEmptyParent removes dir's parent when it is the old name's own
// folder (Windows keeps state and cache under %LOCALAPPDATA%\<name>) and is
// now empty. os.Remove never removes a folder with anything in it.
func removeEmptyParent(dir, oldName string) {
	if p := filepath.Dir(dir); filepath.Base(p) == oldName {
		os.Remove(p)
	}
}
