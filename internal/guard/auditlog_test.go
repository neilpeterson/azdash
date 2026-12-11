package guard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// newLog is a log in a temporary folder, as one process has it open.
func newLog(t *testing.T) *auditLog {
	t.Helper()
	return sameLog(t, filepath.Join(t.TempDir(), "audit.log"))
}

// sameLog is another process's log on the same path.
func sameLog(t *testing.T, path string) *auditLog {
	a := &auditLog{path: path}
	t.Cleanup(a.close)
	return a
}

// fill makes the file at path size bytes: text, then a newline.
func fill(t *testing.T, path, text string, size int64) {
	t.Helper()
	b := make([]byte, size)
	copy(b, text)
	b[size-1] = '\n'
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func missing(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

// TestRotateOnOpen: a log already over the limit is moved to audit.log.1,
// replacing an older one, before the first line is written.
func TestRotateOnOpen(t *testing.T) {
	a := newLog(t)
	fill(t, a.path, "big", maxAudit+1)
	fill(t, a.path+".1", "older", 100)
	a.write("new")
	if got := contents(t, a.path); got != "new\n" {
		t.Errorf("audit.log has %d bytes, want the new line only", len(got))
	}
	if got := contents(t, a.path+".1"); len(got) != maxAudit+1 || !strings.HasPrefix(got, "big") {
		t.Errorf("audit.log.1 has %d bytes", len(got))
	}
	if es, _ := os.ReadDir(filepath.Dir(a.path)); len(es) != 2 {
		t.Errorf("files left: %v", es)
	}
}

// TestRotateOnWrite: the write that crosses the limit rotates the log, its
// line included. A log of exactly the limit isn't rotated.
func TestRotateOnWrite(t *testing.T) {
	a := newLog(t)
	fill(t, a.path, "big", maxAudit-4)
	a.write("abc")
	if !missing(a.path + ".1") {
		t.Fatal("rotated at the limit, not over it")
	}
	a.write("over")
	if got := contents(t, a.path+".1"); !strings.HasSuffix(got, "abc\nover\n") {
		t.Errorf("audit.log.1 ends %q", got[len(got)-20:])
	}
	a.write("next")
	if got := contents(t, a.path); got != "next\n" {
		t.Errorf("audit.log = %q", got)
	}
}

// TestRotateTwoProcesses: when one process rotates the log, another that
// has it open writes its next line to the new file, and the log isn't
// rotated again. No line is lost.
func TestRotateTwoProcesses(t *testing.T) {
	a := newLog(t)
	b := sameLog(t, a.path)
	a.write("a1")
	b.write("b1")
	f, err := os.OpenFile(a.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(append(make([]byte, maxAudit), '\n'))
	f.Close()
	a.write("a2")
	want := "b2\na4\n"
	if missing(a.path + ".1") {
		// Windows can't rename the file while b has it open: a keeps
		// appending. Once b is gone, a's next write reopens the log,
		// rotates it, and starts the new one.
		if got := contents(t, a.path); !strings.HasSuffix(got, "a2\n") {
			t.Fatal("a line was lost when the rename failed")
		}
		b.close()
		a.write("a3")
		want = "a3\n" + want
	}
	old := contents(t, a.path+".1")
	if !strings.HasPrefix(old, "a1\nb1\n") || !strings.HasSuffix(old, "a2\n") {
		t.Fatalf("audit.log.1 starts %q and ends %q", old[:20], old[len(old)-20:])
	}
	b.write("b2")
	a.write("a4")
	if got := contents(t, a.path); got != want {
		t.Errorf("audit.log = %q, want %q", got, want)
	}
	if contents(t, a.path+".1") != old {
		t.Error("rotated twice")
	}
}

// TestRotateChecksSizeUnderLock: a process that decided to rotate just
// after another did leaves the new log alone.
func TestRotateChecksSizeUnderLock(t *testing.T) {
	a := newLog(t)
	fill(t, a.path, "new", 10)
	fill(t, a.path+".1", "big", 100)
	a.rotate()
	if missing(a.path) || len(contents(t, a.path+".1")) != 100 {
		t.Error("a log under the limit was rotated")
	}
	if !missing(a.path + ".lock") {
		t.Error("the lock is left")
	}
}

// TestRotateConcurrently: many processes writing a log over the limit
// rotate it once and lose no line.
func TestRotateConcurrently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	fill(t, path, "big", maxAudit+1)
	var wg sync.WaitGroup
	const n = 8
	for i := range n {
		a := &auditLog{path: path}
		wg.Go(func() {
			for k := range 20 {
				a.write(fmt.Sprintf("line %d.%d", i, k))
			}
			a.close()
		})
	}
	wg.Wait()
	old, all := "", contents(t, path)
	if !missing(path + ".1") { // on Windows the others may have had it open throughout
		old = contents(t, path+".1")
		if len(old) < maxAudit {
			t.Errorf("audit.log.1 has %d bytes: the log was rotated twice", len(old))
		}
	}
	if got := strings.Count(old+all, "line "); got != n*20 {
		t.Errorf("%d lines, want %d", got, n*20)
	}
}

// TestRotateLocked: while another process holds the lock the log keeps
// growing; a lock over 10 seconds old is stale and replaced.
func TestRotateLocked(t *testing.T) {
	a := newLog(t)
	fill(t, a.path, "big", maxAudit+1)
	lock := a.path + ".lock"
	if err := os.WriteFile(lock, []byte("another process"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.write("one")
	if !missing(a.path+".1") || !strings.HasSuffix(contents(t, a.path), "one\n") {
		t.Fatal("rotated while another process held the lock, or lost a line")
	}
	if contents(t, lock) != "another process" {
		t.Error("another process's lock was replaced")
	}
	old := time.Now().Add(-staleLock - time.Second)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	a.write("two")
	if !strings.HasSuffix(contents(t, a.path+".1"), "one\n") || contents(t, a.path) != "two\n" {
		t.Error("a stale lock stopped the rotation")
	}
	if !missing(lock) {
		t.Error("the lock is left")
	}
}

// TestRotateFails: a rename that fails keeps the log and its lines, and a
// later write tries again.
func TestRotateFails(t *testing.T) {
	a := newLog(t)
	fill(t, a.path, "big", maxAudit+1)
	block := filepath.Join(a.path+".1", "in the way")
	if err := os.MkdirAll(block, 0o700); err != nil {
		t.Fatal(err)
	}
	a.write("one")
	a.write("two")
	if !strings.HasSuffix(contents(t, a.path), "one\ntwo\n") {
		t.Fatal("lines were lost when the rename failed")
	}
	if err := os.RemoveAll(a.path + ".1"); err != nil {
		t.Fatal(err)
	}
	a.write("three")
	if !strings.HasSuffix(contents(t, a.path+".1"), "one\ntwo\n") || contents(t, a.path) != "three\n" {
		t.Error("the next write didn't rotate")
	}
}
