package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// journalScreen is the service journal (M26, D-094): the calls the service received, one row each, with the verb and
// the status as badges; enter opens one call with every line it caused. It reads the logs screen's buffer, as the
// request tree does: no new read of the cluster, and the window, the pods and the follow are the logs screen's.
type journalScreen struct {
	logs *logsScreen

	j        domain.Journal
	cacheKey [3]uint64 // buffer length, first sequence, dropped: when they change, the journal is built again
	rows     []*domain.Call

	mode      journalMode
	sort      journalSort
	newestTop bool
	filter    lineEdit
	editing   bool

	cursor    int
	cursorKey uint64 // the call under the cursor, kept across rebuilds
	atEnd     bool   // the cursor is on the live end of the list: it follows new calls
	offset    int
	height    int
	width     int
	stats     journalStats

	// grouped shows the endpoints (verb and route) instead of the calls; endpoint, when set, keeps the calls of one.
	grouped  bool
	eps      []*domain.Endpoint
	gCursor  int
	gKey     string // the endpoint under the cursor, kept across rebuilds
	gOffset  int
	gSort    groupSort
	endpoint string
}

type journalMode int

const (
	journalAll      journalMode = iota
	journalRejected             // 4xx and up, no reply, or an error line inside
	journalFailures             // 5xx, no reply, or an error line inside
)

func (j journalMode) String() string {
	return [...]string{"all calls", "4xx and up", "failures"}[j]
}

type journalSort int

const (
	journalByTime journalSort = iota
	journalBySlowest
	journalByStatus
	journalByPath
)

func (s journalSort) String() string {
	return [...]string{"time", "slowest", "status", "path"}[s]
}

// journalStats are the figures of the header, over the calls shown.
type journalStats struct {
	classes           [4]int // 2xx 3xx 4xx 5xx
	other, noReply    int
	p50, p95, slowest time.Duration
	haveTook          bool
	total, shown      int
}

func newJournalScreen(l *logsScreen) *journalScreen {
	return &journalScreen{logs: l, atEnd: true}
}

func (s *journalScreen) crumbs() []string {
	return []string{"services", s.logs.repo, "journal"}
}

// build reads the calls from the buffer when it changed, then filters and sorts them.
func (s *journalScreen) build() {
	b := s.logs.buf
	key := [3]uint64{uint64(b.Len()), b.FirstSeq(), b.Dropped()}
	if key == s.cacheKey && s.cacheKey != [3]uint64{} {
		return
	}
	s.cacheKey = key
	entries := make([]*domain.LogEntry, 0, b.Len())
	for i := range b.Len() {
		entries = append(entries, b.At(i))
	}
	s.j = domain.BuildJournal(entries)
	s.refilter()
}

// refilter applies the mode, the text filter and the sort to the built journal, keeping the cursor on its call.
func (s *journalScreen) refilter() {
	needle := strings.ToLower(strings.TrimSpace(s.filter.String()))
	invert := strings.HasPrefix(needle, "!") // !text keeps what does not contain text, as in the logs
	if invert {
		needle = strings.TrimSpace(needle[1:])
	}
	rows := make([]*domain.Call, 0, len(s.j.Calls))
	for _, c := range s.j.Calls {
		if s.endpoint != "" && c.Method+" "+c.Route() != s.endpoint {
			continue
		}
		if !s.mode.keeps(c) {
			continue
		}
		if needle != "" && strings.Contains(strings.ToLower(callText(c)), needle) == invert {
			continue
		}
		rows = append(rows, c)
	}
	switch s.sort {
	case journalBySlowest:
		slices.SortStableFunc(rows, func(a, b *domain.Call) int { return int(b.Took - a.Took) })
	case journalByStatus:
		slices.SortStableFunc(rows, func(a, b *domain.Call) int { return statusRank(b) - statusRank(a) })
	case journalByPath:
		slices.SortStableFunc(rows, func(a, b *domain.Call) int { return strings.Compare(a.Target, b.Target) })
	}
	if s.newestTop && s.sort == journalByTime {
		slices.Reverse(rows)
	}
	s.rows = rows
	s.stats = computeJournalStats(s.j, rows)
	s.placeCursor()
	if s.grouped {
		s.eps = domain.GroupEndpoints(rows)
		s.sortGroups()
	}
}

// keeps reports whether a call shows in the mode.
func (m journalMode) keeps(c *domain.Call) bool {
	switch m {
	case journalRejected:
		return c.NoReply() || c.StatusCode() >= 400 || c.Errors > 0
	case journalFailures:
		return c.NoReply() || c.StatusCode() >= 500 || c.Errors > 0
	}
	return true
}

// statusRank orders calls for the status sort: no reply, then the highest status first.
func statusRank(c *domain.Call) int {
	if c.NoReply() {
		return 1000
	}
	return c.StatusCode()
}

// callText is what the text filter searches: the verb, the target, the status, the caller and the audit values.
func callText(c *domain.Call) string {
	caller := ""
	if c.Request != nil && c.Request.Exchange != nil {
		caller = c.Request.Exchange.Caller
	}
	text := c.Method + " " + c.Target + " " + c.Status + " " + caller
	for _, x := range c.Extras() {
		text += " " + x.Value
	}
	return text
}

// placeCursor puts the cursor back on its call after the rows changed, or on the live end when it was there.
func (s *journalScreen) placeCursor() {
	if len(s.rows) == 0 {
		s.cursor, s.cursorKey = 0, 0
		return
	}
	if s.atEnd {
		s.cursor = s.endIndex()
	} else if i := slices.IndexFunc(s.rows, func(c *domain.Call) bool { return c.Key() == s.cursorKey }); i >= 0 {
		s.cursor = i
	}
	s.cursor = min(max(s.cursor, 0), len(s.rows)-1)
	s.cursorKey = s.rows[s.cursor].Key()
}

// endIndex is the live end of the list: the last row, or the first when the newest are on top.
func (s *journalScreen) endIndex() int {
	if s.newestTop && s.sort == journalByTime {
		return 0
	}
	return max(len(s.rows)-1, 0)
}

func (s *journalScreen) move(to int) {
	if len(s.rows) == 0 {
		return
	}
	s.cursor = min(max(to, 0), len(s.rows)-1)
	s.cursorKey = s.rows[s.cursor].Key()
	s.atEnd = s.cursor == s.endIndex() && s.sort == journalByTime
}

func computeJournalStats(j domain.Journal, rows []*domain.Call) journalStats {
	st := journalStats{total: len(j.Calls), shown: len(rows)}
	var tooks []time.Duration
	for _, c := range rows {
		switch {
		case c.NoReply():
			st.noReply++
		case c.StatusCode() >= 200 && c.StatusCode() < 600:
			st.classes[c.StatusCode()/100-2]++
		default:
			st.other++
		}
		if c.TookLogged {
			tooks = append(tooks, c.Took)
		}
	}
	if len(tooks) > 0 {
		slices.Sort(tooks)
		st.haveTook = true
		st.p50 = tooks[(len(tooks)-1)/2]
		st.p95 = tooks[min(len(tooks)-1, len(tooks)*95/100)]
		st.slowest = tooks[len(tooks)-1]
	}
	return st
}

// journalGeom is the column layout at a width: the columns that go first when the terminal narrows are the caller,
// then the milliseconds of the time and the flags. The verb, the path, the status and the duration stay.
type journalGeom struct {
	w                   int
	time, path, took    int
	flags, caller       int
	showFlags, showCall bool
	millis              bool
}

func newJournalGeom(w int) journalGeom {
	g := journalGeom{w: w, millis: w >= 90, showFlags: w >= 80, showCall: w >= 120, took: 8, flags: 9, caller: 18}
	g.time = 8
	if g.millis {
		g.time = 12
	}
	used := 1 + g.time + 2 + verbBadgeWidth() + 2 + 2 + statusBadgeWidth() + 2 + g.took
	if g.showCall {
		used += 2 + g.caller
	}
	if g.showFlags {
		used += 2 + g.flags
	}
	g.path = max(w-used, 8)
	return g
}

func (g journalGeom) header(t *Theme) string {
	h := " " + padCells("TIME", g.time) + "  " + padCells("VERB", verbBadgeWidth()) + "  " + padCells("PATH", g.path) + "  " +
		padCells("STATUS", statusBadgeWidth()) + "  " + fmt.Sprintf("%*s", g.took, "TOOK")
	if g.showCall {
		h += "  " + padCells("CALLER", g.caller)
	}
	if g.showFlags {
		h += "  " + padCells("", g.flags)
	}
	return t.TableHeader.Render(padCells(h, g.w))
}

// journalTime writes the start of a call in the logs' time mode: local, UTC (Z), or relative to now.
func journalTime(at, now time.Time, mode ports.TimestampMode, millis bool) string {
	layout := "15:04:05"
	if millis {
		layout = "15:04:05.000"
	}
	switch mode {
	case ports.TimestampUTC:
		return at.UTC().Format(layout)
	case ports.TimestampRelative:
		d := max(now.Sub(at), 0)
		return fmt.Sprintf("%8s", fmtTook(d)+" ago")
	}
	return at.Local().Format(layout)
}

// pathCells splits a target into the path and its query string, as the rule's query option says: dim (the
// default), hide or show. Both are redacted and escaped: a path is untrusted text and may carry a token (D-094).
func (s *journalScreen) pathCells(m *Model, c *domain.Call) (path, query string) {
	target := m.opts.Redactor.Redact(domain.EscapeControls(c.Target))
	path, query, _ = strings.Cut(target, "?")
	if query != "" {
		query = "?" + query
	}
	mode := "dim"
	if c.Request != nil && c.Request.Exchange != nil && c.Request.Exchange.Query != "" {
		mode = c.Request.Exchange.Query
	}
	switch mode {
	case "hide":
		query = ""
	case "show":
		path, query = path+query, ""
	}
	return path, query
}

// fitPath draws the path in w cells: the middle of a long path is elided so both ends stay readable, and the query
// string takes what is left, cut first.
func fitPath(t *Theme, path, query string, w int) string {
	pw := textWidth(path)
	if pw > w {
		keep := w - 1
		head := keep / 3
		return ansi.Truncate(path, head, "") + "…" + ansi.TruncateLeft(path, pw-(keep-head), "")
	}
	out := path
	if left := w - pw; query != "" && left > 2 {
		out += t.Dim.Render(ansi.Truncate(query, left, "…"))
	}
	return padCells(out, w)
}

// flags is the end of a row: what to look at in the call.
func (s *journalScreen) flags(m *Model, c *domain.Call) string {
	t := &m.opts.Theme
	var parts []string
	if n := len(c.Outbound); n > 0 {
		parts = append(parts, t.Dim.Render(fmt.Sprintf("↳%d", n)))
	}
	if c.Errors > 0 {
		parts = append(parts, t.Bad.Render(fmt.Sprintf("✗%d", c.Errors)))
	}
	if c.Warns > 0 {
		parts = append(parts, t.Warn.Render(fmt.Sprintf("▲%d", c.Warns)))
	}
	if c.NoReply() {
		parts = append(parts, t.Warn.Render("○"))
	}
	if c.ByThread {
		parts = append(parts, t.Dim.Render("≈"))
	}
	if c.Partial() {
		parts = append(parts, t.Dim.Render("…"))
	}
	if c.Shared {
		parts = append(parts, t.Warn.Render("⇄"))
	}
	return strings.Join(parts, " ")
}

// row draws one call; on the cursor row the text takes the selection style and the badges keep their colors.
func (s *journalScreen) row(m *Model, g journalGeom, c *domain.Call, sel bool) string {
	t := &m.opts.Theme
	txt := func(str string) string {
		if sel {
			return t.Selected.Render(str)
		}
		return str
	}
	sep := txt("  ")
	at := journalTime(c.Start(), m.opts.Now(), s.logs.timestamps, g.millis)
	took := "—"
	switch {
	case c.NoReply():
		took = ""
	case c.Took > 0:
		took = fmtTook(c.Took)
		if c.Measured() {
			took = "~" + took
		}
	}
	slow := s.stats.haveTook && c.TookLogged && c.Took >= s.stats.p95 && s.stats.p95 > 0
	tookCell := padLeft(took, g.took)
	if slow {
		tookCell = t.Bold.Render(tookCell)
	}
	path, query := s.pathCells(m, c)
	parts := []string{
		txt(" " + padCells(at, g.time)), sep, t.verbBadge(c.Method), sep,
		fitPath(t, path, query, g.path), sep, t.statusBadge(c.Status, !c.NoReply()), sep, tookCell,
	}
	if sel {
		parts[4] = t.Selected.Render(ansi.Strip(parts[4]))
		if !slow {
			parts[8] = t.Selected.Render(tookCell)
		}
	}
	if g.showCall {
		caller := ""
		if c.Request != nil && c.Request.Exchange != nil {
			caller = c.Request.Exchange.Caller
		}
		caller = m.opts.Redactor.Redact(domain.EscapeControls(caller))
		parts = append(parts, sep, txt(padCells(ansi.Truncate(caller, g.caller, "…"), g.caller)))
	}
	if g.showFlags {
		fl := s.flags(m, c)
		if sel {
			fl = ansi.Strip(fl)
		}
		parts = append(parts, sep, txt(padCells(ansi.Truncate(fl, g.flags, ""), g.flags)))
	}
	line := strings.Join(parts, "")
	if rest := g.w - textWidth(ansi.Strip(line)); rest > 0 {
		line += txt(strings.Repeat(" ", rest))
	}
	return line
}

// summary is the header line: the calls by status class, the latency, and what the window covers.
func (s *journalScreen) summary(m *Model, w int) string {
	t := &m.opts.Theme
	st := s.stats
	n := plural(st.shown, "call")
	if st.shown != st.total {
		n = fmt.Sprintf("%d of %s", st.shown, plural(st.total, "call"))
	}
	class := func(style func(...string) string, name string, count int) string {
		return style("▌") + name + " " + fmt.Sprint(count)
	}
	parts := []string{
		t.Bold.Render(n),
		class(t.Ok.Render, "2xx", st.classes[0]), class(t.Info.Render, "3xx", st.classes[1]),
		class(t.Warn.Render, "4xx", st.classes[2]), class(t.Bad.Render, "5xx", st.classes[3]),
	}
	if st.noReply > 0 {
		parts = append(parts, t.Warn.Render("○ no reply "+fmt.Sprint(st.noReply)))
	}
	line := " " + strings.Join(parts, "  ")
	if s.logs.callsOnly {
		line += t.Dim.Render("  calls only: ✗ ▲ ↳ need the lines, open a call")
	}
	if st.haveTook {
		line += t.Dim.Render(fmt.Sprintf("     p50 %s · p95 %s · slowest %s", fmtTook(st.p50), fmtTook(st.p95), fmtTook(st.slowest)))
	}
	return ansi.Truncate(line, w, "…")
}

func (s *journalScreen) view(m *Model, w, h int) string {
	s.height, s.width = h, w
	t := &m.opts.Theme
	s.build()
	g := newJournalGeom(w)
	if len(s.j.Calls) == 0 {
		if s.logs.loading { // not empty: not here yet
			return centered(m.opts.Theme.Dim.Render("reading the logs of "+s.logs.repo+"…"), w, h)
		}
		return centered(s.emptyMessage(m), w, h)
	}
	if s.grouped {
		return s.groupView(m, w, h)
	}
	body := max(h-2, 1)
	if len(s.rows) > 0 {
		s.cursor = min(s.cursor, len(s.rows)-1)
		switch {
		case s.cursor < s.offset:
			s.offset = s.cursor
		case s.cursor >= s.offset+body:
			s.offset = s.cursor - body + 1
		}
		s.offset = max(min(s.offset, len(s.rows)-body), 0)
	}
	out := []string{s.summary(m, w), g.header(t)}
	for i := s.offset; i < len(s.rows) && len(out) < h; i++ {
		out = append(out, s.row(m, g, s.rows[i], i == s.cursor))
	}
	if len(s.rows) == 0 {
		out = append(out, t.Dim.Render("  no call matches "+s.describeFilter()))
	}
	return strings.Join(out, "\n")
}

func (s *journalScreen) describeFilter() string {
	var parts []string
	if s.mode != journalAll {
		parts = append(parts, s.mode.String())
	}
	if s.endpoint != "" {
		parts = append(parts, s.endpoint)
	}
	if f := strings.TrimSpace(s.filter.String()); f != "" {
		parts = append(parts, fmt.Sprintf("%q", f))
	}
	if len(parts) == 0 {
		return "the filters"
	}
	return strings.Join(parts, " and ")
}

// emptyMessage says why the journal has no call, and what to do (D-094: the same help as the request tree gives).
func (s *journalScreen) emptyMessage(m *Model) string {
	t := &m.opts.Theme
	line1 := "no HTTP call is recognized in the lines of this service"
	line2 := "describe your HTTP filter or access log with exchanges in the format (docs/CONFIG.md)"
	if s.j.Skipped > 0 {
		line1 = fmt.Sprintf("every call of this service was skipped: %s hidden by the rules' skip", plural(s.j.Skipped, "call"))
		line2 = "narrow the skip globs of its exchanges rule"
	}
	return t.Dim.Render(line1) + "\n" + t.Dim.Render(line2)
}

// update handles the keys of the journal; the window, pod and follow keys are the logs screen's.
func (s *journalScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		return false, nil
	case tea.KeyPressMsg:
		return s.key(m, msg)
	case tea.MouseWheelMsg:
		s.build()
		switch msg.Button {
		case tea.MouseWheelDown:
			s.step(3)
		case tea.MouseWheelUp:
			s.step(-3)
		}
		return true, nil
	case tea.MouseClickMsg:
		if ev := msg.Mouse(); ev.Button == tea.MouseLeft && !s.editing {
			s.build()
			s.clickRow(ev.Y)
		}
		return true, nil
	}
	return false, nil
}

// forwarded are the actions that belong to the logs screen: the window, the pods, the follow.
var forwarded = []Action{
	ActWindowNext, ActWindowPick, ActWindow1, ActWindow2, ActWindow3, ActWindow4, ActWindow5, ActWindow6, ActWindow7,
	ActWindowTail, ActWindowHead, ActWindowRange, ActPageNext, ActPagePrev, ActPodScope, ActPodSelector,
	ActAllContainers, ActFollow, ActPause, ActTimestamps,
}

func (s *journalScreen) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	s.build() // keys can come faster than frames (D-091): act on the journal as it is now
	keys, key := m.opts.Keys, k.String()
	if s.editing {
		switch key {
		case "enter":
			s.editing = false
		case "esc":
			s.editing = false
			s.filter.Clear()
			s.refilter()
		default:
			if s.filter.handle(k) {
				s.refilter()
			}
		}
		return true, nil
	}
	if s.grouped {
		if handled, cmd := s.groupKey(m, key); handled {
			return true, cmd
		}
	}
	switch {
	case keys.Is(key, ActGroup):
		s.grouped = true
		s.refilter()
		m.flash("grouped by endpoint: enter shows its calls, E or esc comes back")
	case keys.Is(key, ActCopyRaw):
		return true, s.copyRaw(m)
	case keys.Is(key, ActSave):
		return true, s.saveRows(m)
	case keys.Is(key, ActCorrelationFromLine):
		return true, s.openAcrossServices(m)
	case keys.Is(key, ActDown):
		s.move(s.cursor + 1)
	case keys.Is(key, ActUp):
		s.move(s.cursor - 1)
	case keys.Is(key, ActPageDown):
		s.move(s.cursor + max(s.height-3, 1))
	case keys.Is(key, ActPageUp):
		s.move(s.cursor - max(s.height-3, 1))
	case keys.Is(key, ActTop):
		s.move(0)
	case keys.Is(key, ActBottom):
		s.move(len(s.rows) - 1)
		s.atEnd = s.sort == journalByTime
	case keys.Is(key, ActFilter):
		s.editing = true
	case keys.Is(key, ActErrorsOnly):
		s.setMode(m, journalFailures)
	case keys.Is(key, ActWarnAndError):
		s.setMode(m, journalRejected)
	case keys.Is(key, ActAllLevels):
		s.setMode(m, journalAll)
	case keys.Is(key, ActSort):
		s.sort = (s.sort + 1) % 4
		s.refilter()
		m.flash("sorted by " + s.sort.String())
	case keys.Is(key, ActOrder):
		s.newestTop = !s.newestTop
		s.atEnd = s.sort == journalByTime
		s.refilter()
		m.flash(map[bool]string{true: "newest first", false: "oldest first"}[s.newestTop])
	case keys.Is(key, ActCallsOnly):
		s.logs.callsOnly = !s.logs.callsOnly
		s.cacheKey = [3]uint64{}
		m.flash(map[bool]string{true: "calls only: reloading; a call's lines are read from the cluster when you open it", false: "every line: reloading"}[s.logs.callsOnly])
		return true, s.logs.open(m)
	case keys.Is(key, ActOpen):
		c := s.current()
		if c == nil {
			return true, nil
		}
		if s.logs.callsOnly && c.TraceID != "" { // the buffer holds the call, not its lines
			cs, why := newFetchedCallScreen(m, s.logs, c)
			if cs == nil {
				m.flash(why)
				return true, nil
			}
			return true, m.push(cs)
		}
		return true, m.push(newCallScreen(s.logs, c))
	case keys.Is(key, ActCopy):
		return true, s.copyRow(m)
	case keys.Is(key, ActBack):
		if s.filter.String() != "" || s.mode != journalAll || s.endpoint != "" {
			s.filter.Clear()
			s.mode = journalAll
			s.endpoint = ""
			s.refilter()
			return true, nil
		}
		return false, nil
	default:
		for _, a := range forwarded {
			if keys.Is(key, a) {
				return s.logs.update(m, k)
			}
		}
		return false, nil
	}
	return true, nil
}

func (s *journalScreen) setMode(m *Model, mode journalMode) {
	s.mode = mode
	s.refilter()
	m.flash(mode.String())
}

// current is the call under the cursor.
func (s *journalScreen) current() *domain.Call {
	if s.cursor < 0 || s.cursor >= len(s.rows) {
		return nil
	}
	return s.rows[s.cursor]
}

// copyRow copies the row as text: time, verb, target, status, duration, caller; redacted like every copy.
func (s *journalScreen) copyRow(m *Model) tea.Cmd {
	c := s.current()
	if c == nil {
		return nil
	}
	return m.copyText(cleanCopy(m.opts.Redactor.Redact(callLine(c, m.opts.Now()))), "call", "as shown")
}

// callLine is a call as one line of text.
func callLine(c *domain.Call, now time.Time) string {
	status := c.Status
	if c.NoReply() {
		status = "no reply"
	}
	caller := ""
	if c.Request != nil && c.Request.Exchange != nil {
		caller = c.Request.Exchange.Caller
	}
	took := ""
	if c.Took > 0 {
		took = fmtTook(c.Took)
		if c.Measured() {
			took = "~" + took
		}
	}
	return strings.TrimRight(strings.Join([]string{
		c.Start().Format("2006-01-02T15:04:05.000Z07:00"), c.Method, c.Target, status, took, caller,
	}, "  "), " ")
}

func (s *journalScreen) statusLeft(m *Model) string {
	t := &m.opts.Theme
	bar := t.Status
	if m.env.Production {
		bar = t.StatusProd
	}
	s.build()
	parts := []string{s.logs.repo, plural(s.stats.shown, "call")}
	if s.mode != journalAll {
		parts = append(parts, s.mode.String())
	}
	if s.grouped {
		parts = append(parts, plural(len(s.eps), "endpoint"))
	}
	if s.endpoint != "" {
		parts = append(parts, "endpoint "+s.endpoint)
	}
	if s.j.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d hidden by skip", s.j.Skipped))
	}
	basis := "lines by trace_id"
	if s.logs.callsOnly {
		basis = "calls only: lines read on enter"
	}
	parts = append(parts, "sort "+s.sort.String(), s.logs.window.Label(), basis)
	out := t.Chip.Render("JOURNAL") + bar.Render("  "+strings.Join(parts, "  ·  "))
	if s.logs.buf.Dropped() > 0 {
		out += bar.Render("  ·  ") + t.Warn.Inherit(bar).Render("partial: older lines left the buffer")
	}
	return out
}

func (s *journalScreen) hints(m *Model) []hint {
	return []hint{
		m.pair(ActDown, ActUp, "move"), m.h(ActOpen, "audit"), m.h(ActFilter, "filter"), m.h(ActGroup, "endpoints"), m.h(ActErrorsOnly, "failures"),
		m.h(ActWarnAndError, "4xx+"), m.h(ActSort, "sort"), m.h(ActWindowPick, "window"), m.h(ActBack, "back"), m.h(ActHelp, "help"),
	}
}

func (s *journalScreen) prompt(m *Model) string {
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

// openJournal opens the journal of the logs screen's service.
func (l *logsScreen) openJournal(m *Model) tea.Cmd {
	if l.corr != nil {
		m.flash("the journal is per service: open it from the logs of a service")
		return nil
	}
	return m.push(newJournalScreen(l))
}

// listTop is the screen row of the first call: the header bar, the summary and the column titles come before it.
const listTop = 3

// step moves the cursor of whichever list is shown by n rows.
func (s *journalScreen) step(n int) {
	if s.grouped {
		s.gMove(s.gCursor + n)
		return
	}
	s.move(s.cursor + n)
}

// clickRow puts the cursor on the row drawn at screen row y, when there is one.
func (s *journalScreen) clickRow(y int) {
	i := y - listTop
	if i < 0 {
		return
	}
	if s.grouped {
		if i += s.gOffset; i < len(s.eps) {
			s.gMove(i)
		}
		return
	}
	if i += s.offset; i < len(s.rows) {
		s.move(i)
	}
}
