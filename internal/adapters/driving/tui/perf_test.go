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

// BenchmarkRequestTreeLive is a frame of the tree while lines arrive: each
// batch of a live stream (330 lines, 30 times a second at 10 000 lines/s)
// changes the buffer, and the tree is read again.
func BenchmarkRequestTreeLive(b *testing.B) {
	m, l := requestLogs(b)
	var batch ports.LogBatch
	for i := range 330 {
		batch.Entries = append(batch.Entries, logEntry(i, podB, domain.LevelInfo, "i.g.p.PaymentController", "live line"))
	}
	b.ReportAllocs()
	for b.Loop() {
		l.apply(batch, t0)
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
	tree, l := requestLogs(t)
	var batch ports.LogBatch
	for i := range 330 {
		batch.Entries = append(batch.Entries, logEntry(i, podB, domain.LevelInfo, "x", "live"))
	}
	payloads, _ := payloadLogs(t, 50000)
	for _, tc := range []struct {
		name  string
		frame func()
	}{
		{"request tree while lines arrive", func() { l.apply(batch, t0); _ = tree.View() }},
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
