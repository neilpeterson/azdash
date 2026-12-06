package main

// Mock agent chat: interface ideation only. The "agent" is scripted; it
// recognizes a few intents and proposes edits that really change the view.

import (
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type chatRole int

const (
	roleUser chatRole = iota
	roleAgent
	roleTool
	roleProposal
	roleNote
)

type diffLine struct {
	op   rune // '+', '-', '~'
	text string
}

const (
	pending = iota
	applied
	discarded
)

type chatMsg struct {
	role   chatRole
	text   string
	shown  int  // streamed runes visible (agent text)
	done   bool // tool finished
	status int  // proposal state
	diff   []diffLine
	apply  func(*model) tea.Cmd
}

type step struct {
	wait int // ticks before running
	run  func(*model) tea.Cmd
}

type chatState struct {
	open, focus bool
	input       []rune
	msgs        []*chatMsg
	queue       []step
	spin        int
	sug         int
}

// view state the agent can change (and undo)
type layoutState struct {
	hidden   map[int]map[string]bool
	order    []int
	rangeIdx int
}

type chatTickMsg struct{}

func chatTick() tea.Cmd {
	return tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return chatTickMsg{} })
}

var suggestions = []string{
	"show only errors on apim",
	"swap the panes",
	"switch to the last 7 days",
	"focus on front door",
	"reset the layout",
}

var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

func (m *model) streaming() *chatMsg {
	for _, x := range m.chat.msgs {
		if x.role == roleAgent && x.shown < len([]rune(x.text)) {
			return x
		}
	}
	return nil
}

func (m *model) busy() bool { return len(m.chat.queue) > 0 || m.streaming() != nil }

func (m *model) pendingProposal() *chatMsg {
	for i := len(m.chat.msgs) - 1; i >= 0; i-- {
		if x := m.chat.msgs[i]; x.role == roleProposal && x.status == pending {
			return x
		}
	}
	return nil
}

func (m *model) flashing() bool {
	for _, t := range m.flash {
		if time.Since(t) < 1500*time.Millisecond {
			return true
		}
	}
	return false
}

func (m *model) ensureTick() tea.Cmd {
	if m.ticking {
		return nil
	}
	m.ticking = true
	return chatTick()
}

func (m *model) onChatTick() tea.Cmd {
	m.chat.spin++
	m.stepHelp()
	var cmd tea.Cmd
	if s := m.streaming(); s != nil {
		s.shown = min(len([]rune(s.text)), s.shown+3)
	} else if len(m.chat.queue) > 0 {
		m.chat.queue[0].wait--
		if m.chat.queue[0].wait <= 0 {
			st := m.chat.queue[0]
			m.chat.queue = m.chat.queue[1:]
			if st.run != nil {
				cmd = st.run(m)
			}
		}
	}
	if m.busy() || m.flashing() || m.helpAnimating() || m.animating() {
		return tea.Batch(cmd, chatTick())
	}
	m.ticking = false
	return cmd
}

func (m *model) add(x *chatMsg) { m.chat.msgs = append(m.chat.msgs, x) }

// send queues the scripted agent turn for a user message.
func (m *model) send(text string) tea.Cmd {
	m.add(&chatMsg{role: roleUser, text: text})
	sc := scenarioFor(text)
	q := []step{{wait: 18}} // "thinking"
	for _, t := range sc.tools {
		t := t
		q = append(q,
			step{wait: 2, run: func(m *model) tea.Cmd { m.add(&chatMsg{role: roleTool, text: t}); return nil }},
			step{wait: 16, run: func(m *model) tea.Cmd { m.chat.msgs[len(m.chat.msgs)-1].done = true; return nil }})
	}
	q = append(q, step{wait: 4, run: func(m *model) tea.Cmd { m.add(&chatMsg{role: roleAgent, text: sc.reply}); return nil }})
	if sc.diff != nil {
		q = append(q, step{wait: 6, run: func(m *model) tea.Cmd {
			m.add(&chatMsg{role: roleProposal, diff: sc.diff, apply: sc.apply, text: sc.title})
			return nil
		}})
	}
	if sc.suggest {
		q = append(q, step{wait: 2, run: func(m *model) tea.Cmd {
			m.add(&chatMsg{role: roleNote, text: "try: " + strings.Join(suggestions, " · ")})
			return nil
		}})
	}
	m.chat.queue = append(m.chat.queue, q...)
	return m.ensureTick()
}

func (m *model) snapshot() layoutState {
	h := map[int]map[string]bool{}
	for p, set := range m.hidden {
		h[p] = map[string]bool{}
		for k, v := range set {
			h[p][k] = v
		}
	}
	return layoutState{hidden: h, order: append([]int(nil), m.order...), rangeIdx: m.rangeIdx}
}

func (m *model) restore(s layoutState) tea.Cmd {
	m.hidden, m.order = s.hidden, s.order
	m.flashAll()
	if s.rangeIdx != m.rangeIdx || len(m.zooms) > 0 {
		return m.selectRange(s.rangeIdx)
	}
	return nil
}

func (m *model) flashAll() {
	for i := range m.panes {
		m.flash[i] = time.Now()
	}
}

type undoEntry struct {
	label string
	snap  layoutState
}

// decide applies or discards the pending proposal.
func (m *model) decide(apply bool) tea.Cmd {
	p := m.pendingProposal()
	if p == nil {
		return nil
	}
	if !apply {
		p.status = discarded
		return nil
	}
	p.status = applied
	m.undo = append(m.undo, undoEntry{label: p.text, snap: m.snapshot()})
	cmd := p.apply(m)
	return tea.Batch(cmd, m.ensureTick())
}

func (m *model) undoLast() tea.Cmd {
	if len(m.undo) == 0 {
		return nil
	}
	u := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.add(&chatMsg{role: roleNote, text: "↶ undid: " + u.label})
	return tea.Batch(m.restore(u.snap), m.ensureTick())
}

// ---------- scripted intents ----------

type scenario struct {
	tools   []string
	reply   string
	title   string
	diff    []diffLine
	apply   func(*model) tea.Cmd
	suggest bool
}

var rangeRe = regexp.MustCompile(`\b(1h|hour|4h|1d|24h|day|7d|week|30d|month)\b`)

func scenarioFor(text string) scenario {
	t := strings.ToLower(text)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("error", "4xx", "5xx", "fail"):
		return scenario{
			tools: []string{"reading dashboard.yaml", "checking apim-api-gateway-prd · Requests dimensions"},
			reply: "The APIM pane plots every status category, and 2xx (about 97% of traffic) sets the scale, " +
				"so the errors sit flat on the axis. I'll hide 2xx and None so 4xx and 5xx get the full height; " +
				"the y-axis rescales to the error volume.",
			title: "apim: show only errors",
			diff:  []diffLine{{'~', "panes[apim].series"}, {'-', "2xx, None"}, {'+', "4xx, 5xx   (y-axis rescales)"}},
			apply: func(m *model) tea.Cmd {
				m.hidden[1] = map[string]bool{"2xx": true, "other": true, "3xx": true, "1xx": true}
				m.flash[1] = time.Now()
				return nil
			},
		}
	case has("swap", "flip", "switch places", "other side"):
		return scenario{
			tools: []string{"reading dashboard.yaml"},
			reply: "Swapping the panes so APIM is on the left and Front Door is on the right.",
			title: "swap panes",
			diff:  []diffLine{{'~', "layout.order"}, {'-', "[front door, apim]"}, {'+', "[apim, front door]"}},
			apply: func(m *model) tea.Cmd {
				for i, j := 0, len(m.order)-1; i < j; i, j = i+1, j-1 {
					m.order[i], m.order[j] = m.order[j], m.order[i]
				}
				m.flashAll()
				return nil
			},
		}
	case rangeRe.MatchString(t):
		idx, label := 1, "4h"
		switch rangeRe.FindString(t) {
		case "1h", "hour":
			idx, label = 0, "1h"
		case "1d", "24h", "day":
			idx, label = 2, "1d"
		case "7d", "week":
			idx, label = 3, "7d"
		case "30d", "month":
			idx, label = 4, "30d"
		}
		return scenario{
			tools: []string{"reading dashboard.yaml"},
			reply: "Setting the default time range to " + label + ". Both panes follow it, and the grain adjusts to match Azure.",
			title: "time range " + label,
			diff:  []diffLine{{'~', "timeRange"}, {'-', "4h"}, {'+', label}},
			apply: func(m *model) tea.Cmd { m.flashAll(); return m.selectRange(idx) },
		}
	case has("focus", "only front door", "just front door", "single"):
		return scenario{
			tools: []string{"reading dashboard.yaml"},
			reply: "Focusing on Front Door: the APIM pane is removed from the layout (not deleted; undo brings it back).",
			title: "focus front door",
			diff:  []diffLine{{'~', "layout.order"}, {'-', "[front door, apim]"}, {'+', "[front door]"}},
			apply: func(m *model) tea.Cmd { m.order = []int{0}; m.flashAll(); return nil },
		}
	case has("reset", "show all", "default", "everything"):
		return scenario{
			tools: []string{"reading dashboard.yaml"},
			reply: "Resetting the layout: both panes, all series, 4h range.",
			title: "reset layout",
			diff:  []diffLine{{'~', "layout"}, {'+', "panes [front door, apim] · all series · 4h"}},
			apply: func(m *model) tea.Cmd {
				m.hidden, m.order = map[int]map[string]bool{}, nil
				for i := range m.panes {
					m.order = append(m.order, i)
				}
				m.flashAll()
				return m.selectRange(1)
			},
		}
	}
	return scenario{
		reply: "I'm a mock agent, so I only know a few moves so far. Once I'm connected to a model in Foundry, " +
			"I'll be able to edit any part of dashboard.yaml and look up Azure resources. Press tab in the input to cycle suggestions.",
		suggest: true,
	}
}

// ---------- input ----------

func (m *model) chatKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		if m.busy() { // stop the agent
			m.chat.queue = nil
			if s := m.streaming(); s != nil {
				s.shown = len([]rune(s.text))
			}
			m.add(&chatMsg{role: roleNote, text: "■ stopped"})
			return nil
		}
		m.chat.open, m.chat.focus = false, false
	case tea.KeyEnter:
		if len(m.chat.input) > 0 && !m.busy() && m.pendingProposal() == nil {
			text := strings.TrimSpace(string(m.chat.input))
			m.chat.input = nil
			if text != "" {
				return m.send(text)
			}
		}
	case tea.KeyBackspace:
		if n := len(m.chat.input); n > 0 {
			m.chat.input = m.chat.input[:n-1]
		}
	case tea.KeyCtrlU:
		m.chat.input = nil
	case tea.KeyTab:
		m.chat.input = []rune(suggestions[m.chat.sug%len(suggestions)])
		m.chat.sug++
	case tea.KeySpace:
		m.chat.input = append(m.chat.input, ' ')
	case tea.KeyRunes:
		if len(m.chat.input) == 0 {
			k := string(msg.Runes)
			if m.pendingProposal() != nil && (k == "y" || k == "n") {
				return m.decide(k == "y")
			}
			if k == "u" && len(m.undo) > 0 && len(m.chat.msgs) > 0 {
				if last := m.chat.msgs[len(m.chat.msgs)-1]; last.role == roleProposal && last.status == applied {
					return m.undoLast()
				}
			}
		}
		m.chat.input = append(m.chat.input, msg.Runes...)
	}
	return nil
}

// ---------- rendering ----------

type cline struct {
	prefix   string
	prefixFg rgb
	text     string
	fg       rgb
	bold     bool
	bg       *rgb
}

func wrap(s string, w int) []string {
	if w < 4 {
		return []string{s}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			if line != "" && len([]rune(line))+1+len([]rune(word)) > w {
				out = append(out, line)
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		out = append(out, line)
	}
	return out
}

func (m *model) chatLines(w int) []cline {
	var out []cline
	userBg := lerp(colBg, gTheme[0], 0.12)
	spin := string(spinner[m.chat.spin%len(spinner)])
	agentHeader := false
	for _, x := range m.chat.msgs {
		switch x.role {
		case roleUser:
			out = append(out, cline{})
			for _, l := range wrap(x.text, w-3) {
				out = append(out, cline{prefix: "▍ ", prefixFg: gTheme[0], text: l, fg: colTitle, bg: &userBg})
			}
			agentHeader = false
		case roleTool, roleAgent, roleProposal, roleNote:
			if !agentHeader && x.role != roleNote {
				out = append(out, cline{}, cline{prefix: "◆ ", prefixFg: gTheme[1], text: "azdash", fg: colTitle, bold: true})
				agentHeader = true
			}
		}
		switch x.role {
		case roleTool:
			mark, col := spin, colDim
			if x.done {
				mark, col = "✓", gTheme[0]
			}
			out = append(out, cline{prefix: "  " + mark + " ", prefixFg: col, text: x.text, fg: colDim})
		case roleAgent:
			r := []rune(x.text)
			visible := string(r[:x.shown])
			ls := wrap(visible, w-2)
			for i, l := range ls {
				if i == len(ls)-1 && x.shown < len(r) {
					l += "▌"
				}
				out = append(out, cline{prefix: "  ", text: l, fg: colText})
			}
		case roleProposal:
			out = append(out, m.proposalLines(x, w)...)
		case roleNote:
			for _, l := range wrap(x.text, w-2) {
				out = append(out, cline{prefix: "  ", text: l, fg: colDim})
			}
		}
	}
	if m.busy() && m.streaming() == nil {
		last := m.chat.msgs[len(m.chat.msgs)-1]
		if last.role == roleUser || (last.role == roleTool && last.done) {
			if !agentHeader {
				out = append(out, cline{}, cline{prefix: "◆ ", prefixFg: gTheme[1], text: "azdash", fg: colTitle, bold: true})
			}
			out = append(out, cline{prefix: "  " + spin + " ", prefixFg: gTheme[1], text: "thinking", fg: colDim})
		}
	}
	return out
}

func (m *model) proposalLines(x *chatMsg, w int) []cline {
	bw := w - 2
	border := colBorder
	if x.status == pending {
		border = gTheme[1]
	}
	title := "─ proposed change: " + x.text + " "
	top := "╭" + title + strings.Repeat("─", max(0, bw-2-len([]rune(title)))) + "╮"
	bot := "╰" + strings.Repeat("─", max(0, bw-2)) + "╯"
	out := []cline{{}, {prefix: "  ", text: top, fg: border}}
	row := func(prefix string, pfg rgb, text string, fg rgb, bold bool) {
		inner := bw - 4 - len([]rune(prefix))
		if len([]rune(text)) > inner {
			text = string([]rune(text)[:max(0, inner-1)]) + "…"
		}
		pad := strings.Repeat(" ", max(0, inner-len([]rune(text))))
		out = append(out, cline{prefix: "  │ " + prefix, prefixFg: pfg, text: text + pad + " │", fg: fg, bold: bold})
	}
	for _, d := range x.diff {
		col := colDim
		switch d.op {
		case '+':
			col = gTheme[0]
		case '-':
			col = col5xx
		case '~':
			col = col4xx
		}
		row(string(d.op)+" ", col, d.text, colText, false)
	}
	row("", colDim, "", colDim, false)
	switch x.status {
	case pending:
		row("", colAccent, "y apply   n discard", colTitle, true)
	case applied:
		row("✓ ", gTheme[0], "applied · u to undo", gTheme[0], false)
	case discarded:
		row("✗ ", colDim, "discarded", colDim, false)
	}
	return append(out, cline{prefix: "  ", text: bot, fg: border})
}

// drawChat renders the chat panel into r.
func (m *model) drawChat(c *canvas, r rect) {
	border := colBorder
	if m.chat.focus {
		border = lerp(colBorder, gTheme[0], 0.6)
	}
	c.frame(r, border)
	tx := c.text(r.x+2, r.y, " ◆ ", gTheme[1], true)
	tx = c.text(tx, r.y, "agent ", colTitle, true)
	c.rightText(r.x+r.w-2, r.y, " mock · not connected ", colDim, false)
	_ = tx

	in := rect{r.x + 2, r.y + 1, r.w - 4, r.h - 2}
	inputH := 3
	hist := rect{in.x, in.y, in.w, in.h - inputH - 1}

	if len(m.chat.msgs) == 0 {
		y := hist.y + 1
		c.text(hist.x, y, "Describe a change to this dashboard.", colTitle, true)
		y += 1
		for _, l := range wrap("I'll propose an edit to dashboard.yaml, and you apply it with y or discard it with n. Applied changes can be undone with u.", hist.w) {
			c.text(hist.x, y+1, l, colDim, false)
			y++
		}
		y += 3
		c.text(hist.x, y, "try", colDim, false)
		for i, s := range suggestions {
			col := colText
			mark := "  › "
			if m.chat.focus && i == m.chat.sug%len(suggestions) {
				col, mark = colTitle, "  ▸ "
			}
			c.text(hist.x, y+1+i, mark+s, col, false)
		}
	} else {
		lines := m.chatLines(hist.w)
		start := max(0, len(lines)-hist.h)
		for i, l := range lines[start:] {
			y := hist.y + i
			if l.bg != nil {
				for x := hist.x - 1; x < hist.x+hist.w+1; x++ {
					c.paint(x, y, *l.bg)
				}
			}
			x := c.text(hist.x, y, l.prefix, l.prefixFg, true)
			room := hist.x + hist.w - x
			if t := []rune(l.text); len(t) > room && room > 1 {
				l.text = string(t[:room-1]) + "…"
			}
			c.text(x, y, l.text, l.fg, l.bold)
		}
	}

	// input box
	ib := rect{in.x - 1, in.y + in.h - inputH, in.w + 2, inputH}
	ibc := colBorder
	if m.chat.focus {
		ibc = gTheme[0]
	}
	c.frame(ib, ibc)
	y := ib.y + 1
	x := c.text(ib.x+2, y, "› ", gTheme[0], true)
	avail := ib.w - 6
	switch {
	case m.pendingProposal() != nil && len(m.chat.input) == 0:
		x = c.text(x, y, "y", colAccent, true)
		x = c.text(x+1, y, "apply", colText, false)
		x = c.text(x+3, y, "n", colAccent, true)
		c.text(x+1, y, "discard   (or type to refine)", colText, false)
	case m.busy():
		x = c.text(x, y, string(spinner[m.chat.spin%len(spinner)])+" working", colDim, false)
		c.text(x+3, y, "esc stop", colDim, false)
	case len(m.chat.input) == 0:
		if m.chat.focus {
			c.set(x, y, '▏', colTitle, false)
			c.text(x+1, y, "ask for a change…   tab for ideas", colDim, false)
		} else {
			c.text(x, y, "press / to chat", colDim, false)
		}
	default:
		r := m.chat.input
		if len(r) > avail-1 {
			r = r[len(r)-(avail-1):]
		}
		x = c.text(x, y, string(r), colTitle, false)
		if m.chat.focus {
			c.set(x, y, '▏', colTitle, false)
		}
	}
}

// recolor redraws a pane's frame in col (used to flash changed panes).
func (c *canvas) recolor(r rect, col rgb) {
	x1, y1 := r.x+r.w-1, r.y+r.h-1
	for _, p := range [][2]int{{r.x, r.y}, {x1, r.y}, {r.x, y1}, {x1, y1}} {
		if cl := c.at(p[0], p[1]); cl != nil {
			cl.fg = col
		}
	}
	for x := r.x + 1; x < x1; x++ {
		for _, y := range []int{r.y, y1} {
			if cl := c.at(x, y); cl != nil && strings.ContainsRune("─╭╮╰╯", cl.ch) {
				cl.fg = col
			}
		}
	}
	for y := r.y + 1; y < y1; y++ {
		for _, x := range []int{r.x, x1} {
			if cl := c.at(x, y); cl != nil {
				cl.fg = col
			}
		}
	}
}
