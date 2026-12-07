package render

import "testing"

func TestDiscoBall(t *testing.T) {
	c := NewCanvas(120, 30)
	area := Rect{X: 0, Y: 0, W: 120, H: 30}
	c.Box(area, 1, "chart", "")
	c.Text(5, 5, "data", Text, false)
	before := append([]Cell(nil), c.Cells...)
	ball := DiscoBall(c, area, 1.3, 40)
	if ball.Empty() || c.At(ball.X+ball.W/2, 0).Ch != '┬' {
		t.Fatalf("ball and cord: %+v", ball)
	}
	DiscoLight(c, area, ball, 1.3, 40)
	changed := 0
	for i, b := range before {
		x, y := i%c.W, i/c.W
		if ball.Contains(x, y) {
			continue
		}
		a := c.Cells[i]
		if b.Ch != ' ' && a.Ch != b.Ch {
			t.Errorf("light drew over %q at %d,%d", b.Ch, x, y)
		}
		if a != b {
			changed++
		}
	}
	if changed == 0 {
		t.Error("no light thrown")
	}
	if DiscoBall(NewCanvas(10, 5), Rect{W: 10, H: 5}, 0, 0) != (Rect{}) {
		t.Error("too small for a ball")
	}
}
