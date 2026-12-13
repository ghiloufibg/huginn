package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/rest"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

// apiServer is a small API server: it serves discovery, Tables and objects
// as a real one does, and records every request (method, path, query,
// Accept header) so tests can check what Huginn sends.
type apiServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []string
	// forbidden lists paths answered with 403.
	forbidden map[string]bool
	// handlers answer a path (without query); the body is JSON.
	handlers map[string]string
	accepts  []string
	// dyn answers what handlers does not, by request.
	dyn func(r *http.Request) (string, bool)
}

const tableHead = `{"kind":"Table","apiVersion":"meta.k8s.io/v1","columnDefinitions":[{"name":"Name","priority":0},{"name":"Ready","priority":0},{"name":"Status","priority":0},{"name":"IP","priority":1}],"rows":`

func newAPIServer(t *testing.T) *apiServer {
	t.Helper()
	s := &apiServer{forbidden: map[string]bool{}, handlers: map[string]string{
		"/api":                 `{"kind":"APIVersions","versions":["v1"]}`,
		"/apis":                `{"kind":"APIGroupList","apiVersion":"v1","groups":[{"name":"apps","versions":[{"groupVersion":"apps/v1","version":"v1"}],"preferredVersion":{"groupVersion":"apps/v1","version":"v1"}},{"name":"example.org","versions":[{"groupVersion":"example.org/v1","version":"v1"}],"preferredVersion":{"groupVersion":"example.org/v1","version":"v1"}}]}`,
		"/api/v1":              `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"pods","singularName":"pod","namespaced":true,"kind":"Pod","verbs":["get","list","watch"],"shortNames":["po"]},{"name":"pods/log","namespaced":true,"kind":"Pod","verbs":["get"]},{"name":"nodes","singularName":"node","namespaced":false,"kind":"Node","verbs":["get","list"]},{"name":"secrets","singularName":"secret","namespaced":true,"kind":"Secret","verbs":["get","list"]}]}`,
		"/apis/apps/v1":        `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","singularName":"deployment","namespaced":true,"kind":"Deployment","verbs":["get","list"],"shortNames":["deploy"]}]}`,
		"/apis/example.org/v1": `{"kind":"APIResourceList","groupVersion":"example.org/v1","resources":[{"name":"widgets","singularName":"widget","namespaced":true,"kind":"Widget","verbs":["get","list"]}]}`,
	}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.Method+" "+r.URL.RequestURI())
		s.accepts = append(s.accepts, r.Header.Get("Accept"))
		forbidden := s.forbidden[r.URL.Path]
		body, ok := s.handlers[r.URL.Path]
		dyn := s.dyn
		s.mu.Unlock()
		if !ok && !forbidden && dyn != nil {
			body, ok = dyn(r)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case forbidden:
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","message":"%s is forbidden: User \"u\" cannot list resource","reason":"Forbidden","code":403}`, r.URL.Path)
		case ok:
			fmt.Fprint(w, body)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404,"message":"not found"}`)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *apiServer) set(path, body string) {
	s.mu.Lock()
	s.handlers[path] = body
	s.mu.Unlock()
}

func (s *apiServer) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reqs...)
}

func (s *apiServer) client(t *testing.T) *Client {
	t.Helper()
	return New(Options{NewTransport: func(string) (Transport, error) {
		return newRESTTransport(&rest.Config{Host: s.URL})
	}})
}

var rscope = ports.Scope{Context: "ctx", Namespaces: []string{"ns-a", "ns-b"}}

func kindNamed(t *testing.T, c *Client, name string) domain.ResourceKind {
	t.Helper()
	kinds, err := c.Kinds(context.Background(), rscope)
	if err != nil {
		t.Fatal(err)
	}
	k, ok := domain.ResolveKind(kinds, name)
	if !ok {
		t.Fatalf("no kind %q in %d kinds", name, len(kinds))
	}
	return k
}

func TestKindsFromDiscovery(t *testing.T) {
	s := newAPIServer(t)
	c := s.client(t)
	kinds, err := c.Kinds(context.Background(), rscope)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, k := range kinds {
		names = append(names, k.Qualified())
	}
	got := strings.Join(names, " ")
	if got != "deployments.apps nodes pods secrets widgets.example.org" { // sorted, no pods/log
		t.Errorf("kinds: %s", got)
	}
	pod := kindNamed(t, c, "po")
	if !pod.Namespaced || pod.Kind != "Pod" || pod.Version != "v1" || pod.Group != "" {
		t.Errorf("pod: %+v", pod)
	}
	if d := kindNamed(t, c, "deploy"); d.Group != "apps" || d.Version != "v1" {
		t.Errorf("deploy: %+v", d)
	}
	if n := kindNamed(t, c, "nodes"); n.Namespaced {
		t.Error("nodes are cluster-scoped")
	}
	before := len(s.requests())
	if _, err := c.Kinds(context.Background(), rscope); err != nil {
		t.Fatal(err)
	}
	if len(s.requests()) != before {
		t.Error("the kinds are kept for a few minutes: discovery asked again")
	}
}

func podsTable(rows ...string) string {
	return tableHead + "[" + strings.Join(rows, ",") + `],"metadata":{}}`
}

func podRow(ns, name, ready, status string) string {
	return fmt.Sprintf(`{"cells":["%s","%s","%s","10.0.0.1"],"object":{"kind":"PartialObjectMetadata","apiVersion":"meta.k8s.io/v1","metadata":{"name":"%s","namespace":"%s","creationTimestamp":"2026-01-02T03:04:05Z","labels":{"app":"x"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"rs-1"}]}}}`, name, ready, status, name, ns)
}

func TestListMergesNamespacesAndReadsTheTable(t *testing.T) {
	s := newAPIServer(t)
	s.set("/api/v1/namespaces/ns-a/pods", podsTable(podRow("ns-a", "p1", "1/1", "Running")))
	s.set("/api/v1/namespaces/ns-b/pods", podsTable(podRow("ns-b", "p2", "0/1", "CrashLoopBackOff")))
	c := s.client(t)
	tbl, err := c.List(context.Background(), rscope, kindNamed(t, c, "pods"), ports.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tbl.Columns, ","); got != "Name,Ready,Status" { // IP has priority 1: `-o wide`
		t.Errorf("columns: %s", got)
	}
	if len(tbl.Rows) != 2 || tbl.Total != 2 || tbl.Truncated() {
		t.Fatalf("rows: %+v", tbl)
	}
	r := tbl.Rows[1]
	if r.Ref.Namespace != "ns-b" || r.Ref.Name != "p2" || r.Cells[2] != "CrashLoopBackOff" || r.Labels["app"] != "x" ||
		len(r.Owners) != 1 || r.Owners[0].Kind != "ReplicaSet" || r.Created.Year() != 2026 {
		t.Errorf("row: %+v", r)
	}
	if tbl.RowHealth(r) != domain.HealthBad || tbl.RowHealth(tbl.Rows[0]) != domain.HealthOK {
		t.Error("health of the rows")
	}
	// The request asks the server to print and bounds the list.
	found := false
	for i, rq := range s.requests() {
		if strings.Contains(rq, "/pods?") {
			found = true
			if !strings.Contains(rq, "limit=2000") {
				t.Errorf("no bound: %s", rq)
			}
			if !strings.Contains(s.accepts[i], "as=Table;g=meta.k8s.io;v=v1") {
				t.Errorf("accept: %s", s.accepts[i])
			}
		}
	}
	if !found {
		t.Error("no pods request")
	}
}

func TestListOneNamespaceForbiddenKeepsTheOther(t *testing.T) {
	s := newAPIServer(t)
	s.set("/api/v1/namespaces/ns-a/pods", podsTable(podRow("ns-a", "p1", "1/1", "Running")))
	s.forbidden["/api/v1/namespaces/ns-b/pods"] = true
	c := s.client(t)
	tbl, err := c.List(context.Background(), rscope, kindNamed(t, c, "pods"), ports.ListOptions{})
	if err != nil {
		t.Fatalf("one namespace readable: %v", err)
	}
	if len(tbl.Rows) != 1 || !errors.Is(tbl.Errs["ns-b"], domain.ErrForbidden) || tbl.Errs["ns-a"] != nil {
		t.Errorf("rows %d, errs %v", len(tbl.Rows), tbl.Errs)
	}
}

func TestListEveryNamespaceForbidden(t *testing.T) {
	s := newAPIServer(t)
	s.forbidden["/api/v1/namespaces/ns-a/pods"], s.forbidden["/api/v1/namespaces/ns-b/pods"] = true, true
	c := s.client(t)
	tbl, err := c.List(context.Background(), rscope, kindNamed(t, c, "pods"), ports.ListOptions{})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "forbidden") || len(tbl.Errs) != 2 {
		t.Errorf("the API's own message stays: %v, errs %v", err, tbl.Errs)
	}
}

func TestListClusterScopedKindIsReadOnceAndForbiddenIsAnErrorKind(t *testing.T) {
	s := newAPIServer(t)
	s.set("/api/v1/nodes", tableHead+`[{"cells":["node-a","Ready","10.0.0.9"],"object":{"metadata":{"name":"node-a"}}}],"metadata":{}}`)
	c := s.client(t)
	nodes := kindNamed(t, c, "nodes")
	tbl, err := c.List(context.Background(), rscope, nodes, ports.ListOptions{})
	if err != nil || len(tbl.Rows) != 1 || tbl.Rows[0].Ref.Namespace != "" {
		t.Fatalf("%v %+v", err, tbl)
	}
	s.forbidden["/api/v1/nodes"] = true
	if _, err := c.List(context.Background(), rscope, nodes, ports.ListOptions{}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("err = %v", err)
	}
}

func TestListCutAtTheCap(t *testing.T) {
	s := newAPIServer(t)
	s.set("/api/v1/namespaces/ns-a/pods", tableHead+`[`+podRow("ns-a", "p1", "1/1", "Running")+`,`+podRow("ns-a", "p2", "1/1", "Running")+`],"metadata":{"continue":"abc","remainingItemCount":40}}`)
	s.set("/api/v1/namespaces/ns-b/pods", podsTable())
	c := s.client(t)
	tbl, err := c.List(context.Background(), rscope, kindNamed(t, c, "pods"), ports.ListOptions{MaxRows: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(tbl.Rows) != 2 || tbl.Total != 42 || !tbl.Truncated() {
		t.Errorf("rows %d total %d", len(tbl.Rows), tbl.Total)
	}
	found := false
	for _, rq := range s.requests() {
		if strings.Contains(rq, "limit=2") {
			found = true
		}
	}
	if !found {
		t.Error("the cap is asked of the server (limit), not only applied here")
	}
}

func TestListWhenTheServerCannotPrintATable(t *testing.T) {
	s := newAPIServer(t)
	s.set("/apis/example.org/v1/namespaces/ns-a/widgets", `{"kind":"WidgetList","items":[{"metadata":{"name":"w1","namespace":"ns-a","creationTimestamp":"2026-01-02T03:04:05Z"}}]}`)
	s.set("/apis/example.org/v1/namespaces/ns-b/widgets", `{"kind":"WidgetList","items":[]}`)
	c := s.client(t)
	tbl, err := c.List(context.Background(), rscope, kindNamed(t, c, "widgets"), ports.ListOptions{})
	if err != nil || len(tbl.Rows) != 1 || strings.Join(tbl.Columns, ",") != "Name,Created At" || tbl.Rows[0].Cells[0] != "w1" {
		t.Errorf("%v %+v", err, tbl)
	}
}

func TestMetadata(t *testing.T) {
	s := newAPIServer(t)
	item := func(ns, name string) string {
		return fmt.Sprintf(`{"metadata":{"name":"%s","namespace":"%s","labels":{"app":"x"},"ownerReferences":[{"kind":"Deployment","name":"d"}]}}`, name, ns)
	}
	s.set("/apis/apps/v1/namespaces/ns-a/deployments", `{"kind":"PartialObjectMetadataList","items":[`+item("ns-a", "d1")+`]}`)
	s.set("/apis/apps/v1/namespaces/ns-b/deployments", `{"kind":"PartialObjectMetadataList","items":[`+item("ns-b", "d2")+`]}`)
	c := s.client(t)
	metas, err := c.Metadata(context.Background(), rscope, kindNamed(t, c, "deploy"))
	if err != nil || len(metas) != 2 || metas[1].Ref.Namespace != "ns-b" || metas[0].Labels["app"] != "x" || metas[0].Owners[0].Name != "d" {
		t.Fatalf("%v %+v", err, metas)
	}
	for i, rq := range s.requests() {
		if strings.Contains(rq, "/deployments") && !strings.Contains(s.accepts[i], "as=PartialObjectMetadataList") {
			t.Errorf("a metadata read asks for metadata only: %s", s.accepts[i])
		}
	}
	s.forbidden["/apis/apps/v1/namespaces/ns-a/deployments"], s.forbidden["/apis/apps/v1/namespaces/ns-b/deployments"] = true, true
	if _, err := c.Metadata(context.Background(), rscope, kindNamed(t, c, "deploy")); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("err = %v", err)
	}
}

func TestGetStripsSecretsAndManagedFields(t *testing.T) {
	s := newAPIServer(t)
	s.set("/api/v1/namespaces/ns-a/secrets/db", `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"db","namespace":"ns-a","managedFields":[{"manager":"kubectl"}],
	"annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{\"data\":{\"password\":\"aHVudGVyMg==\"}}"}},
	"type":"Opaque","data":{"password":"aHVudGVyMg=="}}`)
	c := s.client(t)
	obj, err := c.Get(context.Background(), rscope, domain.ObjectRef{Kind: kindNamed(t, c, "secrets"), Namespace: "ns-a", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	y := obj.YAML()
	for _, leak := range []string{"aHVudGVyMg", "hunter2", "managedFields", "last-applied"} {
		if strings.Contains(y, leak) {
			t.Errorf("%q leaked:\n%s", leak, y)
		}
	}
	if !strings.Contains(y, "password: <7 bytes>") || obj.Ref.Name != "db" || obj.Kind != "Secret" {
		t.Errorf("object: %s", y)
	}
}

func TestGetNotFoundAndForbidden(t *testing.T) {
	s := newAPIServer(t)
	s.forbidden["/api/v1/namespaces/ns-a/pods/p"] = true
	c := s.client(t)
	pods := kindNamed(t, c, "pods")
	if _, err := c.Get(context.Background(), rscope, domain.ObjectRef{Kind: pods, Namespace: "ns-a", Name: "p"}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("forbidden: %v", err)
	}
	if _, err := c.Get(context.Background(), rscope, domain.ObjectRef{Kind: pods, Namespace: "ns-a", Name: "gone"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("not found: %v", err)
	}
}

// TestResourceReaderOnlyReads is the verb test of the generic reader
// (D-034): every request a real server receives is a GET, whatever the
// reader is asked.
func TestResourceReaderOnlyReads(t *testing.T) {
	s := newAPIServer(t)
	s.set("/api/v1/namespaces/ns-a/pods", podsTable(podRow("ns-a", "p1", "1/1", "Running")))
	s.set("/api/v1/namespaces/ns-b/pods", podsTable())
	s.set("/api/v1/namespaces/ns-a/pods/p1", `{"kind":"Pod","apiVersion":"v1","metadata":{"name":"p1","namespace":"ns-a"}}`)
	c := s.client(t)
	ctx := context.Background()
	pods := kindNamed(t, c, "pods")
	if _, err := c.List(ctx, rscope, pods, ports.ListOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Metadata(ctx, rscope, pods); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, rscope, domain.ObjectRef{Kind: pods, Namespace: "ns-a", Name: "p1"}); err != nil {
		t.Fatal(err)
	}
	reqs := s.requests()
	if len(reqs) < 5 {
		t.Fatalf("the test no longer covers discovery, list, metadata and get: %v", reqs)
	}
	for _, r := range reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("a request that is not a GET: %s", r)
		}
	}
}

func TestKindsErrorsAreMapped(t *testing.T) {
	s := newAPIServer(t)
	s.forbidden["/api"], s.forbidden["/apis"] = true, true
	c := s.client(t)
	if _, err := c.Kinds(context.Background(), rscope); err == nil {
		t.Error("discovery refused")
	}
}

func TestKindsKeptForAFewMinutesOnly(t *testing.T) {
	s := newAPIServer(t)
	c := s.client(t)
	clock := time.Now()
	r := c.reader()
	r.now = func() time.Time { return clock }
	if _, err := c.Kinds(context.Background(), rscope); err != nil {
		t.Fatal(err)
	}
	n := len(s.requests())
	clock = clock.Add(kindsTTL + time.Second)
	if _, err := c.Kinds(context.Background(), rscope); err != nil {
		t.Fatal(err)
	}
	if len(s.requests()) == n {
		t.Error("the kinds were not read again after their time")
	}
}

func TestCollectionPath(t *testing.T) {
	for _, tc := range []struct {
		k    domain.ResourceKind
		ns   string
		want string
	}{
		{domain.ResourceKind{Version: "v1", Name: "pods", Namespaced: true}, "a", "/api/v1/namespaces/a/pods"},
		{domain.ResourceKind{Version: "v1", Name: "nodes"}, "a", "/api/v1/nodes"},
		{domain.ResourceKind{Group: "apps", Version: "v1", Name: "deployments", Namespaced: true}, "a", "/apis/apps/v1/namespaces/a/deployments"},
		{domain.ResourceKind{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "clusterroles"}, "", "/apis/rbac.authorization.k8s.io/v1/clusterroles"},
	} {
		if got := collectionPath(tc.k, tc.ns); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.k.Name, got, tc.want)
		}
	}
}

// contractServer serves two pods and a secret in ns-a (ns-b is empty), the
// way a real API server does: a Table, metadata or full items according to
// the Accept header, and the limit honored.
func contractServer(t *testing.T) *apiServer {
	t.Helper()
	s := newAPIServer(t)
	s.handlers["/api/v1"] = `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"pods","singularName":"pod","namespaced":true,"kind":"Pod","verbs":["get","list","watch"],"shortNames":["po"]},{"name":"secrets","singularName":"secret","namespaced":true,"kind":"Secret","verbs":["get","list"]},{"name":"nodes","singularName":"node","namespaced":false,"kind":"Node","verbs":["get","list"]}]}`
	s.forbidden["/api/v1/nodes"] = true
	item := func(kind, name string) string {
		extra := ""
		if kind == "Secret" {
			extra = `,"type":"Opaque","data":{"password":"aHVudGVyMg=="}`
		}
		return fmt.Sprintf(`{"kind":"%s","apiVersion":"v1","metadata":{"name":"%s","namespace":"ns-a","creationTimestamp":"2026-01-02T03:04:05Z"}%s}`, kind, name, extra)
	}
	names := map[string][]string{"pods": {"p1", "p2"}, "secrets": {"s1"}}
	kinds := map[string]string{"pods": "Pod", "secrets": "Secret"}
	s.dyn = func(r *http.Request) (string, bool) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // api v1 namespaces ns-a pods [name]
		if len(parts) < 5 || parts[2] != "namespaces" {
			return "", false
		}
		ns, res := parts[3], parts[4]
		all := names[res]
		if ns != "ns-a" {
			all = nil
		}
		if len(parts) == 6 { // a get
			for _, n := range all {
				if n == parts[5] {
					return item(kinds[res], n), true
				}
			}
			return "", false
		}
		limit := len(all)
		if l := r.URL.Query().Get("limit"); l != "" {
			if n, err := strconv.Atoi(l); err == nil && n < limit {
				limit = n
			}
		}
		shown := all[:limit]
		accept := r.Header.Get("Accept")
		switch {
		case strings.Contains(accept, "as=Table"):
			var rows []string
			for _, n := range shown {
				rows = append(rows, fmt.Sprintf(`{"cells":["%s","1/1","Running"],"object":{"metadata":{"name":"%s","namespace":"ns-a"}}}`, n, n))
			}
			return fmt.Sprintf(`%s[%s],"metadata":{"remainingItemCount":%d}}`, tableHead, strings.Join(rows, ","), len(all)-limit), true
		default:
			var items []string
			for _, n := range shown {
				items = append(items, item(kinds[res], n))
			}
			return `{"items":[` + strings.Join(items, ",") + `]}`, true
		}
	}
	return s
}

func TestResourceReaderContract(t *testing.T) {
	portstest.RunResourceReaderContract(t, func(t *testing.T) portstest.ResourceFixture {
		s := contractServer(t)
		return portstest.ResourceFixture{
			Reader: s.client(t), Scope: ports.Scope{Context: "ctx", Namespaces: []string{"ns-a", "ns-b"}},
			Kind: "pods", Secrets: "secrets", Forbidden: "nodes",
		}
	})
}
