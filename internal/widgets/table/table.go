// Package table is the table widget: the rows of one query, with column
// kinds picked from field settings (or type and name), row scrolling and
// client-side sorting.
package table

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/data"
	"github.com/neilpeterson/termetry/internal/frame"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/widgets"
)

const (
	gap    = 3  // between columns
	meterW = 12 // duration meter width
)

// Options are the table widget's own settings: none; columns format
// through the shared field settings.
type Options struct{}

// Type declares the table widget.
var Type = widgets.Type{
	Name:      "table",
	Summary:   "table: the rows of one logs query, sortable; status codes colored, durations drawn as meters; fields set units, meters and thresholds per column",
	Options:   func() any { return &Options{} },
	Schema:    json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
	Accepts:   Accepts,
	New:       func(spec config.Pane) (widgets.Widget, error) { return New(spec), nil },
	MinHeight: 16,
	MinWidth:  48,
	Data:      true,
}

// Accepts takes exactly one frame.
func Accepts(fs []frame.Frame) error {
	if len(fs) != 1 {
		return fmt.Errorf("%d queries; a table shows one", len(fs))
	}
	return nil
}

// Pane is a table.
type Pane struct {
	spec    config.Pane
	results widgets.Results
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

// New builds a table widget.
func New(spec config.Pane) *Pane {
	return &Pane{spec: spec, results: widgets.Results{}, conv: map[string]converted{}}
}

// Column is a table column: its name, type and resolved field settings.
type Column struct {
	Name     string
	Type     frame.FieldType
	Settings config.FieldConfig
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
func toTable(fs []frame.Frame, fields *config.Fields) Table {
	var t Table
	if len(fs) == 0 {
		return t
	}
	f := fs[0]
	t.Capped = f.Meta.Capped
	for _, fl := range f.Fields {
		t.Cols = append(t.Cols, Column{fl.Name, fl.Type, widgets.Settings(fields, fl)})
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

// SetData stores a window's frames; the row offset is kept (clamped on draw).
func (p *Pane) SetData(w data.Window, fs []frame.Frame, err error) { p.results.Set(w.Key, fs, err) }

// Hints while selected.
func (p *Pane) Hints() []widgets.Hint {
	h := []widgets.Hint{{Key: "o", Desc: "sort"}}
	if p.maxRows > 0 {
		h = append(h, widgets.Hint{Key: "↑↓", Desc: "rows"})
	}
	return h
}

// SortCol is the 1-based sort column (0 = query order) and direction.
func (p *Pane) SortCol() (int, bool) { return p.sortCol, p.sortDesc }

// Scroll is the first row shown.
func (p *Pane) Scroll() int { return p.scroll }

func (p *Pane) current() (Table, widgets.Entry, bool) {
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
	t := toTable(e.Frames, p.spec.Fields)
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

// Hit reports whether (x, y) is on a column header (widgets.HitTester: a
// header click sorts, never a drag or a double-click to full screen).
func (p *Pane) Hit(x, y int) bool {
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

// ColKind is how a column renders.
type ColKind int

const (
	Text ColKind = iota
	Time
	Number
	Status
	Duration
)

// KindOf picks a column's kind from its display setting, or for display
// auto from its type and name; mapping http-status shows it as status.
func KindOf(c Column) ColKind {
	switch c.Settings.Display {
	case "text":
		return Text
	case "number":
		return Number
	case "time":
		return Time
	case "status":
		return Status
	case "meter":
		return Duration
	}
	switch {
	case c.Settings.Mapping == "http-status":
		return Status
	case c.Type == frame.Time:
		return Time
	case widgets.StatusName(c.Name):
		return Status
	case widgets.DurationName(c.Name):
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

// formats reports whether a column's field settings change how its
// numbers look: a unit or decimals. Without them a table formats numbers
// as it always has (whole numbers bare, others to one decimal).
func formats(c config.FieldConfig) bool { return c.Unit != "" || c.Decimals != nil }

// scaled reports whether a column's field settings fix or color its meter.
func scaled(c config.FieldConfig) bool {
	return c.Min != nil || c.Max != nil || c.Thresholds != nil || formats(c)
}

// CellFor formats a value for its column: number and meter cells by the
// column's unit and decimals when set (a string that parses as a number is
// formatted too, one that doesn't shows as is); everything else as Cell.
func CellFor(v any, c Column, k ColKind, long bool) string {
	if v == nil || (k != Number && k != Duration) || !formats(c.Settings) {
		return Cell(v, k, long)
	}
	f, ok := widgets.Number(v)
	if !ok {
		return fmt.Sprint(v)
	}
	return widgets.Format(c.Settings, f)
}

// Cell formats a value for its kind, with no field settings.
func Cell(v any, k ColKind, long bool) string {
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

// Caption is the bottom border text.
func (p *Pane) caption(ctx widgets.DrawContext, t Table, ok bool) string {
	s := ctx.Caption()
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
func (p *Pane) Draw(c *render.Canvas, r render.Rect, ctx widgets.DrawContext) {
	p.window = ctx.Window
	p.heads, p.body = p.heads[:0], render.Rect{}
	t, e, ok := p.current()
	if ctx.Rejected != nil {
		t, ok = Table{}, false
	}
	in := c.Box(r, ctx.Hotkey, widgets.Title("table", p.spec.Title, ctx.Name()), p.caption(ctx, t, ok))
	widgets.Border(c, r, ctx)
	th := ctx.Theme
	p.page, p.maxRows = 0, 0
	if widgets.Waiting(c, in, ctx, ok, e.Err) {
		return
	}
	if len(t.Rows) == 0 {
		empty := "no rows for this range"
		if len(ctx.Desc) > 0 && ctx.Desc[0].Empty != "" {
			empty = ctx.Desc[0].Empty
		}
		widgets.Center(c, in, empty, render.Dim)
		return
	}

	long := ctx.Window.End.Sub(ctx.Window.Start) > 20*time.Hour
	kinds := make([]ColKind, len(t.Cols))
	widths := make([]int, len(t.Cols))
	maxes := make([]float64, len(t.Cols)) // per meter column: the largest value loaded
	for i, col := range t.Cols {
		kinds[i] = KindOf(col)
		widths[i] = render.Width(Header(col.Name)) + 2 // room for the sort arrow
	}
	for _, row := range t.Rows {
		for i := range t.Cols {
			if i >= len(row) {
				continue
			}
			widths[i] = max(widths[i], render.Width(CellFor(row[i], t.Cols[i], kinds[i], long)))
			if kinds[i] == Duration {
				if f, ok := num(row[i]); ok {
					maxes[i] = max(maxes[i], f)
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

	// columns that don't fit are left out (a text column is cut to the room
	// left), so nothing draws past the border
	shown := 0
	for x, i := inner.X, 0; i < len(t.Cols); i++ {
		room := inner.X + inner.W - x
		if widths[i] > room {
			if kinds[i] == Text && room >= 4 {
				widths[i], shown = room, i+1
			}
			break
		}
		shown, x = i+1, x+widths[i]+gap
	}

	// header row
	x := inner.X
	for i, col := range t.Cols[:shown] {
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
		for i := range t.Cols[:shown] {
			if i >= len(row) {
				break
			}
			col := t.Cols[i]
			s, w := CellFor(row[i], col, kinds[i], long), widths[i]
			switch kinds[i] {
			case Time:
				c.Text(x, y, s, render.Dim, false)
			case Text:
				c.Text(x, y, render.Clip(s, w), render.Text, false)
			case Status:
				f, _ := num(row[i])
				c.RightText(x+w, y, s, widgets.HTTPStatus(f, th), true)
			case Duration:
				if f, ok := num(row[i]); ok { // blank when the log has no duration
					vw := w - 1 - meterW
					fg, g := render.Title, th.G
					if lc, ok := widgets.LevelColor(widgets.LevelOf(col.Settings, row[i]), th); ok {
						fg, g = lc, render.Gradient{lc, lc, lc} // flat warn or critical
					}
					c.RightText(x+vw, y, s, fg, false)
					c.Meter(x+vw+1, y, meterW, meterFrac(col.Settings, f, maxes[i]), g)
				}
			default:
				fg := render.Title
				if lc, ok := widgets.LevelColor(widgets.LevelOf(col.Settings, row[i]), th); ok {
					fg = lc
				}
				c.RightText(x+w, y, s, fg, false)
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

// meterFrac is how full a meter is: from min (default 0) to max (default
// the largest value loaded). A column with no field settings scales as it
// always has, to at least 1.
func meterFrac(c config.FieldConfig, v, largest float64) float64 {
	if !scaled(c) {
		return v / math.Max(largest, 1)
	}
	return widgets.Scale(c, v, 0, largest)
}

// sorted returns the rows in the chosen order (a copy). Missing values sort
// last either way.
func (p *Pane) sorted(rows [][]any, kinds []ColKind) [][]any {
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

// The table's optional capabilities.
var _ widgets.HitTester = (*Pane)(nil)
