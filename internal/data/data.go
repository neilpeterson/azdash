// Package data turns dashboard sources and a time window into frames: it
// picks grains, fetches concurrently as Bubble Tea commands, and caches in
// memory and on disk (stale-while-revalidate). It knows nothing about drawing
// or about where data comes from.
package data

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

// Window is the time span every pane shows.
type Window struct {
	Start, End time.Time
	Grain      time.Duration // charts; tables ignore it
	Key        string        // cache key: preset label or zoom id
	Live       bool          // preset ranges refresh; zooms don't
}

// Label is the preset label, or "zoom".
func (w Window) Label() string {
	if w.Live {
		return w.Key
	}
	return "zoom"
}

// Presets are the range labels in order, with their spans and fixed grains
// (matching the Azure portal, so values don't change with window width).
var Presets = []struct {
	Label string
	Span  time.Duration
	Grain time.Duration
}{
	{"15m", 15 * time.Minute, time.Minute},
	{"1h", time.Hour, time.Minute},
	{"4h", 4 * time.Hour, 5 * time.Minute},
	{"1d", 24 * time.Hour, 15 * time.Minute},
	{"7d", 7 * 24 * time.Hour, time.Hour},
	{"30d", 30 * 24 * time.Hour, 6 * time.Hour},
}

// PresetIndex returns the index of a range label (4h when unknown).
func PresetIndex(label string) int {
	for i, p := range Presets {
		if p.Label == label {
			return i
		}
	}
	return PresetIndex(DefaultRange)
}

// DefaultRange is used when a dashboard sets none (or an unknown one).
const DefaultRange = "4h"

// PresetWindow ends now, truncated to the minute.
func PresetWindow(label string, now time.Time) Window {
	p := Presets[PresetIndex(label)]
	end := now.Truncate(time.Minute)
	return Window{Start: end.Add(-p.Span), End: end, Grain: p.Grain, Key: p.Label, Live: true}
}

// ZoomGrains are the grains a zoomed window can use, finest first.
var ZoomGrains = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// MaxPoints bounds a zoomed window's points.
const MaxPoints = 240

// ZoomWindow uses the finest grain with at most MaxPoints points and starts
// at a grain boundary.
func ZoomWindow(start, end time.Time) Window {
	g := ZoomGrains[len(ZoomGrains)-1]
	for _, c := range ZoomGrains {
		if end.Sub(start)/c <= MaxPoints {
			g = c
			break
		}
	}
	start = start.Truncate(g)
	if !end.After(start) {
		end = start.Add(g)
	}
	return Window{Start: start, End: end, Grain: g, Key: fmt.Sprintf("zoom:%d-%d", start.Unix(), end.Unix())}
}

// PrevPrefix starts a previous window's key (Previous), so it caches apart
// from the window it is compared with.
const PrevPrefix = "prev:"

// Previous is the window a widget that compares (stat's delta) reads
// beside w: the same length and grain, ending where w starts. Zooms have
// one too. Its key is w's with PrevPrefix, so it is fetched and cached like
// any window, under its own key.
func Previous(w Window) Window {
	span := w.End.Sub(w.Start)
	return Window{Start: w.Start.Add(-span), End: w.Start, Grain: w.Grain, Key: PrevPrefix + w.Key, Live: w.Live}
}

// Compared is the key of the window a previous window is compared with,
// and whether w is a previous window at all.
func Compared(w Window) (string, bool) {
	return strings.CutPrefix(w.Key, PrevPrefix)
}

// ---------- sources ----------

// Source is one query a pane reads: a connection and its query.
type Source interface {
	ID() string // stable, for the cache
	Fetch(ctx context.Context, w Window) ([]frame.Frame, error)
}

// Delayer is an error that says how long to wait before asking again (a
// throttled source); the loader backs off for that long.
type Delayer interface{ Delay() time.Duration }

// Delayed is the error a source reports while it's backing off.
type Delayed struct{ Wait time.Duration }

func (d *Delayed) Error() string        { return "refresh delayed" }
func (d *Delayed) Delay() time.Duration { return d.Wait }

// DelayOf is how long err asks to wait (0 for none).
func DelayOf(err error) time.Duration {
	var d Delayer
	if errors.As(err, &d) {
		return d.Delay()
	}
	return 0
}
