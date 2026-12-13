package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// The kind prompt (key :): type the name of a kind, a short name or a custom
// resource, complete it with tab, open its list with enter
// (docs/plan/M28-resource-browser.md §5). The kinds are the server's, read
// once per environment.

type kindsMsg struct {
	env   string
	kinds []domain.ResourceKind
	err   error
}

// pseudoKinds are words of the prompt that open a screen, not a list.
var pseudoKinds = []struct{ word, what string }{
	{"pulse", "overview of the environment"},
	{"report", "configuration report"},
}

// ensureKinds reads the kinds of the environment when they are not known.
func (m *Model) ensureKinds() tea.Cmd {
	if m.opts.Browse == nil || m.kindsLoading || (m.kindsEnv == m.env.Name && m.kinds != nil) {
		return nil
	}
	m.kindsLoading = true
	b, env := m.opts.Browse, m.env.Name
	return m.readCmd(func(ctx context.Context) tea.Msg {
		kinds, err := b.Kinds(ctx, domain.Env(env))
		return kindsMsg{env: env, kinds: kinds, err: err}
	})
}

// gotKinds stores the answer and opens the kind waited for, if any.
func (m *Model) gotKinds(msg kindsMsg) tea.Cmd {
	if msg.env != m.env.Name {
		return nil
	}
	m.kindsLoading = false
	m.kindsErr = msg.err
	if msg.err == nil {
		m.kinds, m.kindsEnv = msg.kinds, msg.env
	}
	if word := m.pendingKind; word != "" {
		m.pendingKind = ""
		if msg.err != nil {
			m.flash("cannot read the kinds: " + errKind(msg.err))
			return nil
		}
		return m.openKindNow(word)
	}
	return nil
}

// openKindCmd opens the list of the kind a word names, reading the kinds
// first when they are not known.
func (m *Model) openKindCmd(word string) tea.Cmd {
	if m.opts.Browse == nil {
		return nil
	}
	if strings.EqualFold(word, "pulse") || strings.EqualFold(word, "report") {
		return m.openKindNow(word)
	}
	if m.kindsEnv != m.env.Name || m.kinds == nil {
		m.pendingKind = word
		return m.ensureKinds()
	}
	return m.openKindNow(word)
}

// openKindNow opens the screen of a word, the kinds being known. A list
// opened from a list replaces it, so ":pods" then ":svc" is one step from the
// services, not two.
func (m *Model) openKindNow(word string) tea.Cmd {
	switch strings.ToLower(word) {
	case "pulse":
		return m.push(newPulseScreen())
	case "report":
		return m.push(newSanitizeScreen())
	}
	k, ok := domain.ResolveKind(m.kinds, word)
	if !ok {
		m.flash("no such kind: " + word)
		return nil
	}
	s := newBrowseScreen(k)
	if top, isList := m.top().(*browseScreen); isList && top.target == nil && len(m.stack) > 1 {
		top.close()
		m.stack[len(m.stack)-1] = s
		return s.init(m)
	}
	return m.push(s)
}

// kindPicker is the popup of the prompt.
type kindPicker struct {
	in     lineEdit
	cursor int
}

func newKindPicker() *kindPicker { return &kindPicker{} }

// suggestions are the entries shown for what is typed: kinds (and the words
// that open a screen) whose name starts with it.
type kindEntry struct {
	word, extra string
}

func (p *kindPicker) suggestions(m *Model) []kindEntry {
	typed := strings.TrimSpace(p.in.String())
	var out []kindEntry
	for _, ps := range pseudoKinds {
		if strings.HasPrefix(ps.word, strings.ToLower(typed)) {
			out = append(out, kindEntry{ps.word, ps.what})
		}
	}
	for _, k := range domain.Suggest(m.kinds, typed, 10) {
		extra := strings.Join(k.ShortNames, ", ")
		if k.Group != "" {
			if extra != "" {
				extra += " · "
			}
			extra += k.Group
		}
		if !k.Namespaced {
			if extra != "" {
				extra += " · "
			}
			extra += "cluster"
		}
		out = append(out, kindEntry{cleanText(k.Name), cleanText(extra)})
	}
	return out
}

func (p *kindPicker) update(m *Model, k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	sugg := p.suggestions(m)
	p.cursor = max(min(p.cursor, len(sugg)-1), 0)
	switch key {
	case "esc", "ctrl+c":
		m.popup = nil
	case "enter":
		m.popup = nil
		typed := strings.TrimSpace(p.in.String())
		if typed == "" {
			return nil
		}
		if _, ok := domain.ResolveKind(m.kinds, typed); ok || strings.EqualFold(typed, "pulse") || strings.EqualFold(typed, "report") {
			return m.openKindCmd(typed)
		}
		if len(sugg) > 0 {
			return m.openKindCmd(sugg[p.cursor].word)
		}
		if m.kinds == nil { // the kinds are not read yet: the word is tried when they come
			return m.openKindCmd(typed)
		}
		m.flash("no such kind: " + typed)
	case "tab":
		if len(sugg) > 0 {
			p.in.Clear()
			p.in.insert(sugg[p.cursor].word)
		}
	case "down", "ctrl+n": // letters are typed: only these move
		p.cursor = min(p.cursor+1, len(sugg)-1)
	case "up", "ctrl+p":
		p.cursor = max(p.cursor-1, 0)
	default:
		if p.in.handle(k) {
			p.cursor = 0
		}
	}
	return nil
}

func (p *kindPicker) view(m *Model) string {
	t := &m.opts.Theme
	var lines []string
	input := t.Prompt.Render(":") + " " + p.in.String() + t.Dim.Render("_")
	lines = append(lines, input, "")
	switch {
	case m.kindsLoading && m.kinds == nil:
		lines = append(lines, t.Dim.Render("reading the kinds of "+m.env.Name+"…"))
	case m.kindsErr != nil && m.kinds == nil:
		lines = append(lines, t.Bad.Render("cannot read the kinds: "+errKind(m.kindsErr)))
	default:
		sugg := p.suggestions(m)
		p.cursor = max(min(p.cursor, len(sugg)-1), 0)
		width := 0
		for _, e := range sugg {
			width = max(width, len(e.word))
		}
		for i, e := range sugg {
			line := " " + e.word + strings.Repeat(" ", width-len(e.word)+2)
			if i == p.cursor {
				lines = append(lines, t.Selected.Render(line+e.extra+" "))
				continue
			}
			lines = append(lines, line+t.Dim.Render(e.extra))
		}
		if len(sugg) == 0 {
			lines = append(lines, t.Dim.Render("no such kind"))
		}
	}
	help := t.Key.Render(m.label(ActOpen)) + t.Dim.Render(" open  ") + t.Key.Render("tab") + t.Dim.Render(" complete  ") + t.Key.Render(m.label(ActBack)) + t.Dim.Render(" cancel")
	return t.Popup.Render(strings.Join(append([]string{t.PopupTitle.Render("Resource kind"), ""}, append(lines, "", help)...), "\n"))
}

func (p *kindPicker) hints(m *Model) []hint {
	return []hint{m.h(ActOpen, "open"), {"tab", "complete"}, {"↓/↑", "move"}, m.h(ActBack, "cancel")}
}
