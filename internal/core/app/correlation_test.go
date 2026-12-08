package app

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

const corrUUID = "3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10"

// traceDecoder maps "trace=<id>" in a line to trace_id, as a format would,
// and counts how many lines it decoded.
type traceDecoder struct{ decoded atomic.Int64 }

func (d *traceDecoder) Decode(r domain.RawLine) domain.LogEntry {
	d.decoded.Add(1)
	e := domain.LogEntry{Time: r.Time, Pod: r.Pod, Container: r.Container, Message: r.Text, Raw: r.Text}
	if _, after, ok := strings.Cut(r.Text, "trace="); ok {
		e.TraceID, _, _ = strings.Cut(after, " ")
	}
	return e
}

// decodersByRepo gives each repository its own decoder, as formats can.
type decodersByRepo struct {
	byRepo   map[string]ports.LogDecoder
	fallback ports.LogDecoder
}

func (d decodersByRepo) For(repo, _ string) ports.LogFormat {
	if dec, ok := d.byRepo[repo]; ok {
		return ports.LogFormat{Decoder: dec}
	}
	return ports.LogFormat{Decoder: d.fallback}
}

type corrFixture struct {
	cluster *portstest.FakeCluster
	logs    *portstest.FakeLogSource
	dec     *traceDecoder
	s       *CorrelationSearches
}

func corrLine(pod, container string, at time.Time, text string) domain.RawLine {
	return domain.RawLine{Time: at, Pod: pod, Container: container, Text: text}
}

// newCorrFixture builds three namespaces: gateway in ns-a, orders (two pods)
// in ns-b and payments in ns-c, all carrying the same request.
func newCorrFixture(t testing.TB) *corrFixture {
	t.Helper()
	clock := portstest.NewFakeClock(t0)
	fc := portstest.NewFakeCluster()
	logs := portstest.NewFakeLogSource(clock)
	add := func(ns, service string, pods ...string) {
		fc.AddWorkload(deployment(ns, service, service, len(pods), len(pods)))
		for _, name := range pods {
			fc.PutPod(appPod(ns, name, service, true))
		}
	}
	add("ns-a", "gateway", "gateway-0")
	add("ns-b", "orders", "orders-0", "orders-1")
	add("ns-c", "payments", "payments-0")
	id := "trace=" + corrUUID
	at := func(ms int) time.Time { return t0.Add(-10 * time.Minute).Add(time.Duration(ms) * time.Millisecond) }
	logs.SetLines("ns-a", "gateway-0", "gateway", []domain.RawLine{
		corrLine("gateway-0", "gateway", at(0), "request received "+id),
		corrLine("gateway-0", "gateway", at(50), "another request trace=00000000-0000-4000-8000-000000000000"),
		corrLine("gateway-0", "gateway", at(900), "response sent "+id),
	}, nil)
	logs.SetLines("ns-b", "orders-0", "orders", []domain.RawLine{
		corrLine("orders-0", "orders", at(100), "order created "+id),
		corrLine("orders-0", "orders", at(120), "unrelated line"),
	}, nil)
	logs.SetLines("ns-b", "orders-1", "orders", []domain.RawLine{
		corrLine("orders-1", "orders", at(700), "order confirmed "+id),
	}, nil)
	logs.SetLines("ns-c", "payments-0", "payments", []domain.RawLine{
		corrLine("payments-0", "payments", at(300), "charge "+id),
		corrLine("payments-0", "payments", at(310), "charge failed "+id),
	}, nil)
	dec := &traceDecoder{}
	return &corrFixture{cluster: fc, logs: logs, dec: dec, s: &CorrelationSearches{
		Cluster: fc, Logs: logs, Decoders: ports.OneDecoder{LogDecoder: dec},
		Resolver: LabelResolver{Keys: []string{"app.kubernetes.io/part-of"}},
		Scopes:   scopes("ns-a", "ns-b", "ns-c"),
		Filter:   domain.ContainerFilter{Deny: []string{"istio-proxy"}},
	}}
}

func (f *corrFixture) query() ports.CorrelationQuery {
	id, err := domain.ParseCorrelationID(corrUUID)
	if err != nil {
		panic(err)
	}
	return ports.CorrelationQuery{Env: "rec", ID: id, Window: domain.TimeWindow{Since: time.Hour}}
}

// found is everything a search delivered.
type found struct {
	entries  []domain.LogEntry
	notices  []string
	last     ports.CorrelationBatch
	batches  int
	progress []ports.CorrelationProgress
	all      []ports.CorrelationBatch // every batch, with its notices as the port gives them
}

func (f found) messages() []string {
	var out []string
	for _, e := range f.entries {
		out = append(out, e.Message)
	}
	return out
}

func (f found) noticeContaining(s string) bool {
	return slices.ContainsFunc(f.notices, func(n string) bool { return strings.Contains(n, s) })
}

// collectCorrelation reads a search to its end.
// planOpen plans a search and opens the plan, as the views do.
func planOpen(s *CorrelationSearches, ctx context.Context, q ports.CorrelationQuery) (<-chan ports.CorrelationBatch, error) {
	p, err := s.Plan(ctx, q)
	if err != nil {
		return nil, err
	}
	return s.Open(ctx, p)
}

func collectCorrelation(t *testing.T, ch <-chan ports.CorrelationBatch) found {
	t.Helper()
	var out found
	timeout := time.After(5 * time.Second)
	for {
		select {
		case b, ok := <-ch:
			if !ok {
				if !out.last.Done {
					t.Fatal("the channel closed without a batch with Done")
				}
				return out
			}
			out.batches++
			out.all = append(out.all, b)
			out.entries = append(out.entries, b.Entries...)
			out.progress = append(out.progress, b.Progress)
			for _, n := range b.Notices {
				out.notices = append(out.notices, n.Text)
			}
			out.last = b
		case <-timeout:
			t.Fatal("the search did not finish")
		}
	}
}

func TestCorrelationFindsTheIdAcrossNamespaces(t *testing.T) {
	f := newCorrFixture(t)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	domain.SortCorrelated(got.entries)

	want := []string{
		"request received trace=" + corrUUID,
		"order created trace=" + corrUUID,
		"charge trace=" + corrUUID,
		"charge failed trace=" + corrUUID,
		"order confirmed trace=" + corrUUID,
		"response sent trace=" + corrUUID,
	}
	if g := got.messages(); !slices.Equal(g, want) {
		t.Fatalf("entries in time order:\n got %q\nwant %q", g, want)
	}
	origins := map[string]string{}
	for _, e := range got.entries {
		if e.Origin == nil {
			t.Fatalf("entry %q has no origin", e.Message)
		}
		origins[e.Pod] = e.Origin.String()
	}
	for pod, origin := range map[string]string{
		"gateway-0": "ns-a/gateway", "orders-0": "ns-b/orders", "orders-1": "ns-b/orders", "payments-0": "ns-c/payments",
	} {
		if origins[pod] != origin {
			t.Errorf("origin of %s = %q, want %q", pod, origins[pod], origin)
		}
	}
	p := got.last.Progress
	if p.Containers != 4 || p.ContainersDone != 4 || p.Matches != 6 || p.Lines != 8 {
		t.Errorf("final progress = %+v, want 4/4 containers, 8 lines read, 6 matches", p)
	}
	if len(got.notices) != 0 {
		t.Errorf("unexpected notices: %q", got.notices)
	}
}

func TestCorrelationEntriesOfAServiceShareOneOrigin(t *testing.T) {
	f := newCorrFixture(t)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	var orders []*domain.Origin
	for _, e := range collectCorrelation(t, ch).entries {
		if e.Origin.Service == "orders" {
			orders = append(orders, e.Origin)
		}
	}
	if len(orders) != 2 || orders[0] != orders[1] {
		t.Errorf("the entries of one service must share one *Origin (8 bytes each), got %d entries", len(orders))
	}
}

func TestCorrelationPlan(t *testing.T) {
	f := newCorrFixture(t)
	plan, err := f.s.Plan(t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Containers != 4 || plan.Pods != 4 || plan.Services != 3 || !slices.Equal(plan.Namespaces, []string{"ns-a", "ns-b", "ns-c"}) {
		t.Errorf("plan = %+v, want 4 containers in 4 pods of 3 services over 3 namespaces", plan)
	}
}

func TestCorrelationSkipsSidecarsUnlessAllContainers(t *testing.T) {
	f := newCorrFixture(t)
	pod := appPod("ns-a", "gateway-0", "gateway", true)
	pod.Containers = append(pod.Containers, domain.Container{Name: "istio-proxy", State: domain.ContainerRunning, Ready: true})
	f.cluster.PutPod(pod)
	f.logs.SetLines("ns-a", "gateway-0", "istio-proxy", []domain.RawLine{corrLine("gateway-0", "istio-proxy", t0.Add(-time.Minute), "proxy trace="+corrUUID)}, nil)

	q := f.query()
	if plan, _ := f.s.Plan(t.Context(), q); plan.Containers != 4 {
		t.Errorf("application containers only: %d containers, want 4", plan.Containers)
	}
	q.Containers = domain.ContainersAll
	plan, err := f.s.Plan(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Containers != 5 {
		t.Errorf("all containers: %d containers, want 5", plan.Containers)
	}
}

func TestCorrelationNarrowsToNamespaces(t *testing.T) {
	f := newCorrFixture(t)
	q := f.query()
	q.Namespaces = []string{"ns-b"}
	ch, err := planOpen(f.s, t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 2 {
		t.Errorf("ns-b holds 2 matching lines, got %q", got.messages())
	}
	for _, e := range got.entries {
		if e.Origin.Namespace != "ns-b" {
			t.Errorf("a line of %s came from a namespace that was not asked for", e.Origin)
		}
	}
}

func TestCorrelationNeverReadsAnotherEnvironmentsNamespace(t *testing.T) {
	f := newCorrFixture(t)
	q := f.query()
	q.Namespaces = []string{"ns-other-env"}
	_, err := planOpen(f.s, t.Context(), q)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a namespace outside the environment must be refused with ErrNotFound, got %v", err)
	}
	if _, err := f.s.Plan(t.Context(), q); err == nil {
		t.Error("Plan must refuse it too")
	}
}

func TestCorrelationOneForbiddenNamespaceDoesNotHideTheOthers(t *testing.T) {
	f := newCorrFixture(t)
	f.cluster.NamespaceErr = map[string]error{"ns-c": domain.KindError(domain.ErrForbidden, "pods is forbidden")}

	plan, err := f.s.Plan(t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan.Namespaces, []string{"ns-a", "ns-b"}) || len(plan.Notices) != 1 || !strings.Contains(plan.Notices[0].Text, "ns-c") {
		t.Errorf("plan = %+v, want ns-a and ns-b with one notice naming ns-c", plan)
	}
	ch, err := f.s.Open(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 4 {
		t.Errorf("the 4 lines of ns-a and ns-b must still be found, got %q", got.messages())
	}
	if got.noticeContaining("ns-c") {
		t.Errorf("the plan's notice is said once, with the plan, notices = %q", got.notices)
	}
}

func TestCorrelationFailsWhenNoNamespaceCanBeRead(t *testing.T) {
	f := newCorrFixture(t)
	f.cluster.SetErr(domain.KindError(domain.ErrUnreachable, "no route to the cluster"))
	_, err := planOpen(f.s, t.Context(), f.query())
	if !errors.Is(err, domain.ErrUnreachable) {
		t.Fatalf("got %v, want the cause (ErrUnreachable)", err)
	}
}

func TestCorrelationMatchesIdsWhateverTheirCase(t *testing.T) {
	f := newCorrFixture(t)
	upper := strings.ToUpper(corrUUID)
	f.logs.SetLines("ns-a", "gateway-0", "gateway", []domain.RawLine{
		corrLine("gateway-0", "gateway", t0.Add(-time.Minute), "shouted trace="+upper),
	}, nil)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if !slices.Contains(got.messages(), "shouted trace="+upper) {
		t.Errorf("an upper-case id must match, got %q", got.messages())
	}
}

func TestCorrelationDoesNotDecodeLinesWithoutTheId(t *testing.T) {
	f := newCorrFixture(t)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	collectCorrelation(t, ch)
	// 8 lines are read, 6 carry the id: the 2 others never reach the decoder.
	if n := f.dec.decoded.Load(); n != 6 {
		t.Errorf("decoded %d lines, want 6 (only the lines with the id)", n)
	}
}

func TestCorrelationReportsLinesNoFormatMaps(t *testing.T) {
	f := newCorrFixture(t)
	blind := &blindDecoder{}
	f.s.Decoders = decodersByRepo{byRepo: map[string]ports.LogDecoder{"payments": blind}, fallback: f.dec}
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 4 {
		t.Errorf("only the 4 mapped lines are matches, got %q", got.messages())
	}
	if !got.noticeContaining("2 lines of ns-c/payments mention the id but no field maps it") {
		t.Errorf("want a notice about the 2 unmapped lines of payments, notices = %q", got.notices)
	}
}

// blindDecoder never fills trace_id: its format does not map it.
type blindDecoder struct{}

func (blindDecoder) Decode(r domain.RawLine) domain.LogEntry {
	return domain.LogEntry{Time: r.Time, Pod: r.Pod, Container: r.Container, Message: r.Text, Raw: r.Text}
}

func TestCorrelationIgnoresLinesThatOnlyMentionTheId(t *testing.T) {
	f := newCorrFixture(t)
	f.logs.SetLines("ns-a", "gateway-0", "gateway", []domain.RawLine{
		corrLine("gateway-0", "gateway", t0.Add(-time.Minute), "debug: looked up "+corrUUID+" trace=11111111-2222-4333-8444-555555555555"),
	}, nil)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	for _, m := range got.messages() {
		if strings.HasPrefix(m, "debug") {
			t.Errorf("a line whose trace_id is another id must not match: %q", m)
		}
	}
	if got.noticeContaining("no field maps it") {
		t.Error("a line with another trace_id is not an unmapped hit")
	}
}

func TestCorrelationTellsWhenAContainerWasCut(t *testing.T) {
	f := newCorrFixture(t)
	f.s.MaxLines = 2
	f.logs.SetLines("ns-a", "gateway-0", "gateway", []domain.RawLine{
		corrLine("gateway-0", "gateway", t0.Add(-5*time.Minute), "one"),
		corrLine("gateway-0", "gateway", t0.Add(-4*time.Minute), "two trace="+corrUUID),
		corrLine("gateway-0", "gateway", t0.Add(-3*time.Minute), "three trace="+corrUUID),
	}, nil)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if !got.noticeContaining("newest 2 lines of ns-a/gateway-0/gateway") {
		t.Errorf("want a truncation notice naming the namespace of gateway-0 (M25 F-1), notices = %q", got.notices)
	}
	if !slices.Contains(got.messages(), "three trace="+corrUUID) {
		t.Error("the newest lines are the ones kept")
	}
}

func TestCorrelationStopsKeepingMatchesAtTheCap(t *testing.T) {
	f := newCorrFixture(t)
	f.s.MaxMatches = 3
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 3 {
		t.Errorf("kept %d matches, want the cap of 3", len(got.entries))
	}
	if !got.noticeContaining("stopped keeping lines at 3 matches") {
		t.Errorf("want a notice about the cap, notices = %q", got.notices)
	}
}

func TestCorrelationRangeWindow(t *testing.T) {
	f := newCorrFixture(t)
	base := t0.Add(-10 * time.Minute)
	q := f.query()
	// Only the lines of the first 350 ms: gateway "request received",
	// orders "order created" and both payments lines.
	q.Window = domain.TimeWindow{From: base, To: base.Add(350 * time.Millisecond)}
	ch, err := planOpen(f.s, t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	domain.SortCorrelated(got.entries)
	want := []string{"request received trace=" + corrUUID, "order created trace=" + corrUUID, "charge trace=" + corrUUID, "charge failed trace=" + corrUUID}
	if g := got.messages(); !slices.Equal(g, want) {
		t.Errorf("range [0, 350ms):\n got %q\nwant %q", g, want)
	}
}

func TestCorrelationRejectsBadQueries(t *testing.T) {
	f := newCorrFixture(t)
	good := f.query()
	tests := []struct {
		name   string
		mutate func(*ports.CorrelationQuery)
		want   string
	}{
		{"no id", func(q *ports.CorrelationQuery) { q.ID = domain.CorrelationID{} }, "id is required"},
		{"no window", func(q *ports.CorrelationQuery) { q.Window = domain.TimeWindow{} }, "window is required"},
		{"head window", func(q *ports.CorrelationQuery) { q.Window = domain.TimeWindow{Head: 100} }, "head window"},
	}
	for _, tt := range tests {
		q := good
		tt.mutate(&q)
		if _, err := planOpen(f.s, t.Context(), q); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Open error = %v, want one containing %q", tt.name, err, tt.want)
		}
		if _, err := f.s.Plan(t.Context(), q); err == nil {
			t.Errorf("%s: Plan must refuse it too", tt.name)
		}
	}
	q := good
	q.Window = domain.TimeWindow{Tail: 100}
	if _, err := f.s.Plan(t.Context(), q); err != nil {
		t.Errorf("a tail window is allowed: %v", err)
	}
}

func TestCorrelationEmptyResultStillEnds(t *testing.T) {
	f := newCorrFixture(t)
	q := f.query()
	id, _ := domain.ParseCorrelationID("99999999-9999-4999-8999-999999999999")
	q.ID = id
	ch, err := planOpen(f.s, t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 0 || got.last.Progress.ContainersDone != 4 {
		t.Errorf("want no match after reading 4 containers, got %d entries, %+v", len(got.entries), got.last.Progress)
	}
}

func TestCorrelationWithNothingToReadStillEnds(t *testing.T) {
	f := newCorrFixture(t)
	f.s.Scopes = scopes("ns-empty")
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if got.last.Progress.Containers != 0 || len(got.entries) != 0 {
		t.Errorf("an empty namespace has nothing to read, got %+v", got.last.Progress)
	}
}

func TestCorrelationSkipsContainersWithoutLogs(t *testing.T) {
	f := newCorrFixture(t)
	f.cluster.PutPod(appPod("ns-a", "gateway-1", "gateway", false)) // no lines set: its stream says not found
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 6 || len(got.notices) != 0 {
		t.Errorf("a pod without logs is not a problem: %d entries, notices %q", len(got.entries), got.notices)
	}
}

func TestCorrelationReportsAContainerItCannotRead(t *testing.T) {
	f := newCorrFixture(t)
	f.logs.SetErr(domain.KindError(domain.ErrForbidden, "pods/log is forbidden"))
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	// one notice per unreadable container, then the summary that counts and names them (M25 F-10)
	if len(got.notices) != 5 || !got.noticeContaining("ns-a/gateway-0/gateway not read") {
		t.Errorf("want one notice per unreadable container and a summary, got %q", got.notices)
	}
	last := got.notices[len(got.notices)-1]
	if !strings.HasPrefix(last, ports.PartialPrefix+"4 of 4 containers not read (") || !strings.Contains(last, "ns-a/gateway-0/gateway") {
		t.Errorf("the summary comes last, counts the containers and names them, got %q", last)
	}
	var unread int
	for _, b := range got.all {
		for _, n := range b.Notices {
			if n.Unread {
				unread++
				if n.Name == "" {
					t.Errorf("an unread notice names what was not read: %+v", n)
				}
			}
		}
	}
	if unread != 4 {
		t.Errorf("4 notices are marked Unread, got %d", unread)
	}
}

// A container that is cut at its line limit was read; one that is gone is not a problem of the search: neither makes the
// result partial (M25 F-10).
func TestCorrelationCutAndGoneContainersAreNotPartial(t *testing.T) {
	f := newCorrFixture(t)
	f.cluster.PutPod(appPod("ns-a", "gateway-1", "gateway", false)) // no lines set: gone
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if got.noticeContaining(ports.PartialPrefix) {
		t.Errorf("nothing was unreadable, notices %q", got.notices)
	}
}

func TestPartialSummaryNamesAtMostFive(t *testing.T) {
	names := []string{"d/p/c", "a/p/c", "b/p/c", "c/p/c", "e/p/c", "f/p/c", "g/p/c"}
	got := PartialSummary(7, 40, names)
	if !strings.HasPrefix(got, "partial result: 7 of 40 containers not read (a/p/c, b/p/c, c/p/c, d/p/c, e/p/c, +2 more)") {
		t.Errorf("sorted, five named, the rest counted: %q", got)
	}
}

// gateSource is a LogSource whose streams stay open until released, to
// measure how many are read at once and to cancel a search that is running.
type gateSource struct {
	release chan struct{}
	mu      sync.Mutex
	current int
	peak    int
	opened  int
}

func (g *gateSource) Stream(ctx context.Context, _ ports.LogRequest) (ports.LogStream, error) {
	g.mu.Lock()
	g.current++
	g.opened++
	g.peak = max(g.peak, g.current)
	g.mu.Unlock()
	ch := make(chan domain.RawLine)
	go func() {
		defer func() {
			g.mu.Lock()
			g.current--
			g.mu.Unlock()
			close(ch)
		}()
		select {
		case <-g.release:
		case <-ctx.Done():
		}
	}()
	return gateStream{ch}, nil
}

type gateStream struct{ ch chan domain.RawLine }

func (s gateStream) Lines() <-chan domain.RawLine { return s.ch }
func (s gateStream) Err() error                   { return nil }

func (g *gateSource) snapshot() (current, peak, opened int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.current, g.peak, g.opened
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestCorrelationNeverReadsMoreThanMaxParallelContainersAtOnce(t *testing.T) {
	f := newCorrFixture(t)
	for i := range 6 {
		f.cluster.PutPod(appPod("ns-a", fmt.Sprintf("gateway-x%d", i), "gateway", true))
	}
	gate := &gateSource{release: make(chan struct{})}
	f.s.Logs, f.s.MaxParallel = gate, 3
	ch, err := planOpen(f.s, t.Context(), f.query()) // 10 containers
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "3 streams open", func() bool { c, _, _ := gate.snapshot(); return c == 3 })
	time.Sleep(30 * time.Millisecond) // time for a fourth to start, if the bound were broken
	if c, _, _ := gate.snapshot(); c != 3 {
		t.Fatalf("%d streams open at once, want 3", c)
	}
	close(gate.release)
	got := collectCorrelation(t, ch)
	if _, peak, opened := gate.snapshot(); peak != 3 || opened != 10 {
		t.Errorf("peak %d streams, %d opened: want 3 at most, all 10 read", peak, opened)
	}
	if got.last.Progress.ContainersDone != 10 {
		t.Errorf("progress = %+v, want 10 containers done", got.last.Progress)
	}
}

func TestCorrelationCancelStopsEveryStream(t *testing.T) {
	f := newCorrFixture(t)
	gate := &gateSource{release: make(chan struct{})}
	f.s.Logs, f.s.MaxParallel = gate, 4
	ctx, cancel := context.WithCancel(t.Context())
	ch, err := planOpen(f.s, ctx, f.query())
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "4 streams open", func() bool { c, _, _ := gate.snapshot(); return c == 4 })
	cancel()
	eventually(t, "every stream closed", func() bool { c, _, _ := gate.snapshot(); return c == 0 })
	select {
	case _, open := <-ch:
		for open {
			_, open = <-ch
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the channel did not close after the cancel")
	}
}

// A search leaves no goroutine behind, however it ends: read to its end, cut
// by the match cap, or cancelled while streams are open.
func TestCorrelationLeavesNoGoroutineBehind(t *testing.T) {
	f := newCorrFixture(t)
	settled := func() int {
		deadline := time.Now().Add(5 * time.Second)
		n := runtime.NumGoroutine()
		for time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			m := runtime.NumGoroutine()
			if m == n {
				return n
			}
			n = m
		}
		return n
	}
	base := settled()

	for range 20 { // repeated: a leak per search would add up
		ch, err := planOpen(f.s, t.Context(), f.query())
		if err != nil {
			t.Fatal(err)
		}
		collectCorrelation(t, ch)
	}

	f.s.MaxMatches = 1
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	collectCorrelation(t, ch)

	gate := &gateSource{release: make(chan struct{})}
	f.s.Logs, f.s.MaxParallel = gate, 4
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := planOpen(f.s, ctx, f.query()); err != nil { // never read: the consumer left
		t.Fatal(err)
	}
	eventually(t, "streams open", func() bool { c, _, _ := gate.snapshot(); return c == 4 })
	cancel()

	if n := settled(); n > base {
		buf := make([]byte, 1<<16)
		t.Errorf("%d goroutines after the searches, %d before:\n%s", n, base, buf[:runtime.Stack(buf, true)])
	}
}

// Reading one container can take long on a real cluster: the search says
// how much it will read before the first container is done.
func TestCorrelationReportsProgressBeforeAnyContainerIsDone(t *testing.T) {
	f := newCorrFixture(t)
	gate := &gateSource{release: make(chan struct{})}
	f.s.Logs = gate
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	defer close(gate.release)
	select {
	case b := <-ch:
		if b.Progress.Containers == 0 || b.Progress.ContainersDone != 0 || b.Done {
			t.Errorf("first batch = %+v, want the containers to read and none done", b.Progress)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no batch before the first container is done")
	}
}

// Open reads the plan it is given: the cluster is not listed again, and a
// pod that came after the plan is not read.
func TestCorrelationOpenReadsThePlanWithoutListingAgain(t *testing.T) {
	f := newCorrFixture(t)
	plan, err := f.s.Plan(t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	f.cluster.SetErr(domain.KindError(domain.ErrUnreachable, "listing again"))
	ch, err := f.s.Open(t.Context(), plan)
	if err != nil {
		t.Fatalf("open lists the cluster again: %v", err)
	}
	if got := collectCorrelation(t, ch); got.last.Progress.Containers != plan.Containers {
		t.Errorf("read %d containers, the plan holds %d", got.last.Progress.Containers, plan.Containers)
	}
}

func TestCorrelationOpenRefusesAPlanItDidNotMake(t *testing.T) {
	f := newCorrFixture(t)
	if _, err := f.s.Open(t.Context(), ports.CorrelationPlan{Query: f.query(), Containers: 3}); err == nil {
		t.Error("a plan without its containers is refused")
	}
	if _, err := f.s.Open(t.Context(), ports.CorrelationPlan{}); err == nil {
		t.Error("a plan without its query is refused")
	}
}

// A line is found by its trace_id or by a field of correlation.id_fields,
// and kept once when both carry the id (D-086).
func TestCorrelationFindsTheIdInConfiguredFieldsOncePerLine(t *testing.T) {
	f := newCorrFixture(t)
	fields, err := domain.NewCorrelationFields([]string{"correlationId"}, "")
	if err != nil {
		t.Fatal(err)
	}
	f.s.Fields = fields
	other := "trace=11111111-2222-4333-8444-555555555555"
	f.logs.SetLines("ns-a", "gateway-0", "gateway", []domain.RawLine{
		corrLine("gateway-0", "gateway", t0.Add(-3*time.Minute), "both trace="+corrUUID+" correlationId="+corrUUID),
		corrLine("gateway-0", "gateway", t0.Add(-2*time.Minute), "retry "+other+" correlationId="+corrUUID),
		corrLine("gateway-0", "gateway", t0.Add(-time.Minute), "mention "+other+" note="+corrUUID),
	}, nil)
	ch, err := planOpen(f.s, t.Context(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	var gateway []string
	for _, e := range got.entries {
		if e.Pod == "gateway-0" {
			gateway = append(gateway, e.Message)
		}
	}
	slices.Sort(gateway)
	want := []string{"both trace=" + corrUUID + " correlationId=" + corrUUID, "retry " + other + " correlationId=" + corrUUID}
	if !slices.Equal(gateway, want) {
		t.Errorf("gateway lines = %q, want the line of both ids once and the retry of another trace", gateway)
	}
}

// A namespace named twice, by the query or by the environment, is read once:
// its lines would otherwise come twice.
func TestCorrelationReadsANamespaceNamedTwiceOnce(t *testing.T) {
	for name, set := range map[string]func(f *corrFixture, q *ports.CorrelationQuery){
		"query":       func(_ *corrFixture, q *ports.CorrelationQuery) { q.Namespaces = []string{"ns-b", "ns-b"} },
		"environment": func(f *corrFixture, q *ports.CorrelationQuery) { f.s.Scopes = scopes("ns-b", "ns-b") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newCorrFixture(t)
			q := f.query()
			set(f, &q)
			plan, err := f.s.Plan(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Containers != 2 || !slices.Equal(plan.Namespaces, []string{"ns-b"}) {
				t.Errorf("plan = %d containers in %v, want 2 in ns-b", plan.Containers, plan.Namespaces)
			}
			ch, err := f.s.Open(t.Context(), plan)
			if err != nil {
				t.Fatal(err)
			}
			if got := collectCorrelation(t, ch); len(got.entries) != 2 {
				t.Errorf("ns-b holds 2 matching lines, got %q", got.messages())
			}
		})
	}
}

// M26 phase 3: the fetch of one call of the service journal reads its service and no other, and reads nothing when
// no pod belongs to it.
func TestCorrelationRestrictedToOneService(t *testing.T) {
	f := newCorrFixture(t)
	q := f.query()
	q.Repo = "orders"
	plan, err := f.s.Plan(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Containers != 2 || plan.Pods != 2 || plan.Services != 1 {
		t.Fatalf("plan = %+v, want the 2 pods of orders only", plan)
	}
	ch, err := f.s.Open(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	got := collectCorrelation(t, ch)
	if len(got.entries) != 2 {
		t.Fatalf("orders holds 2 matching lines, got %q", got.messages())
	}
	for _, e := range got.entries {
		if e.Origin.Service != "orders" {
			t.Errorf("a line of %s came from a service that was not asked for", e.Origin)
		}
	}
	q.Repo = "nobody"
	if plan, err := f.s.Plan(t.Context(), q); err != nil || plan.Containers != 0 {
		t.Errorf("a service with no pod reads no container: %+v, %v", plan, err)
	}
}
