package render

// SuperS is how many samples Supersample takes along each side of a pixel
// (4×4 per pixel).
const SuperS = 4

// Supersample draws a shape into r as half-block pixels: every cell is one
// pixel wide and two tall, drawn as ▀ with the top pixel as the foreground
// and the bottom pixel as the background. Each pixel averages SuperS×SuperS
// samples of shade, called at points in pixel units (x across 0..r.W, y
// down 0..2*r.H); shade gives the sample's color and coverage (0..1), and
// what isn't covered shows bg. Cells no sample covers are left as they are,
// so text drawn before or after shows through.
//
// Pixels are square when cells are twice as tall as wide; a caller that
// knows the real cell size scales y itself.
func Supersample(c *Canvas, r Rect, bg RGB, shade func(x, y float64) (RGB, float64)) {
	const n = SuperS * SuperS
	pixel := func(px, py int) (RGB, bool) {
		var sr, sg, sb, sa float64
		for j := 0; j < SuperS; j++ {
			for i := 0; i < SuperS; i++ {
				x := float64(px) + (float64(i)+0.5)/SuperS
				y := float64(py) + (float64(j)+0.5)/SuperS
				col, a := shade(x, y)
				if a <= 0 {
					continue
				}
				if a > 1 {
					a = 1
				}
				// The explicit float64 conversions stop arm64 fusing
				// multiply and add, so cells are the same on every platform.
				sr = float64(sr + float64(float64(col.R)*a))
				sg = float64(sg + float64(float64(col.G)*a))
				sb = float64(sb + float64(float64(col.B)*a))
				sa += a
			}
		}
		if sa <= 0 {
			return bg, false
		}
		// the covered samples' average color, over bg by the coverage
		avg := RGB{uint8(float64(sr/sa) + 0.5), uint8(float64(sg/sa) + 0.5), uint8(float64(sb/sa) + 0.5)}
		return Lerp(bg, avg, float64(sa/n)), true
	}
	for row := 0; row < r.H; row++ {
		for col := 0; col < r.W; col++ {
			top, a := pixel(col, row*2)
			bot, b := pixel(col, row*2+1)
			if !a && !b {
				continue
			}
			c.Set(r.X+col, r.Y+row, '▀', top, false)
			c.Paint(r.X+col, r.Y+row, bot)
		}
	}
}
