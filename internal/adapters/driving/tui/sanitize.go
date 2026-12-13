package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// sanitizeScreen is the configuration report (key Z): findings about
// settings that are probably mistakes, by severity
// (docs/plan/M28-resource-browser.md §6.9). It is a snapshot taken when the
// screen opens and on reload, never a background job, and it is advice.
type sanitizeScreen struct {
	report  domain.Report
	have    bool
	err     error
	loading bool
	seq     int

	tbl     table
	filter  lineEdit
	editing bool
	height  int
}

type reportMsg struct {
	s      *sanitizeScreen
	seq    int
	report domain.Report
	err    error
}

func newSanitizeScreen() *sanitizeScreen { return &sanitizeScreen{loading: true} }

func (s *sanitizeScreen) crumbs() []string { return []string{"services", "report"} }

func (s *sanitizeScreen) init(m *Model) tea.Cmd { return s.fetch(m) }

func (s *sanitizeScreen) close() { s.seq++ }

func (s *sanitizeScreen) fetch(m *Model) tea.Cmd {
	b, env, seq := m.opts.Browse, domain.Env(m.env.Name), s.seq
	return m.readCmd(func(ctx context.Context) tea.Msg {
		r, err := b.Report(ctx, env)
		return reportMsg{s: s, seq: seq, report: r, err: err}
	})
}

func (s *sanitizeScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case reportMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		s.loading = false
		if msg.err != nil {
			s.err = msg.err
			return true, nil
		}
		s.err, s.report, s.have = nil, msg.report, true
		m.reportFindings, m.reportRun = len(msg.report.Findings), true
		return true, nil
	case tea.MouseWheelMsg:
		rows := s.rows()
		switch msg.Button {
		case tea.MouseWheelDown:
			s.tbl.cursor = min(s.tbl.cursor+3, len(rows)-1)
		case tea.MouseWheelUp:
			s.tbl.cursor = max(s.tbl.cursor-3, 0)
		}
		return true, nil
	case tea.KeyPressMsg:
		if s.editing {
			switch msg.String() {
			case "enter":
				s.editing = false
			case "esc":
				s.editing = false
				s.filter.Clear()
			default:
				s.filter.handle(msg)
			}
			return true, nil
		}
		return s.key(m, msg)
	}
	return false, nil
}

func (s *sanitizeScreen) paste(_ *Model, text string) (bool, tea.Cmd) {
	if !s.editing {
		return false, nil
	}
	s.filter.insert(text)
	return true, nil
}

// rows are the findings that match the filter, in the report's order.
func (s *sanitizeScreen) rows() []domain.Finding {
	q := strings.ToLower(s.filter.String())
	var out []domain.Finding
	for _, f := range s.report.Findings {
		if q == "" || strings.Contains(strings.ToLower(f.Rule+" "+f.Ref.Namespace+" "+f.Ref.Kind.Kind+" "+f.Ref.Name+" "+f.Message), q) {
			out = append(out, f)
		}
	}
	return out
}

func (s *sanitizeScreen) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	keys, key := m.opts.Keys, k.String()
	rows := s.rows()
	page := max(s.height-2, 1)
	move := func(d int) { s.tbl.cursor = max(min(s.tbl.cursor+d, len(rows)-1), 0) }
	switch {
	case keys.Is(key, ActDown):
		move(1)
	case keys.Is(key, ActUp):
		move(-1)
	case keys.Is(key, ActPageDown):
		move(page)
	case keys.Is(key, ActPageUp):
		move(-page)
	case keys.Is(key, ActTop):
		move(-len(rows))
	case keys.Is(key, ActBottom):
		move(len(rows))
	case keys.Is(key, ActOpen):
		if s.tbl.cursor < len(rows) {
			return true, m.push(newObjectScreen(rows[s.tbl.cursor].Ref))
		}
	case keys.Is(key, ActFilter):
		s.editing = true
	case keys.Is(key, ActCopy):
		if s.tbl.cursor < len(rows) {
			f := rows[s.tbl.cursor]
			return true, m.copyText(m.redactText(findingLine(f)), f.Rule, "text")
		}
	case keys.Is(key, ActRefresh):
		s.loading, s.err = !s.have, nil
		return true, s.fetch(m)
	case keys.Is(key, ActBack) && s.filter.String() != "":
		s.filter.Clear()
	default:
		return false, nil
	}
	return true, nil
}

func findingLine(f domain.Finding) string {
	where := f.Ref.Kind.Kind + "/" + f.Ref.Name
	if f.Ref.Namespace != "" {
		where = f.Ref.Namespace + "/" + where
	}
	return fmt.Sprintf("%s %s %s: %s", f.Rule, f.Severity, where, f.Message)
}

func severityMark(s domain.LintSeverity) string {
	switch s {
	case domain.LintError:
		return "✗"
	case domain.LintWarn:
		return "▲"
	}
	return "○"
}

func (t *Theme) severityStyle(s domain.LintSeverity) lipgloss.Style {
	switch s {
	case domain.LintError:
		return t.Bad
	case domain.LintWarn:
		return t.Warn
	}
	return t.Dim.Bold(true)
}

func (s *sanitizeScreen) view(m *Model, w, h int) string {
	s.height = h
	t := &m.opts.Theme
	switch {
	case s.loading && !s.have:
		return centered(t.Key.Render(m.spinner())+t.Dim.Render(" checking the configuration of "+m.env.Name), w, h)
	case s.err != nil && !s.have:
		return browseErrPanel(m, "the objects for the report", s.err, w, h)
	}
	rows := s.rows()
	s.tbl.cols = []column{
		{title: "", width: 1},
		{title: "RULE", width: 8},
		{title: "NAMESPACE", width: 12, drop: 3},
		{title: "OBJECT", width: 24, flex: true},
		{title: "FINDING", width: 20, fill: true},
	}
	if len(rows) == 0 {
		msg := "nothing to report in " + m.env.Name
		if s.filter.String() != "" {
			msg = fmt.Sprintf("no finding matches %q", s.filter.String())
		}
		return s.tbl.headLine(s.tbl.layout(w, 0), w, t) + "\n" + centered(t.Dim.Render(msg), w, h-1)
	}
	s.tbl.cursor = max(min(s.tbl.cursor, len(rows)-1), 0)
	titles, styles := map[int]string{}, map[int]lipgloss.Style{}
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && rows[j].Severity == rows[i].Severity {
			j++
		}
		titles[i] = strings.ToUpper(rows[i].Severity.String()) + " " + fmt.Sprint(j-i)
		styles[i] = t.severityStyle(rows[i].Severity).Bold(true)
		i = j
	}
	s.tbl.titles, s.tbl.titleStyles = titles, styles
	flex := 0
	for _, f := range rows {
		flex = max(flex, len(f.Ref.Kind.Kind)+1+len(f.Ref.Name))
	}
	get := func(i int) []cell {
		f := rows[i]
		return []cell{
			{text: severityMark(f.Severity), style: t.severityStyle(f.Severity)},
			{text: f.Rule, style: t.Dim},
			{text: cleanText(f.Ref.Namespace), style: t.Dim},
			{text: cleanText(f.Ref.Kind.Kind + "/" + f.Ref.Name)},
			{text: cleanText(m.redactText(f.Message))},
		}
	}
	return s.tbl.render(len(rows), get, flex, w, h, t)
}

func (s *sanitizeScreen) statusLeft(m *Model) string {
	bar := m.barStyle()
	t := &m.opts.Theme
	chip := m.chip("REPORT")
	switch {
	case s.loading && !s.have:
		return chip + bar.Render("reading")
	case s.err != nil && !s.have:
		return chip + t.Bad.Inherit(bar).Render(errKind(s.err))
	}
	r := s.report
	ns := map[string]bool{}
	for _, f := range r.Findings {
		ns[f.Ref.Namespace] = true
	}
	parts := []string{bar.Render(fmt.Sprintf("%s in %s · %d rules", plural(len(r.Findings), "finding"), plural(len(ns), "namespace"), r.Rules))}
	if r.Excluded > 0 {
		parts = append(parts, bar.Render(fmt.Sprintf("%d excluded by browse.yaml", r.Excluded)))
	}
	if len(r.Unread) > 0 {
		var kinds []string
		for k, err := range r.Unread {
			kinds = append(kinds, cleanText(k)+": "+errKind(err))
		}
		sort.Strings(kinds)
		parts = append(parts, t.Warn.Inherit(bar).Render("not read: "+strings.Join(kinds, ", ")))
	}
	if f := s.filter.String(); f != "" {
		parts = append(parts, bar.Render("filter "+f))
	}
	return chip + m.statusJoin(parts...)
}

func (s *sanitizeScreen) hints(m *Model) []hint {
	if s.editing {
		return []hint{{"enter", "keep"}, {"esc", "clear"}, {"ctrl+u", "erase"}}
	}
	return []hint{m.h(ActOpen, "open"), m.h(ActFilter, "filter"), m.h(ActCopy, "copy"), m.h(ActRefresh, "run again"), m.h(ActBack, "back"), m.h(ActHelp, "help")}
}

func (s *sanitizeScreen) prompt(m *Model) string {
	if !s.editing && s.filter.String() == "" {
		return ""
	}
	t := &m.opts.Theme
	text := " " + s.filter.String()
	if s.editing {
		text += "_"
	}
	return t.Prompt.Render("/") + t.Bold.Inherit(t.Status).Render(text)
}
