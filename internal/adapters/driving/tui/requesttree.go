package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// requestScreen is the request tree (D-090): one request as the current
// service logged it, the calls it made with their bodies and replies, as a
// waterfall. It reads the lines of the logs screen's buffer with the
// trace's id: what the service logged, nothing from other services.
type requestScreen struct {
	logs    *logsScreen
	traceID string

	tree     domain.RequestTree
	seen     bool      // the tree had lines once: when it has none now, they left the buffer (M25 H-8)
	cut      bool      // the oldest line of the buffer is this trace's, and older ones were dropped: the tree may be partial
	cacheKey [3]uint64 // buffer length, first sequence, dropped: when they change, the tree is built again

	open   map[uint64]bool // exchanges showing their bodies, by the sequence of their first line
	cursor int             // index in the selectable rows
	offset int             // first drawn row
	height int
	width  int       // of the last frame
	rows   []treeRow // last drawn rows, for the keys
}

// treeRow is one row of the tree: an exchange, a line, or a detail of an
// opened exchange or of the reply sent to the caller. A detail row is
// selectable too, so the cursor walks a long body to its end (D-095); enter
// on it zooms the line it was read from (from).
type treeRow struct {
	text  string
	bar   string // the waterfall, kept in its colors on the cursor row
	x     *domain.Exchange
	entry *domain.LogEntry
	from  *domain.LogEntry
}

func (r treeRow) selectable() bool { return r.x != nil || r.entry != nil || r.from != nil }

func newRequestScreen(l *logsScreen, traceID string) *requestScreen {
	return &requestScreen{logs: l, traceID: traceID, open: map[uint64]bool{}}
}

func (s *requestScreen) crumbs() []string {
	return []string{"services", s.logs.repo, "logs", "request " + shortID(s.traceID)}
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12] + "…"
	}
	return id
}

// build reads the trace's lines from the buffer, when it changed.
func (s *requestScreen) build() {
	b := s.logs.buf
	key := [3]uint64{uint64(b.Len()), b.FirstSeq(), b.Dropped()}
	if key == s.cacheKey && s.cacheKey != [3]uint64{} {
		return
	}
	s.cacheKey = key
	var lines []*domain.LogEntry
	for i := range b.Len() {
		if e := b.At(i); e.TraceID == s.traceID {
			lines = append(lines, e)
		}
	}
	s.tree = domain.BuildRequestTree(lines)
	s.seen = s.seen || len(s.tree.Inbound)+len(s.tree.Outbound) > 0
	s.cut = b.Dropped() > 0 && len(lines) > 0 && lines[0].Seq == b.FirstSeq()
}

func (s *requestScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false, nil
	}
	keys, key := m.opts.Keys, k.String()
	// The rows as they are now: keys can come faster than frames, and
	// the previous key may have opened or closed a call.
	_, s.rows = s.layout(m, cmp.Or(s.width, 120))
	sel := s.selectable()
	switch {
	case keys.Is(key, ActDown):
		s.cursor = min(s.cursor+1, max(len(sel)-1, 0))
	case keys.Is(key, ActUp):
		s.cursor = max(s.cursor-1, 0)
	case keys.Is(key, ActPageDown):
		s.cursor = min(s.cursor+max(s.height-2, 1), max(len(sel)-1, 0))
	case keys.Is(key, ActPageUp):
		s.cursor = max(s.cursor-max(s.height-2, 1), 0)
	case keys.Is(key, ActTop):
		s.cursor = 0
	case keys.Is(key, ActBottom):
		s.cursor = max(len(sel)-1, 0)
	case keys.Is(key, ActOpen):
		if s.cursor >= len(sel) {
			return true, nil
		}
		switch r := sel[s.cursor]; {
		case r.x != nil:
			id := exchangeID(r.x)
			s.open[id] = !s.open[id]
		case r.entry != nil:
			return true, m.push(newZoomScreen(s.logs, r.entry.Seq))
		case r.from != nil:
			return true, m.push(newZoomScreen(s.logs, r.from.Seq))
		}
	default:
		return false, nil
	}
	return true, nil
}

// selectable returns the rows the cursor moves on, from the last drawing.
func (s *requestScreen) selectable() []treeRow {
	var out []treeRow
	for _, r := range s.rows {
		if r.selectable() {
			out = append(out, r)
		}
	}
	return out
}

func exchangeID(x *domain.Exchange) uint64 {
	if x.Request != nil {
		return x.Request.Seq
	}
	return x.Response.Seq
}

// item is a child of the tree: an exchange or a line, placed in time.
type item struct {
	at    time.Time
	x     *domain.Exchange
	entry *domain.LogEntry
}

// layout returns the header and the rows of the tree at width w; no rows
// for an empty tree.
func (s *requestScreen) layout(m *Model, w int) (string, []treeRow) {
	t := &m.opts.Theme
	s.build()
	tr := &s.tree
	if len(tr.Inbound)+len(tr.Outbound) == 0 {
		return "", nil
	}
	g := newTreeGeometry(w, tr)
	var rows []treeRow
	head := g.header(t)
	var children []item
	var roots []*domain.Exchange
	if tr.Attributed() {
		roots = tr.Inbound
		for _, x := range tr.Outbound {
			children = append(children, item{at: x.Start(), x: x})
		}
	} else {
		for _, x := range append(append([]*domain.Exchange{}, tr.Inbound...), tr.Outbound...) {
			children = append(children, item{at: x.Start(), x: x})
		}
	}
	for _, e := range tr.Lines {
		if e.Level == domain.LevelError || e.Level == domain.LevelWarn {
			children = append(children, item{at: e.Time, entry: e})
		}
	}
	sortItems(children)
	// The reply the service sent to its caller, when it is JSON: shown at the end of the tree, opened, so the
	// flow reads from the request to what the caller got back (D-095).
	reply := replyToCaller(roots)
	for _, x := range roots {
		rows = append(rows, s.exchangeRow(m, g, x, "", true))
		rows = append(rows, s.details(m, g, x, "    ", x == reply)...)
	}
	indent := "   "
	if len(roots) == 0 {
		why := "the request that started the trace is not in the loaded lines"
		if len(tr.Inbound) > 1 {
			why = fmt.Sprintf("the service received this trace %d times: calls are not attributed to one", len(tr.Inbound))
		}
		rows = append(rows, treeRow{text: " " + t.Bold.Render("trace "+shortID(s.traceID)) + t.Dim.Render("   "+why)})
	}
	for i, c := range children {
		last := i == len(children)-1 && reply == nil
		branch, cont := "├─ ", "│  "
		if last {
			branch, cont = "└─ ", "   "
		}
		prefix := indent[:1] + m.dim().paint(branch)
		if c.x != nil {
			rows = append(rows, s.exchangeRow(m, g, c.x, prefix, false))
			rows = append(rows, s.details(m, g, c.x, "  "+m.dim().paint(cont)+"   ", false)...)
		} else {
			rows = append(rows, s.lineRow(m, g, c.entry, prefix))
		}
	}
	if reply != nil {
		rows = append(rows, s.replyRows(m, g, reply, " "+indent[:1]+m.dim().paint("└─ "))...)
	}
	return head, rows
}

// replyToCaller returns the request whose reply to the caller is drawn at the end of the tree: the one request
// the service received, when its reply was logged with a JSON body; nil otherwise.
func replyToCaller(roots []*domain.Exchange) *domain.Exchange {
	if len(roots) != 1 {
		return nil
	}
	x := roots[0]
	if x.Response == nil || !isJSONBody(x.ResponseBody) {
		return nil
	}
	return x
}

// replyRows draws the reply sent to the caller: a title, then its JSON body pretty printed, every row zooming
// the reply's line.
func (s *requestScreen) replyRows(m *Model, g treeGeometry, x *domain.Exchange, prefix string) []treeRow {
	t := &m.opts.Theme
	status := t.Ok.Render(orDash(x.Status))
	switch {
	case x.Failed():
		status = t.Bad.Render(orDash(x.Status))
	case x.Rejected():
		status = t.Warn.Render(x.Status)
	}
	head := prefix + t.Bold.Render("← reply to the caller") + "  " + status +
		m.dim().paint("  ·  json  ·  "+x.Response.Time.In(m.location()).Format("15:04:05.000")+"  pod "+podShortID(x.Response.Pod))
	rows := []treeRow{{text: ansi.Truncate(head, g.w, "…"), from: x.Response}}
	for _, l := range bodyLines(m, x.ResponseBody) {
		rows = append(rows, treeRow{text: ansi.Truncate("       "+l, g.w, "…"), from: x.Response})
	}
	return rows
}

func (s *requestScreen) view(m *Model, w, h int) string {
	s.height, s.width = h, w
	t := &m.opts.Theme
	s.build()
	tr := &s.tree
	if len(tr.Inbound)+len(tr.Outbound) == 0 {
		s.rows = nil
		msg := t.Dim.Render("no request or reply line with trace_id "+s.traceID+" in the loaded lines") + "\n" +
			t.Dim.Render("describe the lines of your HTTP filter and clients with exchanges in the format (docs/CONFIG.md)")
		if s.seen {
			// It had lines: newer ones pushed them out of the buffer. That is not a fault of the format
			// (M25 H-8: the old text sent the user to the exchange rules).
			msg = t.Dim.Render("the lines of this request left the buffer: "+plural(s.logs.buf.Len(), "newer line")+" held, "+
				strconv.FormatUint(s.logs.buf.Dropped(), 10)+" dropped") + "\n" +
				t.Dim.Render("raise logs.buffer_lines, or open the request again from a shorter window")
		}
		return centered(msg, w, h)
	}
	head, rows := s.layout(m, w)
	s.rows = rows
	// The cursor: highlighted, and kept in view.
	sel := s.selectable()
	s.cursor = min(s.cursor, max(len(sel)-1, 0))
	cursorRow := 0
	for i, n := 0, -1; i < len(rows); i++ {
		if rows[i].selectable() {
			n++
			if n == s.cursor {
				cursorRow = i
				break
			}
		}
	}
	body := h - 1
	switch {
	case cursorRow < s.offset:
		s.offset = cursorRow
	case cursorRow >= s.offset+body:
		s.offset = cursorRow - body + 1
	}
	s.offset = max(min(s.offset, len(rows)-body), 0)
	out := []string{head}
	for i := s.offset; i < len(rows) && len(out) < h; i++ {
		text, bar := rows[i].text, rows[i].bar
		if i == cursorRow {
			plain := ansi.Strip(text)
			fill := w - textWidth(plain) - textWidth(ansi.Strip(bar))
			text = t.Selected.Render(plain)
			if bar == "" {
				text = t.Selected.Render(plain + strings.Repeat(" ", max(fill, 0)))
			}
		}
		out = append(out, text+bar)
	}
	return strings.Join(out, "\n")
}

func sortItems(items []item) {
	for i := 1; i < len(items); i++ { // few items, stable
		for j := i; j > 0 && items[j].at.Before(items[j-1].at); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// treeGeometry is the column layout of the tree and the scale of its
// waterfall.
type treeGeometry struct {
	w, label, status, took, bar int
	start                       time.Time
	span                        time.Duration
}

func newTreeGeometry(w int, tr *domain.RequestTree) treeGeometry {
	g := treeGeometry{w: w, status: 9, took: 10}
	g.bar = min(max(w/4, 10), 48)
	if w < 80 {
		g.bar = 0
	}
	g.label = w - 1 - g.status - g.took - g.bar - 3
	g.start = tr.Start
	end := tr.End
	for _, x := range append(append([]*domain.Exchange{}, tr.Inbound...), tr.Outbound...) {
		if e := x.Start().Add(x.Took); e.After(end) {
			end = e
		}
	}
	g.span = max(end.Sub(g.start), time.Millisecond)
	return g
}

func (g treeGeometry) header(t *Theme) string {
	head := " " + padRight("REQUEST / CALL", g.label) + " " + padCells("STATUS", g.status) + padCells("TOOK", g.took) + "  "
	if g.bar > 0 {
		scale := "0" + strings.Repeat(" ", max(g.bar-1-len(fmtTook(g.span)), 1)) + fmtTook(g.span)
		head += scale
	}
	return headText(t, head, g.w)
}

// cell lays a label, a status and a duration out in the columns; the bar
// follows them.
func (g treeGeometry) cell(label, status, took string) string {
	label = ansi.Truncate(label, g.label, "…")
	pad := strings.Repeat(" ", max(g.label-textWidth(label), 0))
	return " " + label + pad + " " + padCells(status, g.status) + padCells(took, g.took) + "  "
}

func padLeft(s string, n int) string {
	if w := textWidth(s); w < n {
		return strings.Repeat(" ", n-w) + s
	}
	return s
}

// cols returns the waterfall columns of [from, to).
func (g treeGeometry) cols(from, to time.Time) (int, int) {
	at := func(t time.Time) int {
		return int(float64(t.Sub(g.start)) / float64(g.span) * float64(g.bar))
	}
	a := min(max(at(from), 0), g.bar-1)
	b := min(max(at(to), a+1), g.bar)
	return a, b
}

func (s *requestScreen) exchangeRow(m *Model, g treeGeometry, x *domain.Exchange, prefix string, root bool) treeRow {
	t := &m.opts.Theme
	dir := m.dim().paint(x.Direction.String() + " ")
	what := strings.TrimSpace(x.Method + " " + x.Target)
	if what == "" {
		what = x.Rule
	}
	label := prefix + dir
	if root {
		label += t.Bold.Render(what)
	} else {
		label += what
	}
	status, took := "", ""
	style := t.Info
	switch {
	case x.Response == nil:
		status, style = t.Warn.Render("no reply"), t.Warn
	case x.Failed():
		status, style = t.Bad.Render(orDash(x.Status)), t.Bad
	case x.Rejected():
		status, style = t.Warn.Render(x.Status), t.Warn
	default:
		status = t.Ok.Render(orDash(x.Status))
	}
	if x.Request == nil {
		label += m.dim().paint("  (request before the loaded lines)")
	}
	switch {
	case x.TookLogged:
		took = fmtTook(x.Took)
	case x.Response != nil && x.Request != nil:
		took = "~" + fmtTook(x.Took) // measured between the lines
	}
	bar := ""
	if g.bar > 0 {
		from := x.Start()
		to := x.Start().Add(x.Took)
		fill := "█"
		if x.Response == nil {
			to, fill = g.start.Add(g.span), "░" // still open in the lines read
		}
		a, b := g.cols(from, to)
		bar = strings.Repeat(" ", a) + style.Render(strings.Repeat(fill, b-a))
	}
	return treeRow{text: g.cell(label, status, took), bar: bar, x: x}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func (s *requestScreen) lineRow(m *Model, g treeGeometry, e *domain.LogEntry, prefix string) treeRow {
	t := &m.opts.Theme
	label := prefix + m.ink(levelInkKey(e.Level), func() lipgloss.Style { return t.levelBadge(e.Level) }).paint(e.Level.String()) + " " + ansi.Strip(safeText(oneLine(e.Message)))
	bar := ""
	if g.bar > 0 {
		a, _ := g.cols(e.Time, e.Time)
		bar = strings.Repeat(" ", a) + t.levelStyle(e.Level).Render("◆")
	}
	return treeRow{text: g.cell(label, "", "+"+fmtTook(e.Time.Sub(g.start))), bar: bar, entry: e}
}

func oneLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

// details are the rows of an opened exchange: its request and its reply,
// when and where they were logged, and their bodies.
func (s *requestScreen) details(m *Model, g treeGeometry, x *domain.Exchange, indent string, replyBelow bool) []treeRow {
	if !s.open[exchangeID(x)] {
		return nil
	}
	t := &m.opts.Theme
	var rows []treeRow
	var from *domain.LogEntry
	add := func(text string) {
		rows = append(rows, treeRow{text: ansi.Truncate(indent+text, g.w, "…"), from: from})
	}
	part := func(arrow, what string, e *domain.LogEntry, meta, body string) {
		from = e
		if e == nil {
			add(m.dim().paint(arrow + " " + what + ": not in the loaded lines"))
			return
		}
		head := t.Bold.Render(arrow+" "+what) + m.dim().paint("  "+e.Time.In(m.location()).Format("15:04:05.000")+"  pod "+podShortID(e.Pod))
		if meta != "" {
			head += m.dim().paint("  ·  " + meta)
		}
		add(head)
		if body == "" {
			add(m.dim().paint("    no body logged"))
			return
		}
		if what == "reply" && replyBelow {
			add(m.dim().paint("    body at the end of the tree"))
			return
		}
		for _, l := range bodyLines(m, body) {
			add("    " + l)
		}
	}
	part("→", "request", x.Request, x.Rule, x.RequestBody)
	meta := orDash(x.Status)
	switch {
	case x.TookLogged:
		meta += "  ·  " + fmtTook(x.Took) + " logged"
	case x.Request != nil && x.Response != nil:
		meta += "  ·  " + fmtTook(x.Took) + " between the lines"
	}
	part("←", "reply", x.Response, meta, x.ResponseBody)
	return rows
}

// bodyLines draws a body: JSON pretty printed, other text as logged, one
// row a line.
func bodyLines(m *Model, body string) []string {
	if isJSONBody(body) {
		return payload{kind: payloadJSON, text: body}.prettyLines(m.payloadInks())
	}
	return strings.Split(ansi.Strip(safeText(body)), "\n")
}

// isJSONBody tells a body that is a JSON object or array.
func isJSONBody(body string) bool {
	b := strings.TrimSpace(body)
	return b != "" && (b[0] == '{' || b[0] == '[') && json.Valid([]byte(b))
}

// fmtTook writes a duration short: 0.4 ms, 148 ms, 1.24 s.
func fmtTook(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	case d < time.Second:
		return fmt.Sprintf("%d ms", d/time.Millisecond)
	case d < time.Minute:
		return fmt.Sprintf("%.2f s", d.Seconds())
	}
	return d.Round(time.Second).String()
}

func (s *requestScreen) statusLeft(m *Model) string {
	t := &m.opts.Theme
	bar := t.Status
	if m.env.Production {
		bar = t.StatusProd
	}
	s.build()
	tr := &s.tree
	parts := []string{"trace " + s.traceID}
	if n := len(tr.Inbound); n > 0 {
		parts = append(parts, plural(n, "request")+" received")
	}
	failed, open, measured := 0, 0, false
	for _, x := range append(append([]*domain.Exchange{}, tr.Inbound...), tr.Outbound...) {
		measured = measured || (!x.TookLogged && x.Request != nil && x.Response != nil)
		if x.Direction == domain.Inbound {
			continue
		}
		switch {
		case x.Response == nil:
			open++
		case x.Failed():
			failed++
		}
	}
	parts = append(parts, plural(len(tr.Outbound), "call"))
	out := t.Chip.Render("REQUEST") + bar.Render("  "+strings.Join(parts, "  ·  "))
	if failed > 0 {
		out += bar.Render("  ·  ") + t.Bad.Inherit(bar).Render(fmt.Sprintf("%d failed", failed))
	}
	if open > 0 {
		out += bar.Render("  ·  ") + t.Warn.Inherit(bar).Render(fmt.Sprintf("%d without reply", open))
	}
	if measured {
		out += bar.Render("  ·  ~ measured between lines")
	}
	if s.cut {
		out += bar.Render("  ·  ") + t.Warn.Inherit(bar).Render("partial: older lines left the buffer")
	}
	return out
}

func (s *requestScreen) hints(m *Model) []hint {
	return []hint{m.pair(ActDown, ActUp, "move"), m.h(ActOpen, "bodies / zoom"), m.h(ActBack, "back"), m.h(ActHelp, "help")}
}

func (s *requestScreen) prompt(*Model) string { return "" }

// openRequestTree opens the tree of the cursor line's request.
func (l *logsScreen) openRequestTree(m *Model) tea.Cmd {
	e, ok := l.entryAt(l.displayCursor())
	if !ok {
		return nil
	}
	return l.requestTreeFor(m, e)
}

// requestTreeFor opens the tree of e's request.
func (l *logsScreen) requestTreeFor(m *Model, e *domain.LogEntry) tea.Cmd {
	if l.corr != nil {
		m.flash("the request tree is per service: open it from the logs of a service")
		return nil
	}
	if e.TraceID == "" {
		m.flash("this line has no trace_id: map fields.trace_id in its format")
		return nil
	}
	return m.push(newRequestScreen(l, e.TraceID))
}
