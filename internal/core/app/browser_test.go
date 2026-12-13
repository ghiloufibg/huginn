package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

var (
	bPod    = domain.ResourceKind{Version: "v1", Name: "pods", Singular: "pod", Kind: "Pod", ShortNames: []string{"po"}, Namespaced: true}
	bSvc    = domain.ResourceKind{Version: "v1", Name: "services", Singular: "service", Kind: "Service", Namespaced: true}
	bNode   = domain.ResourceKind{Version: "v1", Name: "nodes", Singular: "node", Kind: "Node"}
	bEvent  = domain.ResourceKind{Version: "v1", Name: "events", Singular: "event", Kind: "Event", Namespaced: true}
	bPVC    = domain.ResourceKind{Version: "v1", Name: "persistentvolumeclaims", Singular: "persistentvolumeclaim", Kind: "PersistentVolumeClaim", Namespaced: true}
	bCM     = domain.ResourceKind{Version: "v1", Name: "configmaps", Singular: "configmap", Kind: "ConfigMap", Namespaced: true}
	bDeploy = domain.ResourceKind{Group: "apps", Version: "v1", Name: "deployments", Singular: "deployment", Kind: "Deployment", Namespaced: true, ShortNames: []string{"deploy"}}
	bRS     = domain.ResourceKind{Group: "apps", Version: "v1", Name: "replicasets", Singular: "replicaset", Kind: "ReplicaSet", Namespaced: true}
	bIng    = domain.ResourceKind{Group: "networking.k8s.io", Version: "v1", Name: "ingresses", Singular: "ingress", Kind: "Ingress", Namespaced: true}
)

func mk(t *testing.T, k domain.ResourceKind, js string) domain.Object {
	t.Helper()
	var f map[string]any
	if err := json.Unmarshal([]byte(js), &f); err != nil {
		t.Fatal(err)
	}
	return domain.ObjectFromFields(k, f)
}

// world: an ingress → a service → a deployment → a replica set → two pods
// (one failing) on a node, with a config map and an event.
func world(t *testing.T) *portstest.FakeResources {
	t.Helper()
	f := portstest.NewFakeResources()
	f.Add(bIng, mk(t, bIng, `{"kind":"Ingress","metadata":{"name":"web","namespace":"n"},"spec":{"rules":[{"http":{"paths":[{"backend":{"service":{"name":"web"}}}]}}]}}`))
	f.Add(bSvc, mk(t, bSvc, `{"kind":"Service","metadata":{"name":"web","namespace":"n"},"spec":{"selector":{"app":"web"}}}`))
	f.Add(bDeploy, mk(t, bDeploy, `{"kind":"Deployment","metadata":{"name":"web","namespace":"n"},"spec":{"replicas":2,"selector":{"matchLabels":{"app":"web"}},
		"template":{"metadata":{"labels":{"app":"web"}},"spec":{"containers":[{"name":"app","image":"r/web:v1"}],"volumes":[{"configMap":{"name":"web-config"}}]}}},"status":{"readyReplicas":1}}`))
	f.Add(bRS, mk(t, bRS, `{"kind":"ReplicaSet","metadata":{"name":"web-7d","namespace":"n","ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"web","controller":true}]},"spec":{"replicas":2}}`))
	f.Add(bPod,
		mk(t, bPod, `{"kind":"Pod","metadata":{"name":"web-7d-a","namespace":"n","labels":{"app":"web"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"web-7d","controller":true}]},"spec":{"nodeName":"node-1","containers":[]}}`),
		mk(t, bPod, `{"kind":"Pod","metadata":{"name":"web-7d-b","namespace":"n","labels":{"app":"web"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"web-7d","controller":true}]},"spec":{"nodeName":"node-1","containers":[]}}`))
	f.Add(bNode, mk(t, bNode, `{"kind":"Node","metadata":{"name":"node-1"}}`))
	f.Add(bCM, mk(t, bCM, `{"kind":"ConfigMap","metadata":{"name":"web-config","namespace":"n"}}`))
	f.Add(bEvent)
	f.Add(bPVC)
	f.Tables["pods"] = domain.ResourceTable{Kind: bPod, Columns: []string{"Name", "Ready", "Status", "Node"}, Rows: []domain.ResourceRow{
		{Ref: domain.ObjectRef{Kind: bPod, Namespace: "n", Name: "web-7d-a"}, Cells: []string{"web-7d-a", "1/1", "Running", "node-1"}, Labels: map[string]string{"app": "web"}},
		{Ref: domain.ObjectRef{Kind: bPod, Namespace: "n", Name: "web-7d-b"}, Cells: []string{"web-7d-b", "0/1", "CrashLoopBackOff", "node-1"}, Labels: map[string]string{"app": "web"}},
		{Ref: domain.ObjectRef{Kind: bPod, Namespace: "n", Name: "other"}, Cells: []string{"other", "1/1", "Running", "node-2"}, Labels: map[string]string{"app": "other"}},
	}}
	return f
}

func newBrowser(f *portstest.FakeResources) *Browser {
	return &Browser{Reader: f, Scopes: func(context.Context, domain.Env) (ports.Scope, error) {
		return ports.Scope{Env: "rec", Context: "ctx", Namespaces: []string{"n"}}, nil
	}}
}

func TestBrowserKindsHidesWhatConfigHides(t *testing.T) {
	b := newBrowser(world(t))
	b.HideKinds = []string{"configmap", "deploy"}
	kinds, err := b.Kinds(context.Background(), "rec")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kinds {
		if k.Name == "configmaps" || k.Name == "deployments" {
			t.Errorf("%s is hidden by configuration", k.Name)
		}
	}
	if _, ok := domain.ResolveKind(kinds, "pods"); !ok {
		t.Error("pods vanished")
	}
}

func TestBrowserListSortsEventsNewestFirstAndCaps(t *testing.T) {
	f := world(t)
	f.Tables["events"] = domain.ResourceTable{Kind: bEvent, Columns: []string{"Last Seen", "Type", "Reason", "Object", "Message"}, Rows: []domain.ResourceRow{
		{Ref: domain.ObjectRef{Kind: bEvent, Namespace: "n", Name: "e1"}, Cells: []string{"3h", "Normal", "Pulled", "pod/a", "m"}},
		{Ref: domain.ObjectRef{Kind: bEvent, Namespace: "n", Name: "e2"}, Cells: []string{"45s", "Warning", "BackOff", "pod/b", "m"}},
		{Ref: domain.ObjectRef{Kind: bEvent, Namespace: "n", Name: "e3"}, Cells: []string{"12m", "Warning", "Failed", "pod/c", "m"}},
	}}
	b := newBrowser(f)
	tbl, err := b.List(context.Background(), "rec", bEvent, ports.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(portstest.SortedNames(tbl), ","); got != "e1,e2,e3" {
		t.Fatal(got)
	}
	if tbl.Rows[0].Ref.Name != "e2" || tbl.Rows[1].Ref.Name != "e3" || tbl.Rows[2].Ref.Name != "e1" {
		t.Errorf("newest first: %v %v %v", tbl.Rows[0].Ref.Name, tbl.Rows[1].Ref.Name, tbl.Rows[2].Ref.Name)
	}
	warn := domain.WarningRows(tbl)
	if len(warn.Rows) != 2 {
		t.Errorf("warnings: %d", len(warn.Rows))
	}
	b.MaxRows = 1
	capped, _ := b.List(context.Background(), "rec", bEvent, ports.ListOptions{})
	if len(capped.Rows) != 1 || !capped.Truncated() {
		t.Errorf("capped: %d of %d", len(capped.Rows), capped.Total)
	}
}

func TestBrowserOpenFindsRelationsChildrenAndEvents(t *testing.T) {
	f := world(t)
	b := newBrowser(f)
	k, _ := domain.ResolveKind(mustKinds(t, b), "deploy")
	v, err := b.Open(context.Background(), "rec", domain.ObjectRef{Kind: k, Namespace: "n", Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Object.Ref.Name != "web" || len(v.Relations) == 0 || v.Relations[0].Kind != "pods" {
		t.Errorf("relations: %+v", v.Relations)
	}
	if len(v.Children) != 1 || v.Children[0].Name != "web-7d" {
		t.Errorf("a deployment owns its replica set: %v", v.Children)
	}
	if v.EventsErr != nil || len(f.Fields) == 0 || !strings.Contains(f.Fields[len(f.Fields)-1], "involvedObject.name=web") {
		t.Errorf("events are asked for this object only: %v %v", f.Fields, v.EventsErr)
	}
	// A cluster-scoped object has no events in the environment's namespaces.
	nk, _ := domain.ResolveKind(mustKinds(t, b), "nodes")
	nv, err := b.Open(context.Background(), "rec", domain.ObjectRef{Kind: nk, Name: "node-1"})
	if err != nil || len(nv.Events.Rows) != 0 || nv.Relations[0].OnNode != "node-1" {
		t.Errorf("node: %+v %v", nv.Relations, err)
	}
	// An object that is not there is an error; a kind without access in the
	// extras only leaves them out.
	if _, err := b.Open(context.Background(), "rec", domain.ObjectRef{Kind: k, Namespace: "n", Name: "gone"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
	f.Errs["events"] = domain.KindError(domain.ErrForbidden, "events is forbidden")
	v, err = b.Open(context.Background(), "rec", domain.ObjectRef{Kind: k, Namespace: "n", Name: "web"})
	if err != nil || !errors.Is(v.EventsErr, domain.ErrForbidden) {
		t.Errorf("events refused: %v %v", err, v.EventsErr)
	}
}

func mustKinds(t *testing.T, b *Browser) []domain.ResourceKind {
	t.Helper()
	kinds, err := b.Kinds(context.Background(), "rec")
	if err != nil {
		t.Fatal(err)
	}
	return kinds
}

func TestBrowserResolveLinks(t *testing.T) {
	b := newBrowser(world(t))
	ctx := context.Background()
	from := domain.ObjectRef{Kind: bPod, Namespace: "n", Name: "web-7d-a"}
	// a named object of a namespaced kind: in the object's namespace
	tg, err := b.Resolve(ctx, "rec", from, domain.Relation{Kind: "configmaps", Name: "web-config"})
	if err != nil || tg.List || tg.Ref.Namespace != "n" || tg.Ref.Name != "web-config" || tg.Ref.Kind.Name != "configmaps" {
		t.Errorf("named: %+v %v", tg, err)
	}
	// a cluster-scoped kind has no namespace
	tg, _ = b.Resolve(ctx, "rec", from, domain.Relation{Kind: "nodes", Name: "node-1"})
	if tg.Ref.Namespace != "" || tg.Ref.Name != "node-1" {
		t.Errorf("node: %+v", tg)
	}
	// an owner resolves by its group
	tg, err = b.Resolve(ctx, "rec", from, domain.Relation{Kind: "replicaset.apps", Name: "web-7d"})
	if err != nil || tg.Ref.Kind.Name != "replicasets" {
		t.Errorf("owner: %+v %v", tg, err)
	}
	// a selector is a list
	tg, _ = b.Resolve(ctx, "rec", domain.ObjectRef{Kind: bSvc, Namespace: "n", Name: "web"}, domain.Relation{Kind: "pods", Selector: map[string]string{"app": "web"}})
	if !tg.List || tg.Kind.Name != "pods" || tg.Title != "pods of web" {
		t.Errorf("selector: %+v", tg)
	}
	rows, err := b.ListTarget(ctx, "rec", tg)
	if err != nil || len(rows.Rows) != 2 {
		t.Errorf("selected: %d %v", len(rows.Rows), err)
	}
	// the pods of a node are those whose Node column says so
	tg, _ = b.Resolve(ctx, "rec", domain.ObjectRef{Kind: bNode, Name: "node-1"}, domain.Relation{Kind: "pods", OnNode: "node-1"})
	rows, err = b.ListTarget(ctx, "rec", tg)
	if err != nil || len(rows.Rows) != 2 || tg.Title != "pods on node-1" {
		t.Errorf("on node: %d %v %q", len(rows.Rows), err, tg.Title)
	}
	if _, err := b.Resolve(ctx, "rec", from, domain.Relation{Kind: "nosuchkind", Name: "x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown kind: %v", err)
	}
}

func TestBrowserPulse(t *testing.T) {
	f := world(t)
	f.Tables["events"] = domain.ResourceTable{Kind: bEvent, Columns: []string{"Last Seen", "Type", "Reason", "Object", "Message"}, Rows: []domain.ResourceRow{
		{Cells: []string{"1m", "Warning", "BackOff", "pod/a", ""}},
		{Cells: []string{"2m", "Warning", "BackOff", "pod/b", ""}},
		{Cells: []string{"3m", "Warning", "Failed", "pod/c", ""}},
		{Cells: []string{"4m", "Normal", "Pulled", "pod/c", ""}},
	}}
	f.Tables["persistentvolumeclaims"] = domain.ResourceTable{Kind: bPVC, Columns: []string{"Name", "Status"}, Rows: []domain.ResourceRow{
		{Cells: []string{"a", "Bound"}}, {Cells: []string{"b", "Pending"}},
	}}
	f.Errs["nodes"] = domain.KindError(domain.ErrForbidden, "nodes is forbidden")
	p, err := newBrowser(f).Pulse(context.Background(), "rec")
	if err != nil {
		t.Fatal(err)
	}
	if p.Warnings != 3 || len(p.Top) != 2 || p.Top[0].Reason != "BackOff" || p.Top[0].Count != 2 {
		t.Errorf("events: %d %v", p.Warnings, p.Top)
	}
	if p.PVCs.OK != 1 || p.PVCs.Warn != 1 || p.PVCs.Err != nil {
		t.Errorf("pvcs: %+v", p.PVCs)
	}
	if !errors.Is(p.Nodes.Err, domain.ErrForbidden) || p.Nodes.Total() != 0 {
		t.Errorf("nodes: %+v", p.Nodes)
	}
}

func TestBrowserReportReadsWhatItCanAndSaysWhatItCannot(t *testing.T) {
	f := world(t)
	f.Errs["secrets"] = domain.KindError(domain.ErrForbidden, "secrets is forbidden")
	f.Add(domain.ResourceKind{Version: "v1", Name: "secrets", Singular: "secret", Kind: "Secret", Namespaced: true})
	r, err := newBrowser(f).Report(context.Background(), "rec")
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(r.Unread["secrets"], domain.ErrForbidden) {
		t.Errorf("unread: %v", r.Unread)
	}
	seen := false
	for _, fd := range r.Findings {
		if fd.Rule == "HG-C-001" { // the deployment's container has no memory limit
			seen = true
		}
	}
	if !seen {
		t.Errorf("no finding: %v", r.Findings)
	}
	// nothing readable at all is an error, not an empty report
	g := portstest.NewFakeResources()
	g.Add(bPod)
	g.Errs["pods"] = domain.KindError(domain.ErrForbidden, "pods is forbidden")
	if _, err := newBrowser(g).Report(context.Background(), "rec"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("err = %v", err)
	}
}

func names(n domain.TreeNode) []string {
	var out []string
	n.Walk(func(n domain.TreeNode, depth int) {
		out = append(out, strings.Repeat(" ", depth)+n.Ref.Kind.Kind+"/"+n.Ref.Name)
	})
	return out
}

func TestBrowserTreeFromAPodGoesUpToTheIngress(t *testing.T) {
	f := world(t)
	b := newBrowser(f)
	tree, err := b.Tree(context.Background(), "rec", domain.ObjectRef{Kind: bPod, Namespace: "n", Name: "web-7d-b"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(tree), "\n")
	for _, want := range []string{"Ingress/web", " Service/web", "  Deployment/web", "   ReplicaSet/web-7d", "    Pod/web-7d-b", "     Node/node-1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// The focus pod carries its health, from the pod table.
	var focus domain.TreeNode
	tree.Walk(func(n domain.TreeNode, _ int) {
		if n.Ref.Name == "web-7d-b" {
			focus = n
		}
	})
	if focus.Health != domain.HealthBad {
		t.Errorf("health of the failing pod: %v", focus.Health)
	}
}

func TestBrowserTreeFromADeploymentGoesDown(t *testing.T) {
	f := world(t)
	tree, err := newBrowser(f).Tree(context.Background(), "rec", domain.ObjectRef{Kind: bDeploy, Namespace: "n", Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(tree), "\n")
	for _, want := range []string{"ReplicaSet/web-7d", "Pod/web-7d-a", "Pod/web-7d-b", "ConfigMap/web-config"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "Ingress/web") {
		t.Errorf("the service and the ingress above the deployment:\n%s", got)
	}
}

func TestBrowserTreeNoAccessToAnOwnerIsShown(t *testing.T) {
	f := world(t)
	// the replica set exists in the metadata but cannot be read whole
	f.Errs["replicasets.apps"] = domain.KindError(domain.ErrForbidden, "replicasets is forbidden")
	tree, err := newBrowser(f).Tree(context.Background(), "rec", domain.ObjectRef{Kind: bPod, Namespace: "n", Name: "web-7d-a"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	tree.Walk(func(n domain.TreeNode, _ int) {
		if n.Ref.Kind.Kind == "ReplicaSet" && n.Note == "no access" {
			found = true
		}
	})
	if !found {
		t.Errorf("the owner that cannot be read is said so:\n%s", strings.Join(names(tree), "\n"))
	}
}

// A service's tree goes through the controllers: the pods hang from their
// replica set, which hangs from its deployment, whatever the order the pods
// are read in (a late child must never land in a copy).
func TestBrowserTreeFromAServiceGroupsPodsByController(t *testing.T) {
	f := world(t)
	// a second replica set of the same deployment with its own pod, a pod of
	// a stateful set, and a bare pod, all selected by the service
	f.Add(bRS, mk(t, bRS, `{"kind":"ReplicaSet","metadata":{"name":"web-9z","namespace":"n","ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"web","controller":true}]}}`))
	f.Add(bPod,
		mk(t, bPod, `{"kind":"Pod","metadata":{"name":"web-9z-c","namespace":"n","labels":{"app":"web"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"web-9z","controller":true}]},"spec":{"containers":[]}}`),
		mk(t, bPod, `{"kind":"Pod","metadata":{"name":"web-7d-d","namespace":"n","labels":{"app":"web"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"web-7d","controller":true}]},"spec":{"containers":[]}}`),
		mk(t, bPod, `{"kind":"Pod","metadata":{"name":"bare","namespace":"n","labels":{"app":"web"}},"spec":{"containers":[]}}`))
	tree, err := newBrowser(f).Tree(context.Background(), "rec", domain.ObjectRef{Kind: bSvc, Namespace: "n", Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(tree), "\n")
	for _, want := range []string{
		"Ingress/web", " Service/web", "  Deployment/web", "   ReplicaSet/web-7d", "    Pod/web-7d-a", "    Pod/web-7d-b", "    Pod/web-7d-d",
		"   ReplicaSet/web-9z", "    Pod/web-9z-c", "  Pod/bare",
	} {
		if !strings.Contains(got, want+"\n") && !strings.HasSuffix(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "Deployment/web"); n != 1 {
		t.Errorf("the deployment appears %d times:\n%s", n, got)
	}
}
