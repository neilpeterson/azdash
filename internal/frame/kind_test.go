package frame

import (
	"strings"
	"testing"
	"time"
)

// TestCheck: the frame contract's rules, each broken once.
func TestCheck(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	series := func() Frame {
		return Frame{Meta: Meta{Type: Series, Grain: time.Minute}, Fields: []Field{
			{Name: "time", Type: Time, Values: []any{t0, t0.Add(time.Minute)}},
			{Name: "Requests", Type: Number, Values: []any{1.0, nil}, Labels: map[string]string{"code": "2xx"}},
			{Name: "Requests", Type: Number, Values: []any{2.0, 3.0}, Labels: map[string]string{"code": "5xx"}},
		}}
	}
	if err := Check(series()); err != nil {
		t.Fatalf("good series: %v", err)
	}
	table := Frame{Meta: Meta{Type: Table}, Fields: []Field{
		{Name: "url", Type: String, Values: []any{"/a"}},
		{Name: "props", Type: String, Values: []any{`{"k":1}`}, Config: FieldConfig{Nested: true}},
	}}
	if err := Check(table); err != nil {
		t.Fatalf("good table: %v", err)
	}
	empty := Frame{Meta: Meta{Type: Series, Grain: time.Minute}, Fields: []Field{{Name: "time", Type: Time}}}
	if err := Check(empty); err != nil {
		t.Fatalf("no data is a typed frame with no rows: %v", err)
	}

	cases := map[string]struct {
		f    func() Frame
		want string
	}{
		"no kind":       {func() Frame { f := series(); f.Meta.Type = ""; return f }, "doesn't declare its kind"},
		"unknown kind":  {func() Frame { f := series(); f.Meta.Type = "logs"; return f }, `unknown frame kind "logs"`},
		"lengths":       {func() Frame { f := series(); f.Fields[1].Values = []any{1.0}; return f }, "has 1 values; the first field has 2"},
		"value type":    {func() Frame { f := series(); f.Fields[1].Values[0] = 1; return f }, "int isn't a number"},
		"duplicate":     {func() Frame { f := series(); f.Fields[2].Labels = map[string]string{"code": "2xx"}; return f }, `two fields are named "Requests"`},
		"no grain":      {func() Frame { f := series(); f.Meta.Grain = 0; return f }, "a series frame needs a grain"},
		"no time":       {func() Frame { f := series(); f.Fields = f.Fields[1:]; return f }, "needs a time field"},
		"no number":     {func() Frame { f := series(); f.Fields = f.Fields[:1]; return f }, "needs a number field"},
		"not ascending": {func() Frame { f := series(); f.Fields[0].Values = []any{t0, t0}; return f }, "isn't ascending at row 1"},
		"missing time":  {func() Frame { f := series(); f.Fields[0].Values = []any{t0, nil}; return f }, "row 1 is missing"},
	}
	for name, c := range cases {
		if err := Check(c.f()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}

	// a long series may repeat times (one row per split value)
	long := Frame{Meta: Meta{Type: SeriesLong, Grain: time.Minute}, Fields: []Field{
		{Name: "TimeGenerated", Type: Time, Values: []any{t0, t0}},
		{Name: "code", Type: String, Values: []any{"200", "500"}},
		{Name: "count_", Type: Number, Values: []any{4.0, 1.0}},
	}}
	if err := Check(long); err != nil {
		t.Errorf("long series: %v", err)
	}
	if err := CheckAll([]Frame{long, {}}); err == nil || !strings.HasPrefix(err.Error(), "frame 2: ") {
		t.Errorf("CheckAll names the frame: %v", err)
	}
}
