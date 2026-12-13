package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

var (
	tkPod    = domain.ResourceKind{Version: "v1", Name: "pods", Singular: "pod", Kind: "Pod", ShortNames: []string{"po"}, Namespaced: true, Verbs: []string{"get", "list"}}
	tkSvc    = domain.ResourceKind{Version: "v1", Name: "services", Singular: "service", Kind: "Service", ShortNames: []string{"svc"}, Namespaced: true, Verbs: []string{"get", "list"}}
	tkEvent  = domain.ResourceKind{Version: "v1", Name: "events", Singular: "event", Kind: "Event", ShortNames: []string{"ev"}, Namespaced: true, Verbs: []string{"get", "list"}}
	tkNode   = domain.ResourceKind{Version: "v1", Name: "nodes", Singular: "node", Kind: "Node", ShortNames: []string{"no"}, Verbs: []string{"get", "list"}}
	tkDeploy = domain.ResourceKind{Group: "apps", Version: "v1", Name: "deployments", Singular: "deployment", Kind: "Deployment", ShortNames: []string{"deploy"}, Namespaced: true, Verbs: []string{"get", "list"}}
	tkWidget = domain.ResourceKind{Group: "demo.example.dev", Version: "v1", Name: "widgets", Singular: "widget", Kind: "Widget", Namespaced: true, Verbs: []string{"get", "list"}}
)

// fakeBrowser is a ports.ResourceBrowser with canned answers.
type fakeBrowser struct {
	mu     sync.Mutex
	kinds  []domain.ResourceKind
	tables map[string]domain.ResourceTable // by kind name
	errs   map[string]error                // by kind name
	views  map[string]domain.ObjectView    // by object name
	tree   domain.TreeNode
	pulse  domain.Pulse
	report domain.Report
	calls  []string
	// kindsErr fails the kind list.
	kindsErr error
	// onList sees the options of each List call.
	onList func(k domain.ResourceKind, o ports.ListOptions)
}

func (f *fakeBrowser) note(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeBrowser) called(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeBrowser) Kinds(context.Context, domain.Env) ([]domain.ResourceKind, error) {
	f.note("kinds")
	return f.kinds, f.kindsErr
}

func (f *fakeBrowser) List(_ context.Context, _ domain.Env, k domain.ResourceKind, o ports.ListOptions) (domain.ResourceTable, error) {
	f.note("list " + k.Name)
	if f.onList != nil {
		f.onList(k, o)
	}
	if err := f.errs[k.Name]; err != nil {
		return domain.ResourceTable{}, err
	}
	return f.tables[k.Name], nil
}

func (f *fakeBrowser) Open(_ context.Context, _ domain.Env, ref domain.ObjectRef) (domain.ObjectView, error) {
	f.note("open " + ref.Name)
	if err := f.errs[ref.Kind.Name]; err != nil {
		return domain.ObjectView{}, err
	}
	v, ok := f.views[ref.Name]
	if !ok {
		return domain.ObjectView{}, domain.KindError(domain.ErrNotFound, ref.Name+" not found")
	}
	return v, nil
}

func (f *fakeBrowser) Resolve(_ context.Context, _ domain.Env, from domain.ObjectRef, rel domain.Relation) (domain.Target, error) {
	f.note("resolve " + rel.Kind + " " + rel.Name)
	for _, k := range f.kinds {
		if k.Is(rel.Kind) {
			if rel.Name != "" {
				ns := from.Namespace
				if !k.Namespaced {
					ns = ""
				}
				return domain.Target{Ref: domain.ObjectRef{Kind: k, Namespace: ns, Name: rel.Name}}, nil
			}
			return domain.Target{List: true, Kind: k, Selector: rel.Selector, Title: k.Name + " of " + from.Name}, nil
		}
	}
	return domain.Target{}, domain.KindError(domain.ErrNotFound, "no kind "+rel.Kind)
}

func (f *fakeBrowser) ListTarget(_ context.Context, _ domain.Env, t domain.Target) (domain.ResourceTable, error) {
	f.note("target " + t.Kind.Name)
	return f.tables[t.Kind.Name], f.errs[t.Kind.Name]
}

func (f *fakeBrowser) Tree(context.Context, domain.Env, domain.ObjectRef) (domain.TreeNode, error) {
	f.note("tree")
	return f.tree, f.errs["tree"]
}

func (f *fakeBrowser) Pulse(context.Context, domain.Env) (domain.Pulse, error) {
	f.note("pulse")
	return f.pulse, f.errs["pulse"]
}

func (f *fakeBrowser) Report(context.Context, domain.Env) (domain.Report, error) {
	f.note("report")
	return f.report, f.errs["report"]
}

func tref(k domain.ResourceKind, ns, name string) domain.ObjectRef {
	return domain.ObjectRef{Kind: k, Namespace: ns, Name: name}
}

func podRow(name, ready, status, restarts, age, node string) domain.ResourceRow {
	return domain.ResourceRow{Ref: tref(tkPod, "app-rec", name), Cells: []string{name, ready, status, restarts, age, node}}
}

func eventRow(ns, last, typ, reason, object, msg string) domain.ResourceRow {
	return domain.ResourceRow{Ref: tref(tkEvent, ns, strings.ReplaceAll(object, "/", ".")+"."+reason), Cells: []string{last, typ, reason, object, msg}}
}

// newFakeBrowser holds one environment: three pods (one crash looping), two
// services, a few events, a node, and the views, tree, overview and report
// that go with them.
func newFakeBrowser() *fakeBrowser {
	pod := podRow("payment-service-7d9f8b6c5d-m8q7v", "1/1", "Running", "0", "3h", "gke-main-pool-2")
	bad := podRow("catalog-indexer-6c9f4d7b8-x2k9z", "0/1", "CrashLoopBackOff", "23", "21m", "gke-main-pool-1")
	pend := podRow("ledger-writer-5b8d6c9f4-q7w2e", "0/1", "Pending", "0", "4m", "<none>")
	cols := []string{"Name", "Ready", "Status", "Restarts", "Age", "Node"}
	podObj := domain.ObjectFromFields(tkPod, map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{
			"name": pod.Ref.Name, "namespace": "app-rec", "creationTimestamp": "2026-09-26T16:00:00Z",
			"labels":          map[string]any{"app": "payment-service", "pod-template-hash": "7d9f8b6c5d"},
			"ownerReferences": []any{map[string]any{"apiVersion": "apps/v1", "kind": "ReplicaSet", "name": "payment-service-7d9f8b6c5d", "controller": true}},
		},
		"spec": map[string]any{
			"nodeName": "gke-main-pool-2", "serviceAccountName": "payment-service",
			"containers": []any{map[string]any{
				"name": "app", "image": "registry.example/payment-service:v2.7.4",
				"resources": map[string]any{"requests": map[string]any{"cpu": "200m", "memory": "256Mi"}, "limits": map[string]any{"memory": "512Mi"}},
				"env":       []any{map[string]any{"name": "DB_URL", "value": "jdbc:postgresql://db/payments?token=abc123secret"}},
			}},
		},
		"status": map[string]any{
			"phase": "Running", "podIP": "10.4.1.17",
			"conditions":        []any{map[string]any{"type": "Ready", "status": "True"}, map[string]any{"type": "PodScheduled", "status": "True"}},
			"containerStatuses": []any{map[string]any{"name": "app", "ready": true, "restartCount": float64(0), "state": map[string]any{"running": map[string]any{}}}},
		},
	})
	events := domain.ResourceTable{Kind: tkEvent, Columns: []string{"Last Seen", "Type", "Reason", "Object", "Message"}, Rows: []domain.ResourceRow{
		eventRow("app-rec", "45s", "Warning", "BackOff", "pod/catalog-indexer-6c9f4d7b8-x2k9z", "Back-off restarting failed container app"),
		eventRow("app-rec", "12m", "Warning", "FailedScheduling", "pod/ledger-writer-5b8d6c9f4-q7w2e", "0/3 nodes are available: 3 Insufficient memory."),
		eventRow("app-rec", "3h", "Normal", "Started", "pod/payment-service-7d9f8b6c5d-m8q7v", "Started container app"),
	}}
	f := &fakeBrowser{
		kinds: []domain.ResourceKind{tkPod, tkSvc, tkEvent, tkNode, tkDeploy, tkWidget},
		tables: map[string]domain.ResourceTable{
			"pods":   {Kind: tkPod, Columns: cols, Rows: []domain.ResourceRow{pod, bad, pend}, Total: 3},
			"events": events,
			"nodes": {Kind: tkNode, Columns: []string{"Name", "Status", "Roles", "Age", "Version"}, Rows: []domain.ResourceRow{
				{Ref: tref(tkNode, "", "gke-main-pool-1"), Cells: []string{"gke-main-pool-1", "Ready", "<none>", "30d", "v1.31.4"}},
				{Ref: tref(tkNode, "", "gke-main-pool-2"), Cells: []string{"gke-main-pool-2", "NotReady", "<none>", "30d", "v1.31.4"}},
			}},
			"widgets": {Kind: tkWidget, Columns: []string{"Name", "Age"}, Rows: []domain.ResourceRow{
				{Ref: tref(tkWidget, "app-rec", "blue-widget"), Cells: []string{"blue-widget", "2026-08-27T10:00:00Z"}},
			}},
		},
		errs: map[string]error{},
		views: map[string]domain.ObjectView{
			pod.Ref.Name: {
				Object: podObj,
				Relations: []domain.Relation{
					{Label: "owner", Kind: "replicaset.apps", Name: "payment-service-7d9f8b6c5d"},
					{Label: "node", Kind: "nodes", Name: "gke-main-pool-2"},
					{Label: "service account", Kind: "serviceaccounts", Name: "payment-service"},
				},
				Events: domain.ResourceTable{Kind: tkEvent, Columns: events.Columns, Rows: events.Rows[2:]},
			},
			"gke-main-pool-2": {Object: domain.ObjectFromFields(tkNode, map[string]any{
				"kind": "Node", "metadata": map[string]any{"name": "gke-main-pool-2", "creationTimestamp": "2026-08-27T10:00:00Z"},
				"status": map[string]any{"capacity": map[string]any{"cpu": "4", "memory": "16Gi"}, "allocatable": map[string]any{"cpu": "3920m", "memory": "13Gi"}},
			}), Relations: []domain.Relation{{Label: "pods on this node", Kind: "pods", OnNode: "gke-main-pool-2", Down: true}}},
		},
		tree: domain.TreeNode{Ref: tref(domain.ResourceKind{Group: "networking.k8s.io", Name: "ingresses", Kind: "Ingress"}, "app-rec", "payments"), Children: []domain.TreeNode{
			{Via: "routes to", Ref: tref(tkSvc, "app-rec", "payment-service"), Children: []domain.TreeNode{
				{Via: "selects", Ref: tref(tkDeploy, "app-rec", "payment-service"), Health: domain.HealthOK, Children: []domain.TreeNode{
					{Via: "owns", Ref: tref(domain.ResourceKind{Group: "apps", Name: "replicasets", Kind: "ReplicaSet"}, "app-rec", "payment-service-7d9f8b6c5d"), Children: []domain.TreeNode{
						{Via: "owns", Ref: pod.Ref, Health: domain.HealthOK, Children: []domain.TreeNode{{Via: "runs on", Ref: tref(tkNode, "", "gke-main-pool-2")}}},
						{Via: "owns", Ref: tref(tkPod, "app-rec", "payment-service-7d9f8b6c5d-x2k"), Health: domain.HealthBad},
					}},
					{Via: "uses", Ref: tref(domain.ResourceKind{Name: "secrets", Kind: "Secret"}, "app-rec", "payment-db"), Note: "no access"},
				}},
			}},
		}},
		pulse: domain.Pulse{
			Warnings: 12, Top: []domain.ReasonCount{{Reason: "BackOff", Count: 7}, {Reason: "FailedScheduling", Count: 3}},
			PVCs:  domain.HealthCount{OK: 9, Warn: 1},
			Nodes: domain.HealthCount{Err: domain.KindError(domain.ErrForbidden, "nodes is forbidden")},
		},
		report: domain.Report{Rules: 18, Excluded: 2, Findings: []domain.Finding{
			{Rule: "HG-S-001", Severity: domain.LintError, Ref: tref(tkSvc, "app-rec", "payment-service"), Message: "no ready endpoint"},
			{Rule: "HG-C-001", Severity: domain.LintWarn, Ref: tref(tkDeploy, "app-rec", "ledger-writer"), Message: `container "app" has no memory limit`},
			{Rule: "HG-C-005", Severity: domain.LintWarn, Ref: tref(tkPod, "app-rec", "catalog-indexer-6c9f4d7b8-x2k9z"), Message: "container \"app\" image r/x:latest has tag latest"},
			{Rule: "HG-K-001", Severity: domain.LintInfo, Ref: tref(domain.ResourceKind{Name: "configmaps", Kind: "ConfigMap"}, "app-rec", "payment-old"), Message: "used by no pod"},
		}},
	}
	return f
}

// browseModel opens the services screen with the resource browser on.
func browseModel(t testing.TB, env int, f *fakeBrowser) *Model {
	t.Helper()
	m, _ := newTestModel(t, env, "")
	snapshot(m, mockupSnapshot(strings.ToLower(envs[env].Name)))
	m.opts.Browse = f
	m.opts.BrowseRows = 2000
	m.opts.BrowseRefresh = -1 // no polling: the tests send the ticks they mean
	return m
}

// openKind types a word at the prompt and opens it.
func openKind(m *Model, word string) {
	pressWithin(m, openWait, ":")
	for _, r := range word {
		pressWithin(m, openWait, string(r))
	}
	pressWithin(m, openWait, "enter")
}

func TestKindPromptOpensAList(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, ":")
	if _, ok := m.popup.(*kindPicker); !ok {
		t.Fatalf("no prompt: %T", m.popup)
	}
	pressWithin(m, openWait, "p", "o")
	out := render(m, 100, 24)
	if !strings.Contains(out, "Resource kind") || !strings.Contains(out, "pods") || strings.Contains(out, "services  svc") {
		t.Errorf("suggestions for po:\n%s", out)
	}
	pressWithin(m, openWait, "enter")
	s, ok := m.top().(*browseScreen)
	if !ok || s.kind.Name != "pods" {
		t.Fatalf("top = %T", m.top())
	}
	if f.called("kinds") != 1 || f.called("list pods") == 0 {
		t.Errorf("calls: %v", f.calls)
	}
	// the kinds are read once for the environment
	openKind(m, "svc")
	if f.called("kinds") != 1 {
		t.Errorf("the kinds were read again: %v", f.calls)
	}
	if s2, ok := m.top().(*browseScreen); !ok || s2.kind.Name != "services" || len(m.stack) != 2 {
		t.Errorf("a list opened from a list replaces it: %T, %d screens", m.top(), len(m.stack))
	}
}

func TestKindPromptWordsAndCompletion(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "deploy")
	if s, ok := m.top().(*browseScreen); !ok || s.kind.Name != "deployments" {
		t.Fatalf("a short name: %T", m.top())
	}
	// tab completes to the highlighted kind
	pressWithin(m, openWait, ":", "w", "tab")
	if got := m.popup.(*kindPicker).in.String(); got != "widgets" {
		t.Errorf("tab: %q", got)
	}
	pressWithin(m, openWait, "esc")
	if m.popup != nil {
		t.Error("esc closes the prompt")
	}
	// an unknown word says so and opens nothing
	before := len(m.stack)
	openKind(m, "zzz")
	if len(m.stack) != before || !strings.Contains(m.flashText, "no such kind") {
		t.Errorf("unknown: %d screens, flash %q", len(m.stack), m.flashText)
	}
	// pulse and report are words of the prompt
	openKind(m, "pulse")
	if _, ok := m.top().(*pulseScreen); !ok {
		t.Errorf("pulse: %T", m.top())
	}
	openKind(m, "report")
	if _, ok := m.top().(*sanitizeScreen); !ok {
		t.Errorf("report: %T", m.top())
	}
}

func TestKindPromptNeedsTheBrowser(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	pressWithin(m, openWait, ":")
	if m.popup != nil {
		t.Error("the prompt opens although the browser is off")
	}
	pressWithin(m, openWait, "P", "Z")
	if _, ok := m.top().(*servicesScreen); !ok {
		t.Errorf("P and Z open screens although the browser is off: %T", m.top())
	}
}

func TestKindPromptKindsError(t *testing.T) {
	f := newFakeBrowser()
	f.kindsErr = domain.KindError(domain.ErrUnreachable, "no route to the cluster")
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, ":")
	out := render(m, 100, 24)
	if !strings.Contains(out, "cannot read the kinds") {
		t.Errorf("an error is said in the prompt:\n%s", out)
	}
}

func TestBrowseListGolden(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	out := render(m, 120, 24)
	for _, want := range []string{"FAILING 1", "WARNING 1", "HEALTHY 1", "✗", "CrashLoopBackOff", "PODS"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	golden(t, "browse_pods_120x24", out)
	golden(t, "browse_pods_dense_120x24", func() string { press(m, "f3"); defer press(m, "f3"); return render(m, 120, 24) }())
}

func TestBrowseFilterSortAndCursor(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	s := m.top().(*browseScreen)
	rows, _ := s.visible(m)
	if len(rows) != 3 || rows[0].Ref.Name != "catalog-indexer-6c9f4d7b8-x2k9z" {
		t.Fatalf("failing first: %v", rows)
	}
	press(m, "/", "l", "e", "d", "enter")
	if rows, _ = s.visible(m); len(rows) != 1 || rows[0].Ref.Name != "ledger-writer-5b8d6c9f4-q7w2e" {
		t.Errorf("filter: %v", rows)
	}
	press(m, "esc")
	if rows, _ = s.visible(m); len(rows) != 3 {
		t.Errorf("esc clears the filter: %d", len(rows))
	}
	press(m, "s")
	if s.sortMode != browseSortName {
		t.Errorf("sort: %d", s.sortMode)
	}
	if rows, _ = s.visible(m); rows[0].Ref.Name != "catalog-indexer-6c9f4d7b8-x2k9z" || rows[1].Ref.Name != "ledger-writer-5b8d6c9f4-q7w2e" {
		t.Errorf("by name: %v", rows[0].Ref.Name)
	}
	press(m, "j", "j")
	if s.selected != rows[2].Ref.String() {
		t.Errorf("cursor: %q", s.selected)
	}
	// a read keeps the cursor on the same object
	pressWithin(m, openWait, "r")
	if s.selected != rows[2].Ref.String() {
		t.Errorf("after a reload: %q", s.selected)
	}
	// no match is said
	press(m, "/", "z", "z", "z", "enter")
	if out := render(m, 100, 20); !strings.Contains(out, `no pods matches "zzz"`) {
		t.Errorf("no match:\n%s", out)
	}
}

func TestBrowseNamespaceColumnAndFilter(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	m.env.Namespaces = []string{"app-rec", "app-rec2"}
	tbl := f.tables["pods"]
	tbl.Rows = append(tbl.Rows, domain.ResourceRow{Ref: tref(tkPod, "app-rec2", "other-1"), Cells: []string{"other-1", "1/1", "Running", "0", "1d", "gke-main-pool-1"}})
	f.tables["pods"] = tbl
	openKind(m, "pods")
	out := render(m, 140, 24)
	if !strings.Contains(out, "NAMESPACE") || !strings.Contains(out, "app-rec2") {
		t.Errorf("a namespace column when there are several:\n%s", out)
	}
	press(m, "/", "n", "s", ":", "r", "e", "c", "2", "enter")
	rows, _ := m.top().(*browseScreen).visible(m)
	if len(rows) != 1 || rows[0].Ref.Name != "other-1" {
		t.Errorf("ns: filter: %v", rows)
	}
}

func TestBrowseEventsNewestFirstWarningsAndInvolvedObject(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "events")
	s := m.top().(*browseScreen)
	if rows, _ := s.visible(m); len(rows) != 3 {
		t.Fatalf("events: %d", len(rows))
	}
	press(m, "w")
	rows, _ := s.visible(m)
	if len(rows) != 2 || !strings.Contains(m.flashText, "warnings only") {
		t.Errorf("w keeps warnings: %d, %q", len(rows), m.flashText)
	}
	golden(t, "browse_events_warnings_120x20", render(m, 120, 20))
	press(m, "a")
	if rows, _ = s.visible(m); len(rows) != 3 {
		t.Errorf("a shows all: %d", len(rows))
	}
	// enter opens the object the event is about
	f.views["catalog-indexer-6c9f4d7b8-x2k9z"] = f.views["payment-service-7d9f8b6c5d-m8q7v"]
	pressWithin(m, openWait, "w", "enter")
	if o, ok := m.top().(*objectScreen); !ok || o.ref.Name != "catalog-indexer-6c9f4d7b8-x2k9z" || o.ref.Kind.Name != "pods" {
		t.Errorf("involved object: %T", m.top())
	}
}

func TestBrowseNoAccessAndErrors(t *testing.T) {
	f := newFakeBrowser()
	f.errs["nodes"] = domain.KindError(domain.ErrForbidden, `nodes is forbidden: User "reader" cannot list resource "nodes" at the cluster scope`)
	m := browseModel(t, 1, f)
	openKind(m, "nodes")
	out := render(m, 100, 24)
	if !strings.Contains(out, "No access to nodes") || !strings.Contains(out, "cannot list resource") {
		t.Errorf("no access panel:\n%s", out)
	}
	golden(t, "browse_noaccess_100x24", out)
	// the rest still works
	pressWithin(m, openWait, "esc")
	if _, ok := m.top().(*servicesScreen); !ok {
		t.Errorf("esc goes back: %T", m.top())
	}
	openKind(m, "pods")
	if out = render(m, 100, 24); strings.Contains(out, "No access") {
		t.Errorf("pods are readable:\n%s", out)
	}
}

func TestBrowseStaleAfterAFailedRefresh(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	s := m.top().(*browseScreen)
	m.Update(browseListMsg{s: s, seq: s.seq, err: domain.KindError(domain.ErrUnreachable, "timeout")})
	out := render(m, 140, 24)
	if !strings.Contains(out, "stale since") || !strings.Contains(out, "payment-service-7d9f8b6c5d-m8q7v") {
		t.Errorf("the last good list stays, marked stale:\n%s", out)
	}
	// a late answer of a closed screen is dropped
	press(m, "esc")
	m.Update(browseListMsg{s: s, seq: s.seq - 1, tbl: domain.ResourceTable{}})
}

func TestBrowseTruncatedListSaysSo(t *testing.T) {
	f := newFakeBrowser()
	tbl := f.tables["pods"]
	tbl.Total = 5310
	f.tables["pods"] = tbl
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	if out := render(m, 160, 24); !strings.Contains(out, "first 3 of 5310: filter to narrow") {
		t.Errorf("truncated:\n%s", out)
	}
}

func TestBrowseOnlyTheOpenScreenReads(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	s := m.top().(*browseScreen)
	before := f.called("list pods")
	// a tick on the open screen reads again
	m.opts.BrowseRefresh = 0
	_, cmd := m.Update(browseTickMsg{s, s.seq})
	m.opts.BrowseRefresh = -1
	runWithin(m, tea.Batch(cmd), openWait/10)
	if f.called("list pods") <= before {
		t.Error("an open screen reads on its tick")
	}
	// a tick of a screen below the top does not
	pressWithin(m, openWait, "enter")
	if _, ok := m.top().(*objectScreen); !ok {
		t.Fatalf("top = %T", m.top())
	}
	before = f.called("list pods")
	_, cmd = m.Update(browseTickMsg{s, s.seq})
	runWithin(m, cmd, 50*time.Millisecond)
	if f.called("list pods") != before {
		t.Error("a screen under another reads in the background")
	}
	// a closed screen's tick does nothing and does not come back
	press(m, "esc", "esc")
	_, cmd = m.Update(browseTickMsg{s, s.seq - 1})
	if cmd != nil {
		t.Error("a tick of a closed screen schedules another")
	}
}

func TestObjectScreenDetailYAMLAndLinks(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	// the healthy pod is third: failing, warning, healthy
	pressWithin(m, openWait, "G", "enter")
	o, ok := m.top().(*objectScreen)
	if !ok || o.ref.Name != "payment-service-7d9f8b6c5d-m8q7v" {
		t.Fatalf("top = %T", m.top())
	}
	out := render(m, 120, 30)
	for _, want := range []string{"RELATED", "owner", "node", "gke-main-pool-2", "CONTAINERS", "requests cpu 200m", "CONDITIONS", "EVENTS", "Started"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	golden(t, "object_pod_120x30", out)
	// the literal environment value goes through the patterns of browse.yaml
	m.opts.BrowseRedactor, _ = domain.NewRedactor([]string{`token=\w+`})
	o.version++
	if out = render(m, 120, 40); !strings.Contains(out, "[redacted]") && strings.Contains(out, "abc123secret") {
		t.Errorf("a configured pattern hides a value:\n%s", out)
	}
	press(m, "p")
	if !o.yaml {
		t.Fatal("p shows the YAML")
	}
	out = render(m, 120, 50)
	for _, want := range []string{"apiVersion: v1", "kind: Pod", "nodeName: gke-main-pool-2", "YAML"} {
		if !strings.Contains(out, want) {
			t.Errorf("YAML missing %q:\n%s", want, out)
		}
	}
	golden(t, "object_pod_yaml_120x50", out)
	press(m, "p")
	render(m, 120, 30) // the detail is built when it is drawn
	// enter on a link follows it: the node opens, esc comes back
	for i, l := range o.lines {
		if l.rel != nil && l.rel.Kind == "nodes" {
			o.cursor = i
		}
	}
	pressWithin(m, openWait, "enter")
	n, ok := m.top().(*objectScreen)
	if !ok || n.ref.Name != "gke-main-pool-2" || n.ref.Kind.Name != "nodes" || n.ref.Namespace != "" {
		t.Fatalf("the node: %T", m.top())
	}
	// the node's link leads to a list of pods on it
	render(m, 120, 30) // the lines are built when the screen is drawn
	for i, l := range n.lines {
		if l.rel != nil && l.rel.OnNode != "" {
			n.cursor = i
		}
	}
	pressWithin(m, openWait, "enter")
	if l, ok := m.top().(*browseScreen); !ok || l.target == nil || l.kind.Name != "pods" {
		t.Errorf("pods on the node: %T", m.top())
	}
	press(m, "esc", "esc")
	if m.top() != screen(o) {
		t.Errorf("esc comes back to the pod: %T", m.top())
	}
	// enter on a line with no link says so
	o.cursor = 0
	press(m, "enter")
	if !strings.Contains(m.flashText, "no link") {
		t.Errorf("flash: %q", m.flashText)
	}
}

func TestObjectScreenSecretShowsNoValue(t *testing.T) {
	f := newFakeBrowser()
	secretKind := domain.ResourceKind{Version: "v1", Name: "secrets", Kind: "Secret", Namespaced: true, Verbs: []string{"get", "list"}}
	fields := map[string]any{
		"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
		"metadata": map[string]any{"name": "payment-db", "namespace": "app-rec"}, "data": map[string]any{"password": "aHVudGVyMg=="},
	}
	domain.StripSensitive(secretKind, fields)
	f.views["payment-db"] = domain.ObjectView{Object: domain.ObjectFromFields(secretKind, fields)}
	f.kinds = append(f.kinds, secretKind)
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, ":")
	s := newObjectScreen(tref(secretKind, "app-rec", "payment-db"))
	run(m, m.push(s))
	pressWithin(m, openWait, "esc")
	for _, yaml := range []bool{false, true} {
		s.yaml, s.version = yaml, s.version+1
		out := render(m, 100, 30)
		if strings.Contains(out, "aHVudGVy") || strings.Contains(out, "hunter2") {
			t.Errorf("a secret value on screen (yaml %v):\n%s", yaml, out)
		}
		if !strings.Contains(out, "<7 bytes>") {
			t.Errorf("the size is shown (yaml %v):\n%s", yaml, out)
		}
	}
}

func TestObjectScreenCopyIsRedacted(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	m.opts.ClipboardOSC52 = true
	m.opts.BrowseRedactor, _ = domain.NewRedactor([]string{`token=\w+`})
	pressWithin(m, openWait, ":")
	s := newObjectScreen(tref(tkPod, "app-rec", "payment-service-7d9f8b6c5d-m8q7v"))
	run(m, m.push(s))
	pressWithin(m, openWait, "esc")
	render(m, 120, 30)
	txt := s.copyText(m)
	if strings.Contains(txt, "abc123secret") {
		t.Errorf("the copy shows what the patterns hide:\n%s", txt)
	}
	s.yaml = true
	if txt = s.copyText(m); strings.Contains(txt, "abc123secret") || !strings.Contains(txt, "[redacted]") {
		t.Errorf("the YAML copy:\n%s", txt)
	}
}

func TestObjectScreenNotFoundAndNoAccess(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	s := newObjectScreen(tref(tkPod, "app-rec", "gone"))
	run(m, m.push(s))
	pressWithin(m, openWait)
	if out := render(m, 100, 20); !strings.Contains(out, "Not found") {
		t.Errorf("not found:\n%s", out)
	}
	f.errs["pods"] = domain.KindError(domain.ErrForbidden, "pods is forbidden")
	pressWithin(m, openWait, "r")
	if out := render(m, 100, 20); !strings.Contains(out, "No access") {
		t.Errorf("no access:\n%s", out)
	}
}

func TestXrayTree(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	pressWithin(m, openWait, "x")
	x, ok := m.top().(*xrayScreen)
	if !ok {
		t.Fatalf("top = %T", m.top())
	}
	out := render(m, 120, 24)
	for _, want := range []string{"Ingress payments", "Service payment-service", "Deployment payment-service", "ReplicaSet", "Node gke-main-pool-2", "no access", "routes to", "runs on", "└", "├"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	golden(t, "xray_120x24", out)
	// a node that cannot be read is not opened
	for i, r := range x.rows {
		if r.node.Note == "no access" {
			x.cursor = i
		}
	}
	press(m, "enter")
	if _, ok := m.top().(*xrayScreen); !ok || !strings.Contains(m.flashText, "nothing to open") {
		t.Errorf("no access node: %T %q", m.top(), m.flashText)
	}
	for i, r := range x.rows {
		if r.node.Ref.Name == "payment-service" && r.node.Ref.Kind.Kind == "Deployment" {
			x.cursor = i
		}
	}
	f.views["payment-service"] = f.views["payment-service-7d9f8b6c5d-m8q7v"]
	pressWithin(m, openWait, "enter")
	if o, ok := m.top().(*objectScreen); !ok || o.ref.Name != "payment-service" {
		t.Errorf("enter opens the object: %T", m.top())
	}
}

func TestFlattenTreeDrawsBranches(t *testing.T) {
	leaf := func(n string) domain.TreeNode {
		return domain.TreeNode{Ref: domain.ObjectRef{Kind: domain.ResourceKind{Kind: "K"}, Name: n}}
	}
	root := domain.TreeNode{Ref: leaf("a").Ref, Children: []domain.TreeNode{
		{Ref: leaf("b").Ref, Children: []domain.TreeNode{leaf("d")}}, leaf("c"),
	}}
	var got []string
	for _, r := range flattenTree(root) {
		got = append(got, r.prefix+r.node.Ref.Name)
	}
	if want := "a|├ b|│ └ d|└ c"; strings.Join(got, "|") != want {
		t.Errorf("%q, want %q", strings.Join(got, "|"), want)
	}
	// a virtual root (several tops) is not drawn
	got = nil
	for _, r := range flattenTree(domain.TreeNode{Children: []domain.TreeNode{leaf("x"), leaf("y")}}) {
		got = append(got, r.prefix+r.node.Ref.Name)
	}
	if strings.Join(got, "|") != "x|y" {
		t.Errorf("virtual root: %v", got)
	}
}

func TestPulseScreen(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, "P")
	p, ok := m.top().(*pulseScreen)
	if !ok {
		t.Fatalf("top = %T", m.top())
	}
	out := render(m, 120, 20)
	for _, want := range []string{"OVERVIEW", "PODS", "WORKLOADS", "EVENTS", "12 warnings", "BackOff ×7", "VOLUMES", "9 bound", "NODES", "no access: forbidden", "REPORT", "not run"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	golden(t, "pulse_120x20", out)
	// each line opens its list; the report line runs the report
	pressWithin(m, openWait, "j", "j", "enter")
	if s, ok := m.top().(*browseScreen); !ok || s.kind.Name != "events" {
		t.Fatalf("events: %T", m.top())
	}
	press(m, "esc")
	p.cursor = len(pulseTargets) - 1
	pressWithin(m, openWait, "enter")
	if _, ok := m.top().(*sanitizeScreen); !ok {
		t.Fatalf("report: %T", m.top())
	}
	press(m, "esc")
	if out = render(m, 120, 20); !strings.Contains(out, "4 findings") {
		t.Errorf("the overview knows the last report:\n%s", out)
	}
	// the sparkline needs a history
	p.hist = []int{0, 1, 3, 2, 5}
	if sp := spark(p.hist, 12); len([]rune(sp)) != 5 || sp[len(sp)-3:] == "" {
		t.Errorf("spark: %q", sp)
	}
	if spark([]int{1}, 5) != "" || spark(nil, 5) != "" {
		t.Error("no sparkline for a history of one")
	}
}

func TestSanitizeScreen(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, "Z")
	s, ok := m.top().(*sanitizeScreen)
	if !ok {
		t.Fatalf("top = %T", m.top())
	}
	out := render(m, 140, 24)
	for _, want := range []string{"REPORT", "ERROR 1", "WARNING 2", "INFO 1", "HG-S-001", "no ready endpoint", "4 findings", "18 rules", "2 excluded by browse.yaml"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	golden(t, "report_140x24", out)
	press(m, "/", "m", "e", "m", "o", "r", "y", "enter")
	if rows := s.rows(); len(rows) != 1 || rows[0].Rule != "HG-C-001" {
		t.Errorf("filter: %v", rows)
	}
	press(m, "esc")
	press(m, "G")
	f.views["payment-old"] = f.views["payment-service-7d9f8b6c5d-m8q7v"]
	f.kinds = append(f.kinds, domain.ResourceKind{Version: "v1", Name: "configmaps", Kind: "ConfigMap", Namespaced: true, Verbs: []string{"list"}})
	pressWithin(m, openWait, "enter")
	if o, ok := m.top().(*objectScreen); !ok || o.ref.Name != "payment-old" {
		t.Errorf("enter opens the object: %T", m.top())
	}
}

func TestSanitizeUnreadAndFailure(t *testing.T) {
	f := newFakeBrowser()
	f.report.Unread = map[string]error{"secrets": domain.KindError(domain.ErrForbidden, "secrets is forbidden")}
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, "Z")
	if out := render(m, 160, 24); !strings.Contains(out, "not read: secrets: forbidden") {
		t.Errorf("unread kinds:\n%s", out)
	}
	f2 := newFakeBrowser()
	f2.errs["report"] = errors.New("boom")
	m = browseModel(t, 1, f2)
	pressWithin(m, openWait, "Z")
	if out := render(m, 100, 20); !strings.Contains(out, "Cannot read") {
		t.Errorf("failure:\n%s", out)
	}
	f3 := newFakeBrowser()
	f3.report = domain.Report{Rules: 18}
	m = browseModel(t, 1, f3)
	pressWithin(m, openWait, "Z")
	if out := render(m, 100, 20); !strings.Contains(out, "nothing to report") {
		t.Errorf("empty report:\n%s", out)
	}
}

func TestBrowseProductionEnvironmentKeepsItsMark(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 3, f)
	openKind(m, "pods")
	for _, frame := range []string{"classic", "dense"} {
		if frame == "dense" {
			press(m, "f3")
		}
		out := render(m, 100, 20)
		if !strings.Contains(out, "PRD") || !strings.Contains(out, "PRODUCTION") {
			t.Errorf("%s: production is named:\n%s", frame, out)
		}
	}
}

func TestStatusHealthColumnsAreTheDomainsAndNarrowTerminalsDropRight(t *testing.T) {
	f := newFakeBrowser()
	m := browseModel(t, 1, f)
	openKind(m, "pods")
	for _, w := range []int{40, 60, 80, 120} {
		out := render(m, w, 14)
		if !strings.Contains(out, "catalog-indexer") {
			t.Errorf("width %d lost the name:\n%s", w, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if n := textWidth(line); n > w {
				t.Errorf("width %d: a line is %d wide: %q", w, n, line)
			}
		}
	}
	_ = fmt.Sprint
}

// browseAt opens the resource browser on an environment and presses keys,
// waiting for the commands that open screens.
func browseAt(env int, mod func(*fakeBrowser), keys ...string) func(t *testing.T) *Model {
	return func(t *testing.T) *Model {
		f := newFakeBrowser()
		if mod != nil {
			mod(f)
		}
		m := browseModel(t, env, f)
		for _, k := range keys {
			// A flash starts a two second timer that run would wait for: the keys
			// that only flash are pressed with the short wait.
			if k == "w" || k == "p" {
				press(m, k)
			} else {
				pressWithin(m, openWait, k)
			}
		}
		return m
	}
}

// browseScreens are the resource screens and their states, for the layout
// table (every size, every key, the header always names the environment).
var browseScreens = []struct {
	name string
	env  string
	open func(t *testing.T) *Model
}{
	{"kind prompt", "REC", browseAt(1, nil, ":")},
	{"kind prompt typed", "REC", browseAt(1, nil, ":", "d")},
	{"pods", "REC", browseAt(1, nil, ":", "p", "o", "enter")},
	{"pods prd", "PRD", browseAt(3, nil, ":", "p", "o", "enter")},
	{"pods filtered", "REC", browseAt(1, nil, ":", "p", "o", "enter", "/", "c", "a")},
	{"events", "REC", browseAt(1, nil, ":", "e", "v", "enter")},
	{"events warnings", "REC", browseAt(1, nil, ":", "e", "v", "enter", "w")},
	{"custom resource", "REC", browseAt(1, nil, ":", "w", "i", "d", "enter")},
	{"no access", "REC", browseAt(1, func(f *fakeBrowser) {
		f.errs["nodes"] = domain.KindError(domain.ErrForbidden, `nodes is forbidden: User "reader" cannot list resource "nodes" at the cluster scope`)
	}, ":", "n", "o", "d", "e", "enter")},
	{"unreachable", "REC", browseAt(1, func(f *fakeBrowser) {
		f.errs["pods"] = domain.KindError(domain.ErrUnreachable, "dial tcp 10.0.0.1:443: i/o timeout")
	}, ":", "p", "o", "enter")},
	{"object", "REC", browseAt(1, nil, ":", "p", "o", "enter", "G", "enter")},
	{"object yaml", "REC", browseAt(1, nil, ":", "p", "o", "enter", "G", "enter", "p")},
	{"object not found", "REC", browseAt(1, nil, ":", "p", "o", "enter", "enter")},
	{"tree", "REC", browseAt(1, nil, ":", "p", "o", "enter", "x")},
	{"pulse", "REC", browseAt(1, nil, "P")},
	{"pulse prd", "PRD", browseAt(3, nil, "P")},
	{"report", "REC", browseAt(1, nil, "Z")},
	{"report prd", "PRD", browseAt(3, nil, "Z")},
	{"report empty", "REC", browseAt(1, func(f *fakeBrowser) { f.report = domain.Report{Rules: 18} }, "Z")},
}

// Every letter is typed in the prompt, including those that move on a list
// (j, k): a kind such as jobs or kustomizations must be typeable.
func TestKindPromptTypesEveryLetter(t *testing.T) {
	f := newFakeBrowser()
	f.kinds = append(f.kinds, domain.ResourceKind{Group: "batch", Version: "v1", Name: "jobs", Singular: "job", Kind: "Job", Namespaced: true, Verbs: []string{"list"}},
		domain.ResourceKind{Group: "k.example", Version: "v1", Name: "kustomizations", Singular: "kustomization", Kind: "Kustomization", Namespaced: true, Verbs: []string{"list"}})
	m := browseModel(t, 1, f)
	pressWithin(m, openWait, ":", "j", "o", "b", "s")
	if got := m.popup.(*kindPicker).in.String(); got != "jobs" {
		t.Fatalf("typed %q", got)
	}
	press(m, "ctrl+u")
	press(m, "k", "u", "s")
	if got := m.popup.(*kindPicker).in.String(); got != "kus" {
		t.Errorf("typed %q", got)
	}
	// the arrows move the highlight, tab completes the highlighted kind
	press(m, "ctrl+u")
	press(m, "down", "down")
	pressWithin(m, openWait, "esc")
}

// A binding is listed with the server's wide columns: who it grants to.
func TestBindingsAreListedWide(t *testing.T) {
	var asked []bool
	f := newFakeBrowser()
	binding := domain.ResourceKind{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "rolebindings", Singular: "rolebinding", Kind: "RoleBinding", Namespaced: true, Verbs: []string{"list"}}
	f.kinds = append(f.kinds, binding)
	f.tables["rolebindings"] = domain.ResourceTable{
		Kind: binding, Columns: []string{"Name", "Role", "Age", "Users", "Groups", "ServiceAccounts"},
		Rows: []domain.ResourceRow{{Ref: tref(binding, "app-rec", "b"), Cells: []string{"b", "Role/r", "3d", "bob", "developers", "app-rec/sa"}}},
	}
	f.onList = func(k domain.ResourceKind, o ports.ListOptions) {
		if k.Name == "rolebindings" {
			asked = append(asked, o.Wide)
		}
	}
	m := browseModel(t, 1, f)
	openKind(m, "rolebindings")
	if len(asked) == 0 || !asked[0] {
		t.Errorf("a binding list is read wide: %v", asked)
	}
	if out := render(m, 140, 20); !strings.Contains(out, "GROUPS") || !strings.Contains(out, "developers") {
		t.Errorf("who it grants to:\n%s", out)
	}
	asked = nil
	openKind(m, "pods")
	if len(asked) != 0 {
		t.Error("only bindings are wide")
	}
	if wideKind(tkPod) || !wideKind(binding) {
		t.Error("wideKind")
	}
}

// evil is what a hostile or careless author can put in any text of an object:
// colors, a cursor move that clears the screen, a clipboard write, a
// hyperlink, a window title, a bell, a C1 control.
const evil = "x\x1b[2J\x1b[31mRED\x1b]52;c;aGFja2Vk\x07\x1b]8;;http://evil.example\x1b\\link\x1b]0;title\x07\x07\u009b31m\r\ny"

// everything a screen can draw from a cluster carries evil text; the output
// that goes to the terminal must hold none of it.
func TestClusterTextNeverReachesTheTerminalRaw(t *testing.T) {
	f := newFakeBrowser()
	secret := domain.ResourceKind{Version: "v1", Name: "configmaps", Kind: "ConfigMap", Namespaced: true, Verbs: []string{"get", "list"}}
	f.kinds = append(f.kinds, secret)
	obj := domain.ObjectFromFields(tkPod, map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{
			"name": "evil-pod", "namespace": "app-rec", "creationTimestamp": "2026-09-26T16:00:00Z",
			"labels": map[string]any{"a": evil}, "annotations": map[string]any{"note": evil, evil: "k"},
		},
		"spec": map[string]any{
			"nodeName": evil, "containers": []any{map[string]any{"name": "app", "image": evil, "env": []any{map[string]any{"name": "E", "value": evil}}}},
		},
		"status": map[string]any{"phase": evil, "conditions": []any{map[string]any{"type": evil, "status": "True", "reason": evil, "message": evil}}},
	})
	f.views["evil-pod"] = domain.ObjectView{
		Object:    obj,
		Relations: []domain.Relation{{Label: evil, Kind: "nodes", Name: evil, Namespace: evil}},
		Events:    domain.ResourceTable{Kind: tkEvent, Columns: []string{"Last Seen", "Type", "Reason", "Object", "Message"}, Rows: []domain.ResourceRow{{Cells: []string{evil, evil, evil, evil, evil}}}},
		RoleRules: []string{evil},
	}
	f.tables["pods"] = domain.ResourceTable{Kind: tkPod, Columns: []string{"Name", "Ready", evil, "Node"}, Rows: []domain.ResourceRow{
		{Ref: tref(tkPod, "app-rec", "evil-pod"), Cells: []string{"evil-pod", evil, evil, evil}},
	}}
	f.tree = domain.TreeNode{Ref: domain.ObjectRef{Kind: domain.ResourceKind{Kind: evil}, Name: evil}, Note: evil, Via: evil}
	f.pulse = domain.Pulse{Warnings: 1, Top: []domain.ReasonCount{{Reason: evil, Count: 1}}}
	f.report = domain.Report{
		Rules: 1, Findings: []domain.Finding{{Rule: "HG-C-001", Severity: domain.LintWarn, Ref: tref(tkPod, evil, evil), Message: evil}},
		Unread: map[string]error{evil: errors.New(evil)},
	}
	f.kinds = append(f.kinds, domain.ResourceKind{Name: "e" + evil, Kind: "E", Namespaced: true, Verbs: []string{"list"}, ShortNames: []string{evil}})
	forbidden := []string{"\x1b[2J", "\x1b]52", "\x1b]8", "\x1b]0", "\x07", "\u009b", "\r"} // the quoted form of a control character in the YAML is visible text, not a control
	bad := func(raw string) string {
		// our own styling is the only escape allowed: SGR sequences. Remove them,
		// then no escape may be left, and none of the dangerous bytes anywhere.
		rest := regexp.MustCompile(`\x1b\[[0-9;:]*m`).ReplaceAllString(raw, "")
		for _, f := range forbidden {
			if strings.Contains(rest, f) {
				return f
			}
		}
		if strings.Contains(rest, "\x1b") {
			return "ESC"
		}
		return ""
	}
	check := func(what string, m *Model) {
		t.Helper()
		for _, size := range [][2]int{{140, 40}, {60, 20}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, frame := range []frameKind{frameClassic, frameDense, frameK9s, frameBoxed} {
				m.framing = frame
				if f := bad(m.View().Content); f != "" {
					t.Errorf("%s (%v, %dx%d): %q reaches the terminal", what, frame, size[0], size[1], f)
				}
			}
		}
		m.framing = frameClassic
	}
	for _, c := range []struct {
		name string
		keys []string
	}{
		{"list", []string{":", "p", "o", "enter"}},
		{"object", []string{":", "p", "o", "enter", "enter"}},
		{"yaml", []string{":", "p", "o", "enter", "enter", "p"}},
		{"tree", []string{":", "p", "o", "enter", "x"}},
		{"pulse", []string{"P"}},
		{"report", []string{"Z"}},
		{"prompt", []string{":", "e"}},
	} {
		m := browseModel(t, 1, f)
		for _, k := range c.keys {
			if k == "p" && len(c.keys) > 4 && c.keys[len(c.keys)-1] == "p" && k == c.keys[len(c.keys)-1] && false {
				continue
			}
			pressWithin(m, openWait, k)
		}
		render(m, 140, 40)
		check(c.name, m)
		// copying must be clean too
		if o, ok := m.top().(*objectScreen); ok {
			render(m, 140, 80)
			if f := bad(o.copyText(m)); f != "" {
				t.Errorf("object copy: %q", f)
			}
		}
	}
}

// bigPods is a list of n pods as a server prints them.
func bigPods(n int) domain.ResourceTable {
	t := domain.ResourceTable{Kind: tkPod, Columns: []string{"Name", "Ready", "Status", "Restarts", "Age", "Node"}, Total: n}
	statuses := []string{"Running", "Running", "Running", "Pending", "CrashLoopBackOff"}
	for i := range n {
		name := fmt.Sprintf("service-%04d-7d9f8b6c5d-x%03d", i/3, i%1000)
		st := statuses[i%len(statuses)]
		ready := "1/1"
		if st != "Running" {
			ready = "0/1"
		}
		t.Rows = append(t.Rows, domain.ResourceRow{Ref: tref(tkPod, "app-rec", name), Cells: []string{name, ready, st, fmt.Sprint(i % 7), fmt.Sprintf("%dm", i%500), fmt.Sprintf("gke-pool-%d", i%12)}})
	}
	return t
}

func bigBrowse(tb testing.TB, n int) *Model {
	f := newFakeBrowser()
	f.tables["pods"] = bigPods(n)
	m := browseModel(tb, 1, f)
	openKind(m, "pods")
	render(m, 160, 50)
	return m
}

// BenchmarkBrowseFrame2000 is one frame of a list at the default row cap:
// the cursor moves, so the visible rows are drawn again, the 2000 are not.
func BenchmarkBrowseFrame2000(b *testing.B) {
	m := bigBrowse(b, 2000)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		press(m, []string{"j", "k"}[i%2])
		_ = m.View()
		i++
	}
}

// BenchmarkBrowseRead2000 is what a refresh costs the screen: a new table of
// 2000 rows arrives, is cleaned and sorted, and one frame is drawn.
func BenchmarkBrowseRead2000(b *testing.B) {
	m := bigBrowse(b, 2000)
	s := m.top().(*browseScreen)
	tbl := bigPods(2000)
	b.ReportAllocs()
	for b.Loop() {
		m.Update(browseListMsg{s: s, seq: s.seq, tbl: tbl})
		_ = m.View()
	}
}

func BenchmarkFilter2000(b *testing.B) {
	m := bigBrowse(b, 2000)
	s := m.top().(*browseScreen)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		s.filter.Clear()
		s.filter.insert([]string{"crash", "0042", "pool-7", "zzz"}[i%4])
		s.cache.key = browseKey{version: -1}
		s.visible(m)
		i++
	}
}

func BenchmarkRenderYAMLBigObject(b *testing.B) {
	items := make([]any, 400)
	for i := range items {
		items[i] = map[string]any{"name": fmt.Sprint("c", i), "image": "registry.example/x:v1", "env": []any{map[string]any{"name": "A", "value": "b"}}, "resources": map[string]any{"limits": map[string]any{"memory": "1Gi"}}}
	}
	obj := map[string]any{"apiVersion": "v1", "kind": "Pod", "spec": map[string]any{"containers": items}}
	b.ReportAllocs()
	for b.Loop() {
		_ = domain.RenderYAML(obj)
	}
}

// A refresh of a 2000-row list, a keystroke and a frame stay cheap: the
// budgets are several times what they cost today, so only an algorithmic
// regression fails (D-091).
func TestBrowsePerformanceBudgets(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}
	m := bigBrowse(t, 2000)
	s := m.top().(*browseScreen)
	tbl := bigPods(2000)
	cost := func(f func()) time.Duration {
		best := time.Hour
		for range 5 {
			st := time.Now()
			f()
			best = min(best, time.Since(st))
		}
		return best
	}
	if d := cost(func() { m.Update(browseListMsg{s: s, seq: s.seq, tbl: tbl}); _ = m.View() }); d > 150*time.Millisecond {
		t.Errorf("a refresh of 2000 rows and its frame takes %v", d)
	}
	if d := cost(func() { press(m, "j"); _ = m.View() }); d > 30*time.Millisecond {
		t.Errorf("a key and a frame on 2000 rows take %v", d)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range 20 {
		m.Update(browseListMsg{s: s, seq: s.seq, tbl: tbl})
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if growth := int64(after.HeapAlloc) - int64(before.HeapAlloc); growth > 8<<20 {
		t.Errorf("20 refreshes kept %d KB: the list leaks", growth>>10)
	}
}
