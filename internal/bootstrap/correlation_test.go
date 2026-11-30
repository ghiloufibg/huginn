package bootstrap

import (
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/adapters/driven/demo"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
	"github.com/ghiloufibg/huginn/internal/diag"
)

// searchDemo reads a correlation search to its end.
func searchDemo(t *testing.T, search ports.CorrelationSearch, id domain.CorrelationID) (entries []domain.LogEntry, last ports.CorrelationBatch) {
	t.Helper()
	ch, err := search.Open(t.Context(), ports.CorrelationQuery{Env: "rec", ID: id, Window: domain.TimeWindow{Since: 15 * time.Minute}})
	if err != nil {
		t.Fatal(err)
	}
	timeout := time.After(20 * time.Second)
	for {
		select {
		case b, ok := <-ch:
			if !ok {
				return entries, last
			}
			entries = append(entries, b.Entries...)
			last = b
		case <-timeout:
			t.Fatal("the search did not finish")
		}
	}
}

// TestDemoCorrelationFollowsOneRequestAcrossServices wires the search the way
// bootstrap does, over the demo cluster and the example formats: an id taken
// from one service's lines is found in the others, in time order, each line
// with its origin.
func TestDemoCorrelationFollowsOneRequestAcrossServices(t *testing.T) {
	c := demoConfig(t)
	clock := portstest.NewFakeClock(t0)
	cluster := demo.New(demo.Options{Seed: c.Huginn.Demo.Seed, Rate: c.Huginn.Demo.Rate, Clock: clock})
	lp, probs := logParts(c)
	if probs != nil {
		t.Fatal(probs)
	}
	sc := scopes(c, nil)
	search := newCorrelation(c, sc, cluster, containerFilter(c), lp.decoders, diag.Discard())

	// Ids of one service's lines, as a user would pick one with ctrl+g.
	sessions := newLogSessions(c, sc, cluster, clock, containerFilter(c), lp.decoders, diag.Discard())
	ch, err := sessions.Open(t.Context(), ports.LogQuery{Env: "rec", Repo: "payment-service", Window: domain.TimeWindow{Since: 15 * time.Minute}})
	if err != nil {
		t.Fatal(err)
	}
	r := &logReader{t: t, ch: ch, clock: clock}
	r.until(10*time.Millisecond, func() bool { return r.history })

	tried := map[string]bool{}
	for _, e := range r.entries {
		if e.TraceID == "" || tried[e.TraceID] || len(tried) >= 40 {
			continue
		}
		tried[e.TraceID] = true
		id, err := domain.ParseCorrelationID(e.TraceID)
		if err != nil {
			continue
		}
		found, last := searchDemo(t, search, id)
		services := map[string]bool{}
		for _, f := range found {
			if f.Origin == nil || f.Origin.Namespace == "" || f.Origin.Service == "" {
				t.Fatalf("a line without its origin: %+v", f)
			}
			if !id.Equal(f.TraceID) {
				t.Fatalf("a line of another id: %q", f.TraceID)
			}
			services[f.Origin.String()] = true
		}
		if len(services) < 2 {
			continue // an id of one service only: the others are the shared ones
		}
		domain.SortCorrelated(found)
		for i := 1; i < len(found); i++ {
			if found[i].Time.Before(found[i-1].Time) {
				t.Fatalf("line %d is out of time order", i)
			}
		}
		if !last.Done || last.Progress.ContainersDone != last.Progress.Containers || last.Progress.Matches != uint64(len(found)) {
			t.Errorf("final progress = %+v with %d lines", last.Progress, len(found))
		}
		return
	}
	t.Fatalf("none of %d ids of payment-service was found in another service: the demo shares no request across services", len(tried))
}
