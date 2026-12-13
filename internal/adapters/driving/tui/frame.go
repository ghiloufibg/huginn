package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// frameKind is how the screen is laid out around the body a screen draws
// (docs/plan/M27-frame-layouts.md, D-099, D-102). A screen never knows it: it
// is given a w×h body and draws into it, whatever surrounds it.
type frameKind int

const (
	// frameClassic is the header on top, then the body, the status bar and
	// the key bar: three to four rows of chrome.
	frameClassic frameKind = iota
	// frameDense is one bar on top (the header and the status bar merged),
	// then the body: one row of chrome, no key bar.
	frameDense
	// frameK9s is an information block on top (facts, the keys in columns),
	// a bordered body with its title, and one bar below: nine rows and two
	// columns of chrome; it needs a terminal of k9sMinW×k9sMinH.
	frameK9s
	// frameBoxed is the classic bars around a bordered, titled body: two
	// rows and two columns more than classic.
	frameBoxed
	frameKinds // how many there are
)

// The terminal sizes below which a layout falls back to classic (the setting
// is kept: a larger terminal brings the layout back).
const (
	k9sMinW, k9sMinH     = 100, 30
	boxedMinW, boxedMinH = 40, 12
	// k9sTop is the rows of the information block.
	k9sTop = 6
	// k9sMarkMinW is the width from which the block shows its right column.
	k9sMarkMinW = 130
	// k9sBoxMaxW bounds the box of keys: a wider terminal gets more room for the
	// facts and the right column, not a longer box.
	k9sBoxMaxW = 72
)

// ParseFrame converts the configured layout ("classic", "dense", "k9s",
// "boxed").
func ParseFrame(s string) (frameKind, error) {
	switch s {
	case "", "classic":
		return frameClassic, nil
	case "dense":
		return frameDense, nil
	case "k9s":
		return frameK9s, nil
	case "boxed":
		return frameBoxed, nil
	}
	return 0, fmt.Errorf("unknown layout %q (classic, dense, k9s, boxed)", s)
}

func (f frameKind) String() string { return [...]string{"classic", "dense", "k9s", "boxed"}[f] }

// effective is the layout actually drawn at a size: a layout that does not
// fit gives way to classic.
func (f frameKind) effective(w, h int) frameKind {
	switch {
	case f == frameK9s && (w < k9sMinW || h < k9sMinH):
		return frameClassic
	case f == frameBoxed && (w < boxedMinW || h < boxedMinH):
		return frameClassic
	}
	return f
}

// cycleFrame switches to the next layout for the rest of the session. It
// never writes ui.yaml: the folder is only read.
func (m *Model) cycleFrame() {
	m.framing = (m.framing + 1) % frameKinds
	text := "layout " + m.framing.String()
	if m.framing.effective(m.width, m.height) != m.framing {
		text += " (too small: classic until the terminal is larger)"
	}
	m.flash(text)
}

// frameGeom is what a layout leaves to the body and what surrounds it.
type frameGeom struct {
	kind         frameKind
	bodyX, bodyY int      // the screen cell of the body's first cell: where a mouse click is read from
	bodyW, bodyH int      // the cells the screen is given
	keyBar       []string // the key bar lines of the layouts that have one
}

// planFrame decides the geometry from the terminal size and whether a
// prompt line is open. It draws nothing.
func (m *Model) planFrame(prompt bool) frameGeom {
	kind := m.framing.effective(m.width, m.height)
	g := frameGeom{kind: kind, bodyY: 1, bodyW: m.width}
	line := 0
	if prompt {
		line = 1
	}
	switch kind {
	case frameDense:
		g.bodyH = m.height - 1 - line
	case frameK9s:
		g.bodyX, g.bodyW = 1, m.width-2
		g.bodyY = k9sTop + 1
		g.bodyH = m.height - k9sTop - 2 - 1 - line
	case frameBoxed:
		g.keyBar = m.keyBarLines()
		g.bodyX, g.bodyW = 1, m.width-2
		g.bodyY = 2
		g.bodyH = m.height - 2 - 2 - len(g.keyBar) - line
		if g.bodyH < 1 {
			g.bodyH, g.keyBar = g.bodyH+len(g.keyBar), nil
		}
	default:
		g.keyBar = m.keyBarLines()
		g.bodyH = m.height - 2 - len(g.keyBar) - line
		if g.bodyH < 1 {
			g.keyBar, g.bodyH = nil, g.bodyH+len(g.keyBar)
		}
	}
	return g
}

// composeFrame puts the bars around the body (already exactly bodyW×bodyH)
// and the prompt line, when one is open.
func (m *Model) composeFrame(g frameGeom, body, prompt string) string {
	t := &m.opts.Theme
	var parts []string
	promptLine := func() {
		if prompt != "" {
			parts = append(parts, fill(t.Status, prompt, "", m.width))
		}
	}
	switch g.kind {
	case frameDense:
		parts = append(parts, m.denseBar(), t.Body.Render(body))
		promptLine()
		return strings.Join(parts, "\n")
	case frameK9s:
		parts = append(parts, m.k9sTopBlock()...)
		parts = append(parts, m.bordered(body, g.bodyW)...)
		promptLine()
		parts = append(parts, m.k9sBottom())
		return strings.Join(parts, "\n")
	case frameBoxed:
		parts = append(parts, m.header())
		parts = append(parts, m.bordered(body, g.bodyW)...)
		promptLine()
		parts = append(parts, m.statusBar())
		return strings.Join(append(parts, g.keyBar...), "\n")
	}
	parts = []string{m.header(), t.Body.Render(body)}
	promptLine()
	parts = append(parts, m.statusBar())
	return strings.Join(append(parts, g.keyBar...), "\n")
}

// rebaseMouse puts the position of a mouse message in the body's own cells
// as the classic layout has them (body at column 0, row 1), which is what
// the screens read, and reports whether it fell on the body. The classic and
// dense layouts need no translation.
func (m *Model) rebaseMouse(msg tea.Msg) (tea.Msg, bool) {
	g := m.planFrame(m.top().prompt(m) != "")
	dx, dy := g.bodyX, g.bodyY-1
	if dx == 0 && dy == 0 {
		return msg, true
	}
	move := func(ev tea.Mouse) (tea.Mouse, bool) {
		ev.X -= dx
		ev.Y -= dy
		return ev, ev.X >= 0 && ev.X < g.bodyW && ev.Y >= 1 && ev.Y <= g.bodyH
	}
	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		mo, ok := move(tea.Mouse(ev))
		return tea.MouseClickMsg(mo), ok
	case tea.MouseMotionMsg:
		mo, ok := move(tea.Mouse(ev))
		return tea.MouseMotionMsg(mo), ok
	case tea.MouseReleaseMsg:
		mo, _ := move(tea.Mouse(ev))
		return tea.MouseReleaseMsg(mo), true // a release always ends a drag
	case tea.MouseWheelMsg:
		mo, ok := move(tea.Mouse(ev))
		return tea.MouseWheelMsg(mo), ok
	}
	return msg, true
}

// frameTitler is implemented by screens that name themselves in the border
// of a bordered body: name, what it is scoped to, and how many rows (-1:
// none to count).
type frameTitler interface {
	frameTitle(m *Model) (name, scope string, count int)
}

// frameTitleText is "name(scope)[count]".
func (m *Model) frameTitleText() string {
	var name, scope string
	count := -1
	if ft, ok := m.top().(frameTitler); ok {
		name, scope, count = ft.frameTitle(m)
	} else if c := m.top().crumbs(); len(c) > 0 {
		name = c[len(c)-1]
	}
	title := name
	if scope != "" {
		title += "(" + scope + ")"
	}
	if count >= 0 {
		title += fmt.Sprintf("[%d]", count)
	}
	if f, ok := m.top().(interface{ filterText() string }); ok && f.filterText() != "" {
		title += " /" + f.filterText()
	}
	return title
}

// borderStyle is the border's color: the rule's, and red in production, so
// that the frame itself says where you are.
func (m *Model) borderStyle() lipgloss.Style {
	if m.env.Production {
		return m.opts.Theme.Bad
	}
	return m.opts.Theme.Rule
}

// bordered draws the body inside a titled border: bodyW+2 cells wide.
func (m *Model) bordered(body string, bodyW int) []string {
	t, bs := &m.opts.Theme, m.borderStyle()
	title := " " + m.frameTitleText() + " "
	if tw := lipgloss.Width(title); tw > bodyW-2 {
		title = truncateTo(title, max(bodyW-2, 0))
	}
	left := (bodyW - lipgloss.Width(title)) / 2
	right := bodyW - lipgloss.Width(title) - left
	top := bs.Render("┌"+strings.Repeat("─", max(left, 0))) + t.Bold.Render(title) + bs.Render(strings.Repeat("─", max(right, 0))+"┐")
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines)+2)
	out = append(out, top)
	side := bs.Render("│")
	for _, l := range lines {
		out = append(out, side+t.Body.Render(l)+side)
	}
	return append(out, bs.Render("└"+strings.Repeat("─", bodyW)+"┘"))
}

// truncateTo cuts text to w cells with an ellipsis.
func truncateTo(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// denseBar is the one bar of the dense layout: the environment first (and
// the production chip, which never goes), then what the screen says about
// itself, then on the right the connection and the way to the help. It
// uses the status bar's style, not the header's: the screens write their
// status text for that background, and a red production header would put
// red words on red. Production stays unmistakable by its chip and tag.
func (m *Model) denseBar() string {
	t, e := &m.opts.Theme, m.env
	bar, tag := t.Status, t.EnvTag
	if e.Production {
		bar, tag = t.StatusProd, t.EnvTagProd
	}
	brand := bar.Render(" ")
	if m.width >= 100 {
		brand = t.Brand.Inherit(bar).Render(" huginn ")
	}
	left := brand + tag.Render(strings.ToUpper(e.Name)) + bar.Render(" ")
	if e.Production {
		left += t.ChipProd.Render("PRODUCTION") + bar.Render(" ")
	}
	// What must stay whatever the width: the environment, the production chip.
	room := m.width - lipgloss.Width(left)
	// A confirmation goes first so a narrow terminal never truncates it.
	if m.flashText != "" {
		left += t.Prompt.Render(m.flashText) + bar.Render(" ")
	}
	// The path only when the user is below the first screen: on it the
	// screen's own chip says where they are.
	if crumbs := m.top().crumbs(); len(crumbs) > 1 {
		left += t.Crumb.Inherit(bar).Render(strings.Join(crumbs[:len(crumbs)-1], " › ")+" › ") +
			t.CrumbCurrent.Inherit(bar).Render(crumbs[len(crumbs)-1]) + bar.Render("  ")
	}
	left += m.top().statusLeft(m)
	if m.note != "" && m.flashText == "" {
		left += bar.Render("  ·  ") + t.Dim.Inherit(bar).Render(m.note)
	}
	help := t.Key.Inherit(bar).Render(m.label(ActHelp)) + bar.Render(" help ")
	conn := m.connection(bar, true) + bar.Render("  ")
	right := conn + help
	if where := m.where(); where != "" && m.width >= 140 {
		right = t.Crumb.Inherit(bar).Render(where) + bar.Render("   ") + right
	}
	// The right side yields before the environment does: first the help, then
	// the connection state, then everything.
	for _, r := range []string{right, conn, ""} {
		if lipgloss.Width(r) <= room-1 {
			right = r
			break
		}
		right = ""
	}
	return fill(bar, left, right, m.width)
}

// where is the cluster context and the namespaces, as the header writes them.
func (m *Model) where() string {
	e := m.env
	w := e.Context
	if w == "" {
		w = "current context"
	}
	if len(e.Namespaces) > 0 {
		w += " / " + strings.Join(e.Namespaces, ",")
	}
	return w
}
