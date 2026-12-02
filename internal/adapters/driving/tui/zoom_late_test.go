package tui

import (
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// A zoom keeps showing its entry when late lines (a stream recovered after
// an outage) renumber the buffer.
func TestZoomKeepsItsEntryWhenLateLinesAreMerged(t *testing.T) {
	m, l := openLogs(t)
	l.buf = domain.NewLogBuffer(1000)
	l.rows = nil
	l.rebuild()
	at := time.Now().Add(time.Hour)
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
		{Pod: "svc-1", Received: at, Message: "call endpoint B payload=B"},
		{Pod: "svc-1", Received: at.Add(3 * time.Second), Message: "endpoint A done payload=A"},
	}})
	press(m, "g", "enter")
	z, ok := m.top().(*zoomScreen)
	if !ok {
		t.Fatalf("top is %T", m.top())
	}
	const want = "call endpoint B payload=B"
	feed(m, l, ports.LogBatch{Late: []domain.LogEntry{
		{Pod: "svc-2", Received: at.Add(-time.Second), Message: "late 1"},
		{Pod: "svc-2", Received: at.Add(-2 * time.Second), Message: "late 2"},
	}})
	m.Update(lateTickMsg{screen: l, gen: l.gen})
	if e, ok := z.entry(); !ok || e.Message != want {
		t.Fatalf("zoom shows %v, %v; want %q", e, ok, want)
	}
	press(m, "esc")
	if l.zoom != nil {
		t.Error("the logs keep a closed zoom")
	}
}

// Marked lines and a range stay on their entries when late lines renumber
// the buffer: y must copy what was marked.
func TestSelectionKeepsItsEntriesWhenLateLinesAreMerged(t *testing.T) {
	m, l := openLogs(t)
	l.buf = domain.NewLogBuffer(1000)
	l.rows = nil
	l.rebuild()
	at := time.Now().Add(time.Hour)
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{
		{Pod: "svc-1", Received: at, Message: "call endpoint B"},
		{Pod: "svc-1", Received: at.Add(3 * time.Second), Message: "endpoint A done"},
	}})
	press(m, "g", "m", "G", "V")
	feed(m, l, ports.LogBatch{Late: []domain.LogEntry{
		{Pod: "svc-2", Received: at.Add(-time.Second), Message: "late 1"},
		{Pod: "svc-2", Received: at.Add(-2 * time.Second), Message: "late 2"},
	}})
	m.Update(lateTickMsg{screen: l, gen: l.gen})
	for seq := range l.sel.marks {
		i, ok := l.buf.Index(seq)
		if !ok || l.buf.At(i).Message != "call endpoint B" {
			t.Errorf("mark moved to another entry (seq %d, held %v)", seq, ok)
		}
	}
	if len(l.sel.marks) != 1 {
		t.Fatalf("marks = %v", l.sel.marks)
	}
	i, ok := l.buf.Index(l.sel.anchor)
	if !ok || l.buf.At(i).Message != "endpoint A done" {
		t.Errorf("range anchor moved to another entry")
	}
}
