package config

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// QueryAt is which of a pane's queries (an index into AllQueries) holds
// line (0-based) of the pane's text, as PaneText gives it: the query's own
// lines under `query:`, or one item of `queries:`. ok is false when the
// line is outside every query; err when the text isn't YAML.
func QueryAt(text string, line int) (i int, ok bool, err error) {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(text), &root); err != nil {
		return 0, false, fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	top := &root
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		top = root.Content[0]
	}
	if top.Kind != yaml.MappingNode {
		return 0, false, nil
	}
	l := line + 1 // yaml.Node lines count from 1
	for k := 0; k+1 < len(top.Content); k += 2 {
		key, val := top.Content[k], top.Content[k+1]
		switch key.Value {
		case "query":
			if val.Kind == yaml.MappingNode && within(val, l) {
				return 0, true, nil
			}
		case "queries":
			if val.Kind != yaml.SequenceNode {
				continue
			}
			for j, item := range val.Content {
				if within(item, l) {
					return j, true, nil
				}
			}
		}
	}
	return 0, false, nil
}

// within reports whether line l is between n's first and last line.
func within(n *yaml.Node, l int) bool {
	lo, hi := n.Line, n.Line
	var walk func(*yaml.Node)
	walk = func(x *yaml.Node) {
		lo, hi = min(lo, x.Line), max(hi, x.Line)
		for _, c := range x.Content {
			walk(c)
		}
	}
	walk(n)
	return l >= lo && l <= hi
}
