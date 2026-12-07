// Package examples embeds the sample dashboards: `azdash new` writes the
// sample as the starter file, and `azdash demo` opens the demo dashboard
// on built-in data.
package examples

import _ "embed"

// Sample is examples/sample.yaml.
//
//go:embed sample.yaml
var Sample []byte

// Demo is examples/demo.yaml: every widget type, for `azdash demo`.
//
//go:embed demo.yaml
var Demo []byte

// Named is an embedded dashboard and the name `azdash demo <name>` opens
// it by.
type Named struct {
	Name string
	YAML []byte
}

// Samples are the dashboards `azdash demo` can open, the default first.
var Samples = []Named{{"demo", Demo}}

// Find returns the sample called name.
func Find(name string) ([]byte, bool) {
	for _, s := range Samples {
		if s.Name == name {
			return s.YAML, true
		}
	}
	return nil, false
}
