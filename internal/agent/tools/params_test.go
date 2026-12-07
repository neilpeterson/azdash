package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// TestParameterTools (#39): add, update and remove parameters; pane tools
// take ${…} only for declared parameters; get_dashboard shows current
// values; the agent never changes the live selection.
func TestParameterTools(t *testing.T) {
	e, m, _ := setup(t)
	live := map[string]string{"env": "staging"}
	e.Selection = func() map[string]string { return live }

	// a pane that uses an undeclared parameter is refused
	if _, err := call(t, m, "update_pane", `{"title":"apim","changes":{"title":"apim ${env}"}}`); err == nil || !strings.Contains(err.Error(), "no parameter named env") {
		t.Errorf("undeclared ${env}: %v", err)
	}
	if _, err := call(t, m, "add_parameter", `{"parameter":{"name":"env","type":"choice","choices":["prod","staging"]}}`); err != nil {
		t.Fatal(err)
	}
	d := load(t, e)
	if len(d.Parameters) != 1 || d.Parameters[0].Choices[1] != "staging" {
		t.Fatalf("parameters %+v", d.Parameters)
	}
	if _, err := call(t, m, "update_pane", `{"title":"apim","changes":{"title":"apim ${env}"}}`); err != nil {
		t.Fatal(err)
	}
	if d = load(t, e); d.Panes[1].Title != "apim ${env}" {
		t.Errorf("the file keeps ${env}: %q", d.Panes[1].Title)
	}
	out, err := call(t, m, "get_dashboard", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	ps := out.(map[string]any)["parameters"].([]map[string]any)
	if len(ps) != 1 || ps[0]["value"] != "staging" || ps[0]["default"] != "prod" {
		t.Errorf("current values %v", ps)
	}
	if !strings.Contains(out.(map[string]any)["yaml"].(string), "parameters:") {
		t.Error("the yaml shows the parameters")
	}

	// bad parameters are refused
	for _, bad := range []string{
		`{"parameter":{"name":"env","type":"text","default":"x"}}`,
		`{"parameter":{"name":"region","type":"text","default":"x' or 1==1"}}`,
		`{"parameter":{"name":"region","type":"text"}}`,
		`{"parameter":{"name":"region","type":"text","default":"x","colour":"red"}}`,
		`{"parameter":{"name":"rg","type":"resource-group","default":"g","subscription":"${later}"}}`,
	} {
		if _, err := call(t, m, "add_parameter", bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}

	// update: a choice removed from the file; the live selection is not
	// the agent's, so it isn't changed, and get_dashboard falls back
	if _, err := call(t, m, "update_parameter", `{"name":"env","changes":{"choices":["prod","dev"],"label":"environment"}}`); err != nil {
		t.Fatal(err)
	}
	if d = load(t, e); d.Parameters[0].Label != "environment" || len(d.Parameters[0].Choices) != 2 {
		t.Errorf("update %+v", d.Parameters[0])
	}
	if live["env"] != "staging" {
		t.Error("the agent changed the live selection")
	}
	cur, _ := e.Current()
	if cur[0].Value != "prod" {
		t.Errorf("a selection the file no longer allows falls back: %s", cur[0].Value)
	}
	if _, err := call(t, m, "update_parameter", `{"name":"nope","changes":{}}`); err == nil || !strings.Contains(err.Error(), "parameters: env") {
		t.Errorf("unknown parameter: %v", err)
	}

	// remove: refused while used, then allowed
	if _, err := call(t, m, "remove_parameter", `{"name":"env"}`); err == nil || !strings.Contains(err.Error(), "still used") {
		t.Errorf("remove a used parameter: %v", err)
	}
	if _, err := call(t, m, "update_pane", `{"title":"apim ${env}","changes":{"title":"apim"}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, m, "remove_parameter", `{"name":"env"}`); err != nil {
		t.Fatal(err)
	}
	if d = load(t, e); len(d.Parameters) != 0 {
		t.Error("removed")
	}
}

// TestParameterTitlesUnique: titles must be unique after substitution.
func TestParameterTitlesUnique(t *testing.T) {
	_, m, _ := setup(t)
	call(t, m, "add_parameter", `{"parameter":{"name":"env","type":"text","default":"apim"}}`)
	if _, err := call(t, m, "update_pane", `{"title":"front door","changes":{"title":"${env}"}}`); err == nil || !strings.Contains(err.Error(), "unique") {
		t.Errorf("a title equal to another after substitution: %v", err)
	}
}

// TestLookupsResolveParams: test_query, list_metrics and list_tables read
// ${…} with the current values; other tools see their arguments as given.
func TestLookupsResolveParams(t *testing.T) {
	var got []string
	echo := func(name string) Tool {
		return Tool{Name: name, Run: func(_ context.Context, args json.RawMessage) (any, error) {
			got = append(got, name+" "+string(args))
			return nil, nil
		}}
	}
	ts := ResolveParams([]Tool{echo("test_query"), echo("find_resources"), echo("list_metrics")}, func() (map[string]string, error) {
		return map[string]string{"env": "staging"}, nil
	})
	ctx := context.Background()
	ts[0].Run(ctx, json.RawMessage(`{"resource":"/subscriptions/s/resourceGroups/rg-${env}/providers/A.B/c/d","kql":"T | extend x = '$${y}'"}`))
	ts[1].Run(ctx, json.RawMessage(`{"name":"${env}"}`))
	ts[2].Run(ctx, json.RawMessage(`{"resource":"plain"}`))
	if len(got) != 3 || !strings.Contains(got[0], "rg-staging") || !strings.Contains(got[0], "'${y}'") || !strings.Contains(got[1], "${env}") || !strings.Contains(got[2], "plain") {
		t.Errorf("%q", got)
	}
	if _, err := ts[0].Run(ctx, json.RawMessage(`{"kql":"${nope}"}`)); err == nil || !strings.Contains(err.Error(), "no parameter named nope") {
		t.Errorf("unknown: %v", err)
	}
}
