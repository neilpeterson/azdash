// Package examples embeds the sample dashboards: `termetry new [-from
// <sample>]` writes one as a starter file, and `termetry demo [sample]` opens
// one on built-in data.
package examples

import _ "embed"

// Sample is examples/sample.yaml, the edge sample: Front Door and API
// Management.
//
//go:embed sample.yaml
var Sample []byte

// Demo is examples/demo.yaml: every widget type but text, for `termetry demo`.
//
//go:embed demo.yaml
var Demo []byte

//go:embed webapp-sql.yaml
var webappSQL []byte

//go:embed aks.yaml
var aks []byte

//go:embed functions-servicebus.yaml
var functionsServiceBus []byte

//go:embed kubernetes.yaml
var kubernetes []byte

// Named is an embedded dashboard, the name `termetry new -from` and `termetry
// demo` know it by, and its file in examples/.
type Named struct {
	Name string
	File string
	YAML []byte
}

// The samples each command opens when none is named.
const (
	DefaultNew  = "edge"
	DefaultDemo = "demo"
)

// Samples are the embedded dashboards.
var Samples = []Named{
	{"edge", "sample.yaml", Sample},
	{"webapp-sql", "webapp-sql.yaml", webappSQL},
	{"aks", "aks.yaml", aks},
	{"functions-servicebus", "functions-servicebus.yaml", functionsServiceBus},
	{"kubernetes", "kubernetes.yaml", kubernetes},
	{"demo", "demo.yaml", Demo},
}

// Find returns the sample called name.
func Find(name string) (Named, bool) {
	for _, s := range Samples {
		if s.Name == name {
			return s, true
		}
	}
	return Named{}, false
}

// Names are the samples' names, in order.
func Names() []string {
	out := make([]string, len(Samples))
	for i, s := range Samples {
		out[i] = s.Name
	}
	return out
}
