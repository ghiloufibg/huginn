package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// xrayScreen draws the dependency tree of an object (key x): what it
// belongs to above it, what it owns and selects below it
// (docs/plan/M28-resource-browser.md §6.7). Rows are drawn as the request
// tree draws its own, with a cursor; enter opens the object.
type xrayScreen struct {
	ref     domain.ObjectRef
	tree    domain.TreeNode
	have    bool
	err     error
	loading bool
	seq     int

	rows           []xrayRow
	cursor, offset int
	height         int
}

type xrayRow struct {
	node   domain.TreeNode
	prefix string // the branch lines before the node
}

type xrayMsg struct {
	s    *xrayScreen
	seq  int
	tree domain.TreeNode
	err  error
}

func newXrayScreen(ref domain.ObjectRef) *xrayScreen {
	return &xrayScreen{ref: cleanRef(ref), loading: true}
}

func (s *xrayScreen) crumbs() []string {
	return []string{"services", s.ref.Kind.Name, s.ref.Name, "tree"}
}

func (s *xrayScreen) init(m *Model) tea.Cmd { return s.fetch(m) }

func (s *xrayScreen) close() { s.seq++ }

func (s *xrayScreen) fetch(m *Model) tea.Cmd {
	b, env, seq, ref := m.opts.Browse, domain.Env(m.env.Name), s.seq, s.ref
	return m.readCmd(func(ctx context.Context) tea.Msg {
		tree, err := b.Tree(ctx, env, ref)
		return xrayMsg{s: s, seq: seq, tree: tree, err: err}
	})
}

func (s *xrayScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case xrayMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		s.loading = false
		if msg.err != nil {
			s.err = msg.err
			return true, nil
		}
		s.err, s.tree, s.have = nil, msg.tree, true
		s.rows = flattenTree(msg.tree)
		for i, r := range s.rows { // the cursor starts on the object asked for
			if r.node.Ref.String() == s.ref.String() {
				s.cursor = i
			}
		}
		return true, nil
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelDown:
			s.move(3)
		case tea.MouseWheelUp:
			s.move(-3)
		}
		return true, nil
	case tea.KeyPressMsg:
		return s.key(m, msg)
	}
	return false, nil
}

func (s *xrayScreen) move(d int) { s.cursor = max(min(s.cursor+d, len(s.rows)-1), 0) }

func (s *xrayScreen) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	keys, key := m.opts.Keys, k.String()
	page := max(s.height-2, 1)
	switch {
	case keys.Is(key, ActDown):
		s.move(1)
	case keys.Is(key, ActUp):
		s.move(-1)
	case keys.Is(key, ActPageDown):
		s.move(page)
	case keys.Is(key, ActPageUp):
		s.move(-page)
	case keys.Is(key, ActTop):
		s.cursor = 0
	case keys.Is(key, ActBottom):
		s.cursor = max(len(s.rows)-1, 0)
	case keys.Is(key, ActOpen):
		if s.cursor < len(s.rows) {
			n := s.rows[s.cursor].node
			if n.Ref.Name == "" || n.Note == "no access" {
				m.flash("nothing to open here")
				return true, nil
			}
			return true, m.push(newObjectScreen(n.Ref))
		}
	case keys.Is(key, ActCopy):
		var b strings.Builder
		for _, r := range s.rows {
			b.WriteString(r.prefix + r.node.Ref.Kind.Kind + " " + r.node.Ref.Name + "\n")
		}
		return true, m.copyText(m.redactText(b.String()), "tree", "text")
	case keys.Is(key, ActRefresh):
		s.loading, s.err = !s.have, nil
		return true, s.fetch(m)
	default:
		return false, nil
	}
	return true, nil
}

// flattenTree lists the nodes in drawing order with the branch lines that
// lead to each. A virtual root (no name) is not drawn: its children are the
// tops.
func flattenTree(root domain.TreeNode) []xrayRow {
	var rows []xrayRow
	var walk func(n domain.TreeNode, prefix string, last, top bool)
	walk = func(n domain.TreeNode, prefix string, last, top bool) {
		branch, next := "", prefix
		if !top {
			if last {
				branch, next = "└ ", prefix+"  "
			} else {
				branch, next = "├ ", prefix+"│ "
			}
		}
		rows = append(rows, xrayRow{node: n, prefix: prefix + branch})
		for i, c := range n.Children {
			walk(c, next, i == len(n.Children)-1, false)
		}
	}
	if root.Ref.Name == "" {
		for _, c := range root.Children {
			walk(c, "", true, true)
		}
		return rows
	}
	walk(root, "", true, true)
	return rows
}

func (s *xrayScreen) view(m *Model, w, h int) string {
	s.height = h
	t := &m.opts.Theme
	what := "the tree of " + s.ref.Name
	switch {
	case s.loading && !s.have:
		return loadingBody(m, what, w, h)
	case s.err != nil && !s.have:
		return browseErrPanel(m, what, s.err, w, h)
	}
	s.cursor = max(min(s.cursor, len(s.rows)-1), 0)
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+h {
		s.offset = s.cursor - h + 1
	}
	s.offset = max(min(s.offset, len(s.rows)-h), 0)
	out := make([]string, 0, h)
	for i := s.offset; i < len(s.rows) && len(out) < h; i++ {
		r := s.rows[i]
		n := r.node
		kind := cleanText(n.Ref.Kind.Kind)
		name := cleanText(n.Ref.Name)
		focus := n.Ref.String() == s.ref.String()
		line := " " + t.Dim.Render(r.prefix) + t.healthStyle(n.Health).Render(healthMark(n.Health)) + " " + t.Dim.Render(kind) + " "
		plain := " " + r.prefix + healthMark(n.Health) + " " + kind + " " + name
		switch {
		case focus:
			line += t.Bold.Render(name) + t.Key.Render(" ◂")
			plain += " ◂"
		case n.Note == "no access":
			line += t.Dim.Render(name)
		default:
			line += name
		}
		if cleanText(n.Via) != "" {
			line += t.Dim.Render("  " + cleanText(n.Via))
			plain += "  " + cleanText(n.Via)
		}
		if cleanText(n.Note) != "" {
			line += t.Dim.Render("  (" + cleanText(n.Note) + ")")
			plain += "  (" + cleanText(n.Note) + ")"
		}
		text := ansi.Truncate(line, w, "…")
		pad := strings.Repeat(" ", max(w-textWidth(text), 0))
		if i == s.cursor {
			text = t.Selected.Render(ansi.Truncate(plain, w, "…") + strings.Repeat(" ", max(w-textWidth(ansi.Truncate(plain, w, "…")), 0)))
			pad = ""
		}
		out = append(out, text+pad)
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	return strings.Join(out, "\n")
}

func (s *xrayScreen) statusLeft(m *Model) string {
	bar := m.barStyle()
	t := &m.opts.Theme
	chip := m.chip("TREE")
	switch {
	case s.loading && !s.have:
		return chip + bar.Render("reading")
	case s.err != nil && !s.have:
		return chip + t.Bad.Inherit(bar).Render(errKind(s.err))
	}
	return chip + m.statusJoin(bar.Render(s.ref.Kind.Name+" "+s.ref.Name), bar.Render(plural(len(s.rows), "object")))
}

func (s *xrayScreen) hints(m *Model) []hint {
	return []hint{m.pair(ActDown, ActUp, "move"), m.h(ActOpen, "open"), m.h(ActCopy, "copy"), m.h(ActRefresh, "reload"), m.h(ActBack, "back"), m.h(ActHelp, "help")}
}

func (s *xrayScreen) prompt(*Model) string { return "" }
