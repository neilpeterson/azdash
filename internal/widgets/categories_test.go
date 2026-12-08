package widgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/widgets"
)

func labels(cs []widgets.Category) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Label)
	}
	return out
}

func values(cs []widgets.Category) []float64 {
	var out []float64
	for _, c := range cs {
		out = append(out, c.Value)
	}
	return out
}

// TestReadCategoriesTable: the first string field labels, the first number
// field values; duplicates summed, missing values skipped, frames joined.
func TestReadCategoriesTable(t *testing.T) {
	tbl := frame.Frame{Fields: []frame.Field{
		{Name: "ApiId", Type: frame.String, Values: []any{"orders", "users", "orders", "", "cart"}},
		{Name: "count_", Type: frame.Number, Values: []any{10.0, 5.0, 2.0, 1.0, nil}},
		{Name: "avg", Type: frame.Number, Values: []any{1.0, 1.0, 1.0, 1.0, 1.0}},
	}}
	more := frame.Frame{Fields: []frame.Field{
		{Name: "name", Type: frame.String, Values: []any{"users", "search"}},
		{Name: "n", Type: frame.Number, Values: []any{3.0, 4.0}},
	}}
	cs, err := widgets.ReadCategories([]frame.Frame{tbl, more}, &config.Fields{Defaults: config.FieldConfig{Unit: "ms"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := labels(cs), []string{"orders", "users", "None", "search"}; !reflect.DeepEqual(got, want) {
		t.Errorf("labels %v, want %v", got, want)
	}
	if got, want := values(cs), []float64{12, 8, 1, 4}; !reflect.DeepEqual(got, want) {
		t.Errorf("values %v, want %v", got, want)
	}
	if cs[0].Settings.Unit != "ms" {
		t.Errorf("settings not applied: %+v", cs[0].Settings)
	}
}

// TestReadCategoriesSeries: each number field of a time series is one
// category, labeled by its split value; sum and count total, others take
// the last value.
func TestReadCategoriesSeries(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f := frame.Frame{Meta: frame.Meta{Grain: time.Minute}, Fields: []frame.Field{
		{Name: "time", Type: frame.Time, Values: []any{t0, t0.Add(time.Minute), t0.Add(2 * time.Minute)}},
		{Name: "Requests", Type: frame.Number, Labels: map[string]string{"Region": "East US"}, Values: []any{1.0, 2.0, 3.0}, Config: frame.FieldConfig{Aggregation: "sum"}},
		{Name: "Requests", Type: frame.Number, Labels: map[string]string{"Region": "West Europe"}, Values: []any{4.0, nil, 1.0}, Config: frame.FieldConfig{Aggregation: "count"}},
		{Name: "Latency", Type: frame.Number, Values: []any{10.0, 20.0, nil}, Config: frame.FieldConfig{Aggregation: "avg"}},
	}}
	cs, err := widgets.ReadCategories([]frame.Frame{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := labels(cs), []string{"East US", "West Europe", "Latency"}; !reflect.DeepEqual(got, want) {
		t.Errorf("labels %v, want %v", got, want)
	}
	if got, want := values(cs), []float64{6, 5, 20}; !reflect.DeepEqual(got, want) {
		t.Errorf("values %v, want %v", got, want)
	}
}

// TestReadCategoriesErrors: the spec's messages for frames it can't read.
func TestReadCategoriesErrors(t *testing.T) {
	noNum := frame.Frame{Fields: []frame.Field{{Name: "a", Type: frame.String, Values: []any{"x"}}}}
	if _, err := widgets.ReadCategories([]frame.Frame{noNum}, nil); err == nil || err.Error() != "it has no number field" {
		t.Errorf("no number: %v", err)
	}
	noText := frame.Frame{Fields: []frame.Field{{Name: "code", Type: frame.Number, Values: []any{200.0}}}}
	if _, err := widgets.ReadCategories([]frame.Frame{noText}, nil); err == nil || err.Error() != "it needs a text column and a number column" {
		t.Errorf("no text: %v", err)
	}
}

// TestSortLimit: value sorts largest first, name by label, query keeps the
// order; limit keeps the largest and sums the rest into other.
func TestSortLimit(t *testing.T) {
	mk := func() []widgets.Category {
		return []widgets.Category{{Label: "b", Value: 2}, {Label: "C", Value: 9}, {Label: "a", Value: -7}, {Label: "d", Value: 1}}
	}
	cs := mk()
	widgets.SortCategories(cs, "value")
	if got := labels(cs); !reflect.DeepEqual(got, []string{"C", "b", "d", "a"}) {
		t.Errorf("value: %v", got)
	}
	cs = mk()
	widgets.SortCategories(cs, "name")
	if got := labels(cs); !reflect.DeepEqual(got, []string{"a", "b", "C", "d"}) {
		t.Errorf("name: %v", got)
	}
	cs = mk()
	widgets.SortCategories(cs, "query")
	if got := labels(cs); !reflect.DeepEqual(got, []string{"b", "C", "a", "d"}) {
		t.Errorf("query: %v", got)
	}
	lim := widgets.LimitCategories(mk(), 2)
	if got := labels(lim); !reflect.DeepEqual(got, []string{"C", "a", "other"}) {
		t.Errorf("limit: %v", got)
	}
	if o := lim[2]; !o.Other || o.Value != 3 {
		t.Errorf("other: %+v", o)
	}
	if got := widgets.LimitCategories(mk(), 4); len(got) != 4 {
		t.Errorf("no other when it fits: %v", labels(got))
	}
}

// TestStatusCategories: labels that read as classes take class colors.
func TestStatusCategories(t *testing.T) {
	cs := []widgets.Category{{Label: "2xx"}, {Label: "4XX"}, {Label: "None"}}
	if !widgets.StatusCategories(cs) {
		t.Error("classes read as status")
	}
	if widgets.StatusCategories([]widgets.Category{{Label: "2xx"}, {Label: "East US"}}) {
		t.Error("a mixed split isn't status")
	}
	if widgets.StatusCategories([]widgets.Category{{Label: "200"}}) {
		t.Error("exact codes aren't classes by default")
	}
	if !widgets.StatusCategories([]widgets.Category{{Label: "404", Settings: config.FieldConfig{Mapping: "http-status"}}}) {
		t.Error("mapping http-status reads codes as status")
	}
}
