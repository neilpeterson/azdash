package prometheus

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/neilpeterson/termetry/internal/guard"
)

// Caption is a short summary of a PromQL expression for a pane's caption:
// the metrics it reads, how it groups them and a top or bottom N, such as
// "container_memory_working_set_bytes by namespace, pod · top 15". An
// expression that reads no metric (vector(1)) is shown on one line, cut at
// 60 characters. It reads the text, not a parsed expression, so an
// unusual expression can come out rough; the pane's caption key overrides
// it.
func Caption(promql string) string {
	s := strings.Join(strings.Fields(promql), " ")
	s = quoted.ReplaceAllString(s, `""`)
	s = matchers.ReplaceAllString(s, "")
	s = durations.ReplaceAllString(s, "")
	var groups []string
	for _, m := range grouping.FindAllStringSubmatch(s, -1) {
		if m[1] == "by" {
			groups = append(groups, m[2])
		}
	}
	s = grouping.ReplaceAllString(s, " ")
	var metrics []string
	seen := map[string]bool{}
	for _, m := range ident.FindAllStringSubmatchIndex(s, -1) {
		name := s[m[2]:m[3]]
		rest := strings.TrimLeft(s[m[3]:], " ")
		if strings.HasPrefix(rest, "(") || keywords[name] || seen[name] {
			continue // a function, an aggregation or a keyword
		}
		seen[name] = true
		metrics = append(metrics, name)
	}
	if len(metrics) == 0 {
		return guard.OneLine(promql, 60)
	}
	out := metrics[0]
	if len(metrics) == 2 {
		out += ", " + metrics[1]
	} else if len(metrics) > 2 {
		out += " and " + strconv.Itoa(len(metrics)-1) + " more"
	}
	if len(groups) > 0 {
		var labels []string
		for _, l := range strings.Split(groups[0], ",") {
			if l = strings.TrimSpace(l); l != "" {
				labels = append(labels, l)
			}
		}
		if len(labels) > 0 {
			out += " by " + strings.Join(labels, ", ")
		}
	}
	if m := topN.FindStringSubmatch(promql); m != nil {
		out += " · " + map[string]string{"topk": "top", "bottomk": "bottom"}[m[1]] + " " + m[2]
	}
	return out
}

var (
	quoted    = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|` + "`[^`]*`")
	matchers  = regexp.MustCompile(`\{[^{}]*\}`)
	durations = regexp.MustCompile(`\[[^\[\]]*\]|\boffset\s+-?[0-9a-z]+|@\s*[0-9.]+`)
	grouping  = regexp.MustCompile(`\b(by|without|on|ignoring|group_left|group_right)\s*\(([^()]*)\)`)
	ident     = regexp.MustCompile(`(?:^|[^a-zA-Z0-9_:.])([a-zA-Z_:][a-zA-Z0-9_:]*)`)
	topN      = regexp.MustCompile(`\b(topk|bottomk)\s*\(\s*([0-9]+)`)
	// keywords are PromQL words that aren't metrics when no ( follows.
	keywords = map[string]bool{
		"by": true, "without": true, "on": true, "ignoring": true, "group_left": true, "group_right": true,
		"bool": true, "offset": true, "and": true, "or": true, "unless": true, "atan2": true,
		"inf": true, "nan": true, "Inf": true, "NaN": true,
	}
)
