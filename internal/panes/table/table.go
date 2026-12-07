// Package table is the table pane: the rows of a KQL query, with column
// kinds picked from type and name, row scrolling and client-side sorting.
package table

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/connect"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
	"github.com/neilpeterson/azdash/internal/panes"
	"github.com/neilpeterson/azdash/internal/render"
)

const (
	gap    = 3  // between columns
	meterW = 12 // duration meter width
)

// Pane is a log table.
type Pane struct {
	spec    config.Pane
	src     connect.Source
	results panes.Results
	conv    map[string]converted // frames read as a table, per window

	window   data.Window // last drawn
	sortCol  int         // 1-based; 0 = query order
	sortDesc bool
	scroll   int
	page     int
	maxRows  int // max scroll
	heads    []render.Rect
	body     render.Rect
}

// New builds a table pane reading its query through conn.
func New(spec config.Pane, conn connect.Connection) *Pane {
	return &Pane{spec: spec, src: connect.Source{Conn: conn, Q: connect.LegacyQuery(spec)}, results: panes.Results{}, conv: map[string]converted{}}
}

// Column is a table column.
type Column struct {
	Name string
	Type frame.FieldType
}

// Table is a frame read as rows.
type Table struct {
	Cols   []Column
	Rows   [][]any
	Capped int // the row cap the query hit; 0 = all rows
}

type converted struct {
	from *frame.Frame
	t    Table
}

// toTable reads the first frame's fields as columns.
func toTable(fs []frame.Frame) Table {
	var t Table
	if len(fs) == 0 {
		return t
	}
	f := fs[0]
	t.Capped = f.Meta.Capped
	for _, fl := range f.Fields {
		t.Cols = append(t.Cols, Column{fl.Name, fl.Type})
	}
	t.Rows = make([][]any, f.Len())
	for r := range t.Rows {
		row := make([]any, len(f.Fields))
		for i, fl := range f.Fields {
			if r < len(fl.Values) {
				row[i] = fl.Values[r]
			}
		}
		t.Rows[r] = row
	}
	return t
}

func (p *Pane) Spec() config.Pane { return p.spec }
func (p *Pane) Sources() []data.Source {
	if config.HasPlaceholder(p.spec.Resource()) {
		return nil // nothing to fetch until the ID is filled in
	}
	return []data.Source{p.src}
}

// SetResult stores a fetch outcome; the row offset is kept (clamped on draw).
func (p *Pane) SetResult(w data.Window, fs []frame.Frame, err error) { p.results.Set(w.Key, fs, err) }

// Hints while selected.
func (p *Pane) Hints() []panes.Hint {
	h := []panes.Hint{{Key: "o", Desc: "sort"}}
	if p.maxRows > 0 {
		h = append(h, panes.Hint{Key: "↑↓", Desc: "rows"})
	}
	return h
}

// SortCol is the 1-based sort column (0 = query order) and direction.
func (p *Pane) SortCol() (int, bool) { return p.sortCol, p.sortDesc }

// Scroll is the first row shown.
func (p *Pane) Scroll() int { return p.scroll }

func (p *Pane) current() (Table, panes.Entry, bool) {
	k := p.window.Key
	e, ok := p.results[k]
	if !ok || e.Frames == nil {
		return Table{}, e, false
	}
	var from *frame.Frame
	if len(e.Frames) > 0 {
		from = &e.Frames[0]
	}
	if c, ok := p.conv[k]; ok && c.from == from {
		return c.t, e, true
	}
	t := toTable(e.Frames)
	p.conv[k] = converted{from, t}
	return t, e, true
}

// Key handles sorting and row scrolling while selected.
func (p *Pane) Key(k string) bool {
	switch k {
	case "o":
		p.cycleSort()
	case "O":
		if p.sortCol > 0 {
			p.sortDesc = !p.sortDesc
			p.scroll = 0
		}
	case "up", "k":
		p.scrollBy(-1)
	case "down", "j":
		p.scrollBy(1)
	case "pgup":
		p.scrollBy(-p.page)
	case "pgdown", " ":
		p.scrollBy(p.page)
	case "g", "home":
		p.scroll = 0
	case "G", "end":
		p.scroll = p.maxRows
	default:
		return false
	}
	return true
}

// Mouse: wheel scrolls rows (passing to the page at the ends); a header
// click sorts.
func (p *Pane) Mouse(m tea.MouseMsg) bool {
	switch {
	case m.Button == tea.MouseButtonWheelUp && p.body.Contains(m.X, m.Y):
		return p.scrollBy(-3)
	case m.Button == tea.MouseButtonWheelDown && p.body.Contains(m.X, m.Y):
		return p.scrollBy(3)
	case m.Button == tea.MouseButtonLeft && m.Action == tea.MouseActionPress:
		for i, h := range p.heads {
			if h.Contains(m.X, m.Y) {
				p.sortBy(i)
				return true
			}
		}
	}
	return false
}

// OverHeader reports whether (x, y) is on a column header (the app must not
// treat a header click as a double-click to full screen).
func (p *Pane) OverHeader(x, y int) bool {
	for _, h := range p.heads {
		if h.Contains(x, y) {
			return true
		}
	}
	return false
}

func (p *Pane) scrollBy(d int) bool {
	n := max(0, min(p.maxRows, p.scroll+d))
	moved := n != p.scroll
	p.scroll = n
	return moved
}

func (p *Pane) sortBy(col int) {
	t, _, ok := p.current()
	if !ok || col < 0 || col >= len(t.Cols) {
		return
	}
	if col == p.sortCol-1 {
		p.sortDesc = !p.sortDesc
	} else {
		p.sortCol, p.sortDesc = col+1, KindOf(t.Cols[col]) != Text
	}
	p.scroll = 0
}

func (p *Pane) cycleSort() {
	t, _, ok := p.current()
	if !ok || len(t.Cols) == 0 {
		return
	}
	if p.sortCol >= len(t.Cols) {
		p.sortCol, p.sortDesc, p.scroll = 0, false, 0
		return
	}
	p.sortBy(p.sortCol)
}

// ---------- column kinds ----------

// Kind is how a column renders.
type Kind int

const (
	Text Kind = iota
	Time
	Number
	Status
	Duration
)

// KindOf picks a column's kind from its type and name.
func KindOf(c Column) Kind {
	n := strings.ToLower(c.Name)
	switch {
	case c.Type == frame.Time:
		return Time
	case strings.Contains(n, "responsecode") || strings.Contains(n, "statuscode") || n == "resultcode":
		return Status
	case strings.Contains(n, "duration") || strings.HasSuffix(n, "ms"):
		return Duration
	case c.Type == frame.Number:
		return Number
	}
	return Text
}

// Header turns a KQL column name into a label: url_s → url.
func Header(name string) string {
	for _, suf := range []string{"_s", "_d", "_b", "_g", "_t"} {
		if strings.HasSuffix(name, suf) {
			return strings.TrimSuffix(name, suf)
		}
	}
	return name
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		var f float64
		_, err := fmt.Sscan(x, &f)
		return f, err == nil
	}
	return 0, false
}

// Cell formats a value for its kind.
func Cell(v any, k Kind, long bool) string {
	if v == nil {
		return ""
	}
	switch k {
	case Time:
		t, ok := v.(time.Time)
		if !ok {
			return fmt.Sprint(v)
		}
		if long {
			return t.Local().Format("Jan 2 3:04:05 PM")
		}
		return t.Local().Format("3:04:05 PM")
	case Number, Status, Duration:
		f, ok := num(v)
		if !ok {
			return fmt.Sprint(v)
		}
		if f == math.Trunc(f) {
			return fmt.Sprintf("%.0f", f)
		}
		return fmt.Sprintf("%.1f", f)
	}
	s := fmt.Sprint(v)
	if i := strings.Index(s, "://"); i >= 0 { // urls: the path is what differs
		if j := strings.IndexByte(s[i+3:], '/'); j >= 0 {
			s = s[i+3+j:]
		}
	}
	return s
}

// tableName guesses the log table from the query's first word.
func (p *Pane) tableName() string {
	f := strings.Fields(p.spec.Query.KQL)
	if len(f) == 0 {
		return "logs"
	}
	return f[0]
}

// Caption is the bottom border text.
func (p *Pane) caption(t Table, ok bool) string {
	s := "logs · " + p.tableName()
	if !ok {
		return s
	}
	s += fmt.Sprintf(" · %d rows", len(t.Rows))
	if t.Capped > 0 {
		s += fmt.Sprintf(" (newest %d)", t.Capped)
	}
	if p.sortCol > 0 && p.sortCol <= len(t.Cols) {
		s += " · sorted by " + Header(t.Cols[p.sortCol-1].Name)
	} else {
		s += " · query order"
	}
	return s
}

// Draw renders the header, zebra rows, status colors and duration meters.
func (p *Pane) Draw(c *render.Canvas, r render.Rect, ctx panes.DrawContext) {
	p.window = ctx.Window
	p.heads, p.body = p.heads[:0], render.Rect{}
	t, e, ok := p.current()
	name := config.ResourceName(p.spec.Query.Resource)
	in := c.Box(r, ctx.Hotkey, "table · "+p.spec.Title+" · "+name, p.caption(t, ok))
	panes.Border(c, r, ctx)
	th := ctx.Theme
	p.page, p.maxRows = 0, 0
	switch {
	case config.HasPlaceholder(p.spec.Resource()):
		panes.Center(c, in, "fill in this pane's resource ID in the dashboard file", render.Dim)
		return
	case !ok && e.Err != nil:
		panes.Center(c, in, "error: "+e.Err.Error(), render.Accent)
		return
	case !ok:
		panes.Center(c, in, "loading "+ctx.Window.Label()+" from Log Analytics…", render.Dim)
		return
	case len(t.Rows) == 0:
		panes.Center(c, in, "no rows for this range; is diagnostic logging on for "+name+"?", render.Dim)
		return
	}

	long := ctx.Window.End.Sub(ctx.Window.Start) > 20*time.Hour
	kinds := make([]Kind, len(t.Cols))
	widths := make([]int, len(t.Cols))
	maxDur := 0.0
	for i, col := range t.Cols {
		kinds[i] = KindOf(col)
		widths[i] = render.Width(Header(col.Name)) + 2 // room for the sort arrow
	}
	for _, row := range t.Rows {
		for i := range t.Cols {
			if i >= len(row) {
				continue
			}
			widths[i] = max(widths[i], render.Width(Cell(row[i], kinds[i], long)))
			if kinds[i] == Duration {
				if f, ok := num(row[i]); ok {
					maxDur = max(maxDur, f)
				}
			}
		}
	}
	// two blank columns inside each side; a blank row under the title when there's room
	inner := render.Rect{X: in.X + 2, Y: in.Y, W: in.W - 4, H: in.H}
	if in.H >= 8 {
		inner.Y, inner.H = in.Y+1, in.H-1
	}
	fixed, nText := 0, 0
	for i, k := range kinds {
		if k == Text {
			nText++
			continue
		}
		if k == Duration {
			widths[i] += 1 + meterW
		}
		fixed += widths[i] + gap
	}
	if nText > 0 {
		each := max(8, (inner.W-fixed)/nText)
		for i, k := range kinds {
			if k == Text {
				widths[i] = min(widths[i], each)
			}
		}
	}

	// header row
	x := inner.X
	for i, col := range t.Cols {
		h, hc := Header(col.Name), render.Dim
		if i == p.sortCol-1 {
			hc = th.G[1]
			if p.sortDesc {
				h += " ▼"
			} else {
				h += " ▲"
			}
		}
		if kinds[i] == Text || kinds[i] == Time {
			c.Text(x, inner.Y, render.Clip(h, widths[i]), hc, true)
		} else {
			c.RightText(x+widths[i], inner.Y, h, hc, true)
		}
		p.heads = append(p.heads, render.Rect{X: x, Y: inner.Y, W: widths[i] + gap, H: 1})
		x += widths[i] + gap
	}
	for xx := in.X; xx < in.X+in.W; xx++ {
		c.Set(xx, inner.Y+1, '─', render.Grid, false)
	}

	y0 := inner.Y + 2
	if e.Err != nil && inner.H > 4 {
		c.Text(inner.X, y0, render.Clip("refresh failed: "+e.Err.Error(), inner.W), render.Accent, false)
		y0++
	}
	page := max(1, in.Y+in.H-y0)
	p.page, p.maxRows = page, max(0, len(t.Rows)-page)
	p.scroll = max(0, min(p.scroll, p.maxRows))
	p.body = render.Rect{X: in.X, Y: y0, W: in.W, H: page}
	first := p.scroll
	rows := p.sorted(t.Rows, kinds)
	zebra := render.Lerp(render.Bg, render.Grid, 0.55)
	for ri := first; ri < len(rows) && ri-first < page; ri++ {
		row, y := rows[ri], y0+ri-first
		if ri%2 == 1 {
			for xx := in.X; xx < in.X+in.W; xx++ {
				c.Paint(xx, y, zebra)
			}
		}
		x := inner.X
		for i := range t.Cols {
			if i >= len(row) {
				break
			}
			s, w := Cell(row[i], kinds[i], long), widths[i]
			switch kinds[i] {
			case Time:
				c.Text(x, y, s, render.Dim, false)
			case Text:
				c.Text(x, y, render.Clip(s, w), render.Text, false)
			case Status:
				f, _ := num(row[i])
				c.RightText(x+w, y, s, panes.Status(f, th), true)
			case Duration:
				if f, ok := num(row[i]); ok { // blank when the log has no duration
					vw := w - 1 - meterW
					c.RightText(x+vw, y, s, render.Title, false)
					c.Meter(x+vw+1, y, meterW, f/math.Max(maxDur, 1), th.G)
				}
			default:
				c.RightText(x+w, y, s, render.Title, false)
			}
			x += w + gap
		}
	}
	if p.maxRows > 0 {
		pos := fmt.Sprintf(" %d–%d of %d ", first+1, min(len(t.Rows), first+page), len(t.Rows))
		c.Text(in.X+in.W-render.Width(pos)-1, in.Y+in.H, pos, render.Dim, false)
		thumb := max(1, page*page/len(t.Rows))
		ty := y0 + (page-thumb)*first/p.maxRows
		for y := ty; y < ty+thumb; y++ {
			c.Set(in.X+in.W, y, '┃', th.G[0], false)
		}
	}
}

// sorted returns the rows in the chosen order (a copy). Missing values sort
// last either way.
func (p *Pane) sorted(rows [][]any, kinds []Kind) [][]any {
	col := p.sortCol - 1
	if col < 0 || col >= len(kinds) {
		return rows
	}
	out := append([][]any(nil), rows...)
	val := func(r []any) any {
		if col < len(r) {
			return r[col]
		}
		return nil
	}
	less := func(a, b any) bool {
		if ta, ok := a.(time.Time); ok {
			if tb, ok := b.(time.Time); ok {
				return ta.Before(tb)
			}
		}
		if kinds[col] == Text || kinds[col] == Time {
			return fmt.Sprint(a) < fmt.Sprint(b)
		}
		fa, _ := num(a)
		fb, _ := num(b)
		return fa < fb
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := val(out[i]), val(out[j])
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		if p.sortDesc {
			return less(b, a)
		}
		return less(a, b)
	})
	return out
}

// Has reports whether the pane has data for window key k.
func (p *Pane) Has(k string) bool { e, ok := p.results[k]; return ok && e.Frames != nil }
