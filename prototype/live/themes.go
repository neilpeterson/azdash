package main

// Color themes to compare side by side. Each pane gets one; press c to
// reroll random ones, C to go back to the curated set.

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type theme struct {
	name   string
	g      gradient // main series, bottom -> top
	c4, c5 rgb      // 4xx and 5xx lines
}

func th(name, a, b, c, c4, c5 string) theme {
	return theme{name, gradient{hex(a), hex(b), hex(c)}, hex(c4), hex(c5)}
}

var curated = []theme{
	th("ember", "#3d7eff", "#b04dff", "#ff2a4d", "#e063ff", "#ff2a4d"),
	th("aurora", "#00c99a", "#00a8ff", "#7b5cff", "#ffb000", "#ff3b5c"),
	th("sunset", "#ffb000", "#ff5e3a", "#d6246e", "#b47cff", "#ff1f3d"),
	th("synthwave", "#2de2e6", "#f706cf", "#fd1d53", "#ffe600", "#ff3864"),
	th("forest", "#1f8a70", "#3fbf7f", "#c4f25f", "#ffcf40", "#ff5a4e"),
	th("glacier", "#2f6bff", "#5fb4ff", "#d8f1ff", "#ffa94d", "#ff4d6a"),
	th("fire", "#ff3d00", "#ff8c00", "#ffe066", "#c77dff", "#ff1744"),
	th("grape", "#6a5acd", "#c77dff", "#ffb3ff", "#ffd166", "#ff4d6d"),
	th("mint", "#14b8a6", "#5eead4", "#ecfeff", "#f472b6", "#ff4d4d"),
	th("gold", "#b8860b", "#ffc933", "#fff3c4", "#6ec8ff", "#ff4d4d"),
}

// candidates are the new named-theme candidates (decision D1): C cycles
// them across the whole dashboard, starting with ember, so they can be
// judged on real data. The ones kept become the shipped themes.
var candidates = []theme{
	th("ember", "#3d7eff", "#b04dff", "#ff2a4d", "#e063ff", "#ff2a4d"), // current default
	th("tide", "#0fb5a6", "#3fd9e0", "#d6fbff", "#ffb347", "#ff4d6d"),
	th("dusk", "#5b6cff", "#e05aa8", "#ffb38a", "#ffd166", "#ff3b3b"),
	th("lagoon", "#2563eb", "#14b8a6", "#a3e635", "#f59e0b", "#ef4444"),
	th("neon", "#22ff88", "#00d4ff", "#a855f7", "#ffcc00", "#ff2e63"),
	th("steel", "#4a6fa5", "#7fa7d9", "#e6eefa", "#f2b134", "#ff5c5c"),
	th("copper", "#b4532a", "#e08d3c", "#ffd6a0", "#c084fc", "#ff4d4d"),
	th("orchid", "#7c3aed", "#d946ef", "#f9a8d4", "#fbbf24", "#f43f5e"),
	th("azure", "#0078d4", "#50e6ff", "#e3f6ff", "#ffb900", "#e81123"),
}

// cycleCandidate shows the next candidate on every pane.
func (m *model) cycleCandidate() {
	m.disco = false
	m.cand = (m.cand + 1) % len(candidates)
	m.themes = []theme{candidates[m.cand]}
}

func hsl(h, s, l float64) rgb {
	h = math.Mod(h+360, 360)
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g = c, x
	case h < 120:
		r, g = x, c
	case h < 180:
		g, b = c, x
	case h < 240:
		g, b = x, c
	case h < 300:
		r, b = x, c
	default:
		r, b = c, x
	}
	f := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return rgb{f(r), f(g), f(b)}
}

func (c rgb) hexStr() string { return fmt.Sprintf("#%02x%02x%02x", c.r, c.g, c.b) }

// randomThemes makes n vivid gradients: a random hue walked 30-90° per stop,
// with lightness rising toward the top. Errors take contrasting hues.
func randomThemes(n int) []theme {
	out := make([]theme, n)
	for i := range out {
		h := rand.Float64() * 360
		step := (30 + rand.Float64()*60) * float64(1-2*rand.Intn(2))
		s := 0.75 + rand.Float64()*0.25
		g := gradient{hsl(h, s, 0.50), hsl(h+step, s, 0.58), hsl(h+2*step, s, 0.66)}
		c4 := hsl(h+180, 0.9, 0.65)
		c5 := hsl(355, 1, 0.58)
		out[i] = theme{name: g[0].hexStr() + "→" + g[2].hexStr(), g: g, c4: c4, c5: c5}
	}
	return out
}

// disco mode: a fresh set of random themes every 625ms until toggled off.

type discoMsg struct{ gen int }

func discoTick(gen int) tea.Cmd {
	return tea.Tick(625*time.Millisecond, func(time.Time) tea.Msg { return discoMsg{gen} }) // 1.6x the original 1s
}

func (m *model) toggleDisco() tea.Cmd {
	m.disco = !m.disco
	m.discoGen++ // stale ticks from an earlier toggle are ignored
	if !m.disco {
		return nil
	}
	m.themes = randomThemes(len(m.panes))
	m.discoBeat++
	return discoTick(m.discoGen)
}

func (m *model) onDisco(msg discoMsg) tea.Cmd {
	if !m.disco || msg.gen != m.discoGen {
		return nil
	}
	m.themes = randomThemes(len(m.panes))
	m.discoBeat++
	return discoTick(m.discoGen)
}
