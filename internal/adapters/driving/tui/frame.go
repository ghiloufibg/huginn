package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// frameKind is how the screen is laid out around the body a screen draws
// (docs/plan/M27-frame-layouts.md, D-099). A screen never knows it: it is
// given a w×h body and draws into it, whatever surrounds it.
type frameKind int

const (
	// frameClassic is the header on top, then the body, the status bar and
	// the key bar: three to four rows of chrome.
	frameClassic frameKind = iota
	// frameDense is one bar on top (the header and the status bar merged),
	// then the body: one row of chrome, no key bar.
	frameDense
	frameKinds // how many there are
)

// ParseFrame converts the configured layout ("classic", "dense").
func ParseFrame(s string) (frameKind, error) {
	switch s {
	case "", "classic":
		return frameClassic, nil
	case "dense":
		return frameDense, nil
	}
	return 0, fmt.Errorf("unknown layout %q (classic, dense)", s)
}

func (f frameKind) String() string { return [...]string{"classic", "dense"}[f] }

// cycleFrame switches to the next layout for the rest of the session. It
// never writes ui.yaml: the folder is only read.
func (m *Model) cycleFrame() {
	m.framing = (m.framing + 1) % frameKinds
	m.flash("layout " + m.framing.String())
}

// frameGeom is what a layout leaves to the body and what surrounds it.
type frameGeom struct {
	kind   frameKind
	bodyY  int      // the screen row of the body's first line: where a mouse click is read from
	bodyH  int      // the rows the screen is given (it is given the whole width)
	keyBar []string // the key bar lines of the classic layout
}

// planFrame decides the geometry from the terminal size and whether a
// prompt line is open. It draws nothing.
func (m *Model) planFrame(prompt bool) frameGeom {
	g := frameGeom{kind: m.framing, bodyY: 1}
	switch m.framing {
	case frameDense:
		g.bodyH = m.height - 1
		if prompt {
			g.bodyH--
		}
	default:
		g.keyBar = m.keyBarLines()
		g.bodyH = m.height - 2 - len(g.keyBar)
		if prompt {
			g.bodyH--
		}
		if g.bodyH < 1 {
			g.keyBar, g.bodyH = nil, g.bodyH+len(g.keyBar)
		}
	}
	return g
}

// composeFrame puts the bars around the body (already exactly width×bodyH)
// and the prompt line, when one is open.
func (m *Model) composeFrame(g frameGeom, body, prompt string) string {
	t := &m.opts.Theme
	if g.kind == frameDense {
		parts := []string{m.denseBar(), t.Body.Render(body)}
		if prompt != "" {
			parts = append(parts, fill(t.Status, prompt, "", m.width))
		}
		return strings.Join(parts, "\n")
	}
	parts := []string{m.header(), t.Body.Render(body)}
	if prompt != "" {
		parts = append(parts, fill(t.Status, prompt, "", m.width))
	}
	parts = append(parts, m.statusBar())
	return strings.Join(append(parts, g.keyBar...), "\n")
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
