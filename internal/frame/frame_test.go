package frame

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestValue(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 500, time.UTC)
	cases := []struct {
		t    FieldType
		in   any
		want any
	}{
		{Number, 3.5, 3.5}, {Number, 7, 7.0}, {Number, int64(7), 7.0}, {Number, json.Number("2"), 2.0}, {Number, "1.5", 1.5}, {Number, "x", nil},
		{Time, at.Format(time.RFC3339Nano), at}, {Time, at, at}, {Time, "yesterday", nil},
		{Bool, true, true}, {Bool, "false", false}, {Bool, 3.0, nil},
		{String, "a", "a"}, {String, 12.0, "12"}, {String, nil, nil},
	}
	for _, c := range cases {
		got := Value(c.t, c.in)
		if gt, ok := got.(time.Time); ok {
			if !gt.Equal(c.want.(time.Time)) {
				t.Errorf("%s %v: %v", c.t, c.in, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s %v: %v, want %v", c.t, c.in, got, c.want)
		}
	}
}

// TestEncodeDecode: frames come back typed as they went in (times are
// times, not text), and anything not in this format is refused.
func TestEncodeDecode(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	in := []Frame{{Name: "m", Meta: Meta{Fetched: at, Grain: time.Minute, Capped: 200}, Fields: []Field{
		{Name: "time", Type: Time, Values: []any{at, nil}},
		{Name: "v", Type: Number, Values: []any{1.5, nil}, Labels: map[string]string{"code": "2xx"}, Config: FieldConfig{Unit: "Count"}},
		{Name: "s", Type: String, Values: []any{"a", "b"}},
		{Name: "b", Type: Bool, Values: []any{true, nil}},
	}}}
	b, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip:\n%+v\n%+v", in, out)
	}
	for _, bad := range []string{`{"kind":"series"}`, `{"frames_version":99,"frames":[]}`, `not json`} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

func TestAccessors(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	f := Frame{Fields: []Field{{Type: Number, Values: []any{1.0, nil}}, {Type: Time, Values: []any{at, at}}}, Meta: Meta{Fetched: at}}
	if f.Len() != 2 || (Frame{}).Len() != 0 {
		t.Error("Len")
	}
	tf, ok := f.Field(Time)
	if tm, ok2 := tf.Time(1); !ok || !ok2 || !tm.Equal(at) {
		t.Error("Field/Time")
	}
	if _, ok := f.Fields[0].Float(1); ok {
		t.Error("a missing value isn't a number")
	}
	if _, ok := f.Fields[0].Float(5); ok {
		t.Error("out of range")
	}
	if !Fetched([]Frame{f, {Meta: Meta{Fetched: at.Add(time.Minute)}}}).Equal(at.Add(time.Minute)) || !Fetched(nil).IsZero() {
		t.Error("Fetched is the latest")
	}
}
