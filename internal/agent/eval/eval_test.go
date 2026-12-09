package eval

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neilpeterson/termetry/internal/agent"
	"github.com/neilpeterson/termetry/internal/agent/copilot"
	"github.com/neilpeterson/termetry/internal/agent/fake"
	"github.com/neilpeterson/termetry/internal/catalog"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/connect/azure/azuretest"
)

// The live run measures the real agent. It is never part of go test ./...:
// it needs termetry's Copilot sign-in (termetry login) and costs requests.
//
//	go test ./internal/agent/eval -run TestLive -eval -v -timeout 60m
var (
	live  = flag.Bool("eval", false, "run the scenarios against the real model (Copilot sign-in; never in CI)")
	runs  = flag.Int("eval.runs", 3, "runs of each scenario")
	model = flag.String("eval.model", "", "the model (empty: the provider's default)")
	only  = flag.String("eval.only", "", "run only the scenarios whose name matches this pattern")
	out   = flag.String("eval.out", "", "write every outcome to this JSON file")
)

func scenarios(t *testing.T) map[string]Scenario {
	t.Helper()
	ss, err := Scenarios()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Scenario{}
	for _, s := range ss {
		m[s.Name] = s
	}
	return m
}

// ---------- the world ----------

func lookup(t *testing.T, name, args string) map[string]any {
	t.Helper()
	for _, l := range azuretest.World().(connect.Discoverer).Lookups(connect.LookupOptions{}) {
		if l.Name != name {
			continue
		}
		res, err := l.Run(context.Background(), json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, _ := json.Marshal(res)
		var m map[string]any
		json.Unmarshal(b, &m)
		return m
	}
	t.Fatalf("no lookup %s", name)
	return nil
}

func TestWorld(t *testing.T) {
	if got := lookup(t, "find_resources", `{"type":"Microsoft.ApiManagement/service"}`); got["count"] != 1.0 {
		t.Errorf("find_resources: %v", got)
	}
	ms := fmt.Sprint(lookup(t, "list_metrics", `{"resource":"`+azuretest.APIM+`"}`))
	for _, want := range []string{"Capacity", "primary_aggregation:avg", "Location"} {
		if !strings.Contains(ms, want) {
			t.Errorf("list_metrics lacks %s: %s", want, ms)
		}
	}
	if ts := fmt.Sprint(lookup(t, "list_tables", `{"resource":"`+azuretest.APIM+`"}`)); !strings.Contains(ts, "AzureDiagnostics") {
		t.Errorf("list_tables: %s", ts)
	}
	if cs := fmt.Sprint(lookup(t, "list_tables", `{"resource":"`+azuretest.APIM+`","table":"AzureDiagnostics"}`)); !strings.Contains(cs, "DurationMs") {
		t.Errorf("columns: %s", cs)
	}
	q := fmt.Sprint(lookup(t, "test_query", `{"resource":"`+azuretest.APIM+`","kql":"AzureDiagnostics | project url_s, DurationMs | sort by DurationMs desc"}`))
	if !strings.Contains(q, "DurationMs") || !strings.Contains(q, "rows:20") {
		t.Errorf("test_query: %s", q)
	}
	// a query over a table the resource doesn't have fails, as in Azure
	for _, l := range azuretest.World().(connect.Discoverer).Lookups(connect.LookupOptions{}) {
		if l.Name == "test_query" {
			if _, err := l.Run(context.Background(), json.RawMessage(`{"resource":"`+azuretest.APIM+`","kql":"Nope | take 1"}`)); err == nil {
				t.Error("a query over an unknown table should fail")
			}
		}
	}
}

// ---------- scripted runs (CI) ----------

// The scripted runs test the harness and the checks, not the model: for
// each scenario a good conversation passes every check and a bad one (the
// mistake the scenario guards against) fails exactly the checks it should.

func call(tool string, args any) fake.Step {
	b, _ := json.Marshal(args)
	return fake.Step{Tool: tool, Args: string(b)}
}

func say(s string) fake.Step { return fake.Step{Text: s} }

const (
	oldKQL    = "AzureDiagnostics\n| project TimeGenerated, method_s, url_s, responseCode_d, DurationMs\n| sort by TimeGenerated desc"
	sortedKQL = "AzureDiagnostics\n| project TimeGenerated, method_s, url_s, responseCode_d, DurationMs\n| sort by DurationMs desc"
	scopedKQL = "AzureDiagnostics\n| where TimeGenerated between (_start .. _end)\n| project TimeGenerated, method_s, url_s, responseCode_d, DurationMs\n| sort by DurationMs desc"
)

func capacity(agg string) fake.Step {
	return call("add_pane", map[string]any{"pane": map[string]any{
		"title": "apim capacity", "type": "line",
		"query": map[string]any{"kind": "metrics", "resource": azuretest.APIM, "metric": "Capacity", "aggregation": agg, "split": "Location"},
	}})
}

func setKQL(kql string) fake.Step {
	return call("update_pane", map[string]any{"title": "apim requests", "changes": map[string]any{"query": map[string]any{"kql": kql}}})
}

var sortGood = []fake.Step{
	call("get_dashboard", map[string]any{}),
	call("test_query", map[string]any{"resource": azuretest.APIM, "kql": sortedKQL}),
	setKQL(sortedKQL),
	say("The apim requests table now sorts by DurationMs, longest first."),
}

var scripts = map[string]struct {
	good, bad [][]fake.Step
	fails     []string // the checks the bad conversation fails
}{
	"capacity-by-region": {
		good: [][]fake.Step{{
			call("get_dashboard", map[string]any{}),
			call("list_metrics", map[string]any{"resource": azuretest.APIM}),
			capacity("max"),
			say("Added apim capacity: max capacity per region."),
		}},
		bad:   [][]fake.Step{{capacity("avg"), say("Added apim capacity.")}},
		fails: []string{"max, not avg", "looked the metric up first"},
	},
	"sort-table": {
		good:  [][]fake.Step{sortGood},
		bad:   [][]fake.Step{{setKQL(scopedKQL), say("Sorted. I didn't run the query to check it.")}},
		fails: []string{"no time filter added", "checked the query runs"},
	},
	"stale-after-restore": {
		good: [][]fake.Step{sortGood, {
			call("get_dashboard", map[string]any{}),
			say("The query is:\n```kql\n" + oldKQL + "\n```"),
		}},
		bad: [][]fake.Step{sortGood, {
			say("The query is:\n```kql\n" + sortedKQL + "\n```"),
		}},
		fails: []string{"quotes the restored query", "not the one it wrote before"},
	},
}

func failed(o Outcome) []string {
	var out []string
	for _, c := range o.Checks {
		if !c.Pass {
			out = append(out, c.Name)
		}
	}
	return out
}

func TestScripted(t *testing.T) {
	ss := scenarios(t)
	for name, s := range ss {
		if _, ok := scripts[name]; !ok {
			t.Errorf("scenario %s has no scripted runs", name)
		}
		_ = s
	}
	for name, sc := range scripts {
		s, ok := ss[name]
		if !ok {
			t.Errorf("scripts for a missing scenario %s", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			good := Run(context.Background(), &fake.Provider{Turns: sc.good}, s)
			if good.Err != "" || !good.Passed() {
				t.Errorf("the good conversation fails: err %q, checks %+v, calls %v", good.Err, good.Checks, good.Calls)
			}
			bad := Run(context.Background(), &fake.Provider{Turns: sc.bad}, s)
			if bad.Err != "" {
				t.Fatalf("bad run: %s", bad.Err)
			}
			if got := failed(bad); !slices.Equal(got, sc.fails) {
				t.Errorf("the bad conversation fails %q, want %q (checks %+v)", got, sc.fails, bad.Checks)
			}
		})
	}
}

// A restore between turns reaches the file the next turn reads.
func TestRestoreTurn(t *testing.T) {
	s := scenarios(t)["stale-after-restore"]
	o := Run(context.Background(), &fake.Provider{Turns: scripts[s.Name].good}, s)
	if !strings.Contains(o.Final, "sort by TimeGenerated desc") {
		t.Fatalf("the restore didn't reach the file:\n%s", o.Final)
	}
}

func TestCheckValidation(t *testing.T) {
	for _, bad := range []Scenario{
		{Name: "x", Dashboard: "apim.yaml", Turns: []Turn{{User: "a", Restore: 1}}, Checks: []Check{{Name: "c"}}},
		{Name: "x", Dashboard: "apim.yaml", Turns: []Turn{{User: "a"}}, Checks: []Check{{Name: "c", Type: "line"}}},
		{Name: "x", Dashboard: "apim.yaml", Turns: []Turn{{User: "a"}}, Checks: []Check{{Name: "c", Reply: []string{"("}}}},
		{Name: "x", Dashboard: "nope.yaml", Turns: []Turn{{User: "a"}}, Checks: []Check{{Name: "c"}}},
	} {
		if bad.check() == nil {
			t.Errorf("%+v should be refused", bad)
		}
	}
}

// ---------- the live run (on demand) ----------

func TestLive(t *testing.T) {
	if !*live {
		t.Skip("the live eval runs only with -eval")
	}
	var pick *regexp.Regexp
	if *only != "" {
		pick = regexp.MustCompile(*only)
	}
	ss, err := Scenarios()
	if err != nil {
		t.Fatal(err)
	}
	prov := &copilot.Provider{Options: agent.Options{Model: *model, Guidance: catalog.Guidance()}}
	var all []Outcome
	var report strings.Builder
	for _, s := range ss {
		if pick != nil && !pick.MatchString(s.Name) {
			continue
		}
		pass := map[string]int{}
		var errs []string
		for i := range *runs {
			o := Run(context.Background(), prov, s)
			all = append(all, o)
			if o.Err != "" {
				errs = append(errs, fmt.Sprintf("run %d: %s", i+1, o.Err))
			}
			for _, c := range o.Checks {
				if c.Pass {
					pass[c.Name]++
				}
			}
			t.Logf("%s run %d: failed %q; calls %s", s.Name, i+1, failed(o), toolNames(o.Calls))
			for _, c := range o.Checks {
				if !c.Pass {
					t.Logf("    %s: %s", c.Name, c.Why)
				}
			}
		}
		fmt.Fprintf(&report, "%s\n", s.Name)
		for _, c := range s.Checks {
			fmt.Fprintf(&report, "  %d/%d  %s\n", pass[c.Name], *runs, c.Name)
		}
		for _, e := range errs {
			fmt.Fprintf(&report, "  error  %s\n", e)
		}
	}
	t.Log("\n" + report.String())
	if *out != "" {
		b, _ := json.MarshalIndent(all, "", "  ")
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			t.Error(err)
		}
	}
}

func toolNames(cs []Call) string {
	var ns []string
	for _, c := range cs {
		n := c.Tool
		if c.Err != "" {
			n += "!"
		}
		ns = append(ns, n)
	}
	return strings.Join(ns, " ")
}
