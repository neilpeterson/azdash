package config

import (
	"strings"
	"testing"
)

const paramsDash = `name: p
parameters:
  - name: env
    type: choice
    label: environment
    choices: [prod, staging]
  - name: sub
    type: subscription
    default: <subscription-id>
  - name: rg
    type: resource-group
    subscription: ${sub}
    default: app-${env}
  - name: region
    type: text
    default: westus2
connections:
  ops:
    type: azure
    workspace: /subscriptions/${sub}/resourceGroups/${rg}/providers/Microsoft.OperationalInsights/workspaces/ws-${env}
panes:
  - title: ${env} requests
    type: line
    query:
      kind: metrics
      resource: /subscriptions/${sub}/resourceGroups/${rg}/providers/Microsoft.Web/sites/web-${env}
      metric: Requests
  - title: errors
    type: table
    query:
      connection: ops
      kind: logs
      kql: AppRequests | where Region == '${region}' | extend note = "$${literal}"
`

func TestParametersParse(t *testing.T) {
	d, err := Parse([]byte(paramsDash))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Parameters) != 4 || d.Parameters[2].Subscription != "${sub}" {
		t.Fatalf("parameters %+v", d.Parameters)
	}
	// the file form is kept: ${…} is still there to save
	if d.Panes[0].Title != "${env} requests" {
		t.Errorf("title %q changed by loading", d.Panes[0].Title)
	}
	out, _ := Marshal(d)
	if !strings.Contains(string(out), "parameters:") || !strings.Contains(string(out), "${env} requests") {
		t.Errorf("marshal lost the parameters:\n%s", out)
	}
}

func TestParametersSubstitute(t *testing.T) {
	d, err := Parse([]byte(paramsDash))
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Resolve(map[string]string{"env": "staging", "sub": "sub-1"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Panes[0].Title != "staging requests" {
		t.Errorf("title %q", r.Panes[0].Title)
	}
	if got := r.Panes[0].Query.String("resource"); got != "/subscriptions/sub-1/resourceGroups/app-staging/providers/Microsoft.Web/sites/web-staging" {
		t.Errorf("resource %q", got)
	}
	if got := r.Panes[1].Query.String("kql"); got != `AppRequests | where Region == 'westus2' | extend note = "${literal}"` {
		t.Errorf("kql %q", got)
	}
	if got := r.Connections["ops"].Settings["workspace"]; got != "/subscriptions/sub-1/resourceGroups/app-staging/providers/Microsoft.OperationalInsights/workspaces/ws-staging" {
		t.Errorf("workspace %q", got)
	}
	// d itself is unchanged
	if d.Panes[0].Title != "${env} requests" || d.Panes[0].Query.String("resource") == r.Panes[0].Query.String("resource") {
		t.Error("Resolve changed the dashboard")
	}
	// defaults: env is the first choice; rg's default uses it
	rs, err := d.ResolveParams(nil)
	if err != nil {
		t.Fatal(err)
	}
	vals := Values(rs)
	if vals["env"] != "prod" || vals["rg"] != "app-prod" || vals["sub"] != "<subscription-id>" || rs[2].Subscription != "<subscription-id>" {
		t.Errorf("defaults %v", vals)
	}
}

// TestParametersPlaceholder: a default of <subscription-id> is filled in
// like any placeholder: the panes that use it wait for it.
func TestParametersPlaceholder(t *testing.T) {
	d, err := Parse([]byte(paramsDash))
	if err != nil {
		t.Fatal(err)
	}
	if ph := Placeholders(d); len(ph) != 2 || ph[0] != "prod requests" {
		t.Errorf("placeholders %v", ph)
	}
	r, _ := d.Resolve(map[string]string{"sub": "sub-1"})
	if ph := Placeholders(r); len(ph) != 0 {
		t.Errorf("with a subscription chosen, placeholders %v", ph)
	}
	// but a chosen value may not be a placeholder
	if _, err := d.Resolve(map[string]string{"sub": "<x>"}); err == nil {
		t.Error("a selected <placeholder> passed the value rule")
	}
}

func TestParametersValueRule(t *testing.T) {
	d, _ := Parse([]byte(paramsDash))
	rs, _ := d.ResolveParams(nil)
	for _, bad := range []string{"", "a'b", "x y", "a|b", `a"`, "a/b", "a;b", "${x}", "a\nb", strings.Repeat("a", 91), "<x>"} {
		if err := rs[3].Check(bad); err == nil {
			t.Errorf("%q passed the value rule", bad)
		}
	}
	for _, good := range []string{"westus2", "00000000-0000-0000-0000-000000000000", "rg.name_(1)", strings.Repeat("a", 90)} {
		if err := rs[3].Check(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	if err := rs[0].Check("dev"); err == nil || !strings.Contains(err.Error(), "not one of prod, staging") {
		t.Errorf("a value outside the choices: %v", err)
	}
	if _, err := d.Resolve(map[string]string{"region": "x' or 1==1 //"}); err == nil {
		t.Error("an injected value resolved")
	}
}

func TestParametersErrors(t *testing.T) {
	base := "name: p\npanes:\n  - title: a\n    type: line\n    query: {kind: metrics, resource: /subscriptions/s/resourceGroups/g/providers/A.B/c/d, metric: m}\n"
	cases := []struct{ params, want string }{
		{"  - {name: a, type: choice}", "choices is required"},
		{"  - {name: a, type: text}", "default is required for type text"},
		{"  - {name: a, type: subscription}", "default is required for type subscription"},
		{"  - {name: a, type: resource-group, default: g}", "subscription is required"},
		{"  - {name: a, type: nope, default: x}", `type "nope"`},
		{"  - {type: text, default: x}", "name is required"},
		{"  - {name: 1a, type: text, default: x}", `name "1a"`},
		{"  - {name: a, type: text, default: x}\n  - {name: a, type: text, default: y}", "used twice"},
		{"  - {name: a, type: text, default: \"x'y\"}", "value \"x'y\""},
		{"  - {name: a, type: choice, choices: [x, \"a b\"]}", `value "a b"`},
		{"  - {name: a, type: choice, choices: [x, y], default: z}", "not one of the choices"},
		{"  - {name: a, type: choice, choices: [x, x]}", "listed twice"},
		{"  - {name: a, type: text, default: x, choices: [y]}", "choices is only for type choice"},
		{"  - {name: a, type: text, default: x, subscription: s}", "subscription is only for type resource-group"},
		{"  - {name: a, type: text, default: x, connection: azure}", "connection is only for"},
		{"  - {name: a, type: text, default: \"${b}\"}\n  - {name: b, type: text, default: x}", "refers to a later parameter"},
		{"  - {name: a, type: text, default: \"${zz}\"}", "no parameter named zz"},
		{"  - {name: a, type: text, default: x, colour: red}", "colour"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(base + "parameters:\n" + c.params + "\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s:\n  got %v, want %q", c.params, err, c.want)
		}
	}
	// an unknown reference in a pane, a title or a connection
	for _, s := range []string{
		"name: p\npanes:\n  - title: ${nope}\n    type: line\n",
		"name: p\npanes:\n  - title: a\n    type: table\n    query: {kind: logs, resource: /subscriptions/s/resourceGroups/g/providers/A.B/c/d, kql: \"T | where x == '${nope}'\"}\n",
		"name: p\nconnections:\n  w: {type: azure, workspace: \"${nope}\"}\npanes:\n  - title: a\n    type: line\n",
	} {
		if _, err := Parse([]byte(s)); err == nil || !strings.Contains(err.Error(), "no parameter named nope") {
			t.Errorf("%s: %v", s, err)
		}
	}
	// $${ is a literal and needs no parameter; an unclosed ${ is an error
	if _, err := Parse([]byte(base[:strings.Index(base, "title: a")] + "title: cost $${x}" + base[strings.Index(base, "title: a")+len("title: a"):])); err != nil {
		t.Errorf("$${ escape: %v", err)
	}
	if _, err := Parse([]byte("name: p\npanes:\n  - title: cost ${x\n    type: line\n")); err == nil || !strings.Contains(err.Error(), "no closing") {
		t.Errorf("unclosed: %v", err)
	}
}

// TestParametersUniqueTitles: titles are compared after substitution.
func TestParametersUniqueTitles(t *testing.T) {
	d, err := Parse([]byte(`name: p
parameters:
  - {name: env, type: choice, choices: [prod, staging]}
panes:
  - {title: "${env} requests", type: line, query: {kind: metrics, resource: /subscriptions/s/resourceGroups/g/providers/A.B/c/d, metric: m}}
  - {title: prod requests, type: line, query: {kind: metrics, resource: /subscriptions/s/resourceGroups/g/providers/A.B/c/d, metric: m}}
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := UniqueTitles(d); err == nil || !strings.Contains(err.Error(), "prod requests") {
		t.Errorf("titles that clash after substitution: %v", err)
	}
}

func TestParametersUses(t *testing.T) {
	d, _ := Parse([]byte(paramsDash))
	for _, n := range []string{"env", "sub", "rg", "region"} {
		if !d.Uses(n) {
			t.Errorf("%s is used", n)
		}
	}
	d.Parameters = append(d.Parameters, Parameter{Name: "spare", Type: ParamText, Default: "x"})
	if d.Uses("spare") {
		t.Error("spare is used by nothing")
	}
	c := d.Clone()
	c.Parameters[0].Choices[0] = "changed"
	if d.Parameters[0].Choices[0] != "prod" {
		t.Error("Clone shares choices")
	}
}

// TestDisplayNameParams (#209): a field's displayName takes ${param}
// values when the file resolves, keeps ${value} (the split value) for the
// widget, keeps "" (hidden), and an unknown ${x} is an error.
func TestDisplayNameParams(t *testing.T) {
	src := `name: x
parameters:
  - {name: env, type: choice, choices: [prod, staging]}
panes:
  - title: t
    type: stat
    fields:
      defaults: {displayName: "${value} in ${env}"}
      overrides:
        - {match: a, displayName: ""}
        - {match: b, displayName: "cost $${x}"}
    query: {kind: metrics, resource: /subscriptions/s/resourceGroups/g/providers/P/x/y, metric: M}
`
	d, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Resolve(map[string]string{"env": "staging"})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Panes[0].Fields
	if got := *f.Defaults.DisplayName; got != "${value} in staging" {
		t.Errorf("defaults: %q", got)
	}
	if got := *f.Overrides[0].DisplayName; got != "" {
		t.Errorf("hidden: %q", got)
	}
	if got := *f.Overrides[1].DisplayName; got != "cost ${x}" {
		t.Errorf("escape: %q", got)
	}
	if got := *d.Panes[0].Fields.Defaults.DisplayName; got != "${value} in ${env}" {
		t.Errorf("the original changed: %q", got)
	}
	if !d.Uses("env") {
		t.Error("env is used by a displayName")
	}
	bad, err := Parse([]byte(strings.Replace(src, "${env}", "${nope}", 1)))
	if err == nil {
		_, err = bad.Resolve(nil)
	}
	if err == nil || !strings.Contains(err.Error(), "displayName") || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown parameter: %v", err)
	}
}

// TestConnectionParam (#237): a choice parameter picks a query's connection;
// every choice must name one the query suits, and the error says which.
func TestConnectionParam(t *testing.T) {
	const base = `name: p
parameters:
  - %s
connections:
  preprod: {type: azure, workspace: 00000000-0000-0000-0000-000000000001}
  prod: {type: azure, workspace: 00000000-0000-0000-0000-000000000002}
  db: {type: sqlserver, server: s.database.windows.net, database: d}
  here: {type: azure}
panes:
  - title: errors
    type: table
    query:
      connection: %s
      kind: logs
      kql: AppRequests
`
	file := func(param, conn string) string {
		return strings.Replace(strings.Replace(base, "%s", param, 1), "%s", conn, 1)
	}
	env := "{name: env, type: choice, choices: [preprod, prod]}"
	d, err := Parse([]byte(file(env, "${env}")))
	if err != nil {
		t.Fatal(err)
	}
	for sel, want := range map[string]string{"": "preprod", "prod": "prod"} {
		m := map[string]string{}
		if sel != "" {
			m["env"] = sel
		}
		r, err := d.Resolve(m)
		if err != nil || r.Panes[0].Query.ConnectionName() != want {
			t.Errorf("env %q: %v %v", sel, r, err)
		}
	}
	if d.Panes[0].Query.Connection != "${env}" {
		t.Error("the file's own form changed")
	}
	if out, _ := Marshal(d); !strings.Contains(string(out), "connection: ${env}") {
		t.Errorf("marshal lost it:\n%s", out)
	}
	if !d.Uses("env") {
		t.Error("a connection is a use")
	}
	for _, c := range []struct{ param, conn, want string }{
		{"{name: env, type: choice, choices: [preprod, qa]}", "${env}", `with env=qa: no connection named "qa"`},
		{"{name: env, type: choice, choices: [preprod, db]}", "${env}", "with env=db: "},     // the wrong type
		{"{name: env, type: choice, choices: [preprod, here]}", "${env}", "with env=here: "}, // no workspace
		{"{name: env, type: text, default: prod}", "${env}", "only a choice can pick"},
		{env, "${nope}", "no parameter named nope"},
	} {
		if _, err := Parse([]byte(file(c.param, c.conn))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.param, err, c.want)
		}
	}
	// two parameters in one name: every combination is checked
	two := "{name: a, type: choice, choices: [pre, x]}\n  - {name: b, type: choice, choices: [prod, y]}"
	if _, err := Parse([]byte(file(two, "${a}${b}"))); err == nil || !strings.Contains(err.Error(), "with a=x b=y: ") {
		t.Errorf("combinations: %v", err)
	}
}
