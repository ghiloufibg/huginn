package tui

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// callScreen is one call of the journal, with every line it caused in order: the audit trail (M26, D-094). The
// lines are those of the call's trace in this service (D-094: by trace_id, nothing guessed by time); it works on a
// snapshot, because the log buffer's slots are reused while the logs keep streaming.
type callScreen struct {
	logs *logsScreen
	key  uint64 // the call's identity across rebuilds: its first line's sequence number
	call domain.Call
	// lines is the snapshot of the call's lines; the call's pointers are re-pointed into it.
	lines    []domain.LogEntry
	cacheKey [3]uint64
	gone     bool // the call left the buffer: the snapshot is what is left of it

	// fetch is the hidden logs screen that reads this call's lines from the cluster (a calls-only journal keeps the
	// calls, not their lines): a correlation search of the call's trace, restricted to this service. logs is that
	// screen then, and the call is found in what it read by ident, since its sequence numbers are not the journal's.
	fetch   *logsScreen
	ident   callIdent
	missing bool // the search ended and the call's lines are not in what it read

	errorsOnly bool
	cursor     int
	offset     int
	height     int
	top        int       // the screen row of the first timeline row, for clicks
	rows       []callRow // last drawn, for the keys
}

// callRow is one row of the timeline: a line, or one of its payloads under it (not selectable).
type callRow struct {
	text  string
	entry *domain.LogEntry
}

// callIdent identifies a call across two buffers: where and when it started, and what it asked.
type callIdent struct {
	start          time.Time
	method, target string
	pod            string
}

func identOf(c *domain.Call) callIdent {
	return callIdent{start: c.Start(), method: c.Method, target: c.Target, pod: c.Pod}
}

func (i callIdent) is(c *domain.Call) bool {
	return c.Start().Equal(i.start) && c.Method == i.method && c.Target == i.target && c.Pod == i.pod
}

// newFetchedCallScreen is the call of a calls-only journal: it reads the lines of the call's trace in its service
// when it is shown, bounded and confirmed like any correlation search (D-081). It reports why it cannot when the
// call has no trace to search.
func newFetchedCallScreen(m *Model, parent *logsScreen, c *domain.Call) (*callScreen, string) {
	if m.opts.Correlation == nil {
		return nil, "the correlation search is not available: a calls-only journal cannot read the lines of a call"
	}
	id, err := domain.ParseCorrelationID(c.TraceID)
	if err != nil {
		return nil, "this call's trace_id cannot be searched: " + err.Error()
	}
	f := newCorrelationScreen(m, id)
	f.corr.repo = parent.repo
	if !parent.window.IsHead() {
		f.window = parent.window // the journal's own window: the call is in it
	}
	f.containerMode = parent.containerMode
	f.repo = parent.repo
	s := &callScreen{logs: f, fetch: f, ident: identOf(c), key: c.Key()}
	f.owner = s
	s.take(c)
	return s, ""
}

// init starts the read: the plan, the confirmation when the environment asks for one, then the search.
func (s *callScreen) init(m *Model) tea.Cmd {
	if s.fetch == nil {
		return nil
	}
	return s.fetch.open(m)
}

// close stops the search a call that was left was still making.
func (s *callScreen) close() {
	if s.fetch != nil {
		s.fetch.close()
	}
}

func newCallScreen(l *logsScreen, c *domain.Call) *callScreen {
	s := &callScreen{logs: l, key: c.Key()}
	s.take(c)
	s.cacheKey = [3]uint64{uint64(l.buf.Len()), l.buf.FirstSeq(), l.buf.Dropped()}
	return s
}

// take snapshots c: its lines are copied, and its exchanges point at the copies.
func (s *callScreen) take(c *domain.Call) {
	s.lines = make([]domain.LogEntry, len(c.Lines))
	at := map[*domain.LogEntry]*domain.LogEntry{}
	for i, e := range c.Lines {
		s.lines[i] = *e
		at[e] = &s.lines[i]
	}
	cp := *c
	cp.Lines = make([]*domain.LogEntry, len(s.lines))
	for i := range s.lines {
		cp.Lines[i] = &s.lines[i]
	}
	ex := *c.Exchange
	ex.Request, ex.Response = at[c.Request], at[c.Response]
	cp.Exchange = &ex
	cp.Outbound = nil
	for _, o := range c.Outbound {
		oc := *o
		oc.Request, oc.Response = at[o.Request], at[o.Response]
		cp.Outbound = append(cp.Outbound, &oc)
	}
	s.call = cp
}

// refresh reads the call again when the buffer changed, so lines that arrive for it show; a call that left the
// buffer keeps its snapshot and says so.
func (s *callScreen) refresh() {
	b := s.logs.buf
	key := [3]uint64{uint64(b.Len()), b.FirstSeq(), b.Dropped()}
	if key == s.cacheKey || s.gone {
		return
	}
	s.cacheKey = key
	entries := make([]*domain.LogEntry, 0, b.Len())
	for i := range b.Len() {
		entries = append(entries, b.At(i))
	}
	for _, c := range domain.BuildJournal(entries).Calls {
		if (s.fetch == nil && c.Key() == s.key) || (s.fetch != nil && s.ident.is(c)) {
			s.take(c)
			return
		}
	}
	if s.fetch != nil { // not found (yet): what the journal held stays, and notes() says what is missing
		s.missing = s.fetch.corr != nil && s.fetch.corr.done
		return
	}
	s.gone = true
}

func (s *callScreen) crumbs() []string {
	return []string{"services", s.logs.repo, "journal", s.call.Method + " " + shortPath(s.call.Target)}
}

// shortPath is a target without its query string and cut for a breadcrumb.
func shortPath(target string) string {
	p, _, _ := strings.Cut(target, "?")
	return ansi.Truncate(domain.EscapeControls(p), 40, "…")
}

// ---- what the request did: the DID line ----------------------------------------------------------------------

var (
	reSQLVerb  = regexp.MustCompile(`(?is)^\s*(?:/\*.*?\*/\s*)?(select|insert|update|delete|with)\b`)
	reSQLTable = regexp.MustCompile("(?is)\\b(?:from|into|update)\\s+([\\w.\"`$]+)")
)

// didItem is one thing the request did, from the lines alone: a SQL statement (its verb and first table), a call it
// made, an error. No application word is interpreted (D-094): the language of the lines, not of an application.
type didItem struct {
	glyph, text string
	count       int
	level       domain.Level
}

// sqlAction is the verb and the first table of a SQL statement: "insert", "orders".
func sqlAction(stmt string) (verb, table string) {
	m := reSQLVerb.FindStringSubmatch(stmt)
	if m == nil {
		return "", ""
	}
	verb = strings.ToLower(m[1])
	if t := reSQLTable.FindStringSubmatch(stmt); t != nil {
		table = strings.Trim(t[1], "\"`")
	}
	return verb, table
}

// did summarises the call: its SQL in the order it ran (equal statements counted), the calls it made, its errors.
func (s *callScreen) did() []didItem {
	var out []didItem
	seen := map[string]int{}
	for _, e := range s.call.Lines {
		if e.Exchange != nil {
			continue
		}
		for _, p := range entryPayloads(e) {
			if p.kind != payloadSQL {
				continue
			}
			verb, table := sqlAction(p.text)
			if verb == "" {
				continue
			}
			label := strings.TrimSpace(verb + " " + table)
			if i, ok := seen[label]; ok {
				out[i].count++
				continue
			}
			seen[label] = len(out)
			out = append(out, didItem{glyph: "◆", text: label, count: 1})
		}
	}
	for _, x := range s.call.Outbound {
		status := x.Status
		if x.Response == nil {
			status = "no reply"
		}
		text := fmt.Sprintf("call %s %s → %s", x.Method, callee(x.Target), status)
		if x.Took > 0 {
			text += " (" + fmtTook(x.Took) + ")"
		}
		lvl := domain.LevelInfo
		if x.Failed() || x.Response == nil {
			lvl = domain.LevelError
		}
		out = append(out, didItem{glyph: "◇", text: text, count: 1, level: lvl})
	}
	if s.call.Errors > 0 {
		out = append(out, didItem{glyph: "✗", text: plural(s.call.Errors, "error"), count: 1, level: domain.LevelError})
	}
	if s.call.Warns > 0 {
		out = append(out, didItem{glyph: "▲", text: plural(s.call.Warns, "warning"), count: 1, level: domain.LevelWarn})
	}
	return out
}

func (d didItem) label() string {
	if d.count > 1 {
		return fmt.Sprintf("%s ×%d", d.text, d.count)
	}
	return d.text
}

// ---- drawing ---------------------------------------------------------------------------------------------------

func (s *callScreen) view(m *Model, w, h int) string {
	s.height = h
	s.refresh()
	s.top = 0
	t := &m.opts.Theme
	c := &s.call
	// title: the badges, the path, the duration
	took := ""
	if c.Took > 0 {
		took = fmtTook(c.Took)
		if c.Measured() {
			took = "~" + took
		}
	}
	right := t.statusBadge(c.Status, !c.NoReply()) + " " + padLeft(took, 8)
	pathW := max(w-verbBadgeWidth()-statusBadgeWidth()-8-6, 8)
	title := " " + t.verbBadge(c.Method) + " " + t.Bold.Render(padCells(ansi.Truncate(m.opts.Redactor.Redact(domain.EscapeControls(c.Target)), pathW, "…"), pathW)) + " " + right
	// context: what an auditor asks first
	ctx := []string{"at " + c.Start().Local().Format("15:04:05.000")}
	if c.Request != nil && c.Request.Exchange != nil && c.Request.Exchange.Caller != "" {
		ctx = append(ctx, "caller "+m.opts.Redactor.Redact(domain.EscapeControls(c.Request.Exchange.Caller)))
	}
	ctx = append(ctx, "pod "+shortPodName(c.Pod))
	for _, x := range c.Extras() {
		ctx = append(ctx, x.Label+" "+m.opts.Redactor.Redact(domain.EscapeControls(x.Value)))
	}
	ctx = append(ctx, s.basis()+" · "+plural(len(c.Lines), "line"))
	notes := s.noteLines()
	did := s.did()
	didLine := " " + t.Bold.Render("DID ")
	if len(did) == 0 {
		didLine += t.Dim.Render(" " + s.didNone())
	}
	for _, d := range did {
		style := t.Dim
		switch d.level {
		case domain.LevelError:
			style = t.Bad
		case domain.LevelWarn:
			style = t.Warn
		}
		didLine += " " + style.Render(d.glyph) + " " + d.label() + " "
	}
	rule := t.Rule.Render(strings.Repeat("─", w))
	head := []string{title, t.Dim.Render(ansi.Truncate(" "+strings.Join(ctx, "   "), w, "…"))}
	if c.TraceID != "" {
		// The whole trace id, on its own line: it is what one copies to search other tools.
		id := m.opts.Redactor.Redact(domain.EscapeControls(c.TraceID))
		head = append(head, ansi.Truncate(" "+t.Dim.Render("trace ")+t.Bold.Render(id), w, "…"))
	}
	head = append(head, ansi.Truncate(didLine, w, "…"))
	for i, n := range notes {
		if i == maxNoteLines-1 && len(notes) > maxNoteLines {
			head = append(head, t.Warn.Render(fmt.Sprintf(" … and %d more notes", len(notes)-i)))
			break
		}
		head = append(head, t.Warn.Render(ansi.Truncate(" "+n, w, "…")))
	}
	head = append(head, rule)
	body := max(h-len(head), 1)

	rows := s.timeline(m, w)
	s.rows = rows
	sel := s.selectable()
	s.cursor = min(s.cursor, max(len(sel)-1, 0))
	cursorRow := 0
	for i, n := 0, -1; i < len(rows); i++ {
		if rows[i].entry != nil {
			n++
			if n == s.cursor {
				cursorRow = i
				break
			}
		}
	}
	switch {
	case cursorRow < s.offset:
		s.offset = cursorRow
	case cursorRow >= s.offset+body:
		s.offset = cursorRow - body + 1
	}
	s.offset = max(min(s.offset, len(rows)-body), 0)
	s.top = 1 + len(head) // the header bar, then the call's own header
	out := slices.Clone(head)
	for i := s.offset; i < len(rows) && len(out) < h; i++ {
		text := rows[i].text
		if i == cursorRow {
			plain := ansi.Strip(text)
			text = t.Selected.Render(plain + strings.Repeat(" ", max(w-textWidth(plain), 0)))
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

// notes says what limits the call, as D-090 and D-091 do for the tree: a shared trace, a call that left the buffer.
func (s *callScreen) notes() string { return strings.Join(s.noteLines(), " · ") }

// maxNoteLines is how many lines of notes the header gives: the rest is counted, not cut mid-sentence.
const maxNoteLines = 4

// noteLines are the notes one to a line: each says one thing whole.
func (s *callScreen) noteLines() []string {
	c := &s.call
	var n []string
	n = append(n, s.fetchNotes()...)
	if c.Shared {
		n = append(n, "⇄ this trace was received more than once by this service: the lines and calls below are the trace's, not this request's alone")
	}
	if c.NoReply() {
		n = append(n, "○ no reply line was logged for this request")
	}
	if c.Partial() {
		n = append(n, "… the request line is not in the lines read")
	}
	if c.ByThread {
		n = append(n, "≈ no trace_id: these are the lines of the request's thread between its request and its reply (lines_by thread): inferred, not proven")
	}
	if c.ThreadRefused != "" {
		n = append(n, "lines by thread refused: "+threadWhy[c.ThreadRefused])
	}
	if s.gone {
		n = append(n, "partial: this call left the buffer; what is shown is what was read")
	}
	return n
}

// callee is a call the service made as the service it called and the path: rates /v1/eur. The host loses its
// domain, the query string goes: a long URL does not fit a DID line and its query is not what the call did.
func callee(target string) string {
	target = domain.EscapeControls(target)
	if i := strings.Index(target, "://"); i >= 0 {
		rest := target[i+3:]
		host, path, _ := strings.Cut(rest, "/")
		host, _, _ = strings.Cut(host, ":")
		host, _, _ = strings.Cut(host, ".")
		path, _, _ = strings.Cut(path, "?")
		return strings.TrimSpace(host + " /" + path)
	}
	return shortPath(target)
}

// fmtOffset is an offset from the first line: 0 ms rather than 0.0 ms.
func fmtOffset(d time.Duration) string {
	if d == 0 {
		return "0 ms"
	}
	return fmtTook(d)
}

func shortPodName(pod string) string {
	if i := strings.LastIndex(pod, "-"); i >= 0 && i < len(pod)-1 {
		return pod[i+1:]
	}
	return pod
}

// timeline draws every line of the call with its offset from the first one; the lines of an exchange are badge
// rows, the others the logs' rows. An opened payload is drawn under its line.
func (s *callScreen) timeline(m *Model, w int) []callRow {
	t := &m.opts.Theme
	c := &s.call
	start := c.Start()
	took := map[*domain.LogEntry]time.Duration{}
	for _, x := range append([]*domain.Exchange{c.Exchange}, c.Outbound...) {
		if x.Response != nil {
			took[x.Response] = x.Took
		}
	}
	var rows []callRow
	for _, e := range c.Lines {
		if s.errorsOnly && e.Exchange == nil && e.Level != domain.LevelError && e.Level != domain.LevelWarn {
			continue
		}
		off := e.Time.Sub(start)
		offText := "+" + fmtOffset(max(off, 0))
		if off < 0 {
			offText = "−" + fmtOffset(-off)
		}
		gutter := " "
		switch e.Level {
		case domain.LevelError:
			gutter = t.Bad.Render("▌")
		case domain.LevelWarn:
			gutter = t.Warn.Render("▏")
		}
		left := " " + t.Dim.Render(padLeft(offText, 9)) + gutter
		avail := max(w-12, 10)
		var text string
		if p := e.Exchange; p != nil {
			text = left + s.exchangeText(m, e, took[e], avail)
		} else {
			lvl := padCells(levelWord(e.Level), 5)
			logger := padCells(ansi.Truncate(shortLogger(e.Logger), 16, "…"), 16)
			msg := m.opts.Redactor.Redact(firstLine(domain.EscapeControls(e.Message)))
			text = left + t.levelBadge(e.Level).Render(lvl) + " " + t.Logger.Render(logger) + " " + ansi.Truncate(msg, max(avail-23, 8), "…")
			if c.ByThread { // inferred: drawn dim, so it is never read as proven
				text = left + t.Dim.Render(ansi.Strip(lvl+" "+logger+" "+ansi.Truncate(msg, max(avail-23, 8), "…")))
			}
		}
		if len(entryPayloads(e)) > 0 && !s.logs.opened[e.Seq] {
			text = ansi.Truncate(text, w-4, "…") + t.Dim.Render(" ▸"+m.label(ActPayload))
		}
		rows = append(rows, callRow{text: ansi.Truncate(text, w, "…"), entry: e})
		if s.logs.opened[e.Seq] {
			for _, r := range s.logs.payloadRows(m, e, "          ", w) {
				rows = append(rows, callRow{text: r})
			}
		}
	}
	if len(rows) == 0 {
		rows = append(rows, callRow{text: t.Dim.Render("  no line in this view: e shows the errors only, a shows every line")})
	}
	return rows
}

// exchangeText is the badge row of an exchange line.
func (s *callScreen) exchangeText(m *Model, e *domain.LogEntry, took time.Duration, avail int) string {
	t := &m.opts.Theme
	p := e.Exchange
	target := m.opts.Redactor.Redact(domain.EscapeControls(p.Target))
	dur := ""
	if took > 0 {
		dur = padLeft(fmtTook(took), 9)
	}
	status := func() string { return t.statusBadge(p.Status, true) }
	switch {
	case p.Role == domain.ExchangeComplete:
		return t.Dim.Render("↔ call ") + t.verbBadge(p.Method) + " " + ansi.Truncate(target, max(avail-verbBadgeWidth()-statusBadgeWidth()-22, 8), "…") + " " + status() + dur
	case p.Direction == domain.Inbound && p.Role == domain.ExchangeRequest:
		return t.Bold.Render("→ request ") + t.verbBadge(p.Method) + " " + ansi.Truncate(target, max(avail-verbBadgeWidth()-14, 8), "…")
	case p.Direction == domain.Inbound:
		return t.Bold.Render("← reply   ") + status() + dur
	case p.Role == domain.ExchangeRequest:
		return t.Dim.Render("⇢ call    ") + t.verbBadge(p.Method) + " " + ansi.Truncate(target, max(avail-verbBadgeWidth()-14, 8), "…")
	}
	return t.Dim.Render("⇠ reply   ") + status() + dur
}

func levelWord(l domain.Level) string {
	switch l {
	case domain.LevelError:
		return "ERROR"
	case domain.LevelWarn:
		return "WARN"
	case domain.LevelInfo:
		return "INFO"
	case domain.LevelDebug:
		return "DEBUG"
	}
	return ""
}

// shortLogger is the last segment of a logger name.
func shortLogger(l string) string {
	if i := strings.LastIndex(l, "."); i >= 0 && i < len(l)-1 {
		return l[i+1:]
	}
	return l
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// selectable are the rows the cursor moves on.
func (s *callScreen) selectable() []callRow {
	var out []callRow
	for _, r := range s.rows {
		if r.entry != nil {
			out = append(out, r)
		}
	}
	return out
}

func (s *callScreen) current() *domain.LogEntry {
	sel := s.selectable()
	if s.cursor < 0 || s.cursor >= len(sel) {
		return nil
	}
	return sel[s.cursor].entry
}

func (s *callScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch mm := msg.(type) {
	case tea.MouseWheelMsg:
		switch mm.Button {
		case tea.MouseWheelDown:
			s.cursor = min(s.cursor+3, max(len(s.selectable())-1, 0))
		case tea.MouseWheelUp:
			s.cursor = max(s.cursor-3, 0)
		}
		return true, nil
	case tea.MouseClickMsg:
		if ev := mm.Mouse(); ev.Button == tea.MouseLeft {
			s.clickLine(ev.Y)
		}
		return true, nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		if s.fetch != nil { // the search's messages are for the hidden screen
			return s.fetch.updateCorrelation(m, msg)
		}
		return false, nil
	}
	keys, key := m.opts.Keys, k.String()
	// The rows as they are now: keys can come faster than frames (D-091).
	_, s.rows = s.layoutRows(m)
	n := len(s.selectable())
	switch {
	case keys.Is(key, ActDown):
		s.cursor = min(s.cursor+1, max(n-1, 0))
	case keys.Is(key, ActUp):
		s.cursor = max(s.cursor-1, 0)
	case keys.Is(key, ActPageDown):
		s.cursor = min(s.cursor+max(s.height-5, 1), max(n-1, 0))
	case keys.Is(key, ActPageUp):
		s.cursor = max(s.cursor-max(s.height-5, 1), 0)
	case keys.Is(key, ActTop):
		s.cursor = 0
	case keys.Is(key, ActBottom):
		s.cursor = max(n-1, 0)
	case keys.Is(key, ActErrorsOnly):
		s.errorsOnly = true
		s.cursor, s.offset = 0, 0
		m.flash("errors, warnings and exchanges only")
	case keys.Is(key, ActAllLevels):
		s.errorsOnly = false
		m.flash("every line")
	case keys.Is(key, ActOpen) && s.fetch != nil:
		m.flash("zoom is not available on a call read on demand: ctrl+g shows its trace across services, O opens a payload")
	case keys.Is(key, ActOpen):
		if e := s.current(); e != nil {
			if _, inBuffer := s.logs.entryBySeq(e.Seq); !inBuffer {
				m.flash("this line left the buffer: it can no longer be zoomed")
				return true, nil
			}
			return true, m.push(newZoomScreen(s.logs, e.Seq))
		}
	case keys.Is(key, ActPayload):
		if e := s.current(); e != nil {
			s.togglePayload(m, e)
		}
	case keys.Is(key, ActCorrelationFromLine):
		if e := s.current(); e != nil {
			return true, m.openCorrelationFor(e)
		}
	case keys.Is(key, ActCopy):
		return true, m.copyText(cleanCopy(m.opts.Redactor.Redact(s.auditText(m))), "audit of the call", "as text")
	case keys.Is(key, ActCopyRaw):
		return true, m.copyText(cleanCopy(m.opts.Redactor.Redact(rawLines(&s.call))), "raw lines of the call", "raw")
	case keys.Is(key, ActSave):
		return true, s.save(m)
	default:
		return false, nil
	}
	return true, nil
}

// layoutRows draws the rows at the last width, for the keys.
func (s *callScreen) layoutRows(m *Model) (string, []callRow) {
	return "", s.timeline(m, max(m.width, 80))
}

// togglePayload opens or closes the payloads of a line of the call, as O does in the logs.
func (s *callScreen) togglePayload(m *Model, e *domain.LogEntry) {
	if s.logs.opened[e.Seq] {
		delete(s.logs.opened, e.Seq)
		return
	}
	if len(entryPayloads(e)) == 0 {
		m.flash("no JSON or SQL in this line")
		return
	}
	if s.logs.opened == nil {
		s.logs.opened = map[uint64]bool{}
	}
	s.logs.opened[e.Seq] = true
}

// ---- the audit text ----------------------------------------------------------------------------------------------

// auditText is the call as plain text: what was asked, what it did, every line in order. The caller redacts it.
func (s *callScreen) auditText(m *Model) string {
	c := &s.call
	var b strings.Builder
	status := c.Status
	if c.NoReply() {
		status = "no reply"
	}
	fmt.Fprintf(&b, "CALL  %s %s  →  %s", c.Method, domain.EscapeControls(c.Target), status)
	if c.Took > 0 {
		fmt.Fprintf(&b, "  (%s)", fmtTook(c.Took))
	}
	fmt.Fprintf(&b, "\nservice %s · env %s · pod %s · at %s\n", s.logs.repo, m.env.Name, c.Pod, c.Start().Format(time.RFC3339Nano))
	if c.Request != nil && c.Request.Exchange != nil && c.Request.Exchange.Caller != "" {
		fmt.Fprintf(&b, "caller %s\n", domain.EscapeControls(c.Request.Exchange.Caller))
	}
	if c.TraceID != "" {
		fmt.Fprintf(&b, "trace_id %s\n", c.TraceID)
	}
	fmt.Fprintf(&b, "%s · %s\n", s.basis(), plural(len(c.Lines), "line"))
	if ex := c.Extras(); len(ex) > 0 {
		b.WriteString("audit")
		for _, x := range ex {
			fmt.Fprintf(&b, " %s=%s", x.Label, domain.EscapeControls(x.Value))
		}
		b.WriteByte('\n')
	}
	if n := s.notes(); n != "" {
		b.WriteString(n + "\n")
	}
	b.WriteString("\nDID\n")
	did := s.did()
	if len(did) == 0 {
		b.WriteString("  " + s.didNone() + "\n")
	}
	for _, d := range did {
		fmt.Fprintf(&b, "  %s %s\n", d.glyph, d.label())
	}
	b.WriteString("\nTIMELINE\n")
	start := c.Start()
	for _, e := range c.Lines {
		off := e.Time.Sub(start)
		fmt.Fprintf(&b, "%+9s  ", fmtSignedTook(off))
		if p := e.Exchange; p != nil {
			fmt.Fprintf(&b, "%s %s %s %s\n", exchangeWord(p), p.Method, domain.EscapeControls(p.Target), p.Status)
			continue
		}
		fmt.Fprintf(&b, "%-5s %s: %s\n", levelWord(e.Level), e.Logger, firstLine(domain.EscapeControls(e.Message)))
	}
	return b.String()
}

func exchangeWord(p *domain.ExchangePart) string {
	switch {
	case p.Role == domain.ExchangeComplete:
		return "call "
	case p.Direction == domain.Inbound && p.Role == domain.ExchangeRequest:
		return "request"
	case p.Direction == domain.Inbound:
		return "reply  "
	case p.Role == domain.ExchangeRequest:
		return "call → "
	}
	return "reply ← "
}

func fmtSignedTook(d time.Duration) string {
	if d < 0 {
		return "-" + fmtOffset(-d)
	}
	return "+" + fmtOffset(d)
}

// save writes the audit text to a file, as ctrl+s saves lines: under save.dir, private, redacted.
func (s *callScreen) save(m *Model) tea.Cmd {
	return saveText(m, "the audit of the call", safeName(s.logs.repo)+"-"+safeName(m.env.Name)+"-call-"+m.opts.Now().Format("20060102-150405")+".txt",
		cleanCopy(m.opts.Redactor.Redact(s.auditText(m))))
}

// saveText writes text, already redacted, to a new file called name under save.dir (read only for the cluster: a file
// of the user's disk), and says where.
func saveText(m *Model, what, name, text string) tea.Cmd {
	if m.opts.Files == nil {
		m.flash("saving is not available")
		return nil
	}
	files, ctx := m.opts.Files, m.opts.Context
	m.flash("saving " + what + "…")
	return func() tea.Msg {
		var n countWriter
		path, err := files.Save(ctx, name, func(out io.Writer) error {
			n.w = out
			_, err := io.WriteString(&n, text)
			return err
		})
		return saveDoneMsg{path: path, lines: strings.Count(text, "\n"), bytes: n.n, err: err}
	}
}

func (s *callScreen) statusLeft(m *Model) string {
	t := &m.opts.Theme
	bar := t.Status
	if m.env.Production {
		bar = t.StatusProd
	}
	c := &s.call
	parts := []string{plural(len(c.Lines), "line")}
	if n := len(c.Outbound); n > 0 {
		parts = append(parts, plural(n, "call")+" made")
	}
	if c.Errors > 0 {
		parts = append(parts, plural(c.Errors, "error"))
	}
	if s.errorsOnly {
		parts = append(parts, "errors only")
	}
	return t.Chip.Render("CALL") + bar.Render("  "+strings.Join(parts, "  ·  "))
}

func (s *callScreen) hints(m *Model) []hint {
	return []hint{
		m.pair(ActDown, ActUp, "move"), m.h(ActOpen, "zoom"), m.h(ActPayload, "payload"), m.h(ActErrorsOnly, "errors"),
		m.h(ActCorrelationFromLine, "all services"), m.h(ActCopy, "copy audit"), m.h(ActCopyRaw, "raw"), m.h(ActSave, "save"), m.h(ActBack, "back"), m.h(ActHelp, "help"),
	}
}

func (s *callScreen) prompt(*Model) string { return "" }

// threadWhy says why a call that asked for the lines of its thread did not get them.
var threadWhy = map[string]string{
	"overlap":   "another call ran on its thread at the same time (async or reactive code): its lines cannot be told apart",
	"no reply":  "its reply was not logged, so where it ended is not known",
	"no thread": "its lines carry no thread",
}

// basis says how the lines of the call were found: what an auditor must know to trust them.
func (s *callScreen) basis() string {
	switch {
	case s.call.TraceID != "":
		return "lines by trace_id"
	case s.call.ByThread:
		return "lines by thread, inferred"
	}
	return "no trace_id: only the request and the reply are known"
}

// fetchNotes says where the lines of a call read on demand are: being read, cut, or not found. It is empty for a call
// of the journal's own buffer.
func (s *callScreen) fetchNotes() []string {
	f := s.fetch
	if f == nil || f.corr == nil {
		return nil
	}
	c := f.corr
	var n []string
	switch {
	case f.err != nil:
		n = append(n, "reading its lines failed: "+f.err.Error())
	case c.confirming:
		n = append(n, "its lines are read from the cluster once you confirm")
	case !c.done:
		p := c.progress
		n = append(n, fmt.Sprintf("reading its lines from this service's logs: %d of %d containers, %d lines read, %d found", p.ContainersDone, p.Containers, p.Lines, p.Matches))
	case c.plan != nil && c.plan.Containers == 0:
		n = append(n, "no container of this service can be read: its lines are not available")
	case s.missing:
		n = append(n, "partial: no other line of its trace was found in this service's logs (older than the window, or cut by the search)")
	}
	n = append(n, c.notices...) // the search's own: a container cut or not read

	return n
}

// clickLine puts the cursor on the line drawn at screen row y: the rows of an opened payload belong to their line.
func (s *callScreen) clickLine(y int) {
	r := s.offset + y - s.top
	if r < 0 || r >= len(s.rows) {
		return
	}
	n := -1
	for i := 0; i <= r; i++ {
		if s.rows[i].entry != nil {
			n++
		}
	}
	s.cursor = max(n, 0)
}

// didNone says why DID is empty. For a call whose lines were not read (yet), empty is not "it did nothing": it is
// "not known", and the audit must never say the first when it is the second.
func (s *callScreen) didNone() string {
	if f := s.fetch; f != nil && f.corr != nil {
		switch {
		case f.err != nil || (f.corr.done && s.missing) || (f.corr.plan != nil && f.corr.plan.Containers == 0):
			return "unknown: the lines of this call could not be read"
		case !f.corr.done:
			return "unknown until its lines are read"
		}
	}
	return "nothing recognised in these lines (no SQL, no call made, no error)"
}
