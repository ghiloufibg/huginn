package tui

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// M26 phase 3: a calls-only journal keeps the calls and reads a call's lines from the cluster when it is opened.

func fetchTrace(n int) string { return fmt.Sprintf("trace-%04d-abcdef", n) }

// callsOnlyBatch is what a calls-only session keeps of three calls of the service: their request and reply lines.
func callsOnlyBatch() ports.LogBatch {
	var es []domain.LogEntry
	call := func(ms, n int, corr, method, target, status, took string) {
		req, rep := callParts(corr, method, target, status, took, "10.45.1.2")
		es = append(es,
			jEntry(ms, fetchTrace(n), domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req),
			jEntry(ms+40, fetchTrace(n), domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep))
	}
	call(0, 1, "c1", "POST", "/v1/payments", "201", "142")
	call(1000, 2, "c2", "GET", "/v1/payments/58", "200", "12")
	call(2000, 3, "c3", "PUT", "/v1/payments/58/lines/3", "409", "9")
	return ports.LogBatch{Entries: es}
}

// fetchedLines are the lines of the first call's trace, as the correlation search of its service returns them: what
// the journal does not keep.
func fetchedLines() []domain.LogEntry {
	req, rep := callParts("c1", "POST", "/v1/payments", "201", "142", "10.45.1.2")
	rq := &domain.ExchangePart{Rule: "http out", Role: domain.ExchangeRequest, Direction: domain.Outbound, Key: "o1", Method: "GET", Target: "http://rates/v1/eur"}
	rp := &domain.ExchangePart{Rule: "http out", Role: domain.ExchangeResponse, Direction: domain.Outbound, Key: "o1", Method: "GET", Target: "http://rates/v1/eur", Status: "200", Duration: "18", Unit: "ms"}
	es := []domain.LogEntry{
		jEntry(0, fetchTrace(1), domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req),
		jEntry(3, fetchTrace(1), domain.LevelDebug, "org.hibernate.SQL", "insert into payments (id, amount) values (?, ?)", nil),
		jEntry(4, fetchTrace(1), domain.LevelDebug, "org.hibernate.SQL", "insert into payment_lines (payment_id, sku) values (?, ?)", nil),
		jEntry(8, fetchTrace(1), domain.LevelInfo, "i.g.p.RatesClient", "outgoing request", rq),
		jEntry(28, fetchTrace(1), domain.LevelInfo, "i.g.p.RatesClient", "outgoing response", rp),
		jEntry(35, fetchTrace(1), domain.LevelWarn, "i.g.p.PaymentService", "rate is 40 minutes old", nil),
		jEntry(40, fetchTrace(1), domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep),
	}
	for i := range es {
		es[i].Origin = originOrders
	}
	return es
}

// openCallsOnly opens the journal of a service whose session is calls only.
func openCallsOnly(t *testing.T, plan ports.CorrelationPlan) (*Model, *logsScreen, *journalScreen, *fakeCorrelation) {
	t.Helper()
	m, l := openLogs(t)
	th, err := NewTheme("none", false)
	if err != nil {
		t.Fatal(err)
	}
	m.opts.Theme = th
	m.opts.ClipboardOSC52 = true
	fc := &fakeCorrelation{plan: plan}
	m.opts.Correlation = fc
	l.callsOnly = true
	feed(m, l, callsOnlyBatch())
	render(m, 140, 30)
	press(m, "J")
	j, ok := m.top().(*journalScreen)
	if !ok {
		t.Fatalf("J opens the journal, top is %T", m.top())
	}
	render(m, 140, 30)
	return m, l, j, fc
}

func feedFetch(m *Model, cs *callScreen, b ports.CorrelationBatch) {
	m.Update(corrBatchMsg{screen: cs.fetch, gen: cs.fetch.gen, batch: b, ch: make(chan ports.CorrelationBatch)})
}

func openFirstCall(t *testing.T, m *Model) *callScreen {
	t.Helper()
	press(m, "g", "enter")
	cs, ok := m.top().(*callScreen)
	if !ok {
		t.Fatalf("enter opens the call, top is %T", m.top())
	}
	return cs
}

func TestCallsOnlyToggleReloadsTheSessionWithTheFlag(t *testing.T) {
	m, l, j := openJournal(t, "none")
	press(m, "c")
	if !l.callsOnly {
		t.Fatal("c turns calls only on")
	}
	sessions.mu.Lock()
	q := sessions.queries[len(sessions.queries)-1]
	sessions.mu.Unlock()
	if !q.CallsOnly || q.Repo != "payment-service" {
		t.Errorf("the session is reopened calls only: %+v", q)
	}
	if out := render(m, 160, 30); !strings.Contains(out, "reading the logs of payment-service") {
		t.Errorf("while it reloads the journal says it is reading, not that no call exists:\n%s", out)
	}
	l.loading = false
	feed(m, l, callsOnlyBatch())
	out := render(m, 160, 30)
	if !strings.Contains(out, "calls only: ✗ ▲ ↳ need the lines, open a call") {
		t.Errorf("the journal says it is calls only:\n%s", out)
	}
	if st := ansi.Strip(j.statusLeft(m)); !strings.Contains(st, "calls only: lines read on enter") {
		t.Errorf("and so does its status bar: %q", st)
	}
	if s := j.rowsText(m); !strings.Contains(s, "calls only: errors, warnings and calls made are not counted") {
		t.Errorf("a saved journal says what it could not count:\n%s", s)
	}
	press(m, "c")
	sessions.mu.Lock()
	q = sessions.queries[len(sessions.queries)-1]
	sessions.mu.Unlock()
	if l.callsOnly || q.CallsOnly {
		t.Errorf("c again reads every line: %+v", q)
	}
}

func TestCallsOnlyEnterReadsTheCallsLinesFromItsService(t *testing.T) {
	m, l, _, fc := openCallsOnly(t, smallPlan)
	cs := openFirstCall(t, m)
	if cs.fetch == nil || cs.fetch.corr == nil || cs.fetch.owner != screen(cs) {
		t.Fatalf("the call reads its lines through a hidden search: %+v", cs.fetch)
	}
	if len(fc.queries) != 1 {
		t.Fatalf("one plan: %d", len(fc.queries))
	}
	q := fc.queries[0]
	if q.Repo != "payment-service" || q.ID.String() != fetchTrace(1) || q.Window != l.window || q.Env != "rec" {
		t.Errorf("the search is of this call's trace, in its own service and window: %+v", q)
	}
	if fc.opened() != 1 {
		t.Fatalf("a small plan is read without asking: %d opened", fc.opened())
	}
	out := render(m, 150, 24)
	if !strings.Contains(out, "reading its lines from this service's logs: 0 of 0 containers") || !strings.Contains(out, "[ POST  ] /v1/payments") {
		t.Errorf("while reading, the call it has shows and says so:\n%s", out)
	}
	if !strings.Contains(out, "DID  unknown until its lines are read") || strings.Contains(out, "nothing recognised") {
		t.Errorf("a call whose lines are not read did nothing we know of, not nothing:\n%s", out)
	}
	if text := cs.auditText(m); !strings.Contains(text, "unknown until its lines are read") {
		t.Errorf("nor does its audit text say it did nothing:\n%s", text)
	}
	golden(t, "call_fetching_none_150x24", out)

	feedFetch(m, cs, ports.CorrelationBatch{Entries: fetchedLines(), Progress: ports.CorrelationProgress{Containers: 2, ContainersDone: 1, Lines: 900, Matches: 7}})
	out = render(m, 150, 24)
	if !strings.Contains(out, "1 of 2 containers, 900 lines read, 7 found") {
		t.Errorf("progress:\n%s", out)
	}
	feedFetch(m, cs, ports.CorrelationBatch{Done: true, Progress: ports.CorrelationProgress{Containers: 2, ContainersDone: 2, Lines: 1800, Matches: 7}})
	out = render(m, 150, 24)
	for _, want := range []string{
		"DID", "◆ insert payments", "◆ insert payment_lines", "◇ call GET rates /v1/eur → 200", "▲ 1 warning",
		"lines by trace_id · 7 lines", "rate is 40 minutes old", "⇢ call", "⇠ reply",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the call read on demand must show %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "reading its lines") {
		t.Errorf("done: no progress line:\n%s", out)
	}
	golden(t, "call_fetched_none_150x24", out)
	if text := cs.auditText(m); !strings.Contains(text, "TIMELINE") || !strings.Contains(text, "insert into payments") {
		t.Errorf("the audit text has what was read:\n%s", text)
	}
}

func TestCallsOnlyAFetchedCallIsFoundByWhatItAsked(t *testing.T) {
	// the other calls' lines must not replace this call's: the search is of one trace, but a second call may share it
	m, _, _, _ := openCallsOnly(t, smallPlan)
	cs := openFirstCall(t, m)
	other := callsOnlyBatch().Entries[2:4] // the second call, with its own trace: not what was asked
	for i := range other {
		other[i].Origin = originOrders
	}
	feedFetch(m, cs, ports.CorrelationBatch{Entries: other, Done: true, Progress: finished(1)})
	render(m, 150, 24)
	if cs.call.Target != "/v1/payments" || len(cs.call.Lines) != 2 {
		t.Errorf("the screen keeps the call it was opened on: %s, %d lines", cs.call.Target, len(cs.call.Lines))
	}
	if !cs.missing {
		t.Error("and says its own lines were not found")
	}
}

func TestCallsOnlyAskedInProductionAndEscCancels(t *testing.T) {
	m, _, j, fc := openCallsOnly(t, bigPlan)
	m.env.Production = true
	press(m, "g", "enter")
	if _, ok := m.top().(*callScreen); !ok || m.popup == nil || fc.opened() != 0 {
		t.Fatalf("a search of production asks first and reads nothing: top %T popup %v opened %d", m.top(), m.popup, fc.opened())
	}
	press(m, "esc")
	if m.popup != nil || m.top() != screen(j) {
		t.Fatalf("esc on the question leaves the call: top %T", m.top())
	}
	if fc.opened() != 0 {
		t.Errorf("nothing was read: %d", fc.opened())
	}
	// and accepting reads, then leaving the call stops the read
	press(m, "g", "enter", "enter")
	if fc.opened() != 1 {
		t.Fatalf("enter reads: %d opened", fc.opened())
	}
	ctx := fc.ctxs[0]
	if ctx.Err() != nil {
		t.Fatal("the search runs while the call is shown")
	}
	press(m, "esc")
	if m.top() != screen(j) || ctx.Err() == nil {
		t.Errorf("leaving the call cancels its search: top %T, ctx err %v", m.top(), ctx.Err())
	}
}

func TestCallsOnlyWhatCannotBeRead(t *testing.T) {
	t.Run("no container of the service", func(t *testing.T) {
		m, _, _, fc := openCallsOnly(t, ports.CorrelationPlan{Namespaces: []string{"app-rec"}})
		openFirstCall(t, m)
		if out := render(m, 150, 24); !strings.Contains(out, "no container of this service can be read") || fc.opened() != 0 || !strings.Contains(out, "unknown: the lines of this call could not be read") {
			t.Errorf("an empty plan says so and reads nothing:\n%s", out)
		}
	})
	t.Run("the search cut or failed to read", func(t *testing.T) {
		m, _, _, _ := openCallsOnly(t, smallPlan)
		cs := openFirstCall(t, m)
		feedFetch(m, cs, ports.CorrelationBatch{Done: true, Progress: finished(1), Notices: []ports.LogNotice{
			{Text: "read only the newest 200000 lines of app-rec/orders-0/orders: the window may hold more"},
			{Text: "container app-rec/orders-1/orders not read: forbidden"},
			{Text: "a third"},
		}})
		out := render(m, 220, 24)
		for _, want := range []string{"read only the newest 200000 lines", "container app-rec/orders-1/orders not read: forbidden", "a third", "partial: no other line of its trace was found"} {
			if !strings.Contains(out, want) {
				t.Errorf("must say %q:\n%s", want, out)
			}
		}
	})
	t.Run("the plan failed", func(t *testing.T) {
		m, _, _, fc := openCallsOnly(t, smallPlan)
		fc.planErr = fmt.Errorf("forbidden: pods is forbidden")
		openFirstCall(t, m)
		if out := render(m, 150, 24); !strings.Contains(out, "reading its lines failed: forbidden: pods is forbidden") {
			t.Errorf("the failure is said, not hidden:\n%s", out)
		}
	})
	t.Run("no search available", func(t *testing.T) {
		m, _, j, _ := openCallsOnly(t, smallPlan)
		m.opts.Correlation = nil
		press(m, "g", "enter")
		if m.top() != screen(j) || !strings.Contains(render(m, 150, 24), "the correlation search is not available") {
			t.Errorf("the journal stays and says why: top %T", m.top())
		}
	})
	t.Run("a trace that cannot be searched", func(t *testing.T) {
		m, l := openLogs(t)
		m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
		l.callsOnly = true
		feed(m, l, journalBatch()) // its traces are "T1": too short for a search
		press(m, "J", "g", "enter")
		if _, ok := m.top().(*journalScreen); !ok || !strings.Contains(render(m, 150, 24), "cannot be searched") {
			t.Errorf("a trace shorter than 8 characters is said, not guessed: top %T", m.top())
		}
	})
	t.Run("a call without a trace has nothing to read", func(t *testing.T) {
		m, l := openLogs(t)
		m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
		l.callsOnly = true
		req, rep := callParts("c1", "GET", "/x", "200", "5", "")
		feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
			jEntry(0, "", domain.LevelInfo, "h.H", "incoming request", req), jEntry(5, "", domain.LevelInfo, "h.H", "incoming response", rep),
		}})
		press(m, "J", "g", "enter")
		cs, ok := m.top().(*callScreen)
		if !ok || cs.fetch != nil {
			t.Fatalf("it opens as it is, with its own request and reply: %T", m.top())
		}
		if out := render(m, 150, 20); !strings.Contains(out, "no trace_id: only the request and the reply are known") {
			t.Errorf("and says so:\n%s", out)
		}
	})
}

func TestCallsOnlyCallKeys(t *testing.T) {
	m, _, _, _ := openCallsOnly(t, smallPlan)
	cs := openFirstCall(t, m)
	feedFetch(m, cs, ports.CorrelationBatch{Entries: fetchedLines(), Done: true, Progress: finished(1)})
	render(m, 150, 24)
	press(m, "j", "enter")
	if _, ok := m.top().(*callScreen); !ok || !strings.Contains(render(m, 150, 24), "zoom is not available on a call read on demand") {
		t.Errorf("zoom needs the logs screen's own lines: says so, stays (top %T)", m.top())
	}
	press(m, "j", "O")
	if out := render(m, 150, 30); !strings.Contains(out, "↳ sql") {
		t.Errorf("O opens the SQL of a line read on demand:\n%s", out)
	}
	press(m, "Y")
	if got := osc52Sent[len(osc52Sent)-1]; strings.Count(got, "\n") < 7 {
		t.Errorf("Y copies the raw lines that were read: %q", got)
	}
	press(m, "esc")
	if _, ok := m.top().(*journalScreen); !ok {
		t.Errorf("esc returns to the journal, top %T", m.top())
	}
}

func TestCallsOnlyFetchesLeaveNothingBehind(t *testing.T) {
	m, _, j, fc := openCallsOnly(t, smallPlan)
	cycle := func() {
		cs := openFirstCall(t, m)
		feedFetch(m, cs, ports.CorrelationBatch{Entries: fetchedLines(), Progress: ports.CorrelationProgress{Containers: 1, ContainersDone: 1}, Done: true})
		_ = m.View()
		press(m, "esc")
		if m.top() != screen(j) {
			t.Fatalf("back on the journal, top %T", m.top())
		}
	}
	for range 5 {
		cycle()
	}
	g0 := runtime.NumGoroutine()
	n0 := len(fc.ctxs)
	for range 100 {
		cycle()
	}
	if g1 := runtime.NumGoroutine(); g1 > g0+3 {
		t.Errorf("goroutines %d → %d over 100 fetches", g0, g1)
	}
	if len(fc.ctxs)-n0 != 100 {
		t.Fatalf("one search per call: %d", len(fc.ctxs)-n0)
	}
	for i, ctx := range fc.ctxs {
		if ctx.Err() == nil {
			t.Fatalf("search %d of %d was left running after its call was closed", i, len(fc.ctxs))
		}
	}
}

// ---- the mouse ---------------------------------------------------------------------------------------------------

func TestJournalMouse(t *testing.T) {
	m, _, j := openJournal(t, "none")
	render(m, 140, 30)
	m.Update(tea.MouseClickMsg{X: 10, Y: listTop + 2, Button: tea.MouseLeft})
	if j.cursor != 2 || j.atEnd {
		t.Errorf("a click puts the cursor on the row it is on: %d", j.cursor)
	}
	m.Update(tea.MouseClickMsg{X: 10, Y: 0, Button: tea.MouseLeft})  // the header bar
	m.Update(tea.MouseClickMsg{X: 10, Y: 29, Button: tea.MouseLeft}) // below the last call
	if j.cursor != 2 {
		t.Errorf("a click that is on no call changes nothing: %d", j.cursor)
	}
	m.Update(tea.MouseClickMsg{X: 10, Y: listTop + 1, Button: tea.MouseRight})
	if j.cursor != 2 {
		t.Errorf("only the left button selects: %d", j.cursor)
	}
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown})
	if j.cursor != 5 {
		t.Errorf("the wheel moves three rows: %d", j.cursor)
	}
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelUp})
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelUp})
	if j.cursor != 0 {
		t.Errorf("up to the first row and no further: %d", j.cursor)
	}
	press(m, "E")
	render(m, 140, 30)
	m.Update(tea.MouseClickMsg{X: 10, Y: listTop + 1, Button: tea.MouseLeft})
	if j.gCursor != 1 {
		t.Errorf("a click on an endpoint: %d", j.gCursor)
	}
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown})
	if j.gCursor != 4 {
		t.Errorf("the wheel on the endpoints: %d", j.gCursor)
	}
}

func TestCallMouse(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	press(m, "g", "enter")
	cs := m.top().(*callScreen)
	render(m, 140, 30)
	m.Update(tea.MouseClickMsg{X: 10, Y: cs.top + 3, Button: tea.MouseLeft})
	if cs.cursor != 3 {
		t.Errorf("a click selects the fourth line: %d", cs.cursor)
	}
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown})
	if cs.cursor != 6 {
		t.Errorf("the wheel moves three lines: %d", cs.cursor)
	}
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown})
	m.Update(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown})
	if last := len(cs.selectable()) - 1; cs.cursor != last {
		t.Errorf("down to the last line and no further: %d of %d", cs.cursor, last)
	}
	m.Update(tea.MouseClickMsg{X: 10, Y: 0, Button: tea.MouseLeft})
	if last := len(cs.selectable()) - 1; cs.cursor != last {
		t.Errorf("a click on the header changes nothing: %d", cs.cursor)
	}
}
