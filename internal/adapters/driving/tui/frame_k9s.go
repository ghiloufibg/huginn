package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The k9s layout (docs/plan/M27-frame-layouts.md §2): a block of facts on
// top, the keys of the screen in columns beside them, a bordered body with its
// title, and one bar below. It shows only what Huginn already knows.

// k9sTopBlock is the k9sTop rows above the body: the facts on the left, the
// keys in a box in the middle, a small column on the right when there is room.
func (m *Model) k9sTopBlock() []string {
	t := &m.opts.Theme
	w := m.width
	facts := m.k9sFacts()
	factW := 0
	for _, f := range facts {
		factW = max(factW, lipgloss.Width(f))
	}
	factW = min(factW+2, max(w/3, 24))
	rightW := 0
	if w >= k9sMarkMinW {
		rightW = 14
	}
	boxW := min(w-factW-rightW-2, k9sBoxMaxW)
	box := m.hintBox(boxW)
	var right []string
	if rightW > 0 {
		right = []string{
			" " + t.Brand.Render(" huginn "), " " + t.Dim.Render("read only"), " " + t.Dim.Render(m.opts.Version), "", "", "",
		}
	}
	rows := make([]string, k9sTop)
	for i := range rows {
		left := ""
		if i < len(facts) {
			left = facts[i]
		}
		line := fitBlock(" "+left, factW, 1) + " "
		line += fitBlock(box[i], boxW, 1)
		// the right column sits at the right edge, whatever the box's width
		line = fitBlock(line, w-rightW, 1)
		if rightW > 0 {
			line += fitBlock(right[i], rightW, 1)
		}
		rows[i] = fitBlock(line, w, 1)
	}
	return rows
}

// k9sFacts are the labelled facts: six rows.
func (m *Model) k9sFacts() []string {
	t, e := &m.opts.Theme, m.env
	label := func(s string) string { return t.Dim.Render(padRight(s, 12)) }
	tag, chip := t.EnvTag, ""
	if e.Production {
		tag, chip = t.EnvTagProd, "  "+t.ChipProd.Render("PRODUCTION")
	}
	where := e.Context
	if where == "" {
		where = "current context"
	}
	ns := strings.Join(e.Namespaces, ", ")
	if ns == "" {
		ns = "all"
	}
	state := m.connection(lipgloss.NewStyle(), true)
	if m.note != "" && m.flashText == "" {
		state += t.Dim.Render("  · " + m.note)
	}
	if m.flashText != "" {
		state = t.Prompt.Render(m.flashText)
	}
	return []string{
		label("Env:") + tag.Render(strings.ToUpper(e.Name)) + chip,
		label("Context:") + where,
		label("Namespaces:") + ns,
		label("Source:") + m.opts.Source,
		label("State:") + state,
		label("Version:") + m.opts.Version,
	}
}

// hintBox draws the keys of the current screen (the ones the key bar would
// show) in columns, filled downwards then across, in a box of k9sTop rows. The
// help hint always stays.
func (m *Model) hintBox(w int) []string {
	t, bs := &m.opts.Theme, m.borderStyle()
	rows := k9sTop - 2
	items := m.keyBarItems()
	inner := max(w-2, 1)
	render := func(h hint) string { return t.Key.Render(h.key) + " " + t.Dim.Render(h.what) }
	// Column width: the widest hint, bounded so that at least two columns fit.
	colW := 0
	for _, h := range items {
		colW = max(colW, lipgloss.Width(render(h)))
	}
	colW = min(colW+2, max(inner/2, 12))
	cols := max(inner/colW, 1)
	if capacity := rows * cols; len(items) > capacity {
		var help *hint
		if n := len(items); n > 0 && items[n-1].what == "help" {
			last := items[n-1]
			help = &last
		}
		keep := capacity
		if help != nil {
			keep--
		}
		items = items[:keep]
		if help != nil {
			items = append(items, *help)
		}
	}
	grid := make([][]string, rows)
	for i, h := range items {
		r, c := i%rows, i/rows
		for len(grid[r]) <= c {
			grid[r] = append(grid[r], "")
		}
		grid[r][c] = render(h)
	}
	out := make([]string, 0, k9sTop)
	title := " keys "
	out = append(out, bs.Render("┌"+title)+bs.Render(strings.Repeat("─", max(w-2-len(title), 0))+"┐"))
	for r := range rows {
		var b strings.Builder
		for _, cell := range grid[r] {
			text := ansi.Truncate(cell, colW-1, "…")
			b.WriteString(text + strings.Repeat(" ", max(colW-lipgloss.Width(text), 0)))
		}
		out = append(out, bs.Render("│")+fitBlock(" "+b.String(), inner, 1)+bs.Render("│"))
	}
	return append(out, bs.Render("└"+strings.Repeat("─", max(w-2, 0))+"┘"))
}

// k9sBottom is the one bar under the body: the production chip, a
// confirmation, the path, what the screen says about itself, and on the right
// the connection. It uses the status bar's style (the screens write their
// text for it).
func (m *Model) k9sBottom() string {
	t := &m.opts.Theme
	bar := t.Status
	left := ""
	if m.env.Production {
		bar = t.StatusProd
		left = t.ChipProd.Render("PRODUCTION") + bar.Render(" ")
	}
	if m.flashText != "" {
		left += t.Prompt.Render(m.flashText) + bar.Render(" ")
	}
	crumbs := m.top().crumbs()
	left += t.Crumb.Inherit(bar).Render(strings.Join(crumbs[:len(crumbs)-1], " › "))
	if len(crumbs) > 1 {
		left += t.Crumb.Inherit(bar).Render(" › ")
	}
	left += t.CrumbCurrent.Inherit(bar).Render(crumbs[len(crumbs)-1]) + bar.Render("  ")
	left += m.top().statusLeft(m)
	if m.note != "" && m.flashText == "" {
		left += bar.Render("  ·  ") + t.Dim.Inherit(bar).Render(m.note)
	}
	right := bar.Render("  ") + m.connection(bar, true) + bar.Render(" ")
	if lipgloss.Width(right) > m.width/2 {
		right = ""
	}
	return fill(bar, left, right, m.width)
}

// frameTitle names the services screen in a bordered body.
func (s *servicesScreen) frameTitle(m *Model) (string, string, int) {
	return "services", strings.Join(m.env.Namespaces, ","), len(s.rows(m))
}

func (s *servicesScreen) filterText() string { return s.filter.String() }

// frameTitle names a list of objects in a bordered body.
func (s *browseScreen) frameTitle(m *Model) (string, string, int) {
	name := s.kind.Name
	if s.target != nil {
		name = s.target.Title
	}
	rows, _ := s.visible(m)
	return name, strings.Join(m.env.Namespaces, ","), len(rows)
}

func (s *browseScreen) filterText() string { return s.filter.String() }
