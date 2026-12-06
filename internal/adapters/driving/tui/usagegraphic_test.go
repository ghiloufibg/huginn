package tui

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// openGraphic opens the usage screen on the graphic view with the mock of
// docs/plan/M21 and the application state of its services.
func openGraphic(t testing.TB) (*Model, *usageScreen) {
	t.Helper()
	m, s, _ := openUsageView(t, "", false)
	m.snap.Services = []domain.ServiceSummary{
		{Repo: "payment-service", Status: domain.StatusCrashLoopBackOff},
		{Repo: "order-orchestrator", Status: domain.StatusHealthy},
		{Repo: "pricing-engine", Status: domain.StatusHealthy},
		{Repo: "ledger-writer", Status: domain.StatusProgressing},
		{Repo: "orphan-job", Status: domain.StatusHealthy, Unassigned: true},
		{Repo: "batch-runner", Status: domain.StatusHealthy},
	}
	feedUsage(m, s, usageSnapshot())
	return m, s
}

// moveTo puts the cursor on the row named name, giving up when it is not there.
func moveTo(t testing.TB, m *Model, s *usageScreen, name string) {
	t.Helper()
	press(m, "g")
	for range 40 {
		if r := s.current(); r != nil && r.name == name {
			return
		}
		press(m, "j")
	}
	t.Fatalf("no row %q", name)
}

func TestUsageGraphicIsTheDefaultAndShowsStateAndBars(t *testing.T) {
	m, _ := openGraphic(t)
	out := render(m, 160, 30)
	for _, want := range []string{
		// The summary of the namespace under the cursor.
		"app-rec  31 pods:", "✓ 0 healthy", "CPU", "14.2 used · 20.0 requested · 29.5 limit", "MEMORY", "38Gi used · 41Gi requested · 49Gi limit",
		// The state of each service, in words, beside its bars.
		"✗ CrashLoopBackOff", "✓ Healthy", "↻ Progressing",
		// A bar, a tick for the request, an open end without a limit.
		"█", "│", "▸ no lim",
		// The legend and the way to the glossary.
		"bar = use ÷ limit", "what do these mean", "view graphic",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("graphic view lacks %q:\n%s", want, out)
		}
	}
	golden(t, "usage_graphic_160x30", out)
	golden(t, "usage_graphic_120x24", render(m, 120, 24))
	// Without the height for the summary, the table alone.
	short := render(m, 120, 20)
	if strings.Contains(short, "requested ·") {
		t.Errorf("the summary takes the table's lines on a short terminal:\n%s", short)
	}
	golden(t, "usage_graphic_120x20", short)
}

func TestUsageGraphicFallsBackToNumbersWhenNarrow(t *testing.T) {
	m, _ := openGraphic(t)
	if out := render(m, 99, 20); strings.Contains(out, "█") || !strings.Contains(out, "%LIM") {
		t.Errorf("below %d columns the numbers are drawn:\n%s", graphicMinWidth, out)
	}
	if out := render(m, graphicMinWidth, 20); !strings.Contains(out, "STATE") {
		t.Errorf("at %d columns the graphic view fits:\n%s", graphicMinWidth, out)
	}
}

func TestUsageViewKeySwitchesAndKeepsTheCursor(t *testing.T) {
	m, s := openGraphic(t)
	press(m, "j", "j")
	row := s.current().id()
	press(m, "v")
	if s.graphic {
		t.Fatal("v does not leave the graphic view")
	}
	out := render(m, 160, 30)
	if !strings.Contains(out, "%REQ") || strings.Contains(out, "STATE") || !strings.Contains(out, "view numbers") {
		t.Errorf("numbers view:\n%s", out)
	}
	if s.current().id() != row {
		t.Errorf("the cursor moved from %s to %s", row, s.current().id())
	}
	press(m, "v")
	if !s.graphic || !strings.Contains(render(m, 160, 30), "STATE") {
		t.Error("v does not come back to the graphic view")
	}
}

func TestUsageViewFromTheConfig(t *testing.T) {
	m, s, _ := openUsageView(t, "", true)
	if s.graphic {
		t.Error("usage.view: numbers still opens the graphic view")
	}
	_ = m
}

func TestUsageGraphicDetailPanel(t *testing.T) {
	m, s := openGraphic(t)
	press(m, "p")
	moveTo(t, m, s, "payment-service")
	out := render(m, 160, 30)
	for _, want := range []string{
		"service payment-service in app-rec", "MEMORY", "in use", "request", "reserved for it by Kubernetes",
		"limit", "the container is killed above this", "slowed down (throttled) above this",
		"memory is at 96% of its limit: the container is killed (OOMKilled) if it goes past",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("detail panel lacks %q:\n%s", want, out)
		}
	}
	golden(t, "usage_graphic_detail_160x30", out)
	// A service without a limit says so in words.
	moveTo(t, m, s, "ledger-writer")
	if out := render(m, 160, 30); !strings.Contains(out, "not set") || !strings.Contains(out, "no memory limit: nothing stops it") {
		t.Errorf("no-limit panel:\n%s", out)
	}
}

func TestUsageGraphicStateOfPodsAndContainers(t *testing.T) {
	m, s := openGraphic(t)
	moveTo(t, m, s, "payment-service")
	press(m, "enter", "j", "enter")
	out := render(m, 160, 30)
	if !strings.Contains(out, "○ not running") {
		t.Errorf("a container that is not running says so:\n%s", out)
	}
	if !strings.Contains(out, "Running") && !strings.Contains(out, "Healthy") {
		t.Errorf("a pod shows its state:\n%s", out)
	}
}

func TestUsageHelpExplainsTheScreen(t *testing.T) {
	m, _ := openGraphic(t)
	press(m, "?")
	out := render(m, 160, 50)
	for _, want := range []string{"WHAT THE SCREEN SHOWS", "what Kubernetes reserves", "the cap: a container above its memory limit is killed", "averages", "over-provisioned", "switch between the graphic view and the table of numbers"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q:\n%s", want, out)
		}
	}
}

// A selected row ignores cell colors: a bar is drawn from its plain text, so
// no inner style leaks into the selection.
func TestTableSelectedRowDrawsThePlainBar(t *testing.T) {
	tbl := table{cols: []column{{title: "BAR", width: 8}}}
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	c := cell{text: "████░░░░", styled: red.Render("████") + "░░░░"}
	sel := lipgloss.NewStyle().Reverse(true)
	if got := tbl.line([]cell{c}, []int{8}, 12, &sel); strings.Contains(got, red.Render("████")) {
		t.Errorf("a selected row kept the bar's own colors: %q", got)
	}
	if got := tbl.line([]cell{c}, []int{8}, 12, nil); !strings.Contains(got, red.Render("████")) {
		t.Errorf("an ordinary row lost the bar's colors: %q", got)
	}
	if got := tbl.line([]cell{c}, []int{4}, 12, nil); strings.Contains(got, red.Render("████")) {
		t.Errorf("a cut bar kept its colors (the cut would split an escape): %q", got)
	}
}

// TestUsageGraphicDoesNotLeak: frames and snapshots of the graphic view keep
// no goroutine and no growing state: the bars kept are bounded, the states
// follow the catalog, the pod counts are one entry.
func TestUsageGraphicDoesNotLeak(t *testing.T) {
	m, s := bigGraphic(t, 200, 5)
	runtime.GC()
	goroutines := runtime.NumGoroutine()
	for tick := range 300 {
		feedUsage(m, s, bigUsageSnapshot(200, 5, tick))
		_ = m.View()
		if tick%50 == 0 {
			press(m, "v", "v", "p", "j", "p")
		}
	}
	// The flash of a key press ends by itself: give the timers time to.
	deadline := time.Now().Add(10 * time.Second)
	for runtime.NumGoroutine() > goroutines && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > goroutines {
		t.Errorf("goroutines went from %d to %d and stayed", goroutines, got)
	}
	if len(s.bars) > barCacheMax {
		t.Errorf("%d bars kept, bound %d", len(s.bars), barCacheMax)
	}
	if len(s.states) > 200 {
		t.Errorf("%d states kept for 200 services", len(s.states))
	}
}
