package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

const corrTestID = "3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10"

// fakeCorrelation records the searches; tests feed the batches themselves.
type fakeCorrelation struct {
	mu      sync.Mutex
	plan    ports.CorrelationPlan
	queries []ports.CorrelationQuery
	ctxs    []context.Context
	planErr error
}

func (f *fakeCorrelation) Plan(_ context.Context, q ports.CorrelationQuery) (ports.CorrelationPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, q)
	return f.plan, f.planErr
}

func (f *fakeCorrelation) Open(ctx context.Context, _ ports.CorrelationPlan) (<-chan ports.CorrelationBatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ctxs = append(f.ctxs, ctx)
	// as the real search: the channel closes when the search is cancelled
	ch := make(chan ports.CorrelationBatch)
	go func() { <-ctx.Done(); close(ch) }()
	return ch, nil
}

func (f *fakeCorrelation) opened() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ctxs)
}

// The services of the test request.
var (
	originGateway  = &domain.Origin{Namespace: "app-rec", Service: "gateway", Workload: "gateway"}
	originOrders   = &domain.Origin{Namespace: "app-rec", Service: "orders", Workload: "orders-api"}
	originPayments = &domain.Origin{Namespace: "app-pay", Service: "payments", Workload: "payments"}
)

func corrEntry(ms int, pod string, o *domain.Origin, lvl domain.Level, msg string) domain.LogEntry {
	e := traceEntry(ms, pod, lvl, "i.g."+o.Service, msg, corrTestID)
	e.Origin = o
	return e
}

// corrBatch arrives out of the order of the entries' own time.
func corrBatch(done bool, progress ports.CorrelationProgress) ports.CorrelationBatch {
	return ports.CorrelationBatch{
		Entries: []domain.LogEntry{
			corrEntry(700, "orders-api-6d8f-k2j9x", originOrders, domain.LevelInfo, "order confirmed"),
			corrEntry(0, "gateway-5c7b-q8w2e", originGateway, domain.LevelInfo, "request received POST /v1/orders"),
			corrEntry(310, "payments-7f4d-n5m1z", originPayments, domain.LevelError, "charge failed"),
			corrEntry(100, "orders-api-6d8f-x4v7b", originOrders, domain.LevelInfo, "order created"),
		},
		Progress: progress, Done: done,
	}
}

func feedCorr(m *Model, l *logsScreen, b ports.CorrelationBatch) {
	m.Update(corrBatchMsg{screen: l, gen: l.gen, batch: b, ch: make(chan ports.CorrelationBatch)})
}

// cursorOnRequest puts the cursor of the logs on the line of the test id.
func cursorOnRequest(l *logsScreen) {
	for i := range l.shown() {
		if e, _ := l.entryAt(i); e.TraceID == corrTestID {
			l.cursor, l.tail = i, false
		}
	}
}

// openCorrelationOf opens the logs, puts the cursor on a line of the test
// request and presses ctrl+g.
func openCorrelationOf(t *testing.T, plan ports.CorrelationPlan) (*Model, *logsScreen, *fakeCorrelation) {
	t.Helper()
	m, l := openLogs(t)
	fc := &fakeCorrelation{plan: plan}
	m.opts.Correlation = fc
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
		corrEntry(0, podA, originGateway, domain.LevelInfo, "request received"),
		traceEntry(50, podA, domain.LevelInfo, "i.g.p.Other", "another request", "other-trace-id"),
	}})
	cursorOnRequest(l)
	press(m, "ctrl+g")
	return m, l, fc
}

var smallPlan = ports.CorrelationPlan{Namespaces: []string{"app-rec", "app-pay"}, Pods: 4, Containers: 4, Services: 3}

var bigPlan = ports.CorrelationPlan{Namespaces: []string{"app-rec"}, Pods: 30, Containers: 60, Services: 12}

func finished(containers int) ports.CorrelationProgress {
	return ports.CorrelationProgress{Containers: containers, ContainersDone: containers}
}

func TestCorrelationFromLineAggregatesAcrossNamespaces(t *testing.T) {
	m, logs, fc := openCorrelationOf(t, smallPlan)
	c, ok := m.top().(*logsScreen)
	if !ok || c == logs || c.corr == nil {
		t.Fatalf("ctrl+g must open the aggregated view on top of the logs, got %T", m.top())
	}
	if c.corr.id.String() != corrTestID {
		t.Errorf("id = %q, want the trace_id of the line", c.corr.id)
	}
	if len(fc.queries) != 1 || fc.queries[0].Env != "rec" || fc.queries[0].ID.String() != corrTestID || fc.queries[0].Window.Since != time.Hour {
		t.Fatalf("query = %+v, want the id over the default hour in the environment", fc.queries)
	}
	if fc.opened() != 1 {
		t.Fatalf("a small plan is searched without asking: %d searches opened", fc.opened())
	}
	feedCorr(m, c, corrBatch(false, ports.CorrelationProgress{Containers: 4, ContainersDone: 2, Lines: 900, Matches: 4}))
	out := render(m, 150, 10)
	golden(t, "correlation_scanning_150x10", out)
	if !strings.Contains(out, "scanning 2/4 containers") {
		t.Errorf("progress is shown while scanning:\n%s", out)
	}

	feedCorr(m, c, ports.CorrelationBatch{Progress: ports.CorrelationProgress{Containers: 4, ContainersDone: 4, Lines: 1800, Matches: 4}, Done: true})
	var msgs []string
	for i := range c.shown() {
		e, _ := c.entryAt(i)
		msgs = append(msgs, e.Message)
	}
	if got, want := strings.Join(msgs, " | "), "request received POST /v1/orders | order created | charge failed | order confirmed"; got != want {
		t.Fatalf("time order across services:\n got %s\nwant %s", got, want)
	}
	out = render(m, 170, 10)
	golden(t, "correlation_done_170x10", out)
	for _, want := range []string{"CORRELATION", "id " + shortTrace(corrTestID), "4 lines · 3 services · 2 namespaces · 4 pods · +700 ms", "app-rec/gateway", "app-pay/payments", "+310 ms"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "scanning") {
		t.Error("the progress goes away when the search is done")
	}
}

func TestCorrelationEscLeavesAndCancelsTheSearch(t *testing.T) {
	m, logs, fc := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	feedCorr(m, c, corrBatch(true, finished(4)))
	press(m, "esc")
	if m.top() != screen(logs) {
		t.Fatalf("esc returns to the logs, got %T", m.top())
	}
	if fc.ctxs[0].Err() == nil {
		t.Error("leaving the view must cancel the search")
	}
}

func TestCorrelationFilterInsideKeepsEveryFilterAndEscClearsItFirst(t *testing.T) {
	m, _, _ := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	feedCorr(m, c, corrBatch(true, finished(4)))
	press(m, "/", "c", "h", "a", "r", "g", "e", "enter")
	if len(c.rows) != 1 {
		t.Fatalf("a filter narrows the aggregated lines: %d rows", len(c.rows))
	}
	if out := render(m, 170, 8); !strings.Contains(out, "filter charge") {
		t.Errorf("the filter is shown, not swallowed as a base filter:\n%s", out)
	}
	press(m, "esc")
	if m.top() != screen(c) || len(c.rows) != 4 {
		t.Fatalf("esc first clears the filter and stays: %d rows", len(c.rows))
	}
}

func TestCorrelationDoesNotNestInsideItself(t *testing.T) {
	m, _, _ := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	feedCorr(m, c, corrBatch(true, finished(4)))
	depth := len(m.stack)
	press(m, "ctrl+g")
	if len(m.stack) != depth || m.top() != screen(c) {
		t.Error("ctrl+g in the aggregated view must not open another one")
	}
	press(m, "v")
	if c.trace == nil || c.corr == nil || len(c.rows) != 4 {
		t.Error("v in the aggregated view must leave it intact")
	}
}

func TestCorrelationAsksBeforeReadingManyContainers(t *testing.T) {
	m, _, fc := openCorrelationOf(t, bigPlan)
	c := m.top().(*logsScreen)
	if fc.opened() != 0 || m.popup == nil {
		t.Fatalf("60 containers is above 20: the search waits for a confirmation (opened %d)", fc.opened())
	}
	out := render(m, 120, 14)
	golden(t, "correlation_confirm_120x14", out)
	for _, want := range []string{"Read 60 containers of 30 pods, 12 services, in 1 namespace", "over 1h"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	press(m, "esc")
	if m.popup != nil || m.top() == screen(c) || fc.opened() != 0 {
		t.Error("esc cancels: no search, and the empty view closes")
	}
}

func TestCorrelationConfirmedSearchRuns(t *testing.T) {
	m, _, fc := openCorrelationOf(t, bigPlan)
	press(m, "enter")
	if m.popup != nil || fc.opened() != 1 {
		t.Fatalf("enter starts the search: popup %v, opened %d", m.popup != nil, fc.opened())
	}
}

func TestCorrelationAlwaysAsksInProduction(t *testing.T) {
	m, l := openLogs(t)
	m.env.Production = true
	fc := &fakeCorrelation{plan: smallPlan}
	m.opts.Correlation = fc
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{corrEntry(0, podA, originGateway, domain.LevelInfo, "request received")}})
	cursorOnRequest(l)
	press(m, "ctrl+g")
	if fc.opened() != 0 || m.popup == nil {
		t.Fatalf("a production environment always asks, even for 4 containers (opened %d)", fc.opened())
	}
	out := render(m, 130, 14)
	golden(t, "correlation_confirm_prod_130x14", out)
	if !strings.Contains(out, "PRODUCTION") {
		t.Errorf("the warning names production:\n%s", out)
	}
}

func TestCorrelationPromptTakesATypedID(t *testing.T) {
	m, _ := openLogs(t)
	fc := &fakeCorrelation{plan: smallPlan}
	m.opts.Correlation = fc
	press(m, "ctrl+x")
	if m.popup == nil {
		t.Fatal("ctrl+x opens the prompt")
	}
	golden(t, "correlation_prompt_120x12", render(m, 120, 12))
	press(m, "a", "b", "c", "enter")
	if m.popup == nil || !strings.Contains(render(m, 120, 12), "too short") {
		t.Fatalf("a short id is refused with the reason:\n%s", render(m, 120, 12))
	}
	for range 3 {
		press(m, "backspace")
	}
	for _, r := range strings.ToUpper(corrTestID) {
		press(m, string(r))
	}
	press(m, "enter")
	c, ok := m.top().(*logsScreen)
	if m.popup != nil || !ok || c.corr == nil || c.corr.id.String() != corrTestID {
		t.Fatalf("a valid id (any case) opens its aggregated view, got %T", m.top())
	}
	if fc.opened() != 1 {
		t.Errorf("the typed search starts: %d opened", fc.opened())
	}
}

func TestCorrelationPromptEscCancels(t *testing.T) {
	m, _ := openLogs(t)
	m.opts.Correlation = &fakeCorrelation{}
	depth := len(m.stack)
	press(m, "ctrl+x", "esc")
	if m.popup != nil || len(m.stack) != depth {
		t.Error("esc closes the prompt and opens nothing")
	}
}

func TestCorrelationFromServicesScreen(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
	press(m, "ctrl+x")
	if m.popup == nil {
		t.Error("the prompt works without any line on screen")
	}
}

func TestCorrelationKeysDoNothingWithoutTheFeature(t *testing.T) {
	m, l := openLogs(t)
	press(m, "ctrl+x")
	if m.popup != nil {
		t.Error("ctrl+x opens nothing when the search is not wired")
	}
	depth := len(m.stack)
	press(m, "ctrl+g")
	if len(m.stack) != depth || m.top() != screen(l) {
		t.Error("ctrl+g opens nothing when the search is not wired")
	}
}

func TestCorrelationLineWithoutTraceID(t *testing.T) {
	m, l := openLogs(t)
	m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
	l.cursor, l.tail = 0, false
	if e, _ := l.entryAt(0); e.TraceID != "" {
		t.Skip("the first line of the fixture has a trace id")
	}
	depth := len(m.stack)
	press(m, "ctrl+g")
	if len(m.stack) != depth || !strings.Contains(m.flashText, "no trace_id") {
		t.Errorf("a line without trace_id says so (flash %q)", m.flashText)
	}
}

func TestCorrelationEmptyResultSaysWhatToDo(t *testing.T) {
	m, _, _ := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	feedCorr(m, c, ports.CorrelationBatch{
		Progress: ports.CorrelationProgress{Containers: 4, ContainersDone: 4, Lines: 1800}, Done: true,
		Notices: []ports.LogNotice{{Text: "2 lines of app-rec/orders mention the id but no field maps it (fields.trace_id in its format)"}},
	})
	out := render(m, 150, 14)
	golden(t, "correlation_empty_150x14", out)
	for _, want := range []string{"no line with this id in 4 containers over 1h", "fields.trace_id", "2 lines of app-rec/orders"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestCorrelationPlanErrorIsShown(t *testing.T) {
	m, l := openLogs(t)
	m.opts.Correlation = &fakeCorrelation{planErr: domain.KindError(domain.ErrForbidden, "pods is forbidden")}
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{corrEntry(0, podA, originGateway, domain.LevelInfo, "request received")}})
	cursorOnRequest(l)
	press(m, "ctrl+g")
	c := m.top().(*logsScreen)
	if c.err == nil || !strings.Contains(render(m, 120, 14), "forbidden") {
		t.Errorf("a failed plan is shown as an error: %v", c.err)
	}
}

// doneCorrelation opens the aggregated view over smallPlan and feeds it the
// four lines of the test request.
func doneCorrelation(t *testing.T) (*Model, *logsScreen) {
	t.Helper()
	m, _, _ := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	feedCorr(m, c, corrBatch(true, finished(4)))
	return m, c
}

func shownMessages(l *logsScreen) string {
	var msgs []string
	for i := range l.shown() {
		e, _ := l.entryAt(i)
		msgs = append(msgs, e.Message)
	}
	return strings.Join(msgs, " | ")
}

func TestCorrelationOrderCyclesTimeNewestFirstThenByService(t *testing.T) {
	m, c := doneCorrelation(t)
	const oldest = "request received POST /v1/orders | order created | charge failed | order confirmed"
	if got := shownMessages(c); got != oldest {
		t.Fatalf("start:\n got %s\nwant %s", got, oldest)
	}

	press(m, "o")
	if got, want := shownMessages(c), "order confirmed | charge failed | order created | request received POST /v1/orders"; got != want {
		t.Errorf("newest first:\n got %s\nwant %s", got, want)
	}

	press(m, "o")
	// By namespace/service, oldest first inside each: app-pay/payments,
	// app-rec/gateway, app-rec/orders-api.
	if got, want := shownMessages(c), "charge failed | request received POST /v1/orders | order created | order confirmed"; got != want {
		t.Errorf("by service:\n got %s\nwant %s", got, want)
	}
	if !strings.Contains(render(m, 170, 10), "+700 ms") {
		t.Error("the summary still spans the whole request when grouped")
	}

	press(m, "o")
	if got := shownMessages(c); got != oldest {
		t.Errorf("back to oldest first:\n got %s\nwant %s", got, oldest)
	}
}

func TestCorrelationOrderKeepsTheCursorOnItsLine(t *testing.T) {
	m, c := doneCorrelation(t)
	c.cursor, c.tail = 2, false // "charge failed"
	press(m, "o")
	press(m, "o")
	if e, _ := c.entryAt(c.displayCursor()); e == nil || e.Message != "charge failed" {
		t.Fatalf("the cursor must stay on its line when the order changes, got %+v", e)
	}
}

func TestCorrelationCopyNamesTheOriginOfEachLine(t *testing.T) {
	m, c := doneCorrelation(t)
	e, _ := c.entryAt(2) // the payments line
	var shown, raw strings.Builder
	c.lineWriter(m, copyShown).write(&shown, e)
	c.lineWriter(m, copyRaw).write(&raw, e)
	if !strings.HasPrefix(shown.String(), "+310 ms app-pay/payments ") {
		t.Errorf("a copy as shown starts with the delta and the origin, got %q", shown.String())
	}
	if strings.Contains(raw.String(), "app-pay/payments") {
		t.Errorf("a raw copy is the line as received, got %q", raw.String())
	}
}

func TestCorrelationPathStripListsServicesInTheOrderOfTheirFirstLine(t *testing.T) {
	m, _ := doneCorrelation(t)
	out := render(m, 170, 10)
	want := "path app-rec/gateway → app-rec/orders → app-pay/payments"
	if !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
	if strings.Contains(out, "pods all") {
		t.Errorf("the pod strip gives way to the path:\n%s", out)
	}
	press(m, "o")
	press(m, "o") // grouped by service: the path stays the order of time
	if !strings.Contains(render(m, 170, 10), want) {
		t.Error("grouping by service must not change the path")
	}
}

// A plan with many notices (namespaces or kinds the user may not read) must
// not push the keys of the confirmation out of the screen: the user would
// wait for a search that waits for them.
func TestCorrelationConfirmationKeepsItsKeysWithManyNotices(t *testing.T) {
	plan := bigPlan
	for i := range 20 {
		plan.Notices = append(plan.Notices, ports.LogNotice{Text: fmt.Sprintf(
			"namespace team-%02d not searched: forbidden: User \"dev\" cannot list resource \"pods\" in API group \"\" in the namespace", i)})
	}
	m, _, fc := openCorrelationOf(t, plan)
	out := render(m, 100, 24)
	if !strings.Contains(out, "enter search") || !strings.Contains(out, "+17 more, listed in the view") {
		t.Fatalf("the confirmation shows its keys and a count of the other notices:\n%s", out)
	}
	if !strings.Contains(out, "nothing is read before you answer") {
		t.Errorf("the view says the search waits for the answer:\n%s", out)
	}
	if fc.opened() != 0 {
		t.Errorf("nothing is read before enter: %d opened", fc.opened())
	}
	press(m, "enter")
	if c := m.top().(*logsScreen); c.corr.confirming || fc.opened() != 1 {
		t.Errorf("enter starts the search: confirming=%v, %d opened", c.corr.confirming, fc.opened())
	}
}

func TestCorrelationClosedSearchStopsSearching(t *testing.T) {
	m, _, _ := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	m.Update(corrBatchMsg{screen: c, gen: c.gen, closed: true})
	if !c.corr.done || c.loading {
		t.Error("a search whose channel closed is over, last batch or not")
	}
}

// A line without trace_id is searched by a field of correlation.id_fields.
func TestCorrelationFromLineUsesAConfiguredFieldWithoutTraceID(t *testing.T) {
	m, l := openLogs(t)
	m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
	fields, err := domain.NewCorrelationFields([]string{"correlationId"}, "")
	if err != nil {
		t.Fatal(err)
	}
	m.opts.CorrelationFields = fields
	e := logEntry(0, podA, domain.LevelInfo, "i.g.p.Retry", "retry sent")
	e.Raw = `{"correlationId":"` + strings.ToUpper(corrTestID) + `","msg":"retry sent"}`
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{e}})
	l.cursor, l.tail = l.shown()-1, false
	if got, _ := l.entryAt(l.cursor); got.Message != "retry sent" || got.TraceID != "" {
		t.Fatalf("cursor on %q (trace %q)", got.Message, got.TraceID)
	}
	press(m, "ctrl+g")
	c, ok := m.top().(*logsScreen)
	if !ok || c.corr == nil || c.corr.id.String() != corrTestID {
		t.Fatalf("ctrl+g searches the id of correlationId, got %T (flash %q)", m.top(), m.flashText)
	}
}

func TestCorrelationProgressShowsTheLinesRead(t *testing.T) {
	m, _, _ := openCorrelationOf(t, smallPlan)
	c := m.top().(*logsScreen)
	feedCorr(m, c, ports.CorrelationBatch{Progress: ports.CorrelationProgress{Containers: 4, ContainersDone: 1, Lines: 1_234_567}})
	if out := render(m, 160, 20); !strings.Contains(out, "scanning 1/4 containers · 1.2M lines read") {
		t.Errorf("the progress names the lines read:\n%s", out)
	}
	for n, want := range map[uint64]string{950: "950", 12_400: "12.4k", 3_100_000: "3.1M"} {
		if got := countLabel(n); got != want {
			t.Errorf("countLabel(%d) = %q, want %q", n, got, want)
		}
	}
}

// M25 F-2: with many cut containers, the status line must still show the notice
// that asks for an action.
func TestHeadlineNoticeSkipsCuts(t *testing.T) {
	cut := "read only the newest 20000 lines of qa-rec/volume-1/volume: the window may hold more"
	forbidden := "qa-restricted/restricted-blocked-0/restricted-blocked not read: forbidden"
	unmapped := "2 lines of qa-rec/volume mention the id but no field maps it"
	for _, tc := range []struct {
		name string
		in   []string
		want string
	}{
		{"none", nil, ""},
		{"only cuts: the first", []string{cut, "read only the newest 20000 lines of qa-rec/volume-2/volume: x"}, cut},
		{"a refusal after 30 cuts wins over the last one", append(append([]string{}, repeat(cut, 30)...), forbidden, cut), forbidden},
		{"the first non-cut in the order said", []string{cut, unmapped, forbidden}, unmapped},
	} {
		if got := headlineNotice(tc.in); got != tc.want {
			t.Errorf("%s: headlineNotice = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func repeat(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

// M25 F-10: when containers could not be read, the status line says the result is partial before any single notice.
func TestHeadlineNoticeShowsThePartialSummaryFirst(t *testing.T) {
	cut := "read only the newest 20000 lines of qa-rec/volume-1/volume: the window may hold more"
	one := "qa-rec2/volume-9/volume not read: Unauthorized"
	sum := ports.PartialPrefix + "9 of 41 containers not read (a, b): the lines of these are missing"
	if got := headlineNotice([]string{cut, one, sum}); got != sum {
		t.Errorf("headlineNotice = %q, want the summary", got)
	}
}
