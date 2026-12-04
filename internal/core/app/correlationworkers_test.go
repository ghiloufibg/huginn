package app

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

func TestWorkerGrowthGrowsWhileTheRateFollows(t *testing.T) {
	g := &workerGrowth{limit: 4, max: 16}
	steps := []struct {
		rate    float64
		waiting int
		want    int // workers after the step
	}{
		{1000, 50, 6},  // first measure: grow by half
		{1500, 50, 9},  // 6 read 1.5 times what 4 did: the ideal, grow
		{1900, 50, 13}, // 9 read 1.27 times what 6 did, above 1.25: grow
		{2000, 50, 13}, // 13 read 1.05 times what 9 did: the cluster gives no more
		{9000, 50, 13}, // and the pool does not grow again
	}
	for i, st := range steps {
		g.next(st.rate, st.waiting)
		if g.limit != st.want {
			t.Fatalf("step %d: %d workers, want %d", i, g.limit, st.want)
		}
	}
}

func TestWorkerGrowthStopsAtItsBoundAndWithoutWork(t *testing.T) {
	g := &workerGrowth{limit: 4, max: 5}
	if add := g.next(100, 10); add != 1 || g.limit != 5 {
		t.Errorf("grows to max_parallel at most: added %d, %d workers", add, g.limit)
	}
	if add := g.next(1000, 10); add != 0 {
		t.Errorf("never above max_parallel: added %d", add)
	}
	g = &workerGrowth{limit: 4, max: 16}
	if add := g.next(100, 0); add != 0 {
		t.Errorf("no container left to start: added %d", add)
	}
}

// feedSource holds every stream open until the test sends it lines.
// After finish, every stream ends at once.
type feedSource struct {
	mu       sync.Mutex
	streams  []chan domain.RawLine
	finished bool
}

func (f *feedSource) Stream(_ context.Context, _ ports.LogRequest) (ports.LogStream, error) {
	ch := make(chan domain.RawLine)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.streams = append(f.streams, ch)
	if f.finished {
		close(ch)
	}
	return gateStream{ch}, nil
}

func (f *feedSource) open() []chan domain.RawLine {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.streams)
}

// feed sends n lines to each of the streams.
func (f *feedSource) feed(streams []chan domain.RawLine, n int) {
	for _, ch := range streams {
		for i := range n {
			ch <- domain.RawLine{Time: t0, Text: fmt.Sprintf("line %d", i)}
		}
	}
}

func (f *feedSource) finish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished = true
	for _, ch := range f.streams {
		close(ch)
	}
}

// The pool starts small, grows while the lines read grow with it, and
// stops growing when they do not.
func TestCorrelationWorkersGrowWithTheRateThenStop(t *testing.T) {
	f := newCorrFixture(t)
	for i := range 20 {
		f.cluster.PutPod(appPod("ns-a", fmt.Sprintf("gateway-x%02d", i), "gateway", true))
	}
	clock := portstest.NewFakeClock(t0)
	src := &feedSource{}
	f.s.Logs, f.s.Clock, f.s.MaxParallel = src, clock, 16
	plan, err := f.s.Plan(t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	ch, err := f.s.Open(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	var batches []ports.CorrelationBatch
	var mu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		for b := range ch {
			mu.Lock()
			batches = append(batches, b)
			mu.Unlock()
		}
	}()
	lines := func() uint64 {
		mu.Lock()
		defer mu.Unlock()
		if len(batches) == 0 {
			return 0
		}
		return batches[len(batches)-1].Progress.Lines
	}
	streams := func(n int) []chan domain.RawLine {
		t.Helper()
		eventually(t, fmt.Sprintf("%d streams open", n), func() bool { return len(src.open()) == n })
		time.Sleep(20 * time.Millisecond) // a further stream would open now
		if got := len(src.open()); got != n {
			t.Fatalf("%d streams open, want %d", got, n)
		}
		return src.open()
	}
	step := func(open []chan domain.RawLine, perStream int, wantLines uint64) {
		t.Helper()
		src.feed(open, perStream)
		time.Sleep(20 * time.Millisecond) // the last lines are counted
		clock.Advance(correlationGrowEvery)
		eventually(t, fmt.Sprintf("%d lines read", wantLines), func() bool { return lines() == wantLines })
	}
	step(streams(4), 128, 512)  // 4 workers: 256 lines/s
	step(streams(6), 128, 1280) // 6 workers: 384 lines/s, as fast as 4 per worker: grow
	step(streams(9), 64, 1856)  // 9 workers: 288 lines/s, slower than 6: stop
	streams(9)                  // no worker added
	src.finish()
	<-done
	if last := batches[len(batches)-1]; !last.Done || last.Progress.ContainersDone != len(plan.Targets) {
		t.Errorf("the search ends with every container read: %+v", last.Progress)
	}
}
