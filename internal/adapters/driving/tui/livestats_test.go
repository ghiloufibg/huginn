package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

func TestLevelCountsFollowTheView(t *testing.T) {
	m, l := openLogs(t)
	if l.levels[domain.LevelError] != 2 || l.levels[domain.LevelWarn] != 1 {
		t.Fatalf("counts %v", l.levels)
	}
	if out := render(m, 160, 20); !strings.Contains(out, "2 errors · 1 warning") {
		t.Fatalf("status bar:\n%s", out)
	}
	press(m, "e") // errors only: the view holds no warning
	if l.levels[domain.LevelError] != 2 || l.levels[domain.LevelWarn] != 0 {
		t.Fatalf("after a level filter: %v", l.levels)
	}
	press(m, "a")
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{logEntry(60, podA, domain.LevelError, "a.B", "boom")}})
	if l.levels[domain.LevelError] != 3 {
		t.Fatalf("live error not counted: %v", l.levels)
	}
}

func TestLevelCountsDropEvictedRows(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	m.opts.BufferLines = 1000
	snapshot(m, mockupSnapshot("rec"))
	l := newLogsScreen(m, "payment-service")
	var b ports.LogBatch
	for i := range 1500 {
		lvl := domain.LevelInfo
		if i < 100 {
			lvl = domain.LevelError // all evicted by the 500 newest
		}
		b.Entries = append(b.Entries, logEntry(i, podA, lvl, "a.B", "x"))
	}
	l.apply(b, t0)
	if l.levels[domain.LevelError] != 0 || l.levels[domain.LevelInfo] != len(l.rows) {
		t.Fatalf("counts %v for %d rows", l.levels, len(l.rows))
	}
}

func TestRateMeter(t *testing.T) {
	var r rateMeter
	if r.label(t0) != "" {
		t.Fatal("no rate before lines")
	}
	for i := range 10 {
		r.add(t0.Add(time.Duration(i)*500*time.Millisecond), 21) // 42 lines/s
	}
	if got := r.label(t0.Add(4500 * time.Millisecond)); got != "42/s" {
		t.Fatalf("rate %q", got)
	}
	if got := r.label(t0.Add(time.Minute)); got != "" {
		t.Fatalf("stale rate %q", got)
	}
	r.add(t0, 2)
	if got := r.label(t0); got != "0.4/s" {
		t.Fatalf("slow rate %q", got)
	}
}

func TestHistoryIsNotCountedAsLive(t *testing.T) {
	_, l := openLogs(t) // the mockup batch is history
	if got := l.rate.label(t0); got != "" {
		t.Fatalf("history counted as live: %q", got)
	}
}

func TestEmptyStatesOfferTheNextStep(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	run(m, m.push(newLogsScreen(m, "payment-service")))
	l := m.top().(*logsScreen)
	if !m.busy() {
		t.Fatal("the spinner runs while the history loads")
	}
	feed(m, l, ports.LogBatch{HistoryDone: true})
	out := render(m, 120, 12)
	if !strings.Contains(out, "no log line in the last 15m") || !strings.Contains(out, "t longer window") || !strings.Contains(out, "0 last lines") {
		t.Fatalf("empty window:\n%s", out)
	}
	if m.busy() || !m.ticking() {
		t.Fatal("loaded and following: no spinner, the clock ticks")
	}
	feed(m, l, paymentBatch())
	press(m, "/", "z", "z", "z", "enter")
	l.rebuild()
	if out := render(m, 120, 12); !strings.Contains(out, "no line out of") || !strings.Contains(out, "esc clear the last filter") {
		t.Fatalf("no match:\n%s", out)
	}
}

func TestLogsErrorCanBeRetried(t *testing.T) {
	m, l := openLogs(t)
	l.err = fmt.Errorf("list pods: %w", domain.ErrForbidden)
	if out := render(m, 120, 12); !strings.Contains(out, "r retry") {
		t.Fatalf("error state:\n%s", out)
	}
	before := len(sessions.queries)
	press(m, "r")
	if len(sessions.queries) != before+1 || l.err != nil || m.flashText != "reloading payment-service" {
		t.Fatalf("r must reopen the logs: %d queries, err %v", len(sessions.queries)-before, l.err)
	}
}

func TestHugeLinesTakeBoundedRowsWhenWrapped(t *testing.T) {
	m, l := openLogs(t)
	e := logEntry(70, podA, domain.LevelInfo, "a.B", strings.Repeat("payload ", 5000))
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{e}})
	press(m, "W")
	rows := l.renderEntry(m, l.buf.At(l.buf.Len()-1), viewRow{}, 80)
	if len(rows) != maxWrapRows || !strings.Contains(rows[len(rows)-1], "more rows, enter to open") {
		t.Fatalf("%d rows, last %q", len(rows), rows[len(rows)-1])
	}
}

func TestPulseDrawsTheLastSecondsByLineTime(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 30, 0, time.UTC)
	var p pulse
	if got := p.render(now, ink{}, ink{}, ink{}); got != "" {
		t.Fatalf("empty pulse drew %q", got)
	}
	// History read when the view opens: one old line (left out), four
	// lines a second ago, and one error now.
	p.add(now, now.Add(-time.Hour), false)
	for range 4 {
		p.add(now, now.Add(-time.Second), false)
	}
	p.add(now, now, true)
	p.add(now, now.Add(time.Minute), false) // a clock ahead: left out
	errInk := ink{pre: "<", post: ">"}
	got := []rune(p.render(now, ink{}, errInk, ink{}))
	want := []rune(strings.Repeat("▁", pulseSeconds-2) + "█<▂>")
	if string(got) != string(want) {
		t.Errorf("render = %q, want %q", string(got), string(want))
	}
	// Twenty seconds later the buckets have expired.
	if got := p.render(now.Add(pulseSeconds*time.Second), ink{}, ink{}, ink{}); got != "" {
		t.Errorf("expired pulse drew %q", got)
	}
}

func TestStatusCountsPaintsEachGroup(t *testing.T) {
	rows := []domain.ServiceSummary{
		{Repo: "a", Status: domain.StatusCrashLoopBackOff},
		{Repo: "b", Status: domain.StatusHealthy},
		{Repo: "c", Status: domain.StatusHealthy, Unassigned: true},
	}
	got := statusCounts(rows, func(g int, s string) string { return fmt.Sprintf("[%d:%s]", g, s) }, "|")
	if want := "[0:1 failing]|[3:2 healthy]|[-1:2 repos + 1 without repo]"; got != want {
		t.Errorf("statusCounts = %q, want %q", got, want)
	}
}

func TestTintRowKeepsTheBackgroundAfterEachReset(t *testing.T) {
	tint := ink{pre: "<bg>", post: sgrReset}
	row := "▌" + "\x1b[1mERROR" + sgrReset + " failed"
	got := tintRow(row, 16, tint)
	want := "<bg>▌\x1b[1mERROR" + sgrReset + "<bg> failed   " + sgrReset
	if got != want {
		t.Errorf("tintRow = %q, want %q", got, want)
	}
	if got := tintRow(row, 16, ink{}); got != row {
		t.Errorf("no tint changed the row: %q", got)
	}
}

func TestErrorRowsAreTintedAcrossTheView(t *testing.T) {
	for _, name := range []string{"dark", "light", "none"} {
		m, l := openLogs(t)
		th, err := NewTheme(name, false)
		if err != nil {
			t.Fatal(err)
		}
		m.opts.Theme, m.inks = th, nil
		bg := newInk(th.ErrorRow).pre
		e := domain.LogEntry{Level: domain.LevelError, Message: "payment failed", Stack: "boom\n\tat a\n\tat b", Structured: true}
		rows := l.renderEntry(m, &e, viewRow{}, 100)
		if len(rows) != 2 {
			t.Fatalf("%s: rows %q", name, rows)
		}
		for _, r := range rows {
			if bg == "" {
				if strings.Contains(r, "\x1b[48") {
					t.Errorf("%s: no tint expected: %q", name, r)
				}
				continue
			}
			if !strings.HasPrefix(r, bg) || strings.Count(r, sgrReset) != strings.Count(r, sgrReset+bg)+1 || textWidth(r) != 100 {
				t.Errorf("%s: error row not tinted across the view: %q", name, r)
			}
		}
		info := domain.LogEntry{Level: domain.LevelInfo, Message: "ok", Structured: true}
		if bg != "" && strings.Contains(strings.Join(l.renderEntry(m, &info, viewRow{}, 100), ""), bg) {
			t.Errorf("%s: an info row is tinted", name)
		}
		if bg != "" && strings.Contains(strings.Join(l.renderEntry(m, &e, viewRow{context: true}, 100), ""), bg) {
			t.Errorf("%s: a context row is tinted", name)
		}
	}
}
