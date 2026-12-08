package tui

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// Performance and resource guards of the TUI. Benchmarks measure; the
// tests fail when a frame or a screen costs far more than it does today
// (budgets are a few times the measured cost, so that only a regression of
// the algorithm fails them, not a slower machine).

// BenchmarkOpenLogsScreen opens a service's logs with a few lines: the
// cost of a screen before its lines, paid on each enter (and each trace
// view or correlation search).
func BenchmarkOpenLogsScreen(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		openLogs(b)
	}
}

// payloadMessages are messages as the views meet them: most without a
// payload, some with a request body or a query, and a long one.
var payloadMessages = map[string]string{
	"none": "request completed POST /v1/payments status=201 duration=96ms traceId=7fd28c90 [exec-1] {}",
	"json": `request body POST /v1/payments {"id":"pay_2c53d","amount":{"value":306.68,"currency":"EUR"},"items":[{"sku":"A-001","qty":2}],"express":true,"note":null}`,
	"sql":  `select t0_.id,t0_.status,t0_.updated_at,c1_.name from payments t0_ left join customers c1_ on c1_.id=t0_.customer_id where t0_.status in ('PENDING','RETRY') and t0_.updated_at<? order by t0_.updated_at desc limit 100`,
	"long": "batch " + strings.Repeat(`{"id":1,"tags":["a","b"],"v":{"x":[1,2,3]}} `, 2000),
}

func BenchmarkFindPayloads(b *testing.B) {
	for _, name := range []string{"none", "json", "sql", "long"} {
		b.Run(name, func(b *testing.B) {
			msg := payloadMessages[name]
			b.ReportAllocs()
			b.SetBytes(int64(len(msg)))
			for b.Loop() {
				findPayloads(msg)
			}
		})
	}
}

func BenchmarkPrettyPayload(b *testing.B) {
	for _, name := range []string{"json", "sql"} {
		b.Run(name, func(b *testing.B) {
			p := findPayloads(payloadMessages[name])[0]
			m, _ := openLogs(b)
			inks := m.payloadInks()
			b.ReportAllocs()
			for b.Loop() {
				p.prettyLines(inks)
			}
		})
	}
}

// payloadLogs is bigLogs with a request body on every fourth line and the
// cursor's payload opened.
func payloadLogs(tb testing.TB, n int) (*Model, *logsScreen) {
	tb.Helper()
	m, l := openLogs(tb)
	var batch ports.LogBatch
	for i := range n {
		msg := fmt.Sprintf("request %d completed POST /v1/payments status=201", i)
		if i%4 == 0 {
			msg = fmt.Sprintf(`request body %d {"id":"pay_%05x","amount":{"value":12.5,"currency":"EUR"},"items":[{"sku":"A-%03d","qty":2}]}`, i, i, i%1000)
		}
		batch.Entries = append(batch.Entries, logEntry(i/10, podA, domain.LevelInfo, "i.g.p.web.RequestLogger", msg))
	}
	feed(m, l, batch)
	render(m, 200, 60)
	press(m, "k", "k", "k", "k") // a line with a body, whatever n
	for range 4 {
		if l.cursorPayload() != "" {
			break
		}
		press(m, "k")
	}
	press(m, "O")
	render(m, 200, 60)
	return m, l
}

// BenchmarkLogsFramePayloads is one frame of the logs at the tail, a body
// on every fourth line (the key bar looks for the cursor line's) and one
// body opened.
func BenchmarkLogsFramePayloads(b *testing.B) {
	m, _ := payloadLogs(b, 50000)
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}

// requestLogs is a full buffer of 50 000 lines, 200 requests of 10 calls
// among them, and the request tree of one of them opened.
func requestLogs(tb testing.TB) (*Model, *logsScreen) {
	tb.Helper()
	m, l := openLogs(tb)
	var batch ports.LogBatch
	part := func(role domain.ExchangeRole, dir domain.ExchangeDirection, key string) *domain.ExchangePart {
		return &domain.ExchangePart{Rule: dir.String(), Role: role, Direction: dir, Key: key, Method: "POST", Target: "http://ledger/v1/entries", Status: "201", Duration: "12", Body: `{"ref":"x","amount":12.5}`}
	}
	for i := range 50000 {
		e := logEntry(i/10, podA, domain.LevelInfo, "i.g.p.web.HttpLogger", fmt.Sprintf("line %d", i))
		e.TraceID = fmt.Sprintf("trace-%03d", i%200)
		switch k := i / 200 % 25; {
		case k == 0:
			e.Exchange = part(domain.ExchangeRequest, domain.Inbound, fmt.Sprint("in", i%200))
		case k == 24:
			e.Exchange = part(domain.ExchangeResponse, domain.Inbound, fmt.Sprint("in", i%200))
		case k%2 == 1:
			e.Exchange = part(domain.ExchangeRequest, domain.Outbound, fmt.Sprint("out", i))
		default:
			e.Exchange = part(domain.ExchangeResponse, domain.Outbound, fmt.Sprint("out", i-200))
		}
		batch.Entries = append(batch.Entries, e)
	}
	feed(m, l, batch)
	render(m, 200, 60)
	cursorOnTrace(tb, l, "trace-042")
	press(m, "h", "j", "enter") // the tree, a call opened
	render(m, 200, 60)
	if _, ok := m.top().(*requestScreen); !ok {
		tb.Fatalf("top %T", m.top())
	}
	return m, l
}

// BenchmarkRequestTreeFrame is one frame of a request tree of 25 lines
// read from a buffer of 50 000 (the tree is built once).
func BenchmarkRequestTreeFrame(b *testing.B) {
	m, _ := requestLogs(b)
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}

// BenchmarkRequestTreeRebuild is a frame of the tree read again from the
// 50 000 lines of the buffer: what each batch of a live stream costs while
// the tree is open (the buffer changed: the trace's lines are looked for
// again). Lines are not appended here: they would evict the trace.
func BenchmarkRequestTreeRebuild(b *testing.B) {
	m, _ := requestLogs(b)
	s := m.top().(*requestScreen)
	b.ReportAllocs()
	for b.Loop() {
		s.cacheKey = [3]uint64{}
		_ = m.View()
	}
}

// TestFramesStayCheap: the allocations of the hottest frames, with budgets
// a few times what they cost (measured, go test -bench .). A frame drawn
// 30 times a second must not start allocating per line of the buffer.
func TestFramesStayCheap(t *testing.T) {
	if testing.Short() {
		t.Skip("builds buffers of 50 000 lines")
	}
	logs, _ := bigLogs(t, 50000)
	payloads, _ := payloadLogs(t, 50000)
	tree, _ := requestLogs(t)
	for _, tc := range []struct {
		name   string
		m      *Model
		budget float64
	}{
		{"logs at the tail", logs, 4000},
		{"logs with payloads", payloads, 6000},
		{"request tree", tree, 4000},
	} {
		got := testing.AllocsPerRun(20, func() { _ = tc.m.View() })
		if got > tc.budget {
			t.Errorf("%s: %.0f allocations a frame, budget %.0f", tc.name, got, tc.budget)
		}
		t.Logf("%s: %.0f allocations a frame", tc.name, got)
	}
}

// TestFramesStayFast: a frame of each hot screen in well under a frame's
// time, on a buffer of 50 000 lines, live lines arriving for the tree.
func TestFramesStayFast(t *testing.T) {
	if testing.Short() {
		t.Skip("builds buffers of 50 000 lines")
	}
	tree, _ := requestLogs(t)
	s := tree.top().(*requestScreen)
	payloads, _ := payloadLogs(t, 50000)
	for _, tc := range []struct {
		name  string
		frame func()
	}{
		{"request tree read again from 50 000 lines", func() { s.cacheKey = [3]uint64{}; _ = tree.View() }},
		{"logs with payloads", func() { _ = payloads.View() }},
	} {
		const n = 30
		start := time.Now()
		for range n {
			tc.frame()
		}
		// 30 frames a second leave 33 ms; a slow CI machine gets 4 times that.
		if per := time.Since(start) / n; per > 130*time.Millisecond {
			t.Errorf("%s: %v a frame", tc.name, per)
		} else {
			t.Logf("%s: %v a frame", tc.name, per)
		}
	}
}

// TestLogsScreenMemoryFollowsItsLines: a logs screen holds memory for its
// lines, not for its capacity. Opening 20 screens of 10 lines used to hold
// 20 times 15 MB (50 000 entries of 300 bytes, allocated up front).
func TestLogsScreenMemoryFollowsItsLines(t *testing.T) {
	heap := func() uint64 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	before := heap()
	screens := make([]*logsScreen, 0, 20)
	for range 20 {
		_, l := openLogs(t)
		screens = append(screens, l)
	}
	grown := int64(heap()) - int64(before)
	runtime.KeepAlive(screens)
	if grown > 40<<20 {
		t.Fatalf("20 logs screens of 10 lines hold %d MB", grown>>20)
	}
	t.Logf("20 logs screens of 10 lines hold %.1f MB", float64(grown)/(1<<20))
}

// journalLogs is a service that received 4 000 calls of 12 lines each (the request, ten lines it caused, the reply)
// in a buffer of 50 000 lines, with its journal open (M26).
func journalLogs(tb testing.TB) (*Model, *journalScreen) {
	tb.Helper()
	m, l := openLogs(tb)
	l.buf = domain.NewLogBuffer(50000)
	const calls = 4000
	var batch []domain.LogEntry
	flush := func() {
		feed(m, l, ports.LogBatch{Entries: batch})
		batch = nil
	}
	for i := range calls {
		trace := fmt.Sprintf("T%05d", i)
		req, rep := callParts(fmt.Sprintf("c%d", i), []string{"GET", "POST", "PUT", "DELETE"}[i%4], fmt.Sprintf("/v1/payments/%d?page=%d", i, i%7), []string{"200", "201", "404", "502"}[i%4], "40", "10.45.1.2")
		base := i * 10
		batch = append(batch, jEntry(base, trace, domain.LevelInfo, "i.g.p.HttpLogger", "incoming request", req))
		for k := range 10 {
			lvl := domain.LevelDebug
			if i%97 == 0 && k == 3 {
				lvl = domain.LevelError
			}
			batch = append(batch, jEntry(base+k, trace, lvl, "org.hibernate.SQL", "select id, amount from payments where id = ?", nil))
		}
		batch = append(batch, jEntry(base+9, trace, domain.LevelInfo, "i.g.p.HttpLogger", "incoming response", rep))
		if len(batch) >= 2000 {
			flush()
		}
	}
	flush()
	press(m, "J")
	j, ok := m.top().(*journalScreen)
	if !ok {
		tb.Fatalf("the journal is not open: %T", m.top())
	}
	_ = m.View()
	return m, j
}

// BenchmarkJournalFrame is one frame of the journal of 4 000 calls (the journal is built once).
func BenchmarkJournalFrame(b *testing.B) {
	m, _ := journalLogs(b)
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}

// BenchmarkJournalRebuild is a frame of the journal built again from the 50 000 lines of the buffer: what each
// batch of a live stream costs while the journal is open.
func BenchmarkJournalRebuild(b *testing.B) {
	m, j := journalLogs(b)
	b.ReportAllocs()
	for b.Loop() {
		j.cacheKey = [3]uint64{}
		_ = m.View()
	}
}

// BenchmarkBuildJournal is the domain's share of the rebuild: pairing and attributing the lines of 4 000 calls.
func BenchmarkBuildJournal(b *testing.B) {
	_, j := journalLogs(b)
	entries := make([]*domain.LogEntry, 0, j.logs.buf.Len())
	for i := range j.logs.buf.Len() {
		entries = append(entries, j.logs.buf.At(i))
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = domain.BuildJournal(entries)
	}
}

// TestJournalStaysCheapAndFast: a frame of the journal costs about what the logs' do, and a rebuild from 50 000
// lines stays well under a frame's time (budgets as in TestFramesStayFast: a regression of the algorithm fails, a
// slower machine does not).
func TestJournalStaysCheapAndFast(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a buffer of 50 000 lines")
	}
	m, j := journalLogs(t)
	if len(j.rows) != 4000 {
		t.Fatalf("4 000 calls, got %d", len(j.rows))
	}
	if got := testing.AllocsPerRun(20, func() { _ = m.View() }); got > 3000 {
		t.Errorf("a frame of the journal: %.0f allocations, budget 3000", got)
	} else {
		t.Logf("a frame of the journal: %.0f allocations", got)
	}
	const n = 20
	start := time.Now()
	for range n {
		j.cacheKey = [3]uint64{}
		_ = m.View()
	}
	if per := time.Since(start) / n; per > 130*time.Millisecond {
		t.Errorf("the journal read again from 50 000 lines: %v a frame", per)
	} else {
		t.Logf("the journal read again from 50 000 lines: %v a frame", per)
	}
}

// TestJournalLeavesNothingBehind: opening and closing the journal and a call 300 times over 50 000 lines must not
// grow the heap or the goroutines: the screens are dropped on esc, the call's snapshot with them, and the logs
// screen keeps nothing of them but the payloads the user opened (M26).
func TestJournalLeavesNothingBehind(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a buffer of 50 000 lines")
	}
	m, j := journalLogs(t)
	logs := j.logs
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	cycle := func() {
		press(m, "g", "enter") // a call
		_ = m.View()
		press(m, "esc", "esc") // back to the logs
		press(m, "J")          // a new journal, built from the buffer
		_ = m.View()
		j, _ = m.top().(*journalScreen)
	}
	for range 20 {
		cycle() // warm up: caches, pools
	}
	g0, h0 := runtime.NumGoroutine(), heap()
	for range 300 {
		cycle()
	}
	g1, h1 := runtime.NumGoroutine(), heap()
	if g1 > g0+2 {
		t.Errorf("goroutines %d → %d after 300 openings", g0, g1)
	}
	if grown := int64(h1) - int64(h0); grown > 8<<20 {
		t.Errorf("heap grew %.1f MB over 300 openings", float64(grown)/(1<<20))
	} else {
		t.Logf("heap %+.2f MB, goroutines %d → %d over 300 openings", float64(grown)/(1<<20), g0, g1)
	}
	if n := len(logs.opened); n != 0 {
		t.Errorf("the logs screen keeps %d opened payloads nobody opened", n)
	}
	runtime.KeepAlive(logs)
}

// BenchmarkJournalGroupedFrame is one frame of the endpoints view over 4 000 calls (grouped once).
func BenchmarkJournalGroupedFrame(b *testing.B) {
	m, _ := journalLogs(b)
	press(m, "E")
	_ = m.View()
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}

// BenchmarkJournalGroupedRebuild is the grouped view rebuilt from the buffer: what each batch of a live stream costs
// while the endpoints are on screen (the calls are built again, then grouped by route).
func BenchmarkJournalGroupedRebuild(b *testing.B) {
	m, j := journalLogs(b)
	press(m, "E")
	b.ReportAllocs()
	for b.Loop() {
		j.cacheKey = [3]uint64{}
		_ = m.View()
	}
}

// TestJournalGroupedStaysCheapAndFast: the endpoints view costs about a frame of the calls, and the rebuild with the
// grouping stays within the budget of the plain rebuild.
func TestJournalGroupedStaysCheapAndFast(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a buffer of 50 000 lines")
	}
	m, j := journalLogs(t)
	press(m, "E")
	_ = m.View()
	if got := testing.AllocsPerRun(20, func() { _ = m.View() }); got > 3000 {
		t.Errorf("a frame of the endpoints: %.0f allocations, budget 3000", got)
	} else {
		t.Logf("a frame of the endpoints: %.0f allocations", got)
	}
	const n = 20
	start := time.Now()
	for range n {
		j.cacheKey = [3]uint64{}
		_ = m.View()
	}
	if per := time.Since(start) / n; per > 130*time.Millisecond {
		t.Errorf("the endpoints rebuilt from 50 000 lines: %v a frame", per)
	} else {
		t.Logf("the endpoints rebuilt from 50 000 lines: %v a frame", per)
	}
}

// BenchmarkBuildJournalByThread is the domain's share when every call has no trace and its rule asks for its thread's
// lines: 4 000 calls, 10 lines each, on 50 threads.
func BenchmarkBuildJournalByThread(b *testing.B) {
	var es []*domain.LogEntry
	seq := uint64(0)
	add := func(ms int, thread string, p *domain.ExchangePart, msg string) {
		seq++
		e := &domain.LogEntry{Seq: seq, Time: t0.Add(time.Duration(ms) * time.Millisecond), Pod: podA, Thread: thread, Message: msg, Exchange: p}
		es = append(es, e)
	}
	for i := range 4000 {
		thread := fmt.Sprintf("exec-%d", i%50)
		ms := (i / 50) * 100 // the 50 threads work at the same time, each on one call at a time
		req, rep := callParts(fmt.Sprintf("c%d", i), "GET", fmt.Sprintf("/v1/x/%d", i), "200", "40", "")
		req.ByThread, rep.ByThread = true, true
		add(ms*1000+i%50, thread, req, "incoming request")
		for k := range 8 {
			add(ms*1000+i%50+k+1, thread, nil, "a line")
		}
		add(ms*1000+i%50+9, thread, rep, "incoming response")
	}
	b.ReportAllocs()
	for b.Loop() {
		if j := domain.BuildJournal(es); len(j.Calls) != 4000 || !j.Calls[0].ByThread {
			b.Fatalf("%d calls, by thread %v", len(j.Calls), j.Calls[0].ByThread)
		}
	}
}
