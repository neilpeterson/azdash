package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/monitor/query/azlogs"
	tea "github.com/charmbracelet/bubbletea"
)

// tableRows caps what a table query returns: a terminal shows a screenful, so
// there is no point pulling thousands of rows.
const tableRows = 200

// logSource is a table pane: a KQL query run against one resource's logs.
type logSource struct {
	title, name, resource, query string
	client                       *azlogs.Client
}

type tableCol struct{ name, typ string }

// tableData is one query result for one view (rk is the view's cache key).
type tableData struct {
	rk      int
	cols    []tableCol
	rows    [][]any
	fetched time.Time
	err     error
}

func newLogSource(resource, title, query string) (*logSource, error) {
	parts := strings.Split(strings.Trim(resource, "/"), "/")
	if len(parts) < 8 {
		return nil, fmt.Errorf("bad resource ID: %q", resource)
	}
	cred, err := azidentity.NewAzureCLICredential(nil)
	if err != nil {
		return nil, err
	}
	client, err := azlogs.NewClient(cred, nil)
	if err != nil {
		return nil, err
	}
	return &logSource{title: title, name: parts[len(parts)-1], resource: resource, query: query, client: client}, nil
}

// fetchTable runs the query (read-only) over the view's time window.
func fetchTable(src *logSource, rk int, start, end time.Time) tea.Cmd {
	return func() tea.Msg {
		d := tableData{rk: rk, fetched: time.Now()}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		q := strings.TrimSpace(src.query) + fmt.Sprintf("\n| take %d", tableRows)
		ti := azlogs.NewTimeInterval(start.UTC(), end.UTC())
		resp, err := src.client.QueryResource(ctx, src.resource, azlogs.QueryBody{Query: &q, Timespan: &ti}, nil)
		if err == nil && resp.Error != nil {
			err = resp.Error
		}
		if err != nil {
			d.err = err
			return d
		}
		if len(resp.Tables) > 0 {
			t := resp.Tables[0]
			for _, c := range t.Columns {
				col := tableCol{}
				if c.Name != nil {
					col.name = *c.Name
				}
				if c.Type != nil {
					col.typ = string(*c.Type)
				}
				d.cols = append(d.cols, col)
			}
			for _, r := range t.Rows {
				d.rows = append(d.rows, []any(r))
			}
		}
		return d
	}
}

func (m *model) onTable(d tableData) tea.Cmd {
	k := key{-1, d.rk}
	m.loading[k] = false
	if m.tables == nil {
		m.tables = map[int]tableData{}
	}
	if old, ok := m.tables[d.rk]; ok && d.err != nil && old.err == nil {
		old.err = d.err // keep the last good rows and say the refresh failed
		m.tables[d.rk] = old
		return nil
	}
	m.tables[d.rk] = d
	return nil
}

// ---------- rendering ----------

// colKind picks how a column is shown, from its type and name.
type colKind int

const (
	kindText colKind = iota
	kindTime
	kindNum
	kindStatus
	kindDur
)

func kindOf(c tableCol) colKind {
	n := strings.ToLower(c.name)
	switch {
	case c.typ == "datetime":
		return kindTime
	case strings.Contains(n, "responsecode") || strings.Contains(n, "statuscode") || n == "resultcode":
		return kindStatus
	case strings.Contains(n, "duration") || strings.HasSuffix(n, "ms"):
		return kindDur
	case c.typ == "int" || c.typ == "long" || c.typ == "real" || c.typ == "decimal":
		return kindNum
	}
	return kindText
}

// header turns a KQL column name into a label: url_s -> url.
func header(name string) string {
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

func cellText(v any, k colKind, long bool) string {
	if v == nil {
		return ""
	}
	switch k {
	case kindTime:
		s, _ := v.(string)
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return s
		}
		if long {
			return t.Local().Format("Jan 2 3:04:05 PM")
		}
		return t.Local().Format("3:04:05 PM")
	case kindNum, kindStatus, kindDur:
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

func (m *model) statusColor(code float64) rgb {
	t := m.theme(pane{})
	switch {
	case code >= 500:
		return t.c5
	case code >= 400:
		return t.c4
	case code >= 300:
		return col3xx
	case code >= 200:
		return t.g[0]
	}
	return colOther
}

const meterW = 12 // duration meter width in cells

// drawTable renders the log table pane: a header row, then the newest rows,
// with status colors and a gradient meter for durations.
func (m *model) drawTable(c *canvas, r rect, hotkey int) {
	src := m.logs
	d, have := m.tables[m.viewKey()]
	foot := "logs · AzureDiagnostics"
	if have && d.err == nil || have && len(d.rows) > 0 {
		foot += fmt.Sprintf(" · %d rows", len(d.rows))
		if len(d.rows) == tableRows {
			foot += fmt.Sprintf(" (newest %d)", tableRows)
		}
		if m.sortCol > 0 && m.sortCol <= len(d.cols) {
			foot += " · sorted by " + header(d.cols[m.sortCol-1].name)
		} else {
			foot += " · query order"
		}
	}
	m.tableHeads = m.tableHeads[:0]
	in := c.box(r, hotkey, "table · "+src.title+" · "+src.name, foot)
	t := m.theme(pane{})
	if m.tableSel() && !m.sel.full {
		c.recolor(r, t.g[1])
	}
	m.tableMax, m.tablePage = 0, 0
	switch {
	case !have:
		msg := "loading " + m.viewLabel() + " from Log Analytics…"
		c.text(in.x+max(1, (in.w-len([]rune(msg)))/2), in.y+in.h/2, msg, colDim, false)
		return
	case len(d.rows) == 0 && d.err != nil:
		c.text(in.x+2, in.y+in.h/2, "error: "+trim(d.err.Error(), in.w-12), colAccent, false)
		return
	case len(d.rows) == 0:
		msg := "no rows for this range"
		c.text(in.x+max(1, (in.w-len(msg))/2), in.y+in.h/2, msg, colDim, false)
		return
	}

	// column widths: fixed columns sized to content, text columns share the rest
	long := m.viewSpan() > 20*time.Hour
	kinds := make([]colKind, len(d.cols))
	widths := make([]int, len(d.cols))
	maxDur := 0.0
	for i, col := range d.cols {
		kinds[i] = kindOf(col)
		widths[i] = len([]rune(header(col.name))) + 2 // room for the sort arrow
	}
	for _, row := range d.rows {
		for i := range d.cols {
			if i >= len(row) {
				continue
			}
			widths[i] = max(widths[i], len([]rune(cellText(row[i], kinds[i], long))))
			if kinds[i] == kindDur {
				if f, ok := num(row[i]); ok {
					maxDur = max(maxDur, f)
				}
			}
		}
	}
	const gap = 3
	inner := rect{in.x + 1, in.y, in.w - 2, in.h}
	fixed, nText := 0, 0
	for i, k := range kinds {
		if k == kindText {
			nText++
			continue
		}
		if k == kindDur {
			widths[i] += 1 + meterW
		}
		fixed += widths[i] + gap
	}
	if nText > 0 {
		each := max(8, (inner.w-fixed)/nText) // share the room, but no wider than the content
		for i, k := range kinds {
			if k == kindText {
				widths[i] = min(widths[i], each)
			}
		}
	}

	// header
	x := inner.x
	for i, col := range d.cols {
		h, hc := header(col.name), colDim
		if i == m.sortCol-1 {
			h, hc = h+" ▲", t.g[1]
			if m.sortDesc {
				h = header(col.name) + " ▼"
			}
		}
		if kinds[i] == kindText || kinds[i] == kindTime {
			c.text(x, inner.y, trim(h, widths[i]), hc, true)
		} else {
			c.rightText(x+widths[i], inner.y, h, hc, true)
		}
		m.tableHeads = append(m.tableHeads, rect{x, inner.y, widths[i] + gap, 1})
		x += widths[i] + gap
	}
	for xx := in.x; xx < in.x+in.w; xx++ {
		c.set(xx, inner.y+1, '─', colGrid, false)
	}

	// rows
	y0 := inner.y + 2
	if d.err != nil && inner.h > 4 {
		c.text(inner.x, y0, "refresh failed: "+trim(d.err.Error(), inner.w-18), colAccent, false)
		y0++
	}
	page := max(1, in.y+in.h-y0)
	m.tablePage, m.tableMax = page, max(0, len(d.rows)-page)
	m.tableScroll = max(0, min(m.tableScroll, m.tableMax))
	first := m.tableScroll
	rows := m.sortRows(d.rows, kinds)
	for ri := first; ri < len(rows) && ri-first < page; ri++ {
		row, y := rows[ri], y0+ri-first
		if ri%2 == 1 {
			for xx := in.x; xx < in.x+in.w; xx++ {
				c.paint(xx, y, lerp(colBg, colGrid, 0.55))
			}
		}
		x := inner.x
		for i := range d.cols {
			if i >= len(row) {
				break
			}
			s := cellText(row[i], kinds[i], long)
			w := widths[i]
			switch kinds[i] {
			case kindTime:
				c.text(x, y, s, colDim, false)
			case kindText:
				c.text(x, y, trim(s, w), colText, false)
			case kindStatus:
				f, _ := num(row[i])
				c.rightText(x+w, y, s, m.statusColor(f), true)
			case kindDur:
				if f, ok := num(row[i]); ok { // blank when the log has no duration
					vw := w - 1 - meterW
					c.rightText(x+vw, y, s, colTitle, false)
					c.meter(x+vw+1, y, meterW, f/math.Max(maxDur, 1), t.g)
				}
			default:
				c.rightText(x+w, y, s, colTitle, false)
			}
			x += w + gap
		}
	}
	if m.tableMax > 0 {
		// where we are, on the bottom border, and a scrollbar on the right border
		pos := fmt.Sprintf(" %d–%d of %d ", first+1, min(len(d.rows), first+page), len(d.rows))
		c.text(in.x+in.w-len([]rune(pos))-1, in.y+in.h, pos, colDim, false)
		th := max(1, page*page/len(d.rows))
		ty := y0 + (page-th)*first/m.tableMax
		for y := y0; y < y0+page; y++ {
			if y >= ty && y < ty+th {
				c.set(in.x+in.w, y, '┃', t.g[0], false)
			}
		}
	}
}

// sortRows returns the rows in the chosen order (a copy; the query's order is
// kept for "query order"). Missing values sort last either way.
func (m *model) sortRows(rows [][]any, kinds []colKind) [][]any {
	col := m.sortCol - 1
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
		if kinds[col] == kindText || kinds[col] == kindTime { // RFC3339 times sort as text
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
		if m.sortDesc {
			return less(b, a)
		}
		return less(a, b)
	})
	return out
}

// sortBy sorts the table by column col: a new column starts descending for
// numbers and times (biggest, newest first) and ascending for text; the same
// column again flips the direction.
func (m *model) sortBy(col int) {
	d, ok := m.tables[m.viewKey()]
	if !ok || col < 0 || col >= len(d.cols) {
		return
	}
	if col == m.sortCol-1 {
		m.sortDesc = !m.sortDesc
	} else {
		m.sortCol, m.sortDesc = col+1, kindOf(d.cols[col]) != kindText
	}
	m.tableScroll = 0
}

// cycleSort moves the sort to the next column; after the last it goes back
// to the query's own order.
func (m *model) cycleSort() {
	d, ok := m.tables[m.viewKey()]
	if !ok || len(d.cols) == 0 {
		return
	}
	next := m.sortCol // the column after the current one (0-based)
	if next >= len(d.cols) {
		m.sortCol, m.sortDesc, m.tableScroll = 0, false, 0
		return
	}
	m.sortBy(next)
}

// clickHeader sorts by the column header under (x, y), if any.
func (m *model) clickHeader(x, y int) bool {
	for i, h := range m.tableHeads {
		if h.contains(x, y) {
			m.sel.on, m.sel.pos = true, len(m.order)
			m.sortBy(i)
			return true
		}
	}
	return false
}

// tableScrollBy moves the table's rows; it reports whether they moved.
func (m *model) tableScrollBy(d int) bool {
	n := max(0, min(m.tableMax, m.tableScroll+d))
	moved := n != m.tableScroll
	m.tableScroll = n
	return moved
}

// scrollKey scrolls the table's rows when it is selected, else the page.
func (m *model) scrollKey(k string) {
	if m.tableSel() {
		switch k {
		case "up", "k":
			m.tableScrollBy(-1)
		case "down", "j":
			m.tableScrollBy(1)
		case "pgup":
			m.tableScrollBy(-m.tablePage)
		case "pgdown", " ":
			m.tableScrollBy(m.tablePage)
		case "g", "home":
			m.tableScroll = 0
		case "G", "end":
			m.tableScroll = m.tableMax
		}
		if !m.sel.full {
			m.ensureVisible(m.sel.pos) // keep the whole table on screen while reading it
		}
		return
	}
	switch k {
	case "up", "k":
		m.scrollBy(-2)
	case "down", "j":
		m.scrollBy(2)
	case "pgup":
		m.scrollBy(-(m.h - 2))
	case "pgdown", " ":
		m.scrollBy(m.h - 2)
	case "g", "home":
		m.scroll = 0
	case "G", "end":
		m.scroll = m.maxScroll
	}
}

// meter draws a gradient bar: filled cells take their color from their
// position along the gradient; the rest are dim.
func (c *canvas) meter(x, y, w int, frac float64, g gradient) {
	frac = math.Max(0, math.Min(1, frac))
	eighths := []rune(" ▏▎▍▌▋▊▉")
	full := frac * float64(w)
	for i := 0; i < w; i++ {
		col := g.at(float64(i) / float64(max(1, w-1)))
		switch {
		case float64(i+1) <= full:
			c.set(x+i, y, '█', col, false)
		case float64(i) < full:
			c.set(x+i, y, eighths[int((full-float64(i))*8)], col, false)
		default:
			c.set(x+i, y, '·', colBorder, false)
		}
	}
}

// viewSpan is the length of the time window on screen.
func (m *model) viewSpan() time.Duration {
	if len(m.zooms) > 0 {
		v := m.zooms[len(m.zooms)-1]
		return v.end.Sub(v.start)
	}
	return ranges[m.rangeIdx].d
}
