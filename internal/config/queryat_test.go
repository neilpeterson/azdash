package config

import "testing"

// TestQueryAt (#182): the query editor finds the query under the cursor.
func TestQueryAt(t *testing.T) {
	const text = `title: x # line 0
type: line
query:
  kind: metrics
  metric: Requests
`
	const many = `title: x
type: line
queries:
  - kind: metrics
    metric: A

  - kind: metrics
    metric: B
options: {}
`
	cases := []struct {
		text string
		line int
		i    int
		ok   bool
	}{
		{text, 0, 0, false},
		{text, 2, 0, false}, // the query: line itself
		{text, 3, 0, true},
		{text, 4, 0, true},
		{many, 3, 0, true},
		{many, 4, 0, true},
		{many, 5, 0, false},
		{many, 6, 1, true},
		{many, 7, 1, true},
		{many, 8, 0, false},
	}
	for _, c := range cases {
		i, ok, err := QueryAt(c.text, c.line)
		if err != nil || i != c.i || ok != c.ok {
			t.Errorf("line %d: %d %v %v; want %d %v", c.line, i, ok, err, c.i, c.ok)
		}
	}
	if _, _, err := QueryAt("a: [", 0); err == nil {
		t.Error("bad YAML is an error")
	}
}
