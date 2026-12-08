package frame

import (
	"testing"
	"time"
)

// fuzzSeeds are encoded frames from the package's own fixtures: a typed
// round-trip frame and long frames as Pivot reads them.
func fuzzSeeds(f *testing.F) [][]byte {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	sets := [][]Frame{
		{{Name: "m", Meta: Meta{Fetched: at, Grain: time.Minute, Capped: 200}, Fields: []Field{
			{Name: "time", Type: Time, Values: []any{at, nil}},
			{Name: "v", Type: Number, Values: []any{1.5, nil}, Labels: map[string]string{"code": "2xx"}, Config: FieldConfig{Unit: "Count"}},
			{Name: "s", Type: String, Values: []any{"a", "b"}},
			{Name: "b", Type: Bool, Values: []any{true, nil}},
		}}},
		{long(5*time.Minute, []Field{
			{Name: "TimeGenerated", Type: Time}, {Name: "Region", Type: String},
			{Name: "Ok", Type: Bool}, {Name: "count_", Type: Number}, {Name: "avg_DurationMs", Type: Number},
		},
			[]any{0, "east", true, 2.0, 100.0},
			[]any{7, "east", false, 1.0, 10.0},
			[]any{15, "west", true, 4.0, 40.0},
			[]any{-10, "east", true, 9.0, 9.0},
		)},
		{long(time.Minute, []Field{{Name: "t", Type: Time}, {Name: "rps", Type: Number, Config: FieldConfig{Aggregation: "sum"}}},
			[]any{0, 1.0}, []any{2, 3.0})},
		{long(time.Minute, []Field{{Name: "t", Type: Time}, {Name: "count_", Type: Number}})},
	}
	var out [][]byte
	for _, s := range sets {
		b, err := Encode(s)
		if err != nil {
			f.Fatal(err)
		}
		out = append(out, b)
	}
	return append(out, []byte(`{"frames_version":99,"frames":[]}`), []byte(`not json`))
}

// FuzzDecode: the disk cache is read back with Decode; whatever is on disk
// (a torn write, another version, garbage) is an error, never a panic.
func FuzzDecode(f *testing.F) {
	for _, b := range fuzzSeeds(f) {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		fs, err := Decode(b)
		if err != nil {
			return
		}
		for _, fr := range fs {
			_ = fr.Len()
			_ = Long(fr)
		}
		_ = Fetched(fs)
		// Encode may refuse what Decode accepts (numeric text "NaN" becomes a
		// NaN, which JSON can't hold), but it must not panic.
		_, _ = Encode(fs)
	})
}

// FuzzPivot: any decoded frame and start time either pivots or returns an
// error; it never panics, and the result is a time series of equal-length
// fields.
func FuzzPivot(f *testing.F) {
	start := time.Date(2026, 12, 5, 10, 2, 0, 0, time.UTC).UnixNano()
	for _, b := range fuzzSeeds(f) {
		f.Add(b, start)
	}
	f.Fuzz(func(t *testing.T, b []byte, startNanos int64) {
		fs, err := Decode(b)
		if err != nil {
			return
		}
		for _, fr := range fs {
			p, err := Pivot(fr, time.Unix(0, startNanos).UTC())
			if err != nil {
				continue
			}
			if len(p.Fields) == 0 || p.Fields[0].Type != Time {
				t.Fatalf("pivot has no time field: %+v", p.Fields)
			}
			n := p.Len()
			for _, fl := range p.Fields {
				if len(fl.Values) != n {
					t.Fatalf("field %q has %d values, want %d", fl.Name, len(fl.Values), n)
				}
			}
		}
	})
}
