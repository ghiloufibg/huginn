package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// objectScreen shows one object whole: its facts, links, conditions, labels,
// what it owns and the events about it, or its YAML (key p), in the style of
// the services preview and the log zoom (docs/plan/M28-resource-browser.md
// §6.2). The lines that lead somewhere (RELATED, OWNS) are opened with enter.
type objectScreen struct {
	ref     domain.ObjectRef
	ov      domain.ObjectView
	have    bool
	err     error
	loading bool
	seq     int
	yaml    bool

	cursor, offset int
	height         int
	placed         bool // the cursor was put on the first link once
	lines          []objLine
	built          struct {
		version, width int
		yaml           bool
	}
	version int
}

// objLine is one line of the object screen. link says where enter leads:
// a relation to follow or an object to open directly.
type objLine struct {
	text    string // styled
	plain   string // for copying
	section bool
	rel     *domain.Relation
	open    *domain.ObjectRef
}

type objectMsg struct {
	s    *objectScreen
	seq  int
	view domain.ObjectView
	err  error
}

func newObjectScreen(ref domain.ObjectRef) *objectScreen {
	return &objectScreen{ref: cleanRef(ref), loading: true}
}

func (s *objectScreen) crumbs() []string {
	name := s.ref.Name
	if s.ref.Kind.Name == "" {
		return []string{"services", name}
	}
	return []string{"services", s.ref.Kind.Name, name}
}

func (s *objectScreen) init(m *Model) tea.Cmd { return s.fetch(m) }

func (s *objectScreen) close() { s.seq++ }

func (s *objectScreen) fetch(m *Model) tea.Cmd {
	b, env, seq, ref := m.opts.Browse, domain.Env(m.env.Name), s.seq, s.ref
	return m.readCmd(func(ctx context.Context) tea.Msg {
		v, err := b.Open(ctx, env, ref)
		return objectMsg{s: s, seq: seq, view: v, err: err}
	})
}

func (s *objectScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case objectMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		s.loading = false
		if msg.err != nil {
			s.err = msg.err
			return true, nil
		}
		s.err, s.ov, s.have = nil, msg.view, true
		s.version++
		return true, nil
	case openTargetMsg:
		if msg.origin != screen(s) {
			return false, nil
		}
		return true, m.openTarget(msg)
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

func (s *objectScreen) move(delta int) {
	s.cursor = max(min(s.cursor+delta, len(s.lines)-1), 0)
}

func (s *objectScreen) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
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
		s.cursor = max(len(s.lines)-1, 0)
	case keys.Is(key, ActObjectYAML):
		s.yaml = !s.yaml
		s.cursor, s.offset = 0, 0
		if s.yaml {
			m.flash("YAML")
		} else {
			m.flash("detail")
		}
	case keys.Is(key, ActOpen):
		if s.cursor >= len(s.lines) || s.yaml {
			return true, nil
		}
		l := s.lines[s.cursor]
		switch {
		case l.open != nil:
			return true, m.push(newObjectScreen(*l.open))
		case l.rel != nil:
			return true, m.resolveCmd(s, s.ref, *l.rel)
		}
		m.flash("no link on this line")
	case keys.Is(key, ActXray):
		return true, m.push(newXrayScreen(s.ref))
	case keys.Is(key, ActCopy):
		return true, m.copyText(s.copyText(m), s.ref.Name, map[bool]string{true: "YAML", false: "detail"}[s.yaml])
	case keys.Is(key, ActRefresh):
		s.loading = !s.have
		s.err = nil
		return true, s.fetch(m)
	default:
		return false, nil
	}
	return true, nil
}

// copyText is the whole of what the screen shows, as text, redacted.
func (s *objectScreen) copyText(m *Model) string {
	if !s.have {
		return ""
	}
	if s.yaml {
		return m.redactText(s.ov.Object.YAML())
	}
	var b strings.Builder
	for _, l := range s.lines {
		b.WriteString(m.redactText(l.plain))
		b.WriteString("\n")
	}
	return b.String()
}

// build writes the lines of the detail or the YAML for a width.
func (s *objectScreen) build(m *Model, w int) {
	key := struct {
		version, width int
		yaml           bool
	}{s.version, w, s.yaml}
	if s.built == key && s.lines != nil {
		return
	}
	s.built = key
	t := &m.opts.Theme
	v := s.ov
	o := v.Object
	var lines []objLine
	if s.yaml {
		for _, l := range strings.Split(strings.TrimRight(o.YAML(), "\n"), "\n") {
			l = m.redactText(l)
			lines = append(lines, objLine{text: yamlLine(t, l), plain: l})
		}
		s.lines = lines
		return
	}
	add := func(plain string, styled string) { lines = append(lines, objLine{text: styled, plain: plain}) }
	section := func(title string) {
		lines = append(lines, objLine{text: sectionRule(t, t.TableHeader, title, w), plain: title, section: true})
	}
	health := domain.HealthUnknown
	for _, c := range o.Conditions {
		if c.Type == "Ready" || c.Type == "Available" {
			health = domain.StatusHealth(c.Status)
		}
	}
	head := " " + t.Bold.Render(cleanText(o.Ref.Name))
	add(cleanText(o.Ref.Name), head)
	facts := []string{cleanText(o.Kind)}
	if o.Ref.Namespace != "" {
		facts = append(facts, cleanText(o.Ref.Namespace))
	}
	facts = append(facts, "age "+sinceShort(m.opts.Now(), o.Created))
	if o.Deleting {
		facts = append(facts, "terminating")
	}
	factLine := " " + t.Dim.Render(strings.Join(facts, " · "))
	if health != domain.HealthUnknown {
		factLine += "  " + t.healthStyle(health).Render(healthMark(health)+" "+map[domain.Health]string{domain.HealthOK: "ready", domain.HealthWarn: "not ready", domain.HealthBad: "not ready"}[health])
	}
	add(strings.Join(facts, " · "), factLine)
	if len(v.Relations) > 0 || len(o.Owners) > 0 {
		section("RELATED")
		for i := range v.Relations {
			r := v.Relations[i]
			r.Label, r.Kind = cleanText(r.Label), cleanText(r.Kind)
			label := fmt.Sprintf(" %-18s ", r.Label)
			target := cleanText(r.Name)
			if r.Name == "" {
				target = selectorText(r)
			}
			if r.Namespace != "" {
				target = cleanText(r.Namespace) + "/" + target
			}
			lines = append(lines, objLine{
				text:  t.Dim.Render(label) + t.Key.Render(r.Kind+" ") + target,
				plain: strings.TrimSpace(label) + " " + r.Kind + " " + target, rel: &v.Relations[i],
			})
		}
	}
	if len(v.Children) > 0 {
		section("OWNS")
		for i := range v.Children {
			c := v.Children[i]
			lines = append(lines, objLine{
				text:  " " + t.Key.Render(c.Kind.Name+" ") + c.Name,
				plain: c.Kind.Name + " " + c.Name, open: &v.Children[i],
			})
		}
	}
	for _, sec := range domain.Describe(o) {
		section(sec.Title)
		for _, l := range sec.Lines {
			l = m.redactText(l)
			add(l, " "+l)
		}
	}
	if len(v.RoleRules) > 0 || v.RoleErr != nil {
		section("ROLE GRANTS")
		if v.RoleErr != nil {
			add("role: "+errKind(v.RoleErr), " "+t.Dim.Render("the role cannot be read: "+errKind(v.RoleErr)))
		}
		for _, l := range v.RoleRules {
			l = cleanText(m.redactText(l))
			add(l, " "+l)
		}
	}
	section("EVENTS")
	switch {
	case v.EventsErr != nil:
		add("events: "+errKind(v.EventsErr), " "+t.Dim.Render("events cannot be read: "+errKind(v.EventsErr)))
	case len(v.Events.Rows) == 0:
		add("no events", " "+t.Dim.Render("no events"))
	default:
		for _, r := range v.Events.Rows {
			age, typ, reason, msg := cleanText(cellOf(v.Events, r, "Last Seen")), cleanText(cellOf(v.Events, r, "Type")), cleanText(cellOf(v.Events, r, "Reason")), cleanText(cellOf(v.Events, r, "Message"))
			ts := t.Dim
			if strings.EqualFold(typ, "Warning") {
				ts = t.Warn
			}
			plain := fmt.Sprintf("%s  %s  %s  %s", age, typ, reason, msg)
			add(m.redactText(plain), " "+t.Dim.Render(fmt.Sprintf("%-6s ", age))+ts.Render(fmt.Sprintf("%-8s %s", typ, reason))+"  "+m.redactText(msg))
		}
	}
	s.lines = lines
	// The cursor starts on the first link: enter follows it, no key needed.
	if !s.placed && !s.yaml {
		s.placed = true
		for i, l := range lines {
			if l.rel != nil || l.open != nil {
				s.cursor = i
				break
			}
		}
	}
}

func cellOf(t domain.ResourceTable, r domain.ResourceRow, col string) string {
	if i := t.Column(col); i >= 0 && i < len(r.Cells) {
		return r.Cells[i]
	}
	return ""
}

func selectorText(r domain.Relation) string {
	switch {
	case r.OnNode != "":
		return "running on " + r.OnNode
	case len(r.Selector) > 0:
		parts := mapPairs(r.Selector)
		return "selected by " + strings.Join(parts, ",")
	}
	return ""
}

func mapPairs(m map[string]string) []string {
	var parts []string
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	slices.Sort(parts)
	return parts
}

// yamlLine colors the key of a YAML line.
func yamlLine(t *Theme, l string) string {
	trimmed := strings.TrimLeft(l, " -")
	i := strings.Index(trimmed, ":")
	if i <= 0 || strings.ContainsAny(trimmed[:i], " \"") {
		return " " + l
	}
	lead := l[:len(l)-len(trimmed)]
	return " " + lead + t.Info.Render(trimmed[:i+1]) + trimmed[i+1:]
}

func (s *objectScreen) viewName() string {
	return map[bool]string{true: "YAML", false: "DETAIL"}[s.yaml]
}

func (s *objectScreen) view(m *Model, w, h int) string {
	s.height = h
	t := &m.opts.Theme
	what := s.ref.Kind.Name + " " + s.ref.Name
	switch {
	case s.loading && !s.have:
		return loadingBody(m, what, w, h)
	case s.err != nil && !s.have:
		return browseErrPanel(m, what, s.err, w, h)
	}
	s.build(m, w)
	s.cursor = max(min(s.cursor, len(s.lines)-1), 0)
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+h {
		s.offset = s.cursor - h + 1
	}
	s.offset = max(min(s.offset, len(s.lines)-h), 0)
	out := make([]string, 0, h)
	for i := s.offset; i < len(s.lines) && len(out) < h; i++ {
		l := s.lines[i]
		text := ansi.Truncate(l.text, w, "…")
		pad := strings.Repeat(" ", max(w-textWidth(text), 0))
		if i == s.cursor {
			text = t.Selected.Render(ansi.Strip(text) + pad)
		} else {
			text += pad
		}
		out = append(out, text)
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	return strings.Join(out, "\n")
}

func (s *objectScreen) statusLeft(m *Model) string {
	bar := m.barStyle()
	t := &m.opts.Theme
	chip := m.chip(s.viewName())
	switch {
	case s.loading && !s.have:
		return chip + bar.Render("reading")
	case s.err != nil && !s.have:
		return chip + t.Bad.Inherit(bar).Render(errKind(s.err))
	}
	parts := []string{bar.Render(s.ref.Kind.Name + " " + s.ref.Name)}
	if n := len(s.ov.Relations); n > 0 && !s.yaml {
		parts = append(parts, bar.Render(fmt.Sprintf("%d links", n)))
	}
	if s.err != nil {
		parts = append(parts, t.Bad.Inherit(bar).Render("stale: "+errKind(s.err)))
	}
	return chip + m.statusJoin(parts...)
}

func (s *objectScreen) hints(m *Model) []hint {
	hs := []hint{m.pair(ActDown, ActUp, "move")}
	if !s.yaml {
		hs = append(hs, m.h(ActOpen, "follow link"))
	}
	return append(hs, m.h(ActObjectYAML, "yaml/detail"), m.h(ActXray, "tree"), m.h(ActCopy, "copy"), m.h(ActRefresh, "reload"), m.h(ActBack, "back"), m.h(ActHelp, "help"))
}

func (s *objectScreen) prompt(*Model) string { return "" }
