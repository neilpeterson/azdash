package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/neilpeterson/termetry/internal/check"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/connect"
	"github.com/neilpeterson/termetry/internal/render"
)

// Pick lists in the query editor (#182): ctrl+space (sent as ctrl+@) on a
// `key: value` line of a query asks that query's connection for values
// (connect.Suggester) and lists them at the cursor. Nothing opens by itself.

// suggestRows is the most rows a pick list shows.
const suggestRows = 8

type suggestState struct {
	open  bool
	row   int    // the line the list belongs to
	key   string // its key
	start int    // where the value starts on the line
	all   []connect.Choice
	idx   int // the cursor, into shown()
	top   int
	gen   int // the latest request; older answers are dropped
	// note is the status line's message: loading, or why no list opened.
	note    string
	loading bool
}

// suggestMsg is a connection's answer to a ctrl+space.
type suggestMsg struct {
	gen     int
	row     int
	key     string
	choices []connect.Choice
	err     error
}

// valueSpan finds a `key: value` line's key and where its value sits:
// [start, end), before a comment and trailing spaces. ok is false for any
// other line (a query's text included).
func valueSpan(lines [][]rune, row int) (key string, start, end int, ok bool) {
	line := lines[row]
	k := keyEnd(line)
	if k == 0 || blockLines(lines)[row] {
		return "", 0, 0, false
	}
	key = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(line[:k])), "- "))
	start = k + 1
	for start < len(line) && line[start] == ' ' {
		start++
	}
	end = len(line)
	if c := commentAt(line); c >= start {
		end = c
	}
	for end > start && line[end-1] == ' ' {
		end--
	}
	return key, start, end, true
}

// shown is the choices the value typed so far keeps: a case-insensitive
// substring of the choice (or its label).
func (s *suggestState) shown(t *textEdit) []connect.Choice {
	f := ""
	if _, start, end, ok := valueSpan(t.lines, s.row); ok && s.row < len(t.lines) {
		f = strings.ToLower(strings.Trim(string(t.lines[s.row][start:end]), `"'`))
	}
	var out []connect.Choice
	for _, c := range s.all {
		if strings.Contains(strings.ToLower(c.Value), f) || c.Label != "" && strings.Contains(strings.ToLower(c.Label), f) {
			out = append(out, c)
		}
	}
	return out
}

// suggestKey handles a key for the pick lists, before the editor's own:
// ctrl+space asks for a list; while one is open, ↑ ↓ move, enter or tab
// writes the choice and esc closes it. done reports that the key was used.
func (m *Model) suggestKey(msg tea.KeyMsg) (cmd tea.Cmd, done bool) {
	ed := &m.ed
	s := &ed.sug
	if !s.loading {
		s.note = ""
	}
	if ed.onPreview {
		return nil, false
	}
	k := msg.String()
	if k == "ctrl+@" {
		return m.askSuggest(), true
	}
	if !s.open {
		return nil, false
	}
	m.followSuggest()
	if !s.open {
		return nil, false
	}
	list := s.shown(ed.te)
	switch k {
	case "up":
		s.idx = max(0, s.idx-1)
	case "down":
		s.idx = max(0, min(len(list)-1, s.idx+1))
	case "esc":
		s.open = false
	case "enter", "tab":
		s.open = false
		if s.idx < len(list) {
			m.pickSuggest(list[s.idx].Value)
		}
	default:
		return nil, false
	}
	return nil, true
}

// askSuggest asks the connection of the query under the cursor for the
// cursor line's key, in the background.
func (m *Model) askSuggest() tea.Cmd {
	ed := &m.ed
	s := &ed.sug
	t := ed.te
	key, _, _, ok := valueSpan(t.lines, t.row)
	if !ok {
		return nil
	}
	*s = suggestState{gen: s.gen + 1}
	qi, inQuery, err := config.QueryAt(t.Value(), t.row)
	switch {
	case err != nil:
		s.note = err.Error()
		return nil
	case !inQuery:
		s.note = "no suggestions for " + key
		return nil
	}
	q, conn, err := m.suggestQuery(qi)
	if err != nil {
		s.note = err.Error()
		return nil
	}
	sg, ok := conn.(connect.Suggester)
	if !ok {
		s.note = "no suggestions for " + key
		return nil
	}
	s.note, s.loading = "loading suggestions…", true
	gen, row := s.gen, t.row
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), check.Timeout)
		defer cancel()
		cs, err := sg.Suggest(ctx, q, key)
		return suggestMsg{gen: gen, row: row, key: key, choices: cs, err: err}
	}
}

// suggestQuery is query qi of the edited pane, its parameters resolved
// with the current picks, and its connection. The pane needn't be valid
// yet: only YAML that doesn't load is an error.
func (m *Model) suggestQuery(qi int) (connect.Query, connect.Connection, error) {
	ed := &m.ed
	raw, err := m.readDash()
	if err != nil {
		return connect.Query{}, nil, err
	}
	out, err := config.SplicePane(raw, ed.idx, ed.te.Value())
	if err != nil {
		return connect.Query{}, nil, err
	}
	d, err := config.Parse(out)
	if d == nil {
		return connect.Query{}, nil, err
	}
	if d, err = d.Resolve(m.pick); err != nil {
		return connect.Query{}, nil, err
	}
	if ed.idx >= len(d.Panes) {
		return connect.Query{}, nil, errors.New("the pane is gone from the file")
	}
	qs := d.Panes[ed.idx].AllQueries()
	if qi >= len(qs) {
		return connect.Query{}, nil, errors.New("no suggestions: the query isn't readable yet")
	}
	return connect.FromConfig(qs[qi]), m.connection(d, qs[qi].ConnectionName()), nil
}

// onSuggest opens the list when the answer lands, if the cursor is still
// on that line; otherwise it says why there's none.
func (m *Model) onSuggest(msg suggestMsg) {
	ed := &m.ed
	s := &ed.sug
	if !ed.open || msg.gen != s.gen {
		return
	}
	s.loading, s.note = false, ""
	var need connect.NeedKeyError
	switch {
	case errors.As(msg.err, &need):
		s.note = need.Error()
		return
	case errors.Is(msg.err, connect.ErrNoSuggestions) || msg.err == nil && len(msg.choices) == 0:
		s.note = "no suggestions for " + msg.key
		return
	case msg.err != nil:
		s.note = msg.err.Error()
		return
	}
	t := ed.te
	if t.row != msg.row {
		return
	}
	key, start, end, ok := valueSpan(t.lines, t.row)
	if !ok || key != msg.key {
		return
	}
	t.col = end // typing goes on from the value's end, filtering
	*s = suggestState{open: true, row: msg.row, key: key, start: start, all: msg.choices, gen: s.gen}
}

// followSuggest closes the list when the cursor leaves its value: another
// line, or back past the value's start.
func (m *Model) followSuggest() {
	s, t := &m.ed.sug, m.ed.te
	if !s.open {
		return
	}
	if t.row != s.row || s.row >= len(t.lines) {
		s.open = false
		return
	}
	key, _, _, ok := valueSpan(t.lines, t.row)
	if !ok || key != s.key || t.col < s.start { // s.start: where the value started when the list opened
		s.open = false
		return
	}
	if n := len(s.shown(t)); s.idx >= n {
		s.idx = max(0, n-1)
	}
}

// pickSuggest writes v as the cursor line's value, the comment kept, and
// puts the cursor after it.
func (m *Model) pickSuggest(v string) {
	ed := &m.ed
	t := ed.te
	_, _, end, ok := valueSpan(t.lines, t.row)
	if !ok {
		return
	}
	line := t.lines[t.row]
	k := keyEnd(line)
	prefix := string(line[:k+1]) + " " + yamlValue(v)
	tail := string(line[end:])
	if tail != "" && !strings.HasPrefix(tail, " ") {
		tail = " " + tail
	}
	t.lines[t.row] = []rune(prefix + tail)
	t.col = len([]rune(prefix))
	ed.dirty = t.Value() != ed.base
}

// yamlValue quotes v when YAML would read it as something other than that
// text.
func yamlValue(v string) string {
	if v == "" || strings.ContainsAny(v[:1], "!&*-?{}[],#|>@`\"'%:") || strings.Contains(v, ": ") || strings.Contains(v, " #") ||
		strings.HasSuffix(v, ":") || strings.TrimSpace(v) != v {
		return strconv.Quote(v)
	}
	switch strings.ToLower(v) {
	case "true", "false", "yes", "no", "on", "off", "null", "~":
		return strconv.Quote(v)
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return strconv.Quote(v)
	}
	return v
}

// suggestStatus is the status line's pick-list message, if any.
func (m *Model) suggestStatus() []statusLine {
	s := &m.ed.sug
	switch {
	case s.note == "":
		return nil
	case s.loading:
		return []statusLine{{s.note, render.Dim, false}}
	}
	return []statusLine{{s.note, render.StatusWarn, false}}
}

// drawSuggest draws the open list in a small rounded box under the
// cursor's line (above it when there's no room below), inside bound.
func (m *Model) drawSuggest(c *render.Canvas, bound render.Rect, accent render.RGB) {
	m.followSuggest()
	s, t := &m.ed.sug, m.ed.te
	if !s.open {
		return
	}
	r := t.drawn
	cy := r.Y + s.row - t.top
	vx := r.X + gutter + 1 + s.start - t.left
	if cy < r.Y || cy >= r.Y+r.H {
		return
	}
	list := s.shown(t)
	n := min(suggestRows, max(1, len(list)))
	vw, dw := 8, 0
	for _, ch := range list {
		vw = max(vw, len([]rune(ch.Value)))
		dw = max(dw, len([]rune(ch.Detail)))
	}
	w := vw + 4
	if dw > 0 {
		w += dw + 3
	}
	w = min(w, bound.W)
	h := n + 2
	y := cy + 1
	if y+h > bound.Y+bound.H && cy-h >= bound.Y {
		y = cy - h
	}
	x := max(bound.X, min(vx-2, bound.X+bound.W-w))
	box := render.Rect{X: x, Y: y, W: w, H: h}
	c.Fill(box, render.TipBg)
	for yy := box.Y; yy < box.Y+box.H; yy++ {
		for xx := box.X; xx < box.X+box.W; xx++ {
			c.Set(xx, yy, ' ', render.Text, false)
		}
	}
	c.Frame(box, render.Lerp(render.Border, accent, 0.7))
	c.Text(box.X+2, box.Y, render.Clip(" "+s.key+" ", box.W-4), render.Title, true)
	if len(list) == 0 {
		c.Text(box.X+2, box.Y+1, render.Clip("no match", box.W-4), render.Dim, false)
		return
	}
	s.idx = max(0, min(s.idx, len(list)-1))
	if s.idx < s.top {
		s.top = s.idx
	}
	if s.idx >= s.top+n {
		s.top = s.idx - n + 1
	}
	s.top = max(0, min(s.top, len(list)-n))
	in := box.W - 4
	for i := s.top; i < len(list) && i < s.top+n; i++ {
		ch, yy := list[i], box.Y+1+i-s.top
		sel := i == s.idx
		if sel {
			for xx := box.X + 1; xx < box.X+box.W-1; xx++ {
				c.Paint(xx, yy, render.Lerp(render.TipBg, render.Accent, 0.25))
			}
		}
		c.Text(box.X+2, yy, render.Clip(ch.Value, in), render.Text, sel)
		if ch.Detail != "" && vw+3 < in {
			c.Text(box.X+2+vw+3, yy, render.Clip(ch.Detail, in-vw-3), render.Dim, false)
		}
	}
	if len(list) > n {
		pos := " " + strconv.Itoa(s.idx+1) + "/" + strconv.Itoa(len(list)) + " "
		c.RightText(box.X+box.W-2, box.Y+box.H-1, pos, render.Dim, false)
	}
}
