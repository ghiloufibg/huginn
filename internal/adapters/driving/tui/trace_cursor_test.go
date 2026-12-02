package tui

import (
	"testing"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// The cursor of the aggregated view must stay on the entry the user
// selected (endpoint B) when other lines (endpoint A, C, D) arrive and
// are sorted around it.
func TestCorrelationCursorStaysOnItsEntryWhenLinesArrive(t *testing.T) {
	for _, newestTop := range []bool{false, true} {
		m, _, _ := openCorrelationOf(t, smallPlan)
		c := m.top().(*logsScreen)
		c.newestTop = newestTop
		feedCorr(m, c, ports.CorrelationBatch{Entries: []domain.LogEntry{
			corrEntry(100, "orders-api-1", originOrders, domain.LevelInfo, "endpoint B call"),
			corrEntry(300, "payments-1", originPayments, domain.LevelInfo, "endpoint C call"),
		}})
		for i := range c.shown() {
			if e, _ := c.entryAt(i); e.Message == "endpoint B call" {
				c.cursor, c.tail = i, false
			}
		}
		// Endpoint A's own lines, earlier and later than B, arrive.
		feedCorr(m, c, ports.CorrelationBatch{Entries: []domain.LogEntry{
			corrEntry(0, "gateway-1", originGateway, domain.LevelInfo, "endpoint A start"),
			corrEntry(50, "gateway-1", originGateway, domain.LevelInfo, "endpoint A before B"),
			corrEntry(900, "gateway-1", originGateway, domain.LevelInfo, "endpoint A end"),
		}})
		e, ok := c.entryAt(c.displayCursor())
		if !ok || e.Message != "endpoint B call" {
			got := "<none>"
			if ok {
				got = e.Message
			}
			t.Errorf("newestTop=%v: cursor moved to %q, want %q", newestTop, got, "endpoint B call")
		}
		press(m, "enter")
		if z, ok := m.top().(*zoomScreen); ok {
			if e, _ := z.entry(); e.Message != "endpoint B call" {
				t.Errorf("newestTop=%v: enter zooms %q", newestTop, e.Message)
			}
		}
	}
}

// Entries evicted from a full buffer must not move the cursor of a trace
// to another entry.
func TestCorrelationCursorStaysOnItsEntryWhenOldLinesAreEvicted(t *testing.T) {
	for _, newestTop := range []bool{false, true} {
		m, _, _ := openCorrelationOf(t, smallPlan)
		c := m.top().(*logsScreen)
		c.buf = domain.NewLogBuffer(4)
		c.rows = nil
		c.newestTop = newestTop
		feedCorr(m, c, ports.CorrelationBatch{Entries: []domain.LogEntry{
			corrEntry(500, "gateway-1", originGateway, domain.LevelInfo, "e1"),
			corrEntry(100, "orders-api-1", originOrders, domain.LevelInfo, "e2"),
			corrEntry(300, "payments-1", originPayments, domain.LevelInfo, "endpoint B call"),
			corrEntry(700, "gateway-1", originGateway, domain.LevelInfo, "e4"),
		}})
		for i := range c.shown() {
			if e, _ := c.entryAt(i); e.Message == "endpoint B call" {
				c.cursor, c.tail = i, false
			}
		}
		feedCorr(m, c, ports.CorrelationBatch{Entries: []domain.LogEntry{
			corrEntry(900, "gateway-1", originGateway, domain.LevelInfo, "e5"),
		}})
		e, ok := c.entryAt(c.displayCursor())
		if !ok || e.Message != "endpoint B call" {
			got := "<none>"
			if ok {
				got = e.Message
			}
			t.Errorf("newestTop=%v: cursor moved to %q, want endpoint B call", newestTop, got)
		}
	}
}
