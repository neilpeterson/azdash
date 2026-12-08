package prepare

import (
	"errors"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/frame"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// long is count by bin(TimeGenerated, 1m), ResultCode: two buckets, two
// codes.
func long() frame.Frame {
	t0, t1 := start, start.Add(time.Minute)
	return frame.Frame{Meta: frame.Meta{Type: frame.SeriesLong, Grain: time.Minute}, Fields: []frame.Field{
		{Name: "TimeGenerated", Type: frame.Time, Values: []any{t0, t0, t1, t1}},
		{Name: "ResultCode", Type: frame.String, Values: []any{"200", "500", "200", "500"}},
		{Name: "count_", Type: frame.Number, Values: []any{10.0, 1.0, 12.0, 2.0}},
	}}
}

func wide() frame.Frame {
	return frame.Frame{Meta: frame.Meta{Type: frame.Series, Grain: time.Minute}, Fields: []frame.Field{
		{Name: "time", Type: frame.Time, Values: []any{start}},
		{Name: "Requests", Type: frame.Number, Values: []any{5.0}},
	}}
}

func table() frame.Frame {
	return frame.Frame{Meta: frame.Meta{Type: frame.Table}, Fields: []frame.Field{
		{Name: "url", Type: frame.String, Values: []any{"/a"}},
	}}
}

func TestRawPassesThrough(t *testing.T) {
	in := []frame.Frame{long(), wide(), table()}
	out, err := Frames(in, Raw, start)
	if err != nil {
		t.Fatal(err)
	}
	for i := range in {
		if out[i].Meta.Type != in[i].Meta.Type || len(out[i].Fields) != len(in[i].Fields) {
			t.Errorf("frame %d changed: %+v", i, out[i].Meta)
		}
	}
	// Unset means raw.
	if out, _ := Frames(in, "", start); out[0].Meta.Type != frame.SeriesLong {
		t.Errorf("unset Want pivoted: %v", out[0].Meta.Type)
	}
}

func TestSeriesPivotsLongOnly(t *testing.T) {
	in := []frame.Frame{long(), wide(), table()}
	out, err := Frames(in, Series, start)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Meta.Type != frame.Series {
		t.Fatalf("long frame not pivoted: %v", out[0].Meta.Type)
	}
	var codes []string
	for _, f := range out[0].Fields[1:] {
		codes = append(codes, f.Labels["ResultCode"])
	}
	if len(codes) != 2 || codes[0] != "200" || codes[1] != "500" {
		t.Errorf("one field per split, want 200 and 500: %v", codes)
	}
	if out[1].Meta.Type != frame.Series || out[1].Fields[1].Name != "Requests" {
		t.Errorf("series frame changed: %+v", out[1])
	}
	if out[2].Meta.Type != frame.Table {
		t.Errorf("table frame changed: %v", out[2].Meta.Type)
	}
	// The input is untouched.
	if in[0].Meta.Type != frame.SeriesLong || len(in[0].Fields) != 3 {
		t.Errorf("input changed: %+v", in[0].Meta)
	}
}

func TestSeriesPivotError(t *testing.T) {
	f := long()
	f.Meta.Grain = 0 // no bin by _grain
	if _, err := Frames([]frame.Frame{wide(), f}, Series, start); !errors.Is(err, frame.ErrNoGrain) {
		t.Errorf("err = %v, want ErrNoGrain", err)
	}
}
