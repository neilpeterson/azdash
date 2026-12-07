package table

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/data"
	"github.com/neilpeterson/azdash/internal/frame"
	"github.com/neilpeterson/azdash/internal/panes"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/theme"
)

const res = "/subscriptions/s/resourceGroups/g/providers/Microsoft.ApiManagement/service/apim"

func fake(rows int) (*Pane, data.Window) {
	p := New(config.Pane{Title: "apim requests", Type: "table", Query: &config.QuerySpec{Resource: res, KQL: "AzureDiagnostics | project x"}}, nil)
	now := time.Now().UTC().Truncate(time.Minute)
	w := data.PresetWindow("4h", now)
	t := Table{Cols: []Column{{Name: "TimeGenerated", Type: frame.Time}, {Name: "url_s", Type: frame.String}, {Name: "responseCode_d", Type: frame.Number}, {Name: "DurationMs", Type: frame.Number}}}
	paths := []string{"/orders/v1/orders?page=2", "/catalog/items/8812", "/auth/token", "/orders/v1/orders/77/lines", "/health"}
	codes := []float64{200, 200, 201, 404, 200, 500, 200, 304, 429, 200}
	for i := range rows {
		var d any = float64(20 + (i*137)%900)
		if i%7 == 3 {
			d = nil
		}
		t.Rows = append(t.Rows, []any{now.Add(-time.Duration(i*7) * time.Second).Format(time.RFC3339Nano),
			"https://example.azure-api.net" + paths[i%len(paths)], codes[i%len(codes)], d})
	}
	p.SetResult(w, frames(t), nil)
	return p, w
}

// frames is a logs connection's answer for t.
func frames(t Table) []frame.Frame {
	f := frame.Frame{Meta: frame.Meta{Fetched: time.Now(), Capped: t.Capped}}
	for i, c := range t.Cols {
		vals := make([]any, len(t.Rows))
		for r, row := range t.Rows {
			vals[r] = frame.Value(c.Type, row[i])
		}
		f.Fields = append(f.Fields, frame.Field{Name: c.Name, Type: c.Type, Values: vals})
	}
	return []frame.Frame{f}
}

func draw(p *Pane, w data.Window, W, H int) string {
	c := render.NewCanvas(W, H)
	p.Draw(c, render.Rect{W: W, H: H}, panes.DrawContext{Window: w, Theme: theme.Default, Hotkey: 3, Hover: -1})
	return c.Plain()
}

func TestTable(t *testing.T) {
	p, w := fake(40)
	out := draw(p, w, 160, 20)
	for _, want := range []string{"table · apim requests · apim", "TimeGenerated", "url", "responseCode", "DurationMs",
		"/orders/v1/orders?page=2", "404", "40 rows · query order", "logs · AzureDiagnostics"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "example.azure-api.net") {
		t.Error("urls should show the path, not the host")
	}
}

func TestNav(t *testing.T) {
	p, w := fake(120)
	draw(p, w, 160, 20)
	if p.maxRows == 0 {
		t.Fatal("120 rows should not fit")
	}
	p.Key("down")
	p.Key("down")
	if p.scroll != 2 {
		t.Errorf("down twice: %d", p.scroll)
	}
	out := draw(p, w, 160, 20)
	if !strings.Contains(out, "3–") || !strings.Contains(out, "of 120") {
		t.Error("missing row position on the border")
	}
	p.Key("G")
	if p.scroll != p.maxRows {
		t.Error("G")
	}
	p.Key("g")
	if p.scroll != 0 {
		t.Error("g")
	}
	// wheel scrolls rows and passes to the page at the top
	if p.Mouse(tea.MouseMsg{X: 5, Y: p.body.Y + 1, Button: tea.MouseButtonWheelUp}) {
		t.Error("wheel up at the top should pass to the page")
	}
	if !p.Mouse(tea.MouseMsg{X: 5, Y: p.body.Y + 1, Button: tea.MouseButtonWheelDown}) || p.scroll != 3 {
		t.Errorf("wheel down: %d", p.scroll)
	}
	// the offset survives a refresh, clamped
	p.Key("G")
	short, _ := fake(30)
	p.SetResult(w, short.results[w.Key].Frames, nil)
	draw(p, w, 160, 20)
	if p.scroll != p.maxRows {
		t.Errorf("clamp after refresh: %d of %d", p.scroll, p.maxRows)
	}
}

func TestSort(t *testing.T) {
	p, w := fake(40)
	draw(p, w, 160, 20)
	kinds := []Kind{Time, Text, Status, Duration}
	col := func(c int) []any {
		var v []any
		for _, r := range p.sorted(toTable(p.results[w.Key].Frames).Rows, kinds) {
			v = append(v, r[c])
		}
		return v
	}
	for range 4 {
		p.Key("o")
	}
	d := col(3)
	if p.sortCol != 4 || !p.sortDesc || d[0].(float64) < d[1].(float64) || d[len(d)-1] != nil {
		t.Fatalf("o x4: col=%d desc=%v first=%v last=%v", p.sortCol, p.sortDesc, d[:2], d[len(d)-1])
	}
	out := draw(p, w, 160, 20)
	if !strings.Contains(out, "DurationMs ▼") || !strings.Contains(out, "sorted by DurationMs") {
		t.Errorf("missing sort arrow or caption\n%s", out)
	}
	p.Key("O")
	if d = col(3); d[0].(float64) > d[1].(float64) || d[len(d)-1] != nil {
		t.Error("O should flip to ascending, missing values still last")
	}
	p.Key("o")
	if p.sortCol != 0 {
		t.Error("o past the last column should return to query order")
	}
	draw(p, w, 160, 20)
	h := p.heads[2]
	p.Mouse(tea.MouseMsg{X: h.X + 1, Y: h.Y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if c := col(2); p.sortCol != 3 || c[0].(float64) != 500 {
		t.Errorf("header click: col=%d first=%v", p.sortCol, c[0])
	}
	p.Mouse(tea.MouseMsg{X: h.X + 1, Y: h.Y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if p.sortDesc {
		t.Error("second header click should reverse")
	}
}

func TestStates(t *testing.T) {
	p := New(config.Pane{Title: "t", Type: "table", Query: &config.QuerySpec{Resource: res, KQL: "T"}}, nil)
	w := data.PresetWindow("1h", time.Now())
	if out := draw(p, w, 100, 16); !strings.Contains(out, "loading 1h from Log Analytics") {
		t.Error(out)
	}
	p.SetResult(w, frames(Table{Cols: []Column{{Name: "a", Type: frame.String}}}), nil)
	if out := draw(p, w, 100, 16); !strings.Contains(out, "no rows") {
		t.Error(out)
	}
	p2, w2 := fake(5)
	p2.SetResult(w2, nil, errString("boom"))
	if out := draw(p2, w2, 120, 16); !strings.Contains(out, "refresh failed: boom") || !strings.Contains(out, "/health") {
		t.Errorf("failed refresh should keep rows\n%s", out)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
