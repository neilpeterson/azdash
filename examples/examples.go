// Package examples embeds the sample dashboard, which `azdash new` writes as
// the starter file.
package examples

import _ "embed"

// Sample is examples/sample.yaml.
//
//go:embed sample.yaml
var Sample []byte
