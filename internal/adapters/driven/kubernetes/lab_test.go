package kubernetes

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

// Tests against the local lab (deploy/lab): HUGINN_LAB=1 go test ./internal/adapters/driven/kubernetes

var labScope = ports.Scope{Env: "rec", Context: "kind-huginn", Namespaces: []string{"app-rec"}}

func lab(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("HUGINN_LAB") == "" {
		t.Skip("set HUGINN_LAB=1 to run against the lab cluster (deploy/lab/up.sh)")
	}
	return New(Options{UserAgent: "huginn/test"})
}

type wallClock struct{}

func (wallClock) Now() time.Time                       { return time.Now() }
func (wallClock) NewTicker(time.Duration) ports.Ticker { panic("not used") }
func labPods(t *testing.T, c *Client) []domain.Pod {
	t.Helper()
	pods, err := c.ListPods(context.Background(), labScope, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pods
}

func TestLabClusterContract(t *testing.T) {
	c := lab(t)
	portstest.RunClusterContract(t, func(t *testing.T) portstest.ClusterFixture {
		return portstest.ClusterFixture{Client: c, Scope: labScope, PodLabels: ports.Selector{"app": "payment-service"}}
	})
}

func TestLabLogSourceContract(t *testing.T) {
	c := lab(t)
	// A crash-looping container (its previous instances wrote a line
	// before exiting; instances killed by a node restart may have no log)
	// and a running one never restarted.
	var prev, noPrev *ports.LogRequest
	// A young lab's crashed instance may not be readable yet (the kubelet
	// answers "unable to retrieve container logs"): wait for one.
	for try := 0; try < 30 && prev == nil; try++ {
		if try > 0 {
			time.Sleep(3 * time.Second)
		}
		prev, noPrev = labLogRequests(t, c)
	}
	if prev == nil || noPrev == nil {
		t.Skip("the lab needs a restarted container and a running one never restarted (kubectl rollout restart deploy/payment-worker)")
	}
	portstest.RunLogSourceContract(t, func(t *testing.T) portstest.LogFixture {
		return portstest.LogFixture{Source: retryPrevious{c}, Clock: wallClock{}, Request: *prev, NoPrevRequest: *noPrev}
	})
}

// retryPrevious absorbs a race of the lab only: a crash-looping container
// restarts every few seconds, and the kubelet can remove the dead container
// the pod status named between our request and its read. The next terminated
// instance is readable, so a previous read that ends in "logs no longer on
// the node" is asked again. Everything else passes through unchanged, and the
// synchronous ErrNotFound of "no previous instance" is never retried.
type retryPrevious struct{ ports.LogSource }

func (r retryPrevious) Stream(ctx context.Context, req ports.LogRequest) (ports.LogStream, error) {
	if !req.Previous || req.Follow {
		return r.LogSource.Stream(ctx, req)
	}
	for try := 0; ; try++ {
		st, err := r.LogSource.Stream(ctx, req)
		if err != nil {
			return nil, err
		}
		var lines []domain.RawLine
		for l := range st.Lines() {
			lines = append(lines, l)
		}
		if err := st.Err(); errors.Is(err, domain.ErrNotFound) && try < 5 {
			select {
			case <-time.After(2 * time.Second):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return replayed{lines: lines, err: st.Err()}.stream(), nil
	}
}

// replayed is a finished stream: its lines are already read.
type replayed struct {
	lines []domain.RawLine
	err   error
}

func (r replayed) stream() ports.LogStream {
	ch := make(chan domain.RawLine, len(r.lines))
	for _, l := range r.lines {
		ch <- l
	}
	close(ch)
	return replayedStream{ch: ch, err: r.err}
}

type replayedStream struct {
	ch  chan domain.RawLine
	err error
}

func (s replayedStream) Lines() <-chan domain.RawLine { return s.ch }
func (s replayedStream) Err() error                   { return s.err }

// labLogRequests picks a crash-looping container whose previous instance
// can be read, and a running container never restarted.
func labLogRequests(t *testing.T, c *Client) (prev, noPrev *ports.LogRequest) {
	for _, p := range labPods(t, c) {
		for _, ct := range p.Containers {
			req := ports.LogRequest{Scope: labScope, Namespace: p.Namespace, Pod: p.Name, Container: ct.Name}
			switch {
			case ct.Init:
			case ct.LastTermination != nil && ct.LastTermination.Reason == "Error" && prev == nil && previousReadable(c, req):
				prev = &req
			case ct.Restarts == 0 && ct.State == domain.ContainerRunning && noPrev == nil:
				noPrev = &req
			}
		}
	}
	return prev, noPrev
}

func previousReadable(c *Client, req ports.LogRequest) bool {
	req.Previous, req.Window = true, domain.TimeWindow{Tail: 10}
	st, err := c.Stream(context.Background(), req)
	if err != nil {
		return false
	}
	n := 0
	for range st.Lines() {
		n++
	}
	return st.Err() == nil && n > 0
}

func TestLabOwnersAndStates(t *testing.T) {
	c := lab(t)
	byOwner := map[string]domain.Pod{}
	for _, p := range labPods(t, c) {
		byOwner[p.OwnerName] = p
	}
	if p, ok := byOwner["payment-service"]; !ok || len(p.Containers) < 2 {
		t.Errorf("payment-service pod: %+v", p)
	}
	if p := byOwner["email-dispatcher"]; p.Reason != "Unschedulable" {
		t.Errorf("pending pod: reason %q", p.Reason)
	}
	if p := byOwner["catalog-indexer"]; p.Restarts() == 0 {
		t.Errorf("crash-looping pod has no restart: %+v", p.Containers)
	}
	ws, err := c.ListWorkloads(context.Background(), labScope)
	if err != nil || len(ws) < 5 {
		t.Fatalf("workloads %d, err %v", len(ws), err)
	}
}

func TestLabNotStarted(t *testing.T) {
	c := lab(t)
	for _, p := range labPods(t, c) {
		if p.OwnerName != "document-renderer" { // ImagePullBackOff
			continue
		}
		_, err := c.Stream(context.Background(), ports.LogRequest{
			Scope: labScope, Namespace: p.Namespace, Pod: p.Name,
			Container: p.Containers[0].Name, Window: domain.TimeWindow{Tail: 10},
		})
		if !errors.Is(err, domain.ErrNotStarted) {
			t.Fatalf("err = %v, want ErrNotStarted", err)
		}
		return
	}
	t.Fatal("no document-renderer pod")
}

func TestLabEvents(t *testing.T) {
	c := lab(t)
	for _, p := range labPods(t, c) {
		if p.OwnerName != "email-dispatcher" {
			continue
		}
		evs, err := c.PodEvents(context.Background(), labScope, p.Namespace, p.Name)
		if err != nil || len(evs) == 0 {
			t.Fatalf("events %v, err %v", evs, err)
		}
		for _, e := range evs {
			if e.LastSeen.IsZero() || e.Count < 1 {
				t.Errorf("event not normalized: %+v", e)
			}
			if e.Reason != "FailedScheduling" && !strings.Contains(e.Message, p.Name) {
				t.Logf("event %s: %s", e.Reason, e.Message)
			}
		}
		return
	}
	t.Fatal("no email-dispatcher pod")
}

func TestLabForbiddenNamespace(t *testing.T) {
	c := lab(t)
	restricted := func(ns string) ports.Scope {
		return ports.Scope{Env: "restricted", Context: "huginn-restricted", Namespaces: []string{ns}}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := c.WatchWorkloads(ctx, restricted("app-rec")); err != nil { // CronJobs are not readable: skipped
		t.Fatalf("allowed namespace: %v", err)
	}
	if _, err := c.WatchWorkloads(ctx, restricted("app-dev")); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("forbidden namespace: %v", err)
	}
	if _, err := c.ListPods(ctx, ports.Scope{Env: "x", Context: "no-such-context", Namespaces: []string{"a"}}, nil); !errors.Is(err, domain.ErrConfig) {
		t.Fatalf("unknown context: %v", err)
	}
}

// The generic reader against a real API server (deploy/lab, then
// kubectl apply -f deploy/lab/browse.yaml): discovery, Tables, the custom
// resources, the secret stripping and the restricted identity.
func TestLabResourceReaderContract(t *testing.T) {
	c := lab(t)
	portstest.RunResourceReaderContract(t, func(t *testing.T) portstest.ResourceFixture {
		return portstest.ResourceFixture{Reader: c, Scope: labScope, Kind: "pods", Secrets: "secrets"}
	})
}

// The restricted identity reads app-rec's pods and nothing cluster-wide.
func TestLabResourceReaderRestricted(t *testing.T) {
	c := lab(t)
	scope := ports.Scope{Env: "rec", Context: "huginn-restricted", Namespaces: []string{"app-rec"}}
	portstest.RunResourceReaderContract(t, func(t *testing.T) portstest.ResourceFixture {
		return portstest.ResourceFixture{Reader: c, Scope: scope, Kind: "deploy", Forbidden: "nodes"}
	})
	kinds, err := c.Kinds(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	k, _ := domain.ResolveKind(kinds, "secrets")
	if _, err := c.List(context.Background(), scope, k, ports.ListOptions{}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("the restricted role cannot list secrets: %v", err)
	}
}

func TestLabCustomResourcesAndTables(t *testing.T) {
	c := lab(t)
	ctx := context.Background()
	kinds, err := c.Kinds(ctx, labScope)
	if err != nil {
		t.Fatal(err)
	}
	widgets, ok := domain.ResolveKind(kinds, "wdg")
	if !ok || widgets.Group != "lab.huginn.dev" {
		t.Fatalf("the custom resource is not discovered by its short name: %+v (kubectl apply -f deploy/lab/browse.yaml)", widgets)
	}
	tbl, err := c.List(ctx, labScope, widgets, ports.ListOptions{})
	if err != nil || len(tbl.Rows) != 1 || strings.Join(tbl.Columns, ",") != "Name,Size,Age" || tbl.Rows[0].Cells[1] != "large" {
		t.Errorf("widgets: %+v %v", tbl, err)
	}
	gadgets, _ := domain.ResolveKind(kinds, "gadgets")
	if tbl, err = c.List(ctx, labScope, gadgets, ports.ListOptions{}); err != nil || strings.Join(tbl.Columns, ",") != "Name,Age" {
		t.Errorf("a custom resource without printer columns: %v %v", tbl.Columns, err)
	}
	pods, _ := domain.ResolveKind(kinds, "po")
	tbl, err = c.List(ctx, labScope, pods, ports.ListOptions{})
	if err != nil || tbl.Column("Status") < 0 || tbl.Column("Ready") < 0 || len(tbl.Rows) == 0 {
		t.Fatalf("pods: %v %v", tbl.Columns, err)
	}
	bad := 0
	for _, r := range tbl.Rows {
		if tbl.RowHealth(r) == domain.HealthBad {
			bad++
		}
	}
	if bad == 0 {
		t.Error("the lab has failing pods (catalog-indexer, document-renderer); none is read as failing")
	}
	// -o wide adds the node
	if wide, err := c.List(ctx, labScope, pods, ports.ListOptions{Wide: true}); err != nil || wide.Column("Node") < 0 {
		t.Errorf("wide: %v %v", wide.Columns, err)
	}
	// a limit smaller than the list cuts it and says how many there are
	if cut, err := c.List(ctx, labScope, pods, ports.ListOptions{MaxRows: 2}); err != nil || len(cut.Rows) != 2 || !cut.Truncated() {
		t.Errorf("a capped list: %d rows of %d, %v", len(cut.Rows), cut.Total, err)
	}
	// the secret has no value, in the object nor in its YAML
	secrets, _ := domain.ResolveKind(kinds, "secrets")
	obj, err := c.Get(ctx, labScope, domain.ObjectRef{Kind: secrets, Namespace: "app-rec", Name: "payment-db"})
	if err != nil {
		t.Fatal(err)
	}
	if y := obj.YAML(); strings.Contains(y, "lab-only") || strings.Contains(y, "bGFi") || !strings.Contains(y, "<") {
		t.Errorf("a secret's YAML:\n%s", y)
	}
	// a node (cluster-scoped, readable by the admin of the lab)
	nodes, _ := domain.ResolveKind(kinds, "nodes")
	if tbl, err = c.List(ctx, labScope, nodes, ports.ListOptions{}); err != nil || len(tbl.Rows) != 1 || tbl.Rows[0].Ref.Namespace != "" {
		t.Errorf("nodes: %+v %v", tbl, err)
	}
	// events: the server prints them, Last Seen first
	events, _ := domain.ResolveKind(kinds, "events")
	if tbl, err = c.List(ctx, labScope, events, ports.ListOptions{}); err != nil || tbl.Column("Last Seen") < 0 || tbl.Column("Reason") < 0 {
		t.Errorf("events: %v %v", tbl.Columns, err)
	}
}
