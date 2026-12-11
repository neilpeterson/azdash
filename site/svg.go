package main

import (
	"bytes"
	"fmt"
	"html"
	"strconv"
	"strings"
)

// screen is a frame as a terminal would show it: cells, and the images under
// their text.
type screen struct {
	w, h  int
	cells [][]cell // rows
	imgs  []placed
}

type cell struct {
	ch     rune
	fg, bg string
	bold   bool
}

// placed is an image over the cells from (x, y), w by h of them.
type placed struct {
	x, y, w, h int
	png        string // base64
}

func (s *screen) at(x, y int) *cell { return &s.cells[y][x] }

// parse reads the escapes termetry's frames use: truecolor SGR, cursor
// positions, OSC 8 links (dropped) and Kitty images.
func parse(frame string, w, h int) (*screen, error) {
	s := &screen{w: w, h: h, cells: make([][]cell, h)}
	for y := range s.cells {
		s.cells[y] = make([]cell, w)
		for x := range s.cells[y] {
			s.cells[y][x].ch = ' '
		}
	}
	var pen cell
	x, y, savedX, savedY := 0, 0, 0, 0
	pngs := map[string]*strings.Builder{}
	last := "" // the image a chunk without an id continues
	r := []rune(frame)
	until := func(i int) (string, int) { // the text to the next ST (ESC \)
		for j := i; j+1 < len(r); j++ {
			if r[j] == 0x1b && r[j+1] == '\\' {
				return string(r[i:j]), j + 2
			}
		}
		return string(r[i:]), len(r)
	}
	for i := 0; i < len(r); {
		if r[i] != 0x1b {
			switch {
			case r[i] == '\n':
				x, y = 0, y+1
			case x < w && y < h:
				c := pen
				c.ch = r[i]
				*s.at(x, y) = c
				x++
			}
			i++
			continue
		}
		if i+1 >= len(r) {
			break
		}
		switch r[i+1] {
		case '7':
			savedX, savedY = x, y
			i += 2
		case '8':
			x, y = savedX, savedY
			i += 2
		case ']':
			_, i = until(i + 2)
		case '_':
			var body string
			body, i = until(i + 3) // past the G
			ctl, payload, _ := strings.Cut(body, ";")
			kv := map[string]string{}
			for _, p := range strings.Split(ctl, ",") {
				k, v, _ := strings.Cut(p, "=")
				kv[k] = v
			}
			num := func(k string) int { n, _ := strconv.Atoi(kv[k]); return n }
			switch {
			case kv["a"] == "t":
				last = kv["i"]
				pngs[last] = &strings.Builder{}
				pngs[last].WriteString(payload)
			case kv["a"] == "" && last != "":
				pngs[last].WriteString(payload)
			case kv["a"] == "p":
				p := pngs[kv["i"]]
				if p == nil {
					return nil, fmt.Errorf("image %s placed but not sent", kv["i"])
				}
				if kv["x"] != "0" || kv["y"] != "0" {
					return nil, fmt.Errorf("a cropped image: the picture is too short for its panes")
				}
				s.imgs = append(s.imgs, placed{x: x, y: y, w: num("c"), h: num("r"), png: p.String()})
			}
		case '[':
			j := i + 2
			for j < len(r) && (r[j] < '@' || r[j] > '~') {
				j++
			}
			if j >= len(r) {
				return nil, fmt.Errorf("an unfinished escape")
			}
			a := strings.Split(string(r[i+2:j]), ";")
			switch r[j] {
			case 'H':
				row, _ := strconv.Atoi(a[0])
				col, _ := strconv.Atoi(a[len(a)-1])
				x, y = col-1, row-1
			case 'm':
				if len(a) == 11 { // the canvas's one form: bold, fg, bg
					pen.bold = a[0] == "1"
					pen.fg, pen.bg = hex(a[3:6]), hex(a[8:11])
				}
			}
			i = j + 1
		default:
			return nil, fmt.Errorf("an escape the site doesn't know: %q", r[i+1])
		}
	}
	return s, nil
}

func hex(rgb []string) string {
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(rgb[i])
	}
	return fmt.Sprintf("#%02x%02x%02x", v[0], v[1], v[2])
}

func (s *screen) plain() string {
	var b strings.Builder
	for y := range s.h {
		for x := range s.w {
			b.WriteRune(s.at(x, y).ch)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// rows is the picture's first row and the one after its last: from the
// first pane when crop is set, without the blank rows at the bottom.
func (s *screen) rows(crop bool) (int, int) {
	has := func(y int, any string) bool {
		for x := range s.w {
			if ch := s.at(x, y).ch; ch != ' ' && (any == "" || strings.ContainsRune(any, ch)) {
				return true
			}
		}
		return false
	}
	top, end := 0, s.h
	for end > 1 && !has(end-1, "") {
		end--
	}
	for crop && top < end-1 && !has(top, "╭") {
		top++
	}
	return top, end
}

// svg draws the screen. Blocks and box lines are shapes, so they meet
// whatever font the reader has; other text is held to its cells.
func (s *screen) svg(crop bool) []byte { return s.svgRows(s.rows(crop)) }

// pad is the space around a picture's cells.
const pad = 8

// mono is the pictures' fonts.
const mono = "ui-monospace,SFMono-Regular,Menlo,Consolas,'DejaVu Sans Mono',monospace"

// svgRows draws the rows from top up to end.
func (s *screen) svgRows(top, end int) []byte {
	bg := s.at(0, 0).bg
	W, H := s.w*cellW+2*pad, (end-top)*cellH+2*pad
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="%s" font-size="15"><rect width="100%%" height="100%%" rx="10" fill="%s"/><g transform="translate(%d %d)">`, W, H, W, H, mono, bg, pad, pad-top*cellH)
	run := func(y, x int, same func(a, b *cell) bool) int { // the end of the run of like cells
		e := x + 1
		for e < s.w && same(s.at(x, y), s.at(e, y)) {
			e++
		}
		return e
	}
	for y := top; y < end; y++ {
		for x := 0; x < s.w; {
			e := run(y, x, func(a, b *cell) bool { return a.bg == b.bg })
			if c := s.at(x, y).bg; c != bg {
				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="%s" shape-rendering="crispEdges"/>`, x*cellW, y*cellH, (e-x)*cellW, cellH, c)
			}
			x = e
		}
	}
	for _, p := range s.imgs {
		fmt.Fprintf(&b, `<image x="%d" y="%d" width="%d" height="%d" preserveAspectRatio="none" href="data:image/png;base64,%s"/>`, p.x*cellW, p.y*cellH, p.w*cellW, p.h*cellH, p.png)
	}
	for y := top; y < end; y++ {
		for x := 0; x < s.w; {
			c := s.at(x, y)
			switch {
			case c.ch == ' ':
				x++
			case isBlock(c.ch):
				e := run(y, x, func(a, b *cell) bool { return a.ch == b.ch && a.fg == b.fg })
				block(&b, c.ch, x, y, e-x, c.fg)
				x = e
			case lines[c.ch] != "":
				e := x + 1
				if c.ch == '─' || c.ch == '━' {
					e = run(y, x, func(a, b *cell) bool { return a.ch == b.ch && a.fg == b.fg })
				}
				d, width := lines[c.ch], 1.0
				if e-x > 1 {
					d = fmt.Sprintf("M0 9.5h%d", (e-x)*cellW)
				}
				if c.ch == '━' {
					width = 2.5
				}
				fmt.Fprintf(&b, `<path d="%s" transform="translate(%d %d)" fill="none" stroke="%s" stroke-width="%g"/>`, d, x*cellW, y*cellH, c.fg, width)
				x = e
			default:
				x = s.text(&b, x, y)
			}
		}
	}
	b.WriteString("</g></svg>\n")
	return b.Bytes()
}

// text draws the run of text from (x, y) and returns the column after it. A
// symbol is drawn alone, centered in its cell.
func (s *screen) text(b *bytes.Buffer, x, y int) int {
	c := s.at(x, y)
	e := x + 1
	ascii := func(r rune) bool { return r > ' ' && r < 0x7f }
	if ascii(c.ch) {
		for e < s.w {
			n := s.at(e, y)
			if ascii(n.ch) && n.fg == c.fg && n.bold == c.bold {
				e++
				continue
			}
			// one space inside a run keeps words together
			if n.ch == ' ' && e+1 < s.w && ascii(s.at(e+1, y).ch) && s.at(e+1, y).fg == c.fg && s.at(e+1, y).bold == c.bold {
				e += 2
				continue
			}
			break
		}
	}
	var t strings.Builder
	for i := x; i < e; i++ {
		t.WriteRune(s.at(i, y).ch)
	}
	weight := ""
	if c.bold {
		weight = ` font-weight="700"`
	}
	base := float64(y*cellH) + 14
	if ascii(c.ch) {
		fmt.Fprintf(b, `<text x="%d" y="%g" textLength="%d" lengthAdjust="spacingAndGlyphs" fill="%s"%s>%s</text>`, x*cellW, base, (e-x)*cellW, c.fg, weight, html.EscapeString(t.String()))
	} else {
		fmt.Fprintf(b, `<text x="%g" y="%g" text-anchor="middle" fill="%s"%s>%s</text>`, (float64(x)+.5)*cellW, base, c.fg, weight, html.EscapeString(t.String()))
	}
	return e
}

func isBlock(r rune) bool { return r >= 0x2580 && r <= 0x259f }

// block draws n block elements in a row.
func block(b *bytes.Buffer, ch rune, x, y, n int, fg string) {
	rect := func(x, y, w, h float64, op string) {
		fmt.Fprintf(b, `<rect x="%g" y="%g" width="%g" height="%g" fill="%s"%s/>`, x, y, w, h, fg, op)
	}
	X, Y, W, H := float64(x*cellW), float64(y*cellH), float64(n*cellW), float64(cellH)
	each := func(f func(x float64)) { // not mergeable across cells
		for i := range n {
			f(X + float64(i*cellW))
		}
	}
	switch {
	case ch == 0x2580: // ▀
		rect(X, Y, W, H/2, "")
	case ch >= 0x2581 && ch <= 0x2588: // ▁ to █
		h := H * float64(ch-0x2580) / 8
		rect(X, Y+H-h, W, h, "")
	case ch >= 0x2589 && ch <= 0x258f: // ▉ to ▏
		w := float64(cellW) * float64(0x2590-ch) / 8
		each(func(x float64) { rect(x, Y, w, H, "") })
	case ch == 0x2590: // ▐
		each(func(x float64) { rect(x+cellW/2., Y, cellW/2., H, "") })
	case ch >= 0x2591 && ch <= 0x2593: // ░ ▒ ▓
		rect(X, Y, W, H, fmt.Sprintf(` fill-opacity="%g"`, .25*float64(ch-0x2590)))
	case ch == 0x2594: // ▔
		rect(X, Y, W, H/8, "")
	case ch == 0x2595: // ▕
		each(func(x float64) { rect(x+cellW*7/8., Y, cellW/8., H, "") })
	default: // quadrants, as upper left, upper right, lower left, lower right
		q := []string{"0010", "0001", "1000", "1011", "1001", "1110", "1101", "0100", "0110", "0111"}[ch-0x2596]
		each(func(x float64) {
			for i := range 4 {
				if q[i] == '1' {
					rect(x+float64(i%2)*cellW/2., Y+float64(i/2)*H/2, cellW/2., H/2, "")
				}
			}
		})
	}
}

// lines are the box-drawing characters, as paths in a 9 by 19 cell.
var lines = map[rune]string{
	'─': "M0 9.5h9", '━': "M0 9.5h9", '│': "M4.5 0v19",
	'╭': "M4.5 19v-5q0-4.5 4.5-4.5", '╮': "M4.5 19v-5q0-4.5-4.5-4.5",
	'╰': "M4.5 0v5q0 4.5 4.5 4.5", '╯': "M4.5 0v5q0 4.5-4.5 4.5",
	'⎿': "M4.5 0v12.5h4.5",
	'┌': "M4.5 19v-9.5h4.5", '┐': "M4.5 19v-9.5h-4.5", '└': "M4.5 0v9.5h4.5", '┘': "M4.5 0v9.5h-4.5",
	'├': "M4.5 0v19M4.5 9.5h4.5", '┤': "M4.5 0v19M4.5 9.5h-4.5",
	'┬': "M0 9.5h9M4.5 9.5v9.5", '┴': "M0 9.5h9M4.5 9.5v-9.5", '┼': "M0 9.5h9M4.5 0v19",
	'┄': "M.5 9.5h2m1 0h2m1 0h2", '┈': "M1 9.5h1m2 0h1m2 0h1", '╌': "M.5 9.5h3m2 0h3", '┊': "M4.5 1v3m0 2v3m0 2v3m0 2v3",
}
