package config

import (
	"bytes"
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Query is one query of a pane: the connection it runs on, its kind, and
// the connector's own fields, kept in the order they were written so a
// saved file reads the way it was written.
type Query struct {
	Connection string // "" = the default connection (azure)
	Kind       string
	Params     []Param // the connector's fields, in order
}

// Param is one connector field of a query.
type Param struct {
	Key   string
	Value any
}

// Get returns a field's value.
func (q Query) Get(key string) (any, bool) {
	for _, p := range q.Params {
		if p.Key == key {
			return p.Value, true
		}
	}
	return nil, false
}

// String returns a text field ("" when absent or not text).
func (q Query) String(key string) string {
	v, _ := q.Get(key)
	s, _ := v.(string)
	return s
}

// Set sets a field, keeping its place if it's already there.
func (q *Query) Set(key string, v any) {
	for i, p := range q.Params {
		if p.Key == key {
			q.Params[i].Value = v
			return
		}
	}
	q.Params = append(q.Params, Param{key, v})
}

// Delete removes a field.
func (q *Query) Delete(key string) {
	for i, p := range q.Params {
		if p.Key == key {
			q.Params = append(q.Params[:i], q.Params[i+1:]...)
			return
		}
	}
}

// LabelKey is the query's label: an termetry key, like connection, that
// names the query's series in a chart. It stays in Params (so a saved file
// keeps it where it was written) but is never sent to the connector and
// isn't part of the cache key (Fields leaves it out).
const LabelKey = "label"

// Label is the query's label ("" when none).
func (q Query) Label() string { return q.String(LabelKey) }

// IncrementalKey turns off incremental refresh for a query (#112) when set
// to false: a termetry key like label, never sent to the connector and not
// part of the cache key.
const IncrementalKey = "incremental"

// Own reports whether key belongs to termetry, not the connector: it's
// left out of Fields.
func Own(key string) bool { return key == LabelKey || key == IncrementalKey }

// Incremental is false when the query turns incremental refresh off.
func (q Query) Incremental() bool {
	v, ok := q.Get(IncrementalKey)
	b, isBool := v.(bool)
	return !ok || !isBool || b
}

// ConnectionName is the connection the query runs on.
func (q Query) ConnectionName() string {
	if q.Connection == "" {
		return DefaultConnection
	}
	return q.Connection
}

// Fields is the query as the connector reads it: kind first, then its
// fields in order (connection, label and incremental are not included).
func (q Query) Fields() json.RawMessage {
	var b bytes.Buffer
	b.WriteString(`{"kind":`)
	k, _ := json.Marshal(q.Kind)
	b.Write(k)
	for _, p := range q.Params {
		if Own(p.Key) {
			continue
		}
		kb, _ := json.Marshal(p.Key)
		vb, err := json.Marshal(p.Value)
		if err != nil {
			vb = []byte("null")
		}
		b.WriteByte(',')
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// Clone deep-copies the query.
func (q Query) Clone() Query {
	c := q
	c.Params = make([]Param, len(q.Params))
	for i, p := range q.Params {
		c.Params[i] = Param{p.Key, deepCopy(p.Value)}
	}
	return c
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		s := make([]any, len(x))
		for i, e := range x {
			s[i] = deepCopy(e)
		}
		return s
	}
	return v
}

// set reads one key into the query.
func (q *Query) set(key string, v any) error {
	switch key {
	case "connection", "kind":
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s must be text", key)
		}
		if key == "connection" {
			q.Connection = s
		} else {
			q.Kind = s
		}
		return nil
	case LabelKey:
		if _, ok := v.(string); !ok {
			return fmt.Errorf("label must be text")
		}
	case IncrementalKey:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("incremental must be true or false")
		}
	}
	for _, p := range q.Params {
		if p.Key == key {
			return fmt.Errorf("%s is set twice", key)
		}
	}
	q.Params = append(q.Params, Param{key, v})
	return nil
}

// ---------- YAML ----------

func (q *Query) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: a query is a map of keys (kind, resource, …)", n.Line)
	}
	*q = Query{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		var v any
		if err := n.Content[i+1].Decode(&v); err != nil {
			return err
		}
		if err := q.set(n.Content[i].Value, v); err != nil {
			return fmt.Errorf("line %d: %v", n.Content[i].Line, err)
		}
	}
	return nil
}

func (q Query) MarshalYAML() (any, error) {
	n := &yaml.Node{Kind: yaml.MappingNode}
	add := func(k string, v any) error {
		var vn yaml.Node
		if err := vn.Encode(v); err != nil {
			return err
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &vn)
		return nil
	}
	if q.Connection != "" {
		add("connection", q.Connection)
	}
	if q.Kind != "" {
		add("kind", q.Kind)
	}
	for _, p := range q.Params {
		if err := add(p.Key, p.Value); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// ---------- JSON ----------

func (q Query) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	write := func(k string, v any) error {
		kb, _ := json.Marshal(k)
		vb, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
		return nil
	}
	if q.Connection != "" {
		write("connection", q.Connection)
	}
	if q.Kind != "" {
		write("kind", q.Kind)
	}
	for _, p := range q.Params {
		if err := write(p.Key, p.Value); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON keeps the keys in the order they were written.
func (q *Query) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("a query is an object of keys (kind, resource, …)")
	}
	*q = Query{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := t.(string)
		var v any
		if err := dec.Decode(&v); err != nil {
			return err
		}
		if err := q.set(key, v); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}
