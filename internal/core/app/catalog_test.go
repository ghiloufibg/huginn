package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

var t0 = time.Date(2026, 9, 26, 19, 0, 0, 0, time.UTC)

func scopes(namespaces ...string) ScopeFunc {
	return func(_ context.Context, e domain.Env) (ports.Scope, error) {
		if e != domain.Env("rec") {
			return ports.Scope{}, fmt.Errorf("environment %q is not configured", e)
		}
		return ports.Scope{Env: e, Namespaces: namespaces}, nil
	}
}

func newCatalog(c ports.ClusterClient, clock ports.Clock, ns ...string) *Catalog {
	return &Catalog{
		Cluster: c, Clock: clock, Scopes: scopes(ns...),
		Resolver: LabelResolver{Keys: []string{"app.kubernetes.io/part-of"}},
		Filter:   domain.ContainerFilter{Deny: []string{"istio-proxy"}},
	}
}

// next advances the fake clock until a snapshot satisfying ok arrives.
func next(t *testing.T, ch <-chan ports.CatalogSnapshot, clock *portstest.FakeClock, ok func(ports.CatalogSnapshot) bool) ports.CatalogSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		clock.Advance(100 * time.Millisecond)
		select {
		case s, open := <-ch:
			if !open {
				t.Fatal("channel closed")
			}
			if ok(s) {
				return s
			}
		case <-time.After(5 * time.Millisecond):
		}
	}
	t.Fatal("no matching snapshot")
	return ports.CatalogSnapshot{}
}

func deployment(ns, name, repo string, desired, ready int) domain.Workload {
	return domain.Workload{
		Ref:    domain.WorkloadRef{Env: domain.Env("rec"), Namespace: ns, Kind: domain.KindDeployment, Name: name},
		Labels: map[string]string{"app.kubernetes.io/part-of": repo}, DesiredReplicas: desired, ReadyReplicas: ready, UpdatedReplicas: desired,
		Selector: map[string]string{"app": name}, Created: t0.Add(-time.Hour),
	}
}

func appPod(ns, name, owner string, ready bool) domain.Pod {
	return domain.Pod{
		Env: domain.Env("rec"), Namespace: ns, Name: name, OwnerName: owner, Phase: domain.PodRunning,
		Labels:     map[string]string{"app": owner},
		Containers: []domain.Container{{Name: owner, Image: "r/" + owner + ":v1", State: domain.ContainerRunning, Ready: ready}},
	}
}

func TestCatalogSnapshotsAndUpdates(t *testing.T) {
	clock := portstest.NewFakeClock(t0)
	fc := portstest.NewFakeCluster()
	fc.AddWorkload(deployment("ns", "api", "shop", 1, 1))
	fc.AddWorkload(deployment("ns", "worker", "shop", 1, 1))
	fc.AddWorkload(deployment("ns", "stray", "", 1, 1))
	fc.PutPod(appPod("ns", "api-1", "api", true))
	fc.PutPod(appPod("ns", "worker-1", "worker", true))
	fc.PutPod(appPod("ns", "stray-1", "stray", true))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := newCatalog(fc, clock, "ns").Watch(ctx, domain.Env("rec"))
	if err != nil {
		t.Fatal(err)
	}
	s := next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return len(s.Services) == 2 && s.Synced })
	shop, stray := s.Services[0], s.Services[1]
	if shop.Repo != "shop" || shop.Workloads != 2 || shop.Status != domain.StatusHealthy || len(shop.Pods) != 2 {
		t.Fatalf("shop: %+v", shop)
	}
	if stray.Repo != "stray" || !stray.Unassigned {
		t.Fatalf("stray: %+v", stray)
	}

	crashing := appPod("ns", "api-1", "api", false)
	crashing.Containers[0].State, crashing.Containers[0].Reason = domain.ContainerWaiting, "CrashLoopBackOff"
	fc.PutPod(crashing)
	s = next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return s.Services[0].Status == domain.StatusCrashLoopBackOff })
	if !s.UpdatedAt.After(t0) {
		t.Fatalf("UpdatedAt %v", s.UpdatedAt)
	}
	fc.DeletePod("ns", "worker-1")
	next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return len(s.Services[0].Pods) == 1 })

	cancel()
	for range ch {
	}
}

func TestCatalogHidesWorkloadsAsIfAbsent(t *testing.T) {
	clock := portstest.NewFakeClock(t0)
	fc := portstest.NewFakeCluster()
	fc.AddWorkload(deployment("ns", "api", "shop", 1, 1))
	fc.AddWorkload(deployment("ns", "cloud-sql-proxy", "shop", 1, 1)) // shares the app's repository
	fc.AddWorkload(deployment("ns", "redis-tunnel", "", 1, 1))
	fc.PutPod(appPod("ns", "api-1", "api", true))
	fc.PutPod(appPod("ns", "cloud-sql-proxy-1", "cloud-sql-proxy", false))
	fc.PutPod(appPod("ns", "redis-tunnel-1", "redis-tunnel", true))
	// A hand-made pod of the proxy: neither a workload row nor a standalone one.
	debug := appPod("ns", "proxy-debug", "", true)
	debug.Name = "cloud-sql-proxy-debug"
	fc.PutPod(debug)
	cat := newCatalog(fc, clock, "ns")
	cat.Standalone = true
	cat.Hide = domain.NameFilter{Patterns: []string{"cloud-sql-proxy*", "redis-tunnel"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := cat.Watch(ctx, domain.Env("rec"))
	if err != nil {
		t.Fatal(err)
	}
	s := next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return len(s.Services) > 0 && s.Synced })
	if len(s.Services) != 1 || s.Services[0].Repo != "shop" || s.Services[0].Workloads != 1 || len(s.Services[0].Pods) != 1 {
		t.Fatalf("services = %+v; want only shop with its api workload and pod", s.Services)
	}
	if s.Services[0].Status != domain.StatusHealthy {
		t.Errorf("a hidden, unready proxy still counts: %v", s.Services[0].Status)
	}
	cancel()
	for range ch {
	}
}

func TestCatalogForbiddenNamespaceDoesNotHideOthers(t *testing.T) {
	clock := portstest.NewFakeClock(t0)
	fc := portstest.NewFakeCluster()
	fc.NamespaceErr = map[string]error{"secret-ns": domain.ErrForbidden}
	fc.AddWorkload(deployment("ok-ns", "api", "shop", 1, 1))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := newCatalog(fc, clock, "ok-ns", "secret-ns").Watch(ctx, domain.Env("rec"))
	s := next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return len(s.Services) == 1 && s.NamespaceErrs["secret-ns"] != nil })
	if s.Err != nil || s.Synced || !errors.Is(s.NamespaceErrs["secret-ns"], domain.ErrForbidden) {
		t.Fatalf("snapshot: %+v", s)
	}
}

func TestCatalogReportsErrorAndRecovers(t *testing.T) {
	clock := portstest.NewFakeClock(t0)
	fc := portstest.NewFakeCluster()
	fc.AddWorkload(deployment("ns", "api", "shop", 1, 1))
	fc.SetErr(domain.ErrUnauthorized)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := newCatalog(fc, clock, "ns").Watch(ctx, domain.Env("rec"))
	s := next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return s.Err != nil })
	if !errors.Is(s.Err, domain.ErrUnauthorized) {
		t.Fatalf("err = %v", s.Err)
	}
	fc.SetErr(nil)
	next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return s.Err == nil && len(s.Services) == 1 && s.Synced })
}

// countingCluster counts the workload watches opened.
type countingCluster struct {
	*portstest.FakeCluster
	watches atomic.Int32
}

func (c *countingCluster) WatchWorkloads(ctx context.Context, s ports.Scope) (<-chan ports.WorkloadEvent, error) {
	c.watches.Add(1)
	return c.FakeCluster.WatchWorkloads(ctx, s)
}

func TestCatalogDoesNotRetryPermanentErrors(t *testing.T) {
	clock := portstest.NewFakeClock(t0)
	fc := &countingCluster{FakeCluster: portstest.NewFakeCluster()}
	fc.SetErr(fmt.Errorf("kube context nope: %w", domain.ErrConfig))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := newCatalog(fc, clock, "ns").Watch(ctx, domain.Env("rec"))
	next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return errors.Is(s.Err, domain.ErrConfig) })
	for range 20 {
		clock.Advance(time.Minute)
		time.Sleep(time.Millisecond)
	}
	if n := fc.watches.Load(); n != 1 {
		t.Fatalf("%d watches, want 1 (no retry)", n)
	}
}

// E8: an incomplete namespace is said so.
func TestCatalogWarnings(t *testing.T) {
	clock := portstest.NewFakeClock(t0)
	fc := portstest.NewFakeCluster()
	fc.AddWorkload(deployment("ns", "api", "shop", 1, 1))
	fc.Warnings = map[string]string{"ns": "cronjobs not readable in ns"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := newCatalog(fc, clock, "ns").Watch(ctx, domain.Env("rec"))
	s := next(t, ch, clock, func(s ports.CatalogSnapshot) bool { return len(s.Services) == 1 })
	if !slices.Equal(s.Warnings, []string{"cronjobs not readable in ns"}) || s.Services[0].Repo != "shop" {
		t.Fatalf("warnings %v", s.Warnings)
	}
}

func TestCatalogUnknownEnv(t *testing.T) {
	c := newCatalog(portstest.NewFakeCluster(), portstest.NewFakeClock(t0), "ns")
	if _, err := c.Watch(context.Background(), domain.Env("prd")); err == nil {
		t.Fatal("expected error")
	}
}

func BenchmarkSnapshot500Repos(b *testing.B) { benchSnapshot(b, domain.NameFilter{}) }

// BenchmarkSnapshot500ReposHiding is the same cluster with hide_workloads
// naming three patterns that match nothing: the cost of looking at every pod.
func BenchmarkSnapshot500ReposHiding(b *testing.B) {
	benchSnapshot(b, domain.NameFilter{Patterns: []string{"cloud-sql-proxy*", "*-db-proxy", "redis-tunnel"}})
}

func benchSnapshot(b *testing.B, hide domain.NameFilter) {
	st := &state{workloads: map[string]domain.Workload{}, pods: map[string]domain.Pod{}, nsErr: map[string]error{}, connected: map[string]bool{"ns": true}}
	for i := range 500 {
		name := "svc-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		st.workloads[key("ns", name)] = deployment("ns", name, name, 6, 6)
		for j := range 6 {
			p := appPod("ns", name+"-"+string(rune('a'+j)), name, true)
			st.pods[key("ns", p.Name)] = p
		}
	}
	c := newCatalog(nil, portstest.NewFakeClock(t0), "ns")
	c.Hide = hide
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		c.snapshot(context.Background(), domain.Env("rec"), []string{"ns"}, st)
	}
}

// TestCatalogStaleSince: a namespace that loses its watch keeps its
// services as last seen; the snapshot says since when, from the first
// failure (retries do not move it) until the watch is back.
func TestCatalogStaleSince(t *testing.T) {
	st := &state{workloads: map[string]domain.Workload{}, pods: map[string]domain.Pod{}, nsErr: map[string]error{}, connected: map[string]bool{}}
	c := newCatalog(nil, portstest.NewFakeClock(t0), "a", "b")
	snap := func() ports.CatalogSnapshot {
		return c.snapshot(context.Background(), domain.Env("rec"), []string{"a", "b"}, st)
	}
	for _, ns := range []string{"a", "b"} {
		st.apply(feedMsg{ns: ns, reset: true}, t0)
		st.apply(feedMsg{ns: ns, workload: &ports.WorkloadEvent{Workload: deployment(ns, "api-"+ns, "shop-"+ns, 1, 1)}}, t0)
	}
	if s := snap(); !s.StaleSince.IsZero() {
		t.Fatalf("all watched: stale since %v", s.StaleSince)
	}
	st.apply(feedMsg{ns: "b", err: domain.ErrUnauthorized}, t0.Add(time.Minute))
	st.apply(feedMsg{ns: "a", err: domain.ErrUnauthorized}, t0.Add(2*time.Minute))
	st.apply(feedMsg{ns: "b", err: domain.ErrUnauthorized}, t0.Add(3*time.Minute)) // a retry
	s := snap()
	if !s.StaleSince.Equal(t0.Add(time.Minute)) || len(s.Services) != 2 {
		t.Fatalf("stale since %v, %d services; want %v and the services kept", s.StaleSince, len(s.Services), t0.Add(time.Minute))
	}
	st.apply(feedMsg{ns: "b", reset: true}, t0.Add(4*time.Minute))
	if s := snap(); !s.StaleSince.Equal(t0.Add(2 * time.Minute)) {
		t.Fatalf("b is back: stale since %v, want a's %v", s.StaleSince, t0.Add(2*time.Minute))
	}
	st.apply(feedMsg{ns: "a", reset: true}, t0.Add(5*time.Minute))
	if s := snap(); !s.StaleSince.IsZero() {
		t.Fatalf("all back: stale since %v", s.StaleSince)
	}
}
