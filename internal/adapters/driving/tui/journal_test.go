package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// jEntry is a line of the payment service, ms milliseconds after the start of the fixture, in trace trace.
func jEntry(ms int, trace string, lvl domain.Level, logger, msg string, p *domain.ExchangePart) domain.LogEntry {
	e := logEntry(-600, podB, lvl, logger, msg)
	e.Time = e.Time.Add(time.Duration(ms) * time.Millisecond)
	e.TraceID, e.Exchange = trace, p
	return e
}

// callParts are the request and the reply lines of an inbound call, with the status and duration logged.
func callParts(corr, method, target, status, took, caller string) (req, rep *domain.ExchangePart) {
	req = &domain.ExchangePart{Rule: "http in", Role: domain.ExchangeRequest, Direction: domain.Inbound, Key: corr, Method: method, Target: target, Caller: caller, Query: "dim"}
	rep = &domain.ExchangePart{Rule: "http in", Role: domain.ExchangeResponse, Direction: domain.Inbound, Key: corr, Method: method, Target: target, Status: status, Duration: took, Unit: "ms", Caller: caller}
	return
}

// journalBatch is a service that received eight calls of every kind, and a probe: a write with SQL and a call it made, reads,
// a conflict with an error line, a delete, a failure that made a failing call, a request never answered, a probe
// the rule skips, and a call with a token in its query string.
func journalBatch() ports.LogBatch {
	var es []domain.LogEntry
	call := func(ms int, trace, corr, method, target, status, took, caller string, inside ...domain.LogEntry) {
		req, rep := callParts(corr, method, target, status, took, caller)
		es = append(es, jEntry(ms, trace, domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req))
		es = append(es, inside...)
		if status != "" {
			es = append(es, jEntry(ms+40, trace, domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep))
		}
	}
	out := func(ms int, trace, corr, method, target string, status, took string) []domain.LogEntry {
		rq := &domain.ExchangePart{Rule: "http out", Role: domain.ExchangeRequest, Direction: domain.Outbound, Key: corr, Method: method, Target: target}
		rp := &domain.ExchangePart{Rule: "http out", Role: domain.ExchangeResponse, Direction: domain.Outbound, Key: corr, Method: method, Target: target, Status: status, Duration: took, Unit: "ms"}
		return []domain.LogEntry{
			jEntry(ms, trace, domain.LevelInfo, "i.g.p.RatesClient", "outgoing request", rq),
			jEntry(ms+20, trace, domain.LevelInfo, "i.g.p.RatesClient", "outgoing response", rp),
		}
	}
	call(0, "T1", "c1", "POST", "/v1/payments?customer=ACME-4412&page=2", "201", "142", "10.45.1.2",
		append([]domain.LogEntry{
			jEntry(3, "T1", domain.LevelDebug, "org.hibernate.SQL", "insert into payments (id, amount) values (?, ?)", nil),
			jEntry(4, "T1", domain.LevelDebug, "org.hibernate.SQL", "insert into payment_lines (payment_id, sku) values (?, ?)", nil),
			jEntry(5, "T1", domain.LevelDebug, "org.hibernate.SQL", "insert into payment_lines (payment_id, sku) values (?, ?)", nil),
		}, out(8, "T1", "o1", "GET", "http://rates/v1/eur", "200", "18")...)...)
	call(1000, "T2", "c2", "GET", "/v1/payments/58", "200", "12", "10.45.1.7")
	call(2000, "T3", "c3", "PUT", "/v1/payments/58/lines/3", "409", "9", "10.45.1.2",
		jEntry(2004, "T3", domain.LevelError, "i.g.p.PaymentService", "line 3 is already settled", nil))
	call(3000, "T4", "c4", "DELETE", "/v1/payments/57", "204", "18", "10.45.1.2")
	call(4000, "T5", "c5", "POST", "/v1/payments", "502", "93", "10.45.1.2",
		append(out(4005, "T5", "o5", "POST", "http://vault/v1/tokens", "504", "30"),
			jEntry(4060, "T5", domain.LevelError, "i.g.p.PaymentService", "token creation failed: vault timed out", nil))...)
	call(5000, "T6", "c6", "POST", "/v1/refunds", "", "", "10.45.1.2") // never answered
	call(6000, "T7", "c7", "OPTIONS", "/v1/payments", "404", "1", "10.45.1.9")
	skip, skipRep := callParts("c8", "GET", "/actuator/health/liveness", "200", "1", "10.0.0.1")
	skip.Skip, skipRep.Skip = true, true
	es = append(es, jEntry(7000, "T8", domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", skip), jEntry(7001, "T8", domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", skipRep))
	call(8000, "T9", "c9", "GET", "/v1/export?access_token=19d5d3b4cafe&from=2026-01-01", "200", "1240", "172.18.0.1:51824")
	for i := range es {
		es[i].Seq = 0
	}
	return ports.LogBatch{Entries: es}
}

// openJournal opens the journal over the logs of payment-service, with the batch fed.
func openJournal(t *testing.T, theme string) (*Model, *logsScreen, *journalScreen) {
	t.Helper()
	return openJournalOf(t, theme, journalBatch())
}

// openJournalOf opens the journal over the logs of payment-service holding batch.
func openJournalOf(t *testing.T, theme string, batch ports.LogBatch) (*Model, *logsScreen, *journalScreen) {
	t.Helper()
	m, l := openLogs(t)
	if theme != "" {
		th, err := NewTheme(theme, false)
		if err != nil {
			t.Fatal(err)
		}
		m.opts.Theme = th
	}
	m.opts.ClipboardOSC52 = true
	feed(m, l, batch)
	render(m, 120, 30)
	press(m, "J")
	j, ok := m.top().(*journalScreen)
	if !ok {
		t.Fatalf("J on the logs opens the journal, top is %T", m.top())
	}
	render(m, 120, 30)
	return m, l, j
}

func TestJournalGolden(t *testing.T) {
	for _, theme := range []string{"dark", "light", "none", "accessible"} {
		for _, size := range [][2]int{{80, 24}, {120, 30}, {160, 30}} {
			m, _, _ := openJournal(t, theme)
			golden(t, fmt.Sprintf("journal_%s_%dx%d", theme, size[0], size[1]), render(m, size[0], size[1]))
		}
	}
}

func TestJournalListsTheCallsAsTheOracleSays(t *testing.T) {
	m, _, j := openJournal(t, "none")
	out := render(m, 140, 30)
	if len(j.rows) != 8 {
		t.Fatalf("eight calls, the probe skipped (it is counted, not listed): %d", len(j.rows))
	}
	for _, want := range []string{
		"[ POST  ]", "[  GET  ]", "[  PUT  ]", "[DELETE ]", "[OPTIONS]", // verbs as brackets, a word, under none
		"[201 ]", "[200 ]", "[409 ]", "[204 ]", "[502 ]", "[404 ]", "[none]",
		"/v1/payments/58", "/v1/payments/58/lines/3", "/v1/refunds",
		"142 ms", "1.24 s", "8 calls", "1 hidden by skip",
		"2xx 4", "4xx 2", "5xx 1", "no reply 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the journal must show %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "actuator") {
		t.Error("a probe the rule skips is not a row")
	}
}

func TestJournalFlagsSayWhatToLookAt(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	out := render(m, 140, 30)
	for _, tc := range []struct{ line, want string }{
		{"/v1/payments?customer", "↳1"},   // the call it made
		{"/v1/payments/58/lines/3", "✗1"}, // the error line inside
		{"/v1/payments  ", "↳1"},          // the failing call it made (the 502)
		{"/v1/refunds", "○"},              // no reply
	} {
		found := false
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, tc.line) && strings.Contains(l, tc.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("a row with %q must carry %q:\n%s", tc.line, tc.want, out)
		}
	}
}

func TestJournalNeverShowsASecretOfAPath(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	rd, err := domain.NewRedactor([]string{`access_token=[0-9a-f]+`})
	if err != nil {
		t.Fatal(err)
	}
	m.opts.Redactor = rd
	out := render(m, 140, 30)
	if strings.Contains(out, "19d5d3b4cafe") || !strings.Contains(out, "[redacted]") {
		t.Fatalf("a token in a query string is redacted on screen:\n%s", out)
	}
	press(m, "G")
	press(m, "y")
	if len(osc52Sent) == 0 {
		t.Fatal("y copies the row")
	}
	last := osc52Sent[len(osc52Sent)-1]
	if strings.Contains(last, "19d5d3b4cafe") {
		t.Errorf("the copy is redacted too: %q", last)
	}
	// a deeper look: the call's audit copy and the title
	press(m, "enter")
	if view := render(m, 140, 30); strings.Contains(view, "19d5d3b4cafe") {
		t.Errorf("the call's title is redacted:\n%s", view)
	}
	press(m, "y")
	if copied := osc52Sent[len(osc52Sent)-1]; strings.Contains(copied, "19d5d3b4cafe") {
		t.Errorf("the audit copy is redacted: %q", copied)
	}
}

func TestJournalCursorStaysOnItsCallAsCallsArrive(t *testing.T) {
	m, l, j := openJournal(t, "none")
	render(m, 120, 30)
	if !j.atEnd || j.current().Target != "/v1/export?access_token=19d5d3b4cafe&from=2026-01-01" {
		t.Fatalf("the journal opens on the live end: %q", j.current().Target)
	}
	press(m, "g")
	press(m, "j", "j") // the PUT
	want := j.current().Key()
	if j.current().Method != "PUT" {
		t.Fatalf("on the PUT, got %s", j.current().Method)
	}
	req, rep := callParts("c10", "GET", "/v1/late", "200", "5", "10.0.0.5")
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
		jEntry(9000, "T10", domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req),
		jEntry(9040, "T10", domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep),
	}})
	render(m, 120, 30)
	if len(j.rows) != 9 || j.current().Key() != want {
		t.Errorf("a new call does not move the cursor of someone reading an old one: %d rows, on %s", len(j.rows), j.current().Method)
	}
	// on the live end, the cursor follows the newest call
	press(m, "G")
	req, rep = callParts("c11", "GET", "/v1/later", "200", "5", "10.0.0.5")
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
		jEntry(9500, "T11", domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req),
		jEntry(9540, "T11", domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep),
	}})
	render(m, 120, 30)
	if j.current().Target != "/v1/later" {
		t.Errorf("the cursor on the live end follows the newest call, on %q", j.current().Target)
	}
}

func TestJournalFiltersAndSorts(t *testing.T) {
	m, _, j := openJournal(t, "none")
	press(m, "e") // failures: 5xx, no reply, an error line
	render(m, 140, 30)
	var targets []string
	for _, c := range j.rows {
		targets = append(targets, c.Method+" "+c.Target)
	}
	if len(j.rows) != 3 {
		t.Fatalf("failures are the 502, the call never answered and the 409 with an error line: %v", targets)
	}
	press(m, "w") // 4xx and up adds the 404
	if len(j.rows) != 4 {
		t.Errorf("4xx and up: %d", len(j.rows))
	}
	press(m, "a")
	press(m, "/", "r", "e", "f", "u")
	if len(j.rows) != 1 || j.rows[0].Target != "/v1/refunds" {
		t.Errorf("a text filter searches verb, path, status and caller: %d rows", len(j.rows))
	}
	press(m, "enter")
	press(m, "esc") // clears the filter first
	if len(j.rows) != 8 {
		t.Errorf("esc clears the filter before it leaves: %d rows", len(j.rows))
	}
	press(m, "s")
	if j.sort != journalBySlowest || j.rows[0].Target != "/v1/export?access_token=19d5d3b4cafe&from=2026-01-01" {
		t.Errorf("sorted by the slowest call first, got %q", j.rows[0].Target)
	}
	press(m, "s", "s", "s")
	if j.sort != journalByTime {
		t.Errorf("four sorts, then time again: %v", j.sort)
	}
	press(m, "o")
	if !j.newestTop || j.rows[0].Method != "GET" || j.rows[0].Target[:10] != "/v1/export" {
		t.Errorf("o puts the newest call first")
	}
}

func TestJournalEnterOpensTheCallAndEscComesBack(t *testing.T) {
	m, l, j := openJournal(t, "none")
	press(m, "g")
	key := j.current().Key()
	press(m, "enter")
	c, ok := m.top().(*callScreen)
	if !ok || c.key != key {
		t.Fatalf("enter opens the call under the cursor, top %T", m.top())
	}
	press(m, "esc")
	if m.top() != screen(j) || j.current().Key() != key {
		t.Fatalf("esc returns to the journal on the same call, top %T", m.top())
	}
	press(m, "esc")
	if m.top() != screen(l) {
		t.Fatalf("esc again leaves the journal for the logs, top %T", m.top())
	}
}

func TestJournalOpensFromTheServicesScreen(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	press(m, "s", "g")
	for range 10 {
		press(m, "j")
	}
	press(m, "J")
	if _, ok := m.top().(*journalScreen); !ok {
		t.Fatalf("J on a service opens its journal, top %T", m.top())
	}
	press(m, "esc")
	if _, ok := m.top().(*logsScreen); !ok {
		t.Fatalf("under the journal are the logs of that service, top %T", m.top())
	}
}

func TestJournalEmptyStateSaysWhatToDo(t *testing.T) {
	m, l := openLogs(t) // the mockup lines carry no exchange
	press(m, "J")
	out := render(m, 120, 20)
	if !strings.Contains(out, "no HTTP call is recognized") || !strings.Contains(out, "exchanges") || !strings.Contains(out, "docs/CONFIG.md") {
		t.Fatalf("an empty journal says how to fill it:\n%s", out)
	}
	_ = l
}

func TestJournalKeepsTheLogsScreensWindowKeys(t *testing.T) {
	m, l, _ := openJournal(t, "none")
	before := l.window
	press(m, "2")
	if l.window == before {
		t.Error("the window keys are the logs screen's: 2 changes its window")
	}
	if _, ok := m.top().(*journalScreen); !ok {
		t.Errorf("and the journal stays on top, got %T", m.top())
	}
}

func TestCallShowsWhatTheRequestDid(t *testing.T) {
	m, _, j := openJournal(t, "none")
	press(m, "g", "enter")
	c, ok := m.top().(*callScreen)
	if !ok {
		t.Fatalf("top %T", m.top())
	}
	if c.call.Target != "/v1/payments?customer=ACME-4412&page=2" {
		t.Fatalf("the first call is the POST, got %q", c.call.Target)
	}
	_ = j
	out := render(m, 140, 30)
	for _, want := range []string{
		"[ POST  ]", "/v1/payments?customer=ACME-4412&page=2", "[201 ]", "142 ms",
		"DID", "◆ insert payments", "◆ insert payment_lines ×2", "◇ call GET rates /v1/eur → 200",
		"→ request", "← reply", "⇢ call", "⇠ reply", "caller 10.45.1.2", "trace T1", "lines by trace_id",
		"+0 ms", "+3 ms", "insert into payments",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the call must show %q:\n%s", want, out)
		}
	}
	// the failing request: its error, its failing call, in the DID
	press(m, "esc")
	press(m, "g", "j", "j", "j", "j", "enter")
	out = render(m, 140, 30)
	for _, want := range []string{"[502 ]", "◇ call POST vault /v1/tokens → 504", "✗ 1 error", "token creation failed"} {
		if !strings.Contains(out, want) {
			t.Errorf("the 502 must show %q:\n%s", want, out)
		}
	}
	golden(t, "call_none_140x30", out)
}

func TestCallWithoutAReplyAndAnErrorsOnlyView(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	press(m, "g", "j", "j", "j", "j", "j", "enter") // POST /v1/refunds, never answered
	out := render(m, 120, 20)
	if !strings.Contains(out, "[none]") || !strings.Contains(out, "no reply line was logged") {
		t.Fatalf("a call without a reply says so, never guesses:\n%s", out)
	}
	press(m, "esc")
	press(m, "g", "j", "j", "enter") // the 409 with its error
	press(m, "e")
	out = render(m, 140, 20)
	if !strings.Contains(out, "line 3 is already settled") || strings.Contains(out, "insert into") {
		t.Fatalf("e keeps the errors, warnings and the exchange lines:\n%s", out)
	}
}

func TestCallAuditTextIsCopiedAndSaved(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	press(m, "g", "enter")
	c := m.top().(*callScreen)
	text := c.auditText(m)
	for _, want := range []string{"CALL  POST /v1/payments?customer=ACME-4412&page=2  →  201  (142 ms)", "caller 10.45.1.2", "trace_id T1", "DID", "◆ insert payments", "TIMELINE", "+0 ms", "request POST"} {
		if !strings.Contains(text, want) {
			t.Errorf("the audit text must hold %q:\n%s", want, text)
		}
	}
	press(m, "y")
	if len(osc52Sent) == 0 || !strings.Contains(osc52Sent[len(osc52Sent)-1], "DID") {
		t.Errorf("y copies the audit text")
	}
}

func TestCallZoomsOnALine(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	press(m, "g", "enter", "j", "j", "enter")
	if _, ok := m.top().(*zoomScreen); !ok {
		t.Fatalf("enter on a line of the call zooms on it, top %T", m.top())
	}
	press(m, "esc")
	if _, ok := m.top().(*callScreen); !ok {
		t.Fatalf("esc returns to the call, top %T", m.top())
	}
}

func TestCallPayloadOfASQLLineOpens(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	press(m, "g", "enter", "j") // the first SQL line
	press(m, "O")
	out := ansi.Strip(render(m, 140, 30))
	if !strings.Contains(out, "↳ sql") {
		t.Fatalf("O opens the SQL under its line:\n%s", out)
	}
}

func TestJournalWithNoTraceHasNoLinesOfItsOwn(t *testing.T) {
	m, l := openLogs(t)
	req, rep := callParts("c1", "GET", "/x", "200", "5", "")
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
		jEntry(0, "", domain.LevelInfo, "h.H", "incoming request", req),
		jEntry(2, "", domain.LevelInfo, "a.B", "a line of some other request", nil),
		jEntry(5, "", domain.LevelInfo, "h.H", "incoming response", rep),
	}})
	press(m, "J")
	render(m, 120, 20)
	press(m, "enter")
	out := render(m, 120, 20)
	if !strings.Contains(out, "no trace_id: only the request and the reply are known") || strings.Contains(out, "some other request") {
		t.Fatalf("nothing is attributed by time alone:\n%s", out)
	}
}

func TestJournalStatusBarAndPartialWarning(t *testing.T) {
	m, l, j := openJournal(t, "none")
	if s := ansi.Strip(j.statusLeft(m)); !strings.Contains(s, "JOURNAL") || !strings.Contains(s, "8 calls") || !strings.Contains(s, "1 hidden by skip") {
		t.Errorf("status bar: %q", s)
	}
	l.buf = domain.NewLogBuffer(5) // older lines left
	feed(m, l, journalBatch())
	if s := ansi.Strip(j.statusLeft(m)); !strings.Contains(s, "partial: older lines left the buffer") {
		t.Errorf("a journal over a buffer that dropped lines says it is partial: %q", s)
	}
}

// D-095: the call shows its whole trace id, on a line of its own, so it can be read and copied.
func TestCallShowsTheWholeTraceID(t *testing.T) {
	m, _, _ := openJournal(t, "none")
	press(m, "g", "enter")
	c, ok := m.top().(*callScreen)
	if !ok {
		t.Fatalf("top %T", m.top())
	}
	const id = "4bf92f3577b34da6a3ce929d0e0e4736"
	c.call.TraceID = id
	out := ansi.Strip(render(m, 100, 30))
	if !strings.Contains(out, " trace "+id) {
		t.Fatalf("the whole trace id is not shown:\n%s", out)
	}
}
