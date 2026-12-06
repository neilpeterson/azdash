package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// fakeTable builds a dashboard of 4 charts plus the log table from fake data.
func fakeTable(w, h int) *model {
	now := time.Now().UTC().Truncate(time.Minute)
	v, e := make([]float64, 48), make([]float64, 48)
	for i := range v {
		v[i] = 150000 + 30000*math.Sin(float64(i)/4) + 12000*math.Sin(float64(i)*1.3)
		e[i] = 9000 + 6000*math.Sin(float64(i)/2)
	}
	cache := map[key]series{}
	var panes []pane
	for i := range 4 {
		cache[key{i, 1}] = series{pane: i, rangeIdx: 1, start: now.Add(-4 * time.Hour), end: now, grain: "PT5M",
			grainD: 5 * time.Minute, n: 48, fetched: time.Now(), dims: map[string][]float64{"2xx": v, "4xx": e}}
		panes = append(panes, pane{title: "apim", name: "apim", metric: "Requests", splitDim: "x"})
	}
	d := tableData{rk: 1, fetched: time.Now(), cols: []tableCol{
		{"TimeGenerated", "datetime"}, {"url_s", "string"}, {"responseCode_d", "real"}, {"DurationMs", "long"}}}
	paths := []string{"/orders/v1/orders?page=2", "/catalog/items/8812", "/auth/token", "/orders/v1/orders/77/lines", "/health"}
	codes := []float64{200, 200, 201, 404, 200, 500, 200, 304, 429, 200}
	for i := range 40 {
		d.rows = append(d.rows, []any{now.Add(-time.Duration(i*7) * time.Second).Format(time.RFC3339Nano),
			"https://example.azure-api.net" + paths[i%len(paths)], codes[i%len(codes)], float64(20 + (i*137)%900)})
	}
	return &model{w: w, h: h, rangeIdx: 1, hover: -1, panes: panes, cache: cache, loading: map[key]bool{},
		logs: &logSource{title: "apim requests", name: "apim"}, tables: map[int]tableData{1: d}}
}

func TestTable(t *testing.T) {
	m := fakeTable(160, 54)
	out := ansi.Strip(m.View())
	for _, want := range []string{"table · apim requests", "TimeGenerated", "url", "responseCode", "DurationMs",
		"/orders/v1/orders?page=2", "404", "40 rows · query order"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "example.azure-api.net") {
		t.Error("urls should show the path, not the host")
	}
	if m.tableRect.w != 160 || m.tableRect.y == 0 {
		t.Errorf("table should be a full-width row below the charts, got %+v", m.tableRect)
	}
	// full screen on a chart hides the table
	m.selectPane(0)
	m.toggleFull()
	m.View()
	if m.tableRect != (rect{}) {
		t.Error("table drawn in full screen")
	}
	if testing.Verbose() {
		fmt.Println(out)
	}
	if p := os.Getenv("AZDASH_TABLE"); p != "" {
		m.toggleFull()
		m.View()
		if err := snapshot(m.lastCanvas, p); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTableNav: ] reaches the table, enter makes it full screen, and the
// arrow keys and wheel scroll its rows.
func TestTableNav(t *testing.T) {
	m := fakeTable(160, 54)
	d := m.tables[1]
	for len(d.rows) < 120 {
		d.rows = append(d.rows, d.rows[len(d.rows)%40])
	}
	m.tables[1] = d
	m.View()
	for range 5 { // four charts, then the table
		m.moveSel(1)
	}
	if !m.tableSel() {
		t.Fatalf("5 presses of ] should select the table, pos=%d", m.sel.pos)
	}
	m.View()
	if m.tableMax == 0 {
		t.Fatal("120 rows should not fit in the grid's table row")
	}
	m.scrollKey("down")
	m.scrollKey("down")
	if m.tableScroll != 2 {
		t.Errorf("down twice: tableScroll=%d, want 2", m.tableScroll)
	}
	out := ansi.Strip(m.View())
	if !strings.Contains(out, "3–") || !strings.Contains(out, "of 120") {
		t.Error("missing row position on the border")
	}

	m.toggleFull()
	out = ansi.Strip(m.View())
	if !strings.Contains(out, "apim requests · apim") || strings.Contains(out, "Requests (Sum)") {
		t.Error("full screen should show only the table, with a breadcrumb")
	}
	if m.tableRect.h != m.h-1 {
		t.Errorf("full-screen table height %d, want %d", m.tableRect.h, m.h-1)
	}
	m.scrollKey("G")
	m.View()
	if m.tableScroll != m.tableMax || m.tableMax == 0 {
		t.Errorf("G: tableScroll=%d max=%d", m.tableScroll, m.tableMax)
	}
	m.scrollKey("g")
	if m.tableScroll != 0 {
		t.Error("g should go to the top")
	}
	// the wheel over the table scrolls rows, and passes to the page at the ends
	r := m.tableScreen
	m.Update(tea.MouseMsg{X: r.x + 5, Y: r.y + 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.tableScroll != 3 {
		t.Errorf("wheel: tableScroll=%d, want 3", m.tableScroll)
	}
	m.toggleFull()
	m.View()
	m.moveSel(1) // wraps to the first chart
	if m.tableSel() || m.sel.pos != 0 {
		t.Errorf("] from the table should wrap to pane 0, pos=%d", m.sel.pos)
	}
}

// TestTableSort: o cycles columns (numbers start biggest first), O flips,
// clicking a header sorts by it, and the cycle ends back at query order.
func TestTableSort(t *testing.T) {
	m := fakeTable(160, 54)
	m.View()
	m.selectPane(len(m.order)) // the table
	kinds := []colKind{kindTime, kindText, kindStatus, kindDur}
	col := func(c int) []float64 {
		var v []float64
		for _, r := range m.sortRows(m.tables[1].rows, kinds) {
			f, _ := num(r[c])
			v = append(v, f)
		}
		return v
	}
	for range 4 { // TimeGenerated, url, responseCode, DurationMs
		m.cycleSort()
	}
	d := col(3)
	if m.sortCol != 4 || !m.sortDesc || d[0] < d[1] || d[0] < d[len(d)-1] {
		t.Fatalf("o x4: want DurationMs descending, col=%d desc=%v first=%v", m.sortCol, m.sortDesc, d[:3])
	}
	out := ansi.Strip(m.View())
	if !strings.Contains(out, "DurationMs ▼") || !strings.Contains(out, "sorted by DurationMs") {
		t.Error("missing sort arrow or footer")
	}
	m.sortBy(m.sortCol - 1) // O
	if d = col(3); d[0] > d[1] {
		t.Error("O should flip to ascending")
	}
	m.cycleSort()
	if m.sortCol != 0 {
		t.Error("o past the last column should return to query order")
	}
	// click the responseCode header
	m.View()
	h := m.tableHeads[2]
	m.Update(tea.MouseMsg{X: h.x + 1, Y: h.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if c := col(2); m.sortCol != 3 || c[0] != 500 {
		t.Errorf("header click: col=%d first=%v", m.sortCol, c[0])
	}
	m.Update(tea.MouseMsg{X: h.x + 1, Y: h.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if m.sel.full || m.sortDesc {
		t.Error("a second quick header click should reverse the sort, not go full screen")
	}
}
