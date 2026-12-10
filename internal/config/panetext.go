package config

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// The query editor (#181) edits one pane's YAML as the file has it, and
// writes it back without touching anything else: these find a pane's lines
// in the file and splice new ones in their place.

// paneSpan is where pane i sits in a file: whole lines [from, to), and the
// column of its "- ".
type paneSpan struct {
	from, to int // byte offsets of whole lines
	dash     int // the "- " column (0-based)
}

// PaneText returns pane i's text as written in raw (comments included),
// without its list indentation and "- ": the YAML of one pane mapping.
func PaneText(raw []byte, i int) (string, error) {
	sp, err := findPane(raw, i)
	if err != nil {
		return "", err
	}
	lines := strings.SplitAfter(string(raw[sp.from:sp.to]), "\n")
	var b strings.Builder
	for n, l := range lines {
		if n == 0 { // "  - title: x" → "title: x"
			l = l[sp.dash+2:]
		} else {
			l = dedent(l, sp.dash+2)
		}
		b.WriteString(l)
	}
	return b.String(), nil
}

// SplicePane returns raw with pane i's text replaced by text (one pane
// mapping, as PaneText gives it). Every other byte is kept.
func SplicePane(raw []byte, i int, text string) ([]byte, error) {
	sp, err := findPane(raw, i)
	if err != nil {
		return nil, err
	}
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("the pane is empty")
	}
	pad := strings.Repeat(" ", sp.dash)
	nl := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		nl = "\r\n"
	}
	var b bytes.Buffer
	b.Write(raw[:sp.from])
	for n, l := range strings.Split(text, "\n") {
		switch {
		case n == 0:
			b.WriteString(pad + "- " + l)
		case strings.TrimSpace(l) == "":
			// a blank line stays blank
		default:
			b.WriteString(pad + "  " + l)
		}
		b.WriteString(nl)
	}
	b.Write(raw[sp.to:])
	return b.Bytes(), nil
}

// findPane locates pane i: from its "- " line to the line before the next
// item, less trailing blank lines and comments at the list's own indent
// (those belong to what follows).
func findPane(raw []byte, i int) (paneSpan, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return paneSpan{}, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return paneSpan{}, fmt.Errorf("not a dashboard")
	}
	ps := get(doc.Content[0], "panes")
	switch {
	case ps == nil || ps.Kind != yaml.SequenceNode:
		return paneSpan{}, fmt.Errorf("no panes list")
	case ps.Style&yaml.FlowStyle != 0:
		return paneSpan{}, fmt.Errorf("panes is written inline ([...]): it can't be edited in place")
	case i < 0 || i >= len(ps.Content):
		return paneSpan{}, fmt.Errorf("no pane %d", i+1)
	}
	item := ps.Content[i]
	if item.Kind != yaml.MappingNode || item.Style&yaml.FlowStyle != 0 {
		return paneSpan{}, fmt.Errorf("pane %d is written inline ({...}): it can't be edited in place", i+1)
	}
	starts := lineStarts(raw)
	line := item.Line - 1 // 0-based
	dash := item.Column - 3
	if line >= len(starts) || dash < 0 || !bytes.HasPrefix(raw[starts[line]+dash:], []byte("- ")) {
		return paneSpan{}, fmt.Errorf("pane %d doesn't start its own line with \"- \": it can't be edited in place", i+1)
	}
	end := len(starts) // the line after the pane
	if i+1 < len(ps.Content) {
		end = ps.Content[i+1].Line - 1
	} else {
		// the last pane ends at the first line back at (or left of) the
		// list's indent that isn't blank or a comment: the next top-level key
		for l := line + 1; l < len(starts); l++ {
			s := lineAt(raw, starts, l)
			t := strings.TrimLeft(s, " ")
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			if len(s)-len(t) <= dash {
				end = l
				break
			}
		}
	}
	// leave trailing blank lines and comments at the list's indent outside
	for end-1 > line {
		s := lineAt(raw, starts, end-1)
		t := strings.TrimLeft(s, " ")
		if t == "" || strings.HasPrefix(t, "#") && len(s)-len(t) <= dash {
			end--
			continue
		}
		break
	}
	to := len(raw)
	if end < len(starts) {
		to = starts[end]
	}
	return paneSpan{from: starts[line], to: to, dash: dash}, nil
}

func lineStarts(raw []byte) []int {
	starts := []int{0}
	for i, c := range raw {
		if c == '\n' && i+1 < len(raw) {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// lineAt is line l's text without its line ending.
func lineAt(raw []byte, starts []int, l int) string {
	end := len(raw)
	if l+1 < len(starts) {
		end = starts[l+1]
	}
	return strings.TrimRight(string(raw[starts[l]:end]), "\r\n")
}

// dedent removes up to n leading spaces.
func dedent(l string, n int) string {
	i := 0
	for i < n && i < len(l) && l[i] == ' ' {
		i++
	}
	return l[i:]
}
