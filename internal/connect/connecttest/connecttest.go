// Package connecttest checks a connector against the connector contract
// (spec, Widgets and data connections; docs/connectors.md): every
// connector's tests run its queries through Run, so a new connector meets
// the same rules as the azure and demo ones.
package connecttest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
)

// Case is one query and what its frames must be.
type Case struct {
	Name   string
	Conn   connect.Connection
	Query  connect.Query
	Window data.Window
	// Kind is the kind every frame must declare ("" = any valid kind).
	Kind frame.Kind
}

// Run runs each case and checks its frames against the contract:
//   - the query succeeds, and every frame passes frame.Check;
//   - every frame has the case's kind, and a fetched time;
//   - a series' grain is at least the window's, and its times fall in the
//     window (from its start truncated to the grain, before its end);
//   - the same query run from two goroutines at once gives the same kinds
//     and row counts (run the tests with -race to catch data races).
func Run(t *testing.T, cases []Case) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			fs, err := c.Conn.Query(context.Background(), c.Query, c.Window)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			Frames(t, fs, c.Window, c.Kind)
			var wg sync.WaitGroup
			got := make([][]frame.Frame, 2)
			for i := range got {
				wg.Add(1)
				go func() {
					defer wg.Done()
					got[i], _ = c.Conn.Query(context.Background(), c.Query, c.Window)
				}()
			}
			wg.Wait()
			for _, g := range got {
				if shape(g) != shape(fs) {
					t.Errorf("concurrent queries gave %s, want %s", shape(g), shape(fs))
				}
			}
		})
	}
}

// Frames checks frames a connection returned for w against the contract;
// kind "" accepts any valid kind.
func Frames(t *testing.T, fs []frame.Frame, w data.Window, kind frame.Kind) {
	t.Helper()
	if err := frame.CheckAll(fs); err != nil {
		t.Fatal(err)
	}
	for i, f := range fs {
		if kind != "" && f.Meta.Type != kind {
			t.Errorf("frame %d is %s, want %s", i, f.Meta.Type, kind)
		}
		if f.Meta.Fetched.IsZero() {
			t.Errorf("frame %d has no fetched time", i)
		}
		if !f.IsSeries() {
			continue
		}
		if f.Meta.Grain < w.Grain {
			t.Errorf("frame %d's grain %v is finer than the window's %v", i, f.Meta.Grain, w.Grain)
		}
		tf, _ := f.Field(frame.Time)
		from := w.Start.Truncate(f.Meta.Grain)
		for r := range tf.Values {
			if tm, ok := tf.Time(r); ok && (tm.Before(from) || !tm.Before(w.End)) {
				t.Errorf("frame %d row %d: %v is outside the window [%v, %v)", i, r, tm, from, w.End)
				break
			}
		}
	}
}

// Error checks an error a connection returned: one that asks for a sign-in
// names its command in its message.
func Error(t *testing.T, err error) {
	t.Helper()
	if cmd := connect.SignInCommand(err); cmd != "" && !strings.Contains(err.Error(), cmd) {
		t.Errorf("%q asks for %q but doesn't say so", err, cmd)
	}
}

// shape is the frames' kinds and row counts, for comparing two runs.
func shape(fs []frame.Frame) string {
	var b strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&b, "%s:%d ", f.Meta.Type, f.Len())
	}
	return b.String()
}
