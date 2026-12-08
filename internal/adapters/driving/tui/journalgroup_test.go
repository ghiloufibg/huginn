package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// phase2Batch is the journalBatch and calls that exercise what M26 phase 2 adds: three more reads of one endpoint
// (one with audit values, a 404, a 500), a call with no trace whose rule attributes its thread's lines, and two calls
// with no trace that ran on one thread at the same time.
func phase2Batch() ports.LogBatch {
	b := journalBatch()
	es := b.Entries
	call := func(ms int, trace, corr, method, target, status string, mut func(req, rep *domain.ExchangePart), inside ...domain.LogEntry) {
		req, rep := callParts(corr, method, target, status, "30", "10.45.1.40")
		if mut != nil {
			mut(req, rep)
		}
		es = append(es, jEntry(ms, trace, domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req))
		es = append(es, inside...)
		es = append(es, jEntry(ms+30, trace, domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep))
	}
	call(10000, "T21", "c21", "GET", "/v1/payments/61", "200", func(req, rep *domain.ExchangePart) {
		req.Extra = []domain.ExtraValue{{Label: "user", Value: "alice"}, {Label: "tenant", Value: "acme"}}
	})
	call(11000, "T22", "c22", "GET", "/v1/payments/62", "404", nil)
	call(12000, "T23", "c23", "GET", "/v1/payments/63", "500", nil,
		jEntry(12010, "T23", domain.LevelError, "i.g.p.PaymentService", "ledger unavailable", nil))
	// no trace; the rule lets the journal use the thread
	thread := func(e domain.LogEntry, name string) domain.LogEntry { e.Thread = name; return e }
	reqT, repT := callParts("c24", "POST", "/v1/settle", "201", "30", "10.45.1.41")
	reqT.ByThread, repT.ByThread = true, true
	es = append(es,
		thread(jEntry(13000, "", domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", reqT), "exec-9"),
		thread(jEntry(13005, "", domain.LevelDebug, "org.hibernate.SQL", "insert into settlements (id) values (?)", nil), "exec-9"),
		thread(jEntry(13007, "", domain.LevelInfo, "i.g.p.Other", "another thread's line", nil), "exec-3"),
		thread(jEntry(13030, "", domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", repT), "exec-9"))
	// two calls on one thread at once: the journal must not guess whose lines they are
	reqA, repA := callParts("c25", "POST", "/v1/async/a", "202", "50", "10.45.1.42")
	reqB, repB := callParts("c26", "POST", "/v1/async/b", "202", "50", "10.45.1.42")
	for _, p := range []*domain.ExchangePart{reqA, repA, reqB, repB} {
		p.ByThread = true
	}
	es = append(es,
		thread(jEntry(14000, "", domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", reqA), "exec-7"),
		thread(jEntry(14010, "", domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", reqB), "exec-7"),
		thread(jEntry(14020, "", domain.LevelInfo, "i.g.p.Other", "whose line is this", nil), "exec-7"),
		thread(jEntry(14050, "", domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", repA), "exec-7"),
		thread(jEntry(14060, "", domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", repB), "exec-7"))
	return ports.LogBatch{Entries: es}
}

func TestJournalGroupsByEndpoint(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "E")
	out := render(m, 140, 30)
	if !j.grouped {
		t.Fatal("E groups the calls by endpoint")
	}
	for _, want := range []string{
		"VERB", "ROUTE", "CALLS", "2xx", "5xx", "P50", "P95", "LAST FAILURE",
		"/v1/payments/{id}", "/v1/payments/{id}/lines/{id}", "/v1/export", "/v1/refunds",
		"endpoints", // the status bar says what is shown
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the grouped view must show %q:\n%s", want, out)
		}
	}
	// three reads of /v1/payments/{id} (58, 61 .. 63 is four: 58, 61, 62, 63) lead the list
	if len(j.eps) == 0 || j.eps[0].Key() != "GET /v1/payments/{id}" || len(j.eps[0].Calls) != 4 {
		t.Fatalf("the busiest endpoint first: %v", j.eps[0].Key())
	}
	if e := j.eps[0]; e.Class != [4]int{2, 0, 1, 1} || e.LastFailed == nil || e.LastFailed.Target != "/v1/payments/63" {
		t.Errorf("GET /v1/payments/{id}: classes %v, last failure %v", e.Class, e.LastFailed)
	}
	first := strings.Split(out, "\n")[3]
	if !strings.Contains(first, "[  GET  ]") || !strings.Contains(first, "/v1/payments/{id}") || !strings.Contains(first, "[500 ]") {
		t.Errorf("the first row is GET /v1/payments/{id} with its last failure's status: %q", first)
	}
	golden(t, "journal_grouped_none_140x30", out)
}

func TestJournalGroupedGoldenInEveryTheme(t *testing.T) {
	for _, theme := range []string{"dark", "light", "accessible"} {
		m, _, _ := openJournalOf(t, theme, phase2Batch())
		press(m, "E")
		golden(t, "journal_grouped_"+theme+"_120x30", render(m, 120, 30))
	}
	m, _, _ := openJournalOf(t, "none", phase2Batch())
	press(m, "E")
	golden(t, "journal_grouped_none_80x24", render(m, 80, 24))
}

func TestJournalEnterOnAnEndpointShowsItsCallsAndEscComesBack(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "E", "enter")
	if j.grouped || j.endpoint != "GET /v1/payments/{id}" {
		t.Fatalf("enter leaves the grouping on the endpoint: grouped %v endpoint %q", j.grouped, j.endpoint)
	}
	render(m, 140, 30)
	if len(j.rows) != 4 {
		t.Fatalf("the four calls of the endpoint, got %d", len(j.rows))
	}
	for _, c := range j.rows {
		if c.Method != "GET" || !strings.HasPrefix(c.Target, "/v1/payments/") {
			t.Errorf("a call of another endpoint: %s %s", c.Method, c.Target)
		}
	}
	if s := j.statusLeft(m); !strings.Contains(s, "endpoint GET /v1/payments/{id}") {
		t.Errorf("the status bar names the endpoint: %q", s)
	}
	press(m, "esc") // clears the endpoint, stays on the journal
	if j.endpoint != "" || len(j.rows) != 14 || m.top() != screen(j) {
		t.Errorf("esc shows every call again: endpoint %q, %d rows", j.endpoint, len(j.rows))
	}
}

func TestJournalGroupedKeys(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "E")
	press(m, "j")
	if j.gCursor != 1 {
		t.Errorf("j moves the cursor over the endpoints: %d", j.gCursor)
	}
	key := j.gKey
	press(m, "s") // calls → p95
	if j.gSort != groupByP95 {
		t.Errorf("s sorts the endpoints: %v", j.gSort)
	}
	press(m, "s", "s")
	if j.gSort != groupByRoute || j.eps[0].Key() > j.eps[1].Key() {
		t.Errorf("by route: %v %q %q", j.gSort, j.eps[0].Key(), j.eps[1].Key())
	}
	if j.eps[j.gCursor].Key() != key {
		t.Errorf("the cursor stays on its endpoint when the sort changes: %q, was %q", j.eps[j.gCursor].Key(), key)
	}
	press(m, "G")
	if j.gCursor != len(j.eps)-1 {
		t.Errorf("G goes to the last endpoint: %d of %d", j.gCursor, len(j.eps))
	}
	press(m, "g")
	if j.gCursor != 0 {
		t.Errorf("g goes to the first: %d", j.gCursor)
	}
	press(m, "e") // a call filter still applies to the calls behind the endpoints
	if len(j.eps) == 0 || len(j.eps) >= 8 {
		t.Errorf("failures only leaves the endpoints that failed: %d", len(j.eps))
	}
	press(m, "a", "esc")
	if j.grouped || m.top() != screen(j) {
		t.Error("esc leaves the grouping first, not the journal")
	}
	press(m, "E", "E")
	if j.grouped {
		t.Error("E again ungroups")
	}
	// a keystroke of a call-only action says what to do instead of doing something else
	press(m, "E", "ctrl+g")
	if !strings.Contains(render(m, 140, 30), "enter on an endpoint shows its calls") {
		t.Error("ctrl+g in the grouped view says it acts on one call")
	}
}

func TestJournalGroupedCopyIsRedacted(t *testing.T) {
	m, _, _ := openJournalOf(t, "none", phase2Batch())
	rd, err := domain.NewRedactor([]string{`/v1/payments`})
	if err != nil {
		t.Fatal(err)
	}
	m.opts.Redactor = rd
	press(m, "E", "y")
	if len(osc52Sent) == 0 {
		t.Fatal("y copies the endpoint")
	}
	if got := osc52Sent[len(osc52Sent)-1]; strings.Contains(got, "/v1/payments") {
		t.Errorf("the copy is redacted: %q", got)
	}
}

func TestJournalInvertedFilter(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "/", "!", "g", "e", "t", "enter")
	for _, c := range j.rows {
		if c.Method == "GET" {
			t.Errorf("!get keeps what is not a GET: %s %s", c.Method, c.Target)
		}
	}
	if len(j.rows) == 0 || len(j.rows) >= 14 {
		t.Errorf("some calls are left and some are not: %d", len(j.rows))
	}
}

func TestJournalSearchesTheAuditValues(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "/", "a", "l", "i", "c", "e", "enter")
	if len(j.rows) != 1 || j.rows[0].Target != "/v1/payments/61" {
		t.Fatalf("the user alice's call is found by her name: %d rows", len(j.rows))
	}
	press(m, "enter")
	out := render(m, 140, 30)
	for _, want := range []string{"user alice", "tenant acme"} {
		if !strings.Contains(out, want) {
			t.Errorf("the call's header shows %q:\n%s", want, out)
		}
	}
	if text := m.top().(*callScreen).auditText(m); !strings.Contains(text, "audit user=alice tenant=acme") {
		t.Errorf("the audit text carries them:\n%s", text)
	}
}

func TestJournalAuditValuesAreRedactedLikeAnythingElse(t *testing.T) {
	m, _, _ := openJournalOf(t, "none", phase2Batch())
	rd, err := domain.NewRedactor([]string{`alice`})
	if err != nil {
		t.Fatal(err)
	}
	m.opts.Redactor = rd
	press(m, "/", "a", "l", "i", "c", "e", "enter", "enter") // the filter reads the value, the screen never shows it
	out := render(m, 140, 30)
	if strings.Contains(out, "alice") {
		t.Errorf("an audit value is redacted on screen:\n%s", out)
	}
	press(m, "y")
	if copied := osc52Sent[len(osc52Sent)-1]; strings.Contains(copied, "alice") {
		t.Errorf("and in the copy: %q", copied)
	}
}

func TestJournalLinesByThreadAreMarkedInferredAndDim(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	var settle *domain.Call
	for _, c := range j.rows {
		if c.Target == "/v1/settle" {
			settle = c
		}
	}
	if settle == nil || !settle.ByThread || len(settle.Lines) != 3 {
		t.Fatalf("the settlement has its request, its SQL and its reply, not another thread's line: %+v", settle)
	}
	out := render(m, 160, 30)
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "/v1/settle") && !strings.Contains(l, "≈") {
			t.Errorf("a row whose lines are inferred carries ≈: %q", l)
		}
	}
	press(m, "/", "s", "e", "t", "t", "l", "e", "enter", "enter")
	view := render(m, 160, 30)
	for _, want := range []string{"≈ no trace_id", "inferred, not proven", "lines by thread, inferred · 3 lines", "insert into settlements"} {
		if !strings.Contains(view, want) {
			t.Errorf("the call must say %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "another thread's line") {
		t.Error("another thread's line is not the call's")
	}
	if text := m.top().(*callScreen).auditText(m); !strings.Contains(text, "lines by thread, inferred") {
		t.Errorf("the audit text says how its lines were found:\n%s", text)
	}
}

func TestJournalRefusesThreadLinesOfCallsThatRanAtOnce(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "/", "a", "s", "y", "n", "c", "/", "a", "enter", "enter")
	view := render(m, 160, 30)
	if !strings.Contains(view, "lines by thread refused: another call ran on its thread at the same time") {
		t.Errorf("the overlap is said, not hidden:\n%s", view)
	}
	if strings.Contains(view, "whose line is this") {
		t.Error("the line of an overlapping thread is given to no call")
	}
	c := m.top().(*callScreen).call
	if c.ByThread || len(c.Lines) != 2 {
		t.Errorf("only its own request and reply: by thread %v, %d lines", c.ByThread, len(c.Lines))
	}
	_ = j
}

func TestJournalRawCopyAndSaveAreRedacted(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	fs := withFiles(m)
	rd, err := domain.NewRedactor([]string{`access_token=[0-9a-f]+`})
	if err != nil {
		t.Fatal(err)
	}
	m.opts.Redactor = rd
	press(m, "G")
	for j.current().Target != "/v1/export?access_token=19d5d3b4cafe&from=2026-01-01" {
		press(m, "k")
	}
	press(m, "Y")
	if len(osc52Sent) == 0 || !strings.Contains(osc52Sent[len(osc52Sent)-1], "incoming request") {
		t.Fatalf("Y copies the raw lines of the call under the cursor: %v", osc52Sent)
	}
	press(m, "ctrl+s")
	name, content := onlyFile(t, fs)
	if !strings.Contains(name, "payment-service-rec-journal-") || !strings.HasSuffix(name, ".txt") {
		t.Errorf("name %q", name)
	}
	for _, want := range []string{"JOURNAL  service payment-service", "14 calls", "1 hidden by skip", "POST  /v1/payments?customer=ACME-4412", "lines by thread, inferred", "user alice", "[calls made 1]", "[errors 1]"} {
		if !strings.Contains(content, want) {
			t.Errorf("the saved journal must hold %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "19d5d3b4cafe") || strings.Contains(content, "\x1b") {
		t.Errorf("the saved journal is redacted and has no escape:\n%s", content)
	}
}

func TestCallRawCopyAndSave(t *testing.T) {
	m, _, _ := openJournalOf(t, "none", phase2Batch())
	fs := withFiles(m)
	press(m, "g", "enter", "Y")
	if got := osc52Sent[len(osc52Sent)-1]; strings.Count(got, "\n") < 7 {
		t.Errorf("Y copies every raw line of the call: %q", got)
	}
	press(m, "ctrl+s")
	if name, content := onlyFile(t, fs); !strings.Contains(name, "-call-") || !strings.Contains(content, "TIMELINE") {
		t.Errorf("ctrl+s saves the call's audit: %q", name)
	}
}

func TestJournalCtrlGFollowsTheTraceAcrossServices(t *testing.T) {
	m, _, j := openJournalOf(t, "none", phase2Batch())
	press(m, "g")
	j.move(0)
	press(m, "ctrl+g")
	if _, ok := m.top().(*journalScreen); ok && m.opts.Correlation != nil {
		t.Errorf("ctrl+g opens the aggregated view of the call's trace, top is %T", m.top())
	}
	if m.opts.Correlation == nil {
		if out := render(m, 140, 30); !strings.Contains(out, "the correlation search is not available") {
			t.Errorf("without the search the key says so:\n%s", out)
		}
	}
	// a call with no trace has no id to follow
	press(m, "/", "s", "e", "t", "t", "l", "e", "enter", "ctrl+g")
	if out := render(m, 160, 30); strings.Contains(out, "no trace_id") == false && m.opts.Correlation != nil {
		t.Errorf("a call with no trace_id says it has none:\n%s", out)
	}
}

func TestJournalGroupingScalesWithTheJournal(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a buffer of 50 000 lines")
	}
	m, j := journalLogs(t)
	press(m, "E")
	_ = m.View()
	// 4 000 calls over 4 verbs, each on its own id: four endpoints
	if len(j.eps) != 4 {
		var ks []string
		for _, e := range j.eps {
			ks = append(ks, fmt.Sprintf("%s(%d)", e.Key(), len(e.Calls)))
		}
		t.Fatalf("4 000 calls on 4 verbs make 4 endpoints: %v", ks)
	}
	for _, e := range j.eps {
		if len(e.Calls) != 1000 || e.Route != "/v1/payments/{id}" {
			t.Errorf("%s: %d calls", e.Key(), len(e.Calls))
		}
	}
}
