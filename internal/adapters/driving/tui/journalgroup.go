package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// The journal's second view (M26 phase 2, D-094): the calls grouped by endpoint, one row per verb and route, with
// how they went. It answers "what is this API doing" before "what happened to this request"; enter on a row goes
// back to the calls of that endpoint.

type groupSort int

const (
	groupByCalls groupSort = iota
	groupByP95
	groupByFailures
	groupByRoute
)

func (g groupSort) String() string {
	return [...]string{"calls", "p95", "failures", "route"}[g]
}

// sortGroups orders the endpoints by the chosen key and keeps the cursor on its endpoint.
func (s *journalScreen) sortGroups() {
	switch s.gSort {
	case groupByP95:
		slices.SortStableFunc(s.eps, func(a, b *domain.Endpoint) int { return int(b.P95 - a.P95) })
	case groupByFailures:
		slices.SortStableFunc(s.eps, func(a, b *domain.Endpoint) int { return b.Failed - a.Failed })
	case groupByRoute:
		slices.SortStableFunc(s.eps, func(a, b *domain.Endpoint) int { return strings.Compare(a.Key(), b.Key()) })
	}
	if i := slices.IndexFunc(s.eps, func(e *domain.Endpoint) bool { return e.Key() == s.gKey }); i >= 0 {
		s.gCursor = i
	}
	s.gCursor = min(max(s.gCursor, 0), max(len(s.eps)-1, 0))
	if len(s.eps) > 0 {
		s.gKey = s.eps[s.gCursor].Key()
	}
}

func (s *journalScreen) gMove(to int) {
	s.gCursor = min(max(to, 0), max(len(s.eps)-1, 0))
	if len(s.eps) > 0 {
		s.gKey = s.eps[s.gCursor].Key()
	}
}

// groupKey handles the keys that mean something else in the grouped view; the others fall through to the journal's.
func (s *journalScreen) groupKey(m *Model, key string) (bool, tea.Cmd) {
	keys := m.opts.Keys
	switch {
	case keys.Is(key, ActDown):
		s.gMove(s.gCursor + 1)
	case keys.Is(key, ActUp):
		s.gMove(s.gCursor - 1)
	case keys.Is(key, ActPageDown):
		s.gMove(s.gCursor + max(s.height-3, 1))
	case keys.Is(key, ActPageUp):
		s.gMove(s.gCursor - max(s.height-3, 1))
	case keys.Is(key, ActTop):
		s.gMove(0)
	case keys.Is(key, ActBottom):
		s.gMove(len(s.eps) - 1)
	case keys.Is(key, ActSort):
		s.gSort = (s.gSort + 1) % 4
		s.sortGroups()
		m.flash("endpoints sorted by " + s.gSort.String())
	case keys.Is(key, ActOpen):
		if len(s.eps) == 0 {
			return true, nil
		}
		s.endpoint = s.eps[s.gCursor].Key()
		s.grouped, s.atEnd = false, true
		s.refilter()
		m.flash("the calls of " + s.endpoint + ": esc shows them all")
	case keys.Is(key, ActGroup), keys.Is(key, ActBack):
		s.grouped = false
		s.refilter()
	case keys.Is(key, ActCopy):
		return true, s.copyGroup(m)
	case keys.Is(key, ActCopyRaw), keys.Is(key, ActCorrelationFromLine), keys.Is(key, ActOrder):
		m.flash("these act on one call: enter on an endpoint shows its calls")
	default:
		return false, nil
	}
	return true, nil
}

// groupLine is an endpoint as one line of text.
func groupLine(e *domain.Endpoint) string {
	took := ""
	if e.HaveTook {
		took = fmt.Sprintf("p50 %s p95 %s", fmtTook(e.P50), fmtTook(e.P95))
	}
	return strings.TrimRight(fmt.Sprintf("%s %s  %d calls  2xx %d 3xx %d 4xx %d 5xx %d no reply %d  %s",
		e.Method, e.Route, len(e.Calls), e.Class[0], e.Class[1], e.Class[2], e.Class[3], e.NoReply, took), " ")
}

func (s *journalScreen) copyGroup(m *Model) tea.Cmd {
	if len(s.eps) == 0 {
		return nil
	}
	return m.copyText(cleanCopy(m.opts.Redactor.Redact(groupLine(s.eps[s.gCursor]))), "endpoint", "as shown")
}

type groupGeom struct {
	w, route  int
	showLast  bool
	lastWidth int
}

func newGroupGeom(w int) groupGeom {
	g := groupGeom{w: w, showLast: w >= 110, lastWidth: 20}
	used := 1 + verbBadgeWidth() + 2 + 2 + 6 + 4*6 + 2 + 8 + 1 + 8
	if g.showLast {
		used += 2 + g.lastWidth
	}
	g.route = max(w-used, 8)
	return g
}

func (s *journalScreen) groupHeader(t *Theme, g groupGeom) string {
	h := " " + padCells("VERB", verbBadgeWidth()) + "  " + padCells("ROUTE", g.route) + "  " + fmt.Sprintf("%6s", "CALLS") +
		fmt.Sprintf(" %5s %5s %5s %5s", "2xx", "3xx", "4xx", "5xx") + "  " + fmt.Sprintf("%8s %8s", "P50", "P95")
	if g.showLast {
		h += "  " + padCells("LAST FAILURE", g.lastWidth)
	}
	return t.TableHeader.Render(padCells(h, g.w))
}

// count draws a class count: dim when zero, in the class's color when not.
func (s *journalScreen) count(t *Theme, n int, style func(...string) string) string {
	cell := fmt.Sprintf("%5d", n)
	if n == 0 {
		return t.Dim.Render(cell)
	}
	return style(cell)
}

func (s *journalScreen) groupRow(m *Model, g groupGeom, e *domain.Endpoint, sel bool) string {
	t := &m.opts.Theme
	txt := func(str string) string {
		if sel {
			return t.Selected.Render(str)
		}
		return str
	}
	sep := txt("  ")
	route := m.opts.Redactor.Redact(domain.EscapeControls(e.Route))
	if textWidth(route) > g.route {
		route = ansi.Truncate(route, g.route-1, "") + "…"
	}
	took := t.Dim.Render(fmt.Sprintf("%8s %8s", "—", "—"))
	if e.HaveTook {
		took = fmt.Sprintf("%8s %8s", fmtTook(e.P50), fmtTook(e.P95))
	}
	warn, bad := t.Warn.Render, t.Bad.Render
	classes := " " + s.count(t, e.Class[0], func(a ...string) string { return strings.Join(a, "") }) + " " + s.count(t, e.Class[1], func(a ...string) string { return strings.Join(a, "") }) +
		" " + s.count(t, e.Class[2], warn) + " " + s.count(t, e.Class[3], bad)
	calls := fmt.Sprintf("%6d", len(e.Calls))
	if e.NoReply > 0 {
		calls = t.Warn.Render(calls) // the calls include some never answered: the row says so in the flag below
	}
	parts := []string{
		txt(" "), t.verbBadge(e.Method), sep, txt(padCells(route, g.route)), sep, calls, classes, sep, took,
	}
	if sel {
		parts[5], parts[6], parts[8] = t.Selected.Render(ansi.Strip(parts[5])), t.Selected.Render(ansi.Strip(parts[6])), t.Selected.Render(ansi.Strip(parts[8]))
	}
	if g.showLast {
		last := t.Dim.Render("—")
		if c := e.LastFailed; c != nil {
			last = journalTime(c.Start(), m.opts.Now(), s.logs.timestamps, false) + " " + t.statusBadge(c.Status, !c.NoReply())
			if sel {
				last = t.Selected.Render(journalTime(c.Start(), m.opts.Now(), s.logs.timestamps, false)) + " " + t.statusBadge(c.Status, !c.NoReply())
			}
		}
		parts = append(parts, sep, last+strings.Repeat(" ", max(g.lastWidth-textWidth(ansi.Strip(last)), 0)))
	}
	line := strings.Join(parts, "")
	if rest := g.w - textWidth(ansi.Strip(line)); rest > 0 {
		line += txt(strings.Repeat(" ", rest))
	}
	return line
}

func (s *journalScreen) groupView(m *Model, w, h int) string {
	t := &m.opts.Theme
	g := newGroupGeom(w)
	body := max(h-2, 1)
	s.gCursor = min(s.gCursor, max(len(s.eps)-1, 0))
	switch {
	case s.gCursor < s.gOffset:
		s.gOffset = s.gCursor
	case s.gCursor >= s.gOffset+body:
		s.gOffset = s.gCursor - body + 1
	}
	s.gOffset = max(min(s.gOffset, len(s.eps)-body), 0)
	out := []string{s.summary(m, w), s.groupHeader(t, g)}
	for i := s.gOffset; i < len(s.eps) && len(out) < h; i++ {
		out = append(out, s.groupRow(m, g, s.eps[i], i == s.gCursor))
	}
	if len(s.eps) == 0 {
		out = append(out, t.Dim.Render("  no call matches "+s.describeFilter()))
	}
	return strings.Join(out, "\n")
}

// ---- exports (the audit, as much as we can) ------------------------------------------------------------------------

// copyRaw copies the raw lines of the call under the cursor: what the service wrote, redacted like every copy.
func (s *journalScreen) copyRaw(m *Model) tea.Cmd {
	c := s.current()
	if c == nil {
		return nil
	}
	return m.copyText(cleanCopy(m.opts.Redactor.Redact(rawLines(c))), "raw lines of the call", "raw")
}

// rawLines are the lines of a call as the service wrote them, in order.
func rawLines(c *domain.Call) string {
	var b strings.Builder
	for _, e := range c.Lines {
		b.WriteString(e.Raw)
		b.WriteByte('\n')
	}
	return b.String()
}

// openAcrossServices follows the call's trace through every service of the environment (the aggregated view).
func (s *journalScreen) openAcrossServices(m *Model) tea.Cmd {
	c := s.current()
	if c == nil {
		return nil
	}
	e := c.Request
	if e == nil {
		e = c.Response
	}
	return m.openCorrelationFor(e)
}

// rowsText is the rows of the journal as text, one call a line, with the header of what they are.
func (s *journalScreen) rowsText(m *Model) string {
	var b strings.Builder
	fmt.Fprintf(&b, "JOURNAL  service %s · env %s · %s · sort %s", s.logs.repo, m.env.Name, plural(len(s.rows), "call"), s.sort)
	if s.mode != journalAll || s.endpoint != "" || strings.TrimSpace(s.filter.String()) != "" {
		fmt.Fprintf(&b, " · filtered by %s", s.describeFilter())
	}
	if s.j.Skipped > 0 {
		fmt.Fprintf(&b, " · %d hidden by skip", s.j.Skipped)
	}
	if s.logs.buf.Dropped() > 0 {
		b.WriteString(" · partial: older lines left the buffer")
	}
	if s.logs.callsOnly {
		b.WriteString(" · calls only: errors, warnings and calls made are not counted (their lines were not read)")
	}
	b.WriteString("\n\n")
	for _, c := range s.rows {
		b.WriteString(callLine(c, m.opts.Now()))
		var marks []string
		if n := len(c.Outbound); n > 0 {
			marks = append(marks, fmt.Sprintf("calls made %d", n))
		}
		if c.Errors > 0 {
			marks = append(marks, fmt.Sprintf("errors %d", c.Errors))
		}
		if c.Warns > 0 {
			marks = append(marks, fmt.Sprintf("warnings %d", c.Warns))
		}
		if c.Shared {
			marks = append(marks, "trace shared")
		}
		if c.ByThread {
			marks = append(marks, "lines by thread, inferred")
		}
		for _, x := range c.Extras() {
			marks = append(marks, x.Label+" "+x.Value)
		}
		if len(marks) > 0 {
			b.WriteString("  [" + strings.Join(marks, "; ") + "]")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// saveRows writes the rows to a file under save.dir, redacted.
func (s *journalScreen) saveRows(m *Model) tea.Cmd {
	return saveText(m, "the journal", safeName(s.logs.repo)+"-"+safeName(m.env.Name)+"-journal-"+m.opts.Now().Format("20060102-150405")+".txt",
		cleanCopy(m.opts.Redactor.Redact(s.rowsText(m))))
}
