package guard

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const (
	// maxAudit is the size past which the log is rotated: the log and the
	// one older file kept are about 20 MB at most (#203).
	maxAudit = 10 << 20
	// staleLock is the age past which a rotation lock belongs to a process
	// that died holding it: a rotation takes milliseconds.
	staleLock = 10 * time.Second
)

// auditLog appends lines to the file at path, and renames it to <path>.1
// when it's over maxAudit. Several processes may write the same file.
// Nothing here returns an error: the log never stops or fails a request.
type auditLog struct {
	mu   sync.Mutex
	path string
	f    *os.File // nil until a line is written
	off  bool
}

// write appends line, rotating the log when it's over the limit as it is
// opened and after the write.
func (a *auditLog) write(line string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.off {
		return
	}
	if a.f != nil && a.movedAway() {
		a.close()
	}
	if a.f == nil {
		if !a.open() {
			return
		}
		if a.tooBig() {
			a.rotate()
			if a.f == nil && !a.open() {
				return
			}
		}
	}
	fmt.Fprintln(a.f, line)
	if a.tooBig() {
		a.rotate()
	}
}

func (a *auditLog) open() bool {
	if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err != nil {
		return false
	}
	for try := 0; ; try++ {
		f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			a.f = f
			return true
		}
		if runtime.GOOS != "windows" || try == 5 {
			return false
		}
		time.Sleep(2 * time.Millisecond) // another process is renaming it
	}
}

func (a *auditLog) close() {
	if a.f != nil {
		a.f.Close()
		a.f = nil
	}
}

// movedAway reports whether the open file is no longer the one at path:
// another process rotated the log, or someone deleted it.
func (a *auditLog) movedAway() bool {
	at, err := os.Stat(a.path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	open, err := a.f.Stat()
	return err == nil && !os.SameFile(at, open)
}

// tooBig reports whether the file at path is over the limit.
func (a *auditLog) tooBig() bool {
	fi, err := os.Stat(a.path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() > maxAudit
}

// rotate renames the log to <path>.1, unless another process just did.
// It closes the log first, as Windows can't rename an open file. When the
// lock is taken or the rename fails, the log stays where it is, and the
// next write tries again.
func (a *auditLog) rotate() {
	a.close()
	lock := a.path + ".lock"
	token, ok := takeLock(lock)
	if !ok {
		return
	}
	defer func() {
		if holdsLock(lock, token) {
			os.Remove(lock)
		}
	}()
	// The size is checked under the lock: another process may have rotated
	// since. And the lock is checked last, in case it was taken as stale.
	if a.tooBig() && holdsLock(lock, token) {
		os.Rename(a.path, a.path+".1")
	}
}

// takeLock creates the lock file, replacing a stale one. The token it
// returns is the file's content, which tells our lock from another's.
func takeLock(lock string) (token string, ok bool) {
	token = rand.Text()
	if createLock(lock, token) {
		return token, true
	}
	fi, err := os.Lstat(lock)
	if err != nil || !stale(fi) {
		return "", false
	}
	// Two processes may find the same stale lock. Renaming it lets only one
	// have it, and the other, if it got a new lock instead, sees that it
	// isn't stale and backs off.
	aside := lock + "." + token
	if os.Rename(lock, aside) != nil {
		return "", false
	}
	fi, err = os.Lstat(aside)
	os.Remove(aside)
	if err != nil || !stale(fi) {
		return "", false
	}
	return token, createLock(lock, token)
}

func createLock(lock, token string) bool {
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_, err = f.WriteString(token)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(lock)
	}
	return err == nil
}

func holdsLock(lock, token string) bool {
	b, err := os.ReadFile(lock)
	return err == nil && string(b) == token
}

// stale reports whether a lock is too old to be in use. One from the
// future (the clock was set back) counts, or it would never expire.
func stale(fi fs.FileInfo) bool {
	age := time.Since(fi.ModTime())
	return age > staleLock || age < -staleLock
}
