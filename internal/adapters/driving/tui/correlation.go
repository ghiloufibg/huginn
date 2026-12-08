package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// The aggregated view (docs/plan/M24-correlation-search.md): every line that
// carries one correlation id, in every namespace of the environment, in the
// order of its own time. It is a logs screen that fills its buffer from a
// ports.CorrelationSearch instead of a log session, and reuses the trace
// view's time-ordered rows, delta column and summary.

// corrState marks a logs screen as an aggregated search.
type corrState struct {
	id   domain.CorrelationID
	ctx  context.Context
	plan *ports.CorrelationPlan
	// progress is the search's own count; notices are what it said.
	progress ports.CorrelationProgress
	notices  []string
	done     bool
	// confirming: the plan waits for the user's answer in a popup; nothing
	// is read until enter.
	confirming bool
	// byService groups the rows by service, in time order inside each (o).
	byService bool
	// repo restricts the search to one service: the fetch of one call of the service journal (M26 phase 3).
	repo string
}

// Messages of the search, tagged with the screen and its generation.
type (
	corrPlannedMsg struct {
		screen *logsScreen
		gen    int
		plan   ports.CorrelationPlan
		err    error
	}
	corrStartedMsg struct {
		screen *logsScreen
		gen    int
		ch     <-chan ports.CorrelationBatch
		err    error
	}
	corrBatchMsg struct {
		screen *logsScreen
		gen    int
		batch  ports.CorrelationBatch
		ch     <-chan ports.CorrelationBatch
		closed bool
	}
)

// maxOriginWidth caps the origin column.
const maxOriginWidth = 28

// newCorrelationScreen is the aggregated view of an id.
func newCorrelationScreen(m *Model, id domain.CorrelationID) *logsScreen {
	l := newLogsScreen(m, id.String())
	l.window, l.follow, l.tail = m.opts.CorrelationWindow, false, false
	l.corr = &corrState{id: id}
	l.trace = &traceState{id: id.String()}
	return l
}

// openCorrelationFor opens the aggregated view of the id of an entry.
func (m *Model) openCorrelationFor(e *domain.LogEntry) tea.Cmd {
	if m.opts.Correlation == nil {
		m.flash("the correlation search is not available")
		return nil
	}
	value := e.TraceID
	if value == "" { // a field of correlation.id_fields, when the line has one
		value = m.opts.CorrelationFields.Find(e.Raw)
	}
	if value == "" {
		m.flash("this line has no trace_id: map fields.trace_id in its format, or name its id field in correlation.id_fields")
		return nil
	}
	id, err := domain.ParseCorrelationID(value)
	if err != nil {
		m.flash("this line's trace_id cannot be searched: " + err.Error())
		return nil
	}
	return m.push(newCorrelationScreen(m, id))
}

// openCorrelation reads the plan of the search; the search starts once it is
// known and, when it asks for it, confirmed.
func (l *logsScreen) openCorrelation(m *Model) tea.Cmd {
	c := l.corr
	c.plan, c.progress, c.notices, c.done = nil, ports.CorrelationProgress{}, nil, false
	l.trace = &traceState{id: c.id.String()}
	l.tail, l.follow, l.originWidth = false, false, 0
	search := m.opts.Correlation
	if search == nil {
		l.err, l.loading = errors.New("the correlation search is not available"), false
		return nil
	}
	ctx, cancel := context.WithCancel(m.opts.Context)
	l.cancel, c.ctx = cancel, ctx
	gen, q := l.gen, l.correlationQuery(m)
	return func() tea.Msg {
		plan, err := search.Plan(ctx, q)
		return corrPlannedMsg{screen: l, gen: gen, plan: plan, err: err}
	}
}

func (l *logsScreen) correlationQuery(m *Model) ports.CorrelationQuery {
	return ports.CorrelationQuery{Env: domain.Env(m.env.Name), ID: l.corr.id, Window: l.window, Containers: l.containerMode, Repo: l.corr.repo}
}

// needsConfirmation: a production environment always asks, since the search
// reads the logs of every container; others when there are many.
func (m *Model) needsConfirmation(p ports.CorrelationPlan) bool {
	return p.Containers > 0 && (m.env.Production || p.Containers > m.opts.CorrelationConfirmAbove)
}

func (l *logsScreen) updateCorrelation(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case corrPlannedMsg:
		if msg.screen != l || msg.gen != l.gen {
			return false, nil
		}
		if msg.err != nil {
			l.err, l.loading = msg.err, false
			return true, nil
		}
		l.corr.plan = &msg.plan
		for _, n := range msg.plan.Notices {
			l.corr.notices = append(l.corr.notices, n.Text)
		}
		if m.needsConfirmation(msg.plan) {
			l.corr.confirming = true
			m.popup = &correlationConfirm{screen: l, gen: l.gen, owner: l.owner}
			return true, nil
		}
		return true, l.startSearch(m)
	case corrStartedMsg:
		if msg.screen != l || msg.gen != l.gen {
			return false, nil
		}
		if msg.err != nil {
			l.err, l.loading = msg.err, false
			return true, nil
		}
		return true, l.waitCorrelation(msg.gen, msg.ch)
	case corrBatchMsg:
		if msg.screen != l || msg.gen != l.gen {
			return false, nil
		}
		if msg.closed {
			// The search ended: a channel closed without its last batch
			// must not leave the view saying it is still searching.
			l.corr.done, l.loading = true, false
			return true, nil
		}
		l.applyCorrelation(msg.batch)
		return true, l.waitCorrelation(msg.gen, msg.ch)
	}
	return false, nil
}

// startSearch opens the search once its plan is accepted.
func (l *logsScreen) startSearch(m *Model) tea.Cmd {
	l.corr.confirming = false
	if l.corr.plan != nil && l.corr.plan.Containers == 0 {
		l.corr.done, l.loading = true, false
		return nil
	}
	if l.corr.plan == nil { // planned first: corrPlannedMsg starts the search
		return nil
	}
	ctx, gen, plan, search := l.corr.ctx, l.gen, *l.corr.plan, m.opts.Correlation
	return func() tea.Msg {
		ch, err := search.Open(ctx, plan) // the plan as confirmed: not listed again
		return corrStartedMsg{screen: l, gen: gen, ch: ch, err: err}
	}
}

func (l *logsScreen) waitCorrelation(gen int, ch <-chan ports.CorrelationBatch) tea.Cmd {
	return func() tea.Msg {
		b, ok := <-ch
		return corrBatchMsg{screen: l, gen: gen, batch: b, ch: ch, closed: !ok}
	}
}

// applyCorrelation stores a batch: the lines found go to the buffer, and the
// rows are put in time order.
func (l *logsScreen) applyCorrelation(b ports.CorrelationBatch) {
	c := l.corr
	c.progress = b.Progress
	for _, n := range b.Notices {
		c.notices = append(c.notices, n.Text)
	}
	for i := range b.Entries {
		l.noteOrigin(b.Entries[i].Origin)
	}
	if l.paused {
		l.hold(b.Entries, nil)
	} else {
		l.ingest(b.Entries)
	}
	if len(b.Notices) > 0 {
		l.notice = b.Notices[len(b.Notices)-1].Text
	}
	if b.Done {
		c.done, l.loading = true, false
		releaseMemory()
	}
	l.evict()
}

// noteOrigin gives a service its color and widens the origin column.
func (l *logsScreen) noteOrigin(o *domain.Origin) {
	if o == nil {
		return
	}
	key := originKey(o)
	if _, ok := l.podColor[key]; !ok {
		l.podColor[key] = len(l.podColor)
	}
	l.originWidth = max(l.originWidth, min(utf8.RuneCountInString(o.String()), maxOriginWidth))
}

// originKey is the color key of an origin: no pod is named like it.
func originKey(o *domain.Origin) string { return "\x00" + o.String() }

// originSegment is the namespace/service column of a line of the aggregated
// view, drawn before the pod.
func (l *logsScreen) originSegment(m *Model, o *domain.Origin) string {
	text := o.String()
	if utf8.RuneCountInString(text) > l.originWidth {
		text = string([]rune(text)[:max(l.originWidth-1, 1)]) + "…"
	}
	return m.podInk(l.podColor[originKey(o)]).paint(padRight(text, l.originWidth) + " ")
}

// scanning says how far the search is: the containers read, and the lines
// read so far, which move while a long container is read.
func (c *corrState) scanning() string {
	s := fmt.Sprintf("scanning %d/%d containers", c.progress.ContainersDone, c.progress.Containers)
	if c.progress.Lines > 0 {
		s += " · " + countLabel(c.progress.Lines) + " lines read"
	}
	return s
}

// corrSummary is the status bar of the aggregated view.
func (l *logsScreen) corrSummary() []string {
	c, t := l.corr, l.trace
	out := []string{"id " + shortTrace(c.id.String())}
	switch {
	case len(l.rows) == 0 && c.done:
		out = append(out, "no line found")
	case len(l.rows) == 0:
	default:
		out = append(out, fmt.Sprintf("%d lines · %d services · %d namespaces · %d pods · %s",
			len(l.rows), t.services, t.namespaces, t.pods, formatDelta(t.end.Sub(t.start))))
	}
	if !c.done && c.progress.Containers > 0 {
		out = append(out, c.scanning())
	} else if c.done && len(c.notices) > 0 {
		out = append(out, fmt.Sprintf("%s: %s", plural(len(c.notices), "notice"), headlineNotice(c.notices)))
	}
	if len(l.filter.Texts) > 0 {
		var extra []string
		for _, f := range l.filter.Texts {
			extra = append(extra, f.String())
		}
		out = append(out, "filter "+strings.Join(extra, " AND "))
	}
	return out
}

// corrEmptyMessage says what an aggregated view without a line is doing, or
// why it found nothing, and offers the next step.
func (l *logsScreen) corrEmptyMessage(m *Model) string {
	t, c := &m.opts.Theme, l.corr
	var lines []string
	switch {
	case c.confirming:
		lines = append(lines, t.Dim.Render("nothing is read before you answer: ")+t.Key.Render("enter")+t.Dim.Render(" searches, ")+t.Key.Render("esc")+t.Dim.Render(" cancels"))
	case !c.done && c.plan == nil:
		lines = append(lines, t.Key.Render(m.spinner())+t.Dim.Render(" reading what to search"))
	case !c.done && c.progress.Containers == 0:
		lines = append(lines, t.Key.Render(m.spinner())+t.Dim.Render(fmt.Sprintf(" searching %s", plural(c.plan.Containers, "container"))))
	case !c.done:
		lines = append(lines, t.Key.Render(m.spinner())+t.Dim.Render(" "+c.scanning()))
	case c.plan != nil && c.plan.Containers == 0:
		lines = append(lines, t.Dim.Render("no container to read in "+m.env.Name))
	default:
		lines = append(lines,
			t.Dim.Render(fmt.Sprintf("no line with this id in %s over %s", plural(c.progress.Containers, "container"), l.window.Label())),
			t.Dim.Render("check fields.trace_id in the formats of the services involved"))
	}
	for _, n := range c.notices {
		lines = append(lines, t.Dim.Render(n))
	}
	return strings.Join(lines, "\n") + "\n\n" + l.keyHint(m, ActWindowNext, "longer window", ActBack, "back")
}

// correlationPrompt is the popup (ctrl+x) to type the id to aggregate.
type correlationPrompt struct {
	id  lineEdit
	err string
}

func (p *correlationPrompt) update(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.popup = nil
	case "enter":
		id, err := domain.ParseCorrelationID(p.id.String())
		if err != nil {
			p.err = err.Error()
			return nil
		}
		m.popup = nil
		return m.push(newCorrelationScreen(m, id))
	default:
		if p.id.handle(k) {
			p.err = ""
		}
	}
	return nil
}

// paste puts a pasted id in the prompt.
func (p *correlationPrompt) paste(_ *Model, text string) (bool, tea.Cmd) {
	p.id.insert(unquoteToken(text))
	p.err = ""
	return true, nil
}

func (p *correlationPrompt) view(m *Model) string {
	t := &m.opts.Theme
	status := t.Dim.Render("type or paste a UUID, or any id of 8 characters or more")
	if p.err != "" {
		status = t.Bad.Render(p.err)
	}
	help := t.Key.Render("enter") + t.Dim.Render(" search  ") + t.Key.Render("ctrl+u") + t.Dim.Render(" clear  ") + t.Key.Render("esc") + t.Dim.Render(" cancel")
	lines := []string{
		t.PopupTitle.Render("Correlation id") + t.Dim.Render("  every line of the id, in every namespace of "+m.env.Name),
		"",
		t.Key.Render("id") + "  " + t.Bold.Render(p.id.String()+"_"),
		"",
		status,
		"",
		help,
	}
	return t.Popup.Render(padLines(lines))
}

// The confirmation shows a few notices, each on one short line: a plan
// with many (a namespace or kind the user may not read, each) would push
// the keys out of the screen, and the user would wait for a search that
// waits for them. The view lists every notice.
const (
	maxConfirmNotices  = 3
	confirmNoticeWidth = 72
)

// correlationConfirm asks before a search that reads many containers, or any
// in a production environment.
type correlationConfirm struct {
	screen *logsScreen
	gen    int
	// owner is the screen on top while the search runs, when the logs screen is hidden behind it (the fetch of a
	// call in the service journal): esc leaves it. nil: the logs screen itself.
	owner screen
}

func (c *correlationConfirm) update(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "enter":
		m.popup = nil
		if c.gen != c.screen.gen {
			return nil
		}
		return c.screen.startSearch(m)
	case "esc":
		m.popup = nil
		target := c.owner // the screen that reads for a hidden one: the call of the journal
		if target == nil {
			target = c.screen
		}
		if m.top() == target {
			m.pop()
		}
	}
	return nil
}

func (c *correlationConfirm) view(m *Model) string {
	t := &m.opts.Theme
	l, p := c.screen, c.screen.corr.plan
	where := fmt.Sprintf("%d containers of %d pods, %d services, in %s", p.Containers, p.Pods, p.Services, plural(len(p.Namespaces), "namespace"))
	lines := []string{
		t.PopupTitle.Render("Search id " + shortTrace(l.corr.id.String())),
		"",
		"Read " + where,
		"over " + l.window.Label() + " of logs?",
	}
	if m.env.Production {
		lines = append(lines, "", t.Bad.Render("PRODUCTION: this reads the logs of every container of "+m.env.Name+"."))
	}
	if len(p.Notices) > 0 {
		lines = append(lines, "")
	}
	for i, n := range p.Notices {
		if i == maxConfirmNotices {
			lines = append(lines, t.Dim.Render(fmt.Sprintf("+%d more, listed in the view", len(p.Notices)-i)))
			break
		}
		lines = append(lines, t.Dim.Render(ansi.Truncate(n.Text, confirmNoticeWidth, "…")))
	}
	lines = append(lines, "", t.Key.Render("enter")+t.Dim.Render(" search  ")+t.Key.Render("esc")+t.Dim.Render(" cancel"))
	return t.Popup.Render(padLines(lines))
}

// padLines pads lines to one width, as the popups draw them.
func padLines(lines []string) string {
	w := 0
	for _, l := range lines {
		w = max(w, lipgloss.Width(l))
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l + strings.Repeat(" ", w-lipgloss.Width(l))
	}
	return strings.Join(out, "\n")
}

// cycleCorrelationOrder is o in the aggregated view: oldest first, newest
// first, then grouped by service (oldest first inside each).
func (l *logsScreen) cycleCorrelationOrder(m *Model) {
	var keep uint64
	if !l.tail {
		if e, ok := l.entryAt(l.displayCursor()); ok {
			keep = e.Seq
		}
	}
	c := l.corr
	var label string
	switch {
	case c.byService:
		c.byService, l.newestTop, label = false, false, "oldest first"
	case l.newestTop:
		c.byService, l.newestTop, label = true, false, "by service, oldest first"
	default:
		l.newestTop, label = true, "newest first"
	}
	l.orderTrace()
	if i := slices.IndexFunc(l.rows, func(r viewRow) bool { return r.seq == keep }); keep != 0 && i >= 0 {
		l.cursor = i
		if l.newestTop {
			l.cursor = len(l.rows) - 1 - i
		}
	}
	m.flash(label)
}

// pathStrip replaces the pod strip of the aggregated view: the services the
// request went through, in the order their first line came.
func (l *logsScreen) pathStrip(m *Model, w int) string {
	t := &m.opts.Theme
	parts := []string{t.Dim.Render(" path ")}
	if len(l.trace.path) == 0 {
		parts = append(parts, t.Dim.Render("no line yet"))
	}
	for i, o := range l.trace.path {
		if i > 0 {
			parts = append(parts, t.Dim.Render(" → "))
		}
		parts = append(parts, m.podInk(l.podColor[originKey(o)]).paint(o.String()))
	}
	return ansi.Truncate(strings.Join(parts, ""), w, "…")
}

// headlineNotice is the notice the status line shows when a search ended with
// several. A container cut at its line limit is the commonest and the least
// urgent ("read only the newest N lines"); with 30 of them the single
// unreadable namespace, the one the user must act on, was hidden because the
// line showed only the last notice (M25 F-2). A notice that is not a cut comes
// first, in the order the search said them, and a cut is shown only when
// nothing else was said.
func headlineNotice(notices []string) string {
	for _, n := range notices {
		if strings.HasPrefix(n, ports.PartialPrefix) {
			return strings.TrimSpace(n) // the share of the containers not read comes before any single one
		}
	}
	for _, n := range notices {
		if !strings.HasPrefix(n, "read only the ") {
			return strings.TrimSpace(n)
		}
	}
	if len(notices) == 0 {
		return ""
	}
	return strings.TrimSpace(notices[0])
}
