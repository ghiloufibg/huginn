package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// Transport is the part of the API Huginn's generic reader uses: GET
// requests by path, and discovery. It has no way to send anything else, so
// the reader cannot change a cluster (the test of the verbs checks the
// requests a real server receives).
type Transport interface {
	// Get returns the body of GET path?query with the Accept header.
	Get(ctx context.Context, path string, query url.Values, accept string) ([]byte, error)
	// Discover lists the resources the server serves, preferred versions.
	Discover(ctx context.Context) ([]*metav1.APIResourceList, error)
}

const (
	acceptTable    = "application/json;as=Table;g=meta.k8s.io;v=v1,application/json"
	acceptMetadata = "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1,application/json"
	acceptJSON     = "application/json"

	// defaultMaxRows bounds one list when the caller gives no bound.
	defaultMaxRows = 2000
	// kindsTTL is how long the kinds of a context are kept: discovery is a
	// handful of requests, the answer changes when a CRD is installed.
	kindsTTL = 5 * time.Minute
	// metadataMax bounds a metadata list (relations and the tree read it).
	metadataMax = 5000
)

// restTransport is the Transport of a kubeconfig context.
type restTransport struct {
	rc   *rest.RESTClient
	disc discovery.DiscoveryInterface
}

// newRESTTransport builds the transport of a configuration. Both clients
// share the configuration's authentication.
func newRESTTransport(cfg *rest.Config) (*restTransport, error) {
	c := rest.CopyConfig(cfg)
	c.GroupVersion = &schema.GroupVersion{Version: "v1"}
	c.NegotiatedSerializer = scheme.Codecs.WithoutConversion()
	rc, err := rest.RESTClientFor(c)
	if err != nil {
		return nil, err
	}
	d, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &restTransport{rc: rc, disc: d}, nil
}

func (t *restTransport) Get(ctx context.Context, path string, query url.Values, accept string) ([]byte, error) {
	req := t.rc.Get().AbsPath(path).SetHeader("Accept", accept)
	for k, vs := range query {
		for _, v := range vs {
			req = req.Param(k, v)
		}
	}
	// Do, then Error: DoRaw keeps a generic message, while Error reads the
	// API's own Status (which names the resource and the missing permission).
	res := req.Do(ctx)
	if err := res.Error(); err != nil {
		return nil, err
	}
	return res.Raw()
}

func (t *restTransport) Discover(ctx context.Context) ([]*metav1.APIResourceList, error) {
	type result struct {
		lists []*metav1.APIResourceList
		err   error
	}
	done := make(chan result, 1)
	go func() { // discovery does not take a context
		_, lists, err := t.disc.ServerGroupsAndResources()
		done <- result{lists, err}
	}()
	select {
	case r := <-done:
		// A group that does not answer (a broken aggregated API) is a partial
		// error: the groups that did answer are used.
		if r.err != nil && len(r.lists) == 0 {
			return nil, r.err
		}
		return r.lists, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// resourceReader implements ports.ResourceReader over a Transport per
// kube context.
type resourceReader struct {
	new func(context string) (Transport, error)
	log *slog.Logger
	now func() time.Time

	mu    sync.Mutex
	trans map[string]Transport
	kinds map[string]cachedKinds
}

type cachedKinds struct {
	at    time.Time
	kinds []domain.ResourceKind
}

func (c *Client) reader() *resourceReader {
	c.rdOnce.Do(func() {
		newT := c.opts.NewTransport
		if newT == nil {
			newT = func(context string) (Transport, error) {
				cfg, name, err := restConfig(context, c.opts.UserAgent)
				if err != nil {
					return nil, err
				}
				var t *restTransport
				err = quietPlugin(cfg, c.opts.Log, func() (err error) {
					t, err = newRESTTransport(cfg)
					return err
				})
				if err != nil {
					return nil, domain.KindError(domain.ErrConfig, fmt.Sprintf("kube context %s: %v", name, err))
				}
				return t, nil
			}
		}
		c.rd = &resourceReader{new: newT, log: c.opts.Log, now: time.Now, trans: map[string]Transport{}, kinds: map[string]cachedKinds{}}
	})
	return c.rd
}

// Kinds implements ports.ResourceReader.
func (c *Client) Kinds(ctx context.Context, scope ports.Scope) ([]domain.ResourceKind, error) {
	return c.reader().Kinds(ctx, scope)
}

// List implements ports.ResourceReader.
func (c *Client) List(ctx context.Context, scope ports.Scope, kind domain.ResourceKind, opt ports.ListOptions) (domain.ResourceTable, error) {
	return c.reader().List(ctx, scope, kind, opt)
}

// Metadata implements ports.ResourceReader.
func (c *Client) Metadata(ctx context.Context, scope ports.Scope, kind domain.ResourceKind) ([]domain.ObjectMeta, error) {
	return c.reader().Metadata(ctx, scope, kind)
}

// Get implements ports.ResourceReader.
func (c *Client) Get(ctx context.Context, scope ports.Scope, ref domain.ObjectRef) (domain.Object, error) {
	return c.reader().Get(ctx, scope, ref)
}

func (r *resourceReader) transport(context string) (Transport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.trans[context]; ok {
		return t, nil
	}
	t, err := r.new(context)
	if err != nil {
		return nil, err
	}
	r.trans[context] = t
	return t, nil
}

func (r *resourceReader) Kinds(ctx context.Context, scope ports.Scope) ([]domain.ResourceKind, error) {
	r.mu.Lock()
	if c, ok := r.kinds[scope.Context]; ok && r.now().Sub(c.at) < kindsTTL {
		r.mu.Unlock()
		return slices.Clone(c.kinds), nil
	}
	r.mu.Unlock()
	t, err := r.transport(scope.Context)
	if err != nil {
		return nil, err
	}
	lists, err := t.Discover(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	kinds := kindsOf(lists)
	r.mu.Lock()
	r.kinds[scope.Context] = cachedKinds{at: r.now(), kinds: kinds}
	r.mu.Unlock()
	return slices.Clone(kinds), nil
}

// kindsOf turns discovery's lists into kinds: subresources ("pods/log") are
// left out, a kind is kept once (the first version listed is the preferred
// one), the result is sorted by qualified name.
func kindsOf(lists []*metav1.APIResourceList) []domain.ResourceKind {
	seen := map[string]bool{}
	var out []domain.ResourceKind
	for _, l := range lists {
		gv, err := schema.ParseGroupVersion(l.GroupVersion)
		if err != nil {
			continue
		}
		for _, res := range l.APIResources {
			if strings.Contains(res.Name, "/") {
				continue
			}
			group, version := gv.Group, gv.Version
			if res.Group != "" {
				group = res.Group
			}
			if res.Version != "" {
				version = res.Version
			}
			k := domain.ResourceKind{
				Group: group, Version: version, Name: res.Name, Singular: res.SingularName, Kind: res.Kind,
				ShortNames: res.ShortNames, Namespaced: res.Namespaced, Verbs: res.Verbs,
			}
			if k.Singular == "" {
				k.Singular = strings.ToLower(k.Kind)
			}
			if seen[k.Qualified()] {
				continue
			}
			seen[k.Qualified()] = true
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Qualified() < out[j].Qualified() })
	return out
}

// collectionPath is the path of a kind's collection in a namespace ("" for
// a cluster-scoped kind or the whole kind).
func collectionPath(k domain.ResourceKind, namespace string) string {
	var b strings.Builder
	if k.Group == "" {
		b.WriteString("/api/" + k.Version)
	} else {
		b.WriteString("/apis/" + k.Group + "/" + k.Version)
	}
	if k.Namespaced && namespace != "" {
		b.WriteString("/namespaces/" + url.PathEscape(namespace))
	}
	b.WriteString("/" + k.Name)
	return b.String()
}

// namespacesOf is where a kind is read: its namespaces, or once for a
// cluster-scoped kind.
func namespacesOf(k domain.ResourceKind, scope ports.Scope) []string {
	if !k.Namespaced {
		return []string{""}
	}
	return scope.Namespaces
}

func (r *resourceReader) List(ctx context.Context, scope ports.Scope, kind domain.ResourceKind, opt ports.ListOptions) (domain.ResourceTable, error) {
	t, err := r.transport(scope.Context)
	if err != nil {
		return domain.ResourceTable{}, err
	}
	max := opt.MaxRows
	if max <= 0 {
		max = defaultMaxRows
	}
	namespaces := namespacesOf(kind, scope)
	out := domain.ResourceTable{Kind: kind}
	var first error
	for _, ns := range namespaces {
		tbl, total, err := listTable(ctx, t, kind, ns, opt, max, r.now())
		if err != nil {
			err = mapErr(err)
			if first == nil {
				first = err
			}
			if out.Errs == nil {
				out.Errs = map[string]error{}
			}
			out.Errs[ns] = err
			continue
		}
		if out.Columns == nil {
			out.Columns = tbl.Columns
		}
		out.Rows = append(out.Rows, tbl.Rows...)
		out.Total += total
	}
	if len(out.Errs) == len(namespaces) && first != nil {
		return domain.ResourceTable{Kind: kind, Errs: out.Errs}, first
	}
	if len(out.Rows) > max {
		out.Rows = out.Rows[:max]
	}
	if out.Total < len(out.Rows) {
		out.Total = len(out.Rows)
	}
	return out, nil
}

// tableJSON is the part of a meta.k8s.io Table Huginn reads.
type tableJSON struct {
	Kind              string `json:"kind"`
	ColumnDefinitions []struct {
		Name     string `json:"name"`
		Priority int    `json:"priority"`
	} `json:"columnDefinitions"`
	Rows []struct {
		Cells  []any `json:"cells"`
		Object struct {
			Metadata map[string]any `json:"metadata"`
		} `json:"object"`
	} `json:"rows"`
	Metadata struct {
		Continue           string `json:"continue"`
		RemainingItemCount *int64 `json:"remainingItemCount"`
	} `json:"metadata"`
	// Items is the body of a server that cannot print a Table: a plain list.
	Items []map[string]any `json:"items"`
}

// listTable reads one namespace of a kind. total is how many objects the
// server holds there when it said, else the rows read (plus one when it
// said there are more).
func listTable(ctx context.Context, t Transport, kind domain.ResourceKind, namespace string, opt ports.ListOptions, max int, now time.Time) (domain.ResourceTable, int, error) {
	q := url.Values{"limit": {strconv.Itoa(max)}}
	if sel := selectorParam(opt.Selector); sel != "" {
		q.Set("labelSelector", sel)
	}
	if opt.Field != "" {
		q.Set("fieldSelector", opt.Field)
	}
	body, err := t.Get(ctx, collectionPath(kind, namespace), q, acceptTable)
	if err != nil {
		return domain.ResourceTable{}, 0, err
	}
	var tj tableJSON
	if err := json.Unmarshal(body, &tj); err != nil {
		return domain.ResourceTable{}, 0, fmt.Errorf("reading the %s list: %w", kind.Name, err)
	}
	tbl := domain.ResourceTable{Kind: kind}
	if tj.Kind != "Table" {
		// A server (an aggregated API) that does not print: name and age only.
		// The columns a server prints for a kind with none of its own (seen on a
		// real 1.33 server: Name and Age).
		tbl.Columns = []string{"Name", "Age"}
		for _, it := range tj.Items {
			meta := domain.FieldMap(it, "metadata")
			age := "<unknown>"
			if created := domain.ParseTime(domain.FieldString(meta, "creationTimestamp")); !created.IsZero() {
				age = domain.FormatAge(now.Sub(created))
			}
			tbl.Rows = append(tbl.Rows, rowOf(kind, namespace, meta, []string{domain.FieldString(meta, "name"), age}))
		}
	} else {
		var shown []int
		for i, c := range tj.ColumnDefinitions {
			if c.Priority == 0 || opt.Wide { // wider columns are what `-o wide` adds
				tbl.Columns = append(tbl.Columns, c.Name)
				shown = append(shown, i)
			}
		}
		for _, row := range tj.Rows {
			cells := make([]string, 0, len(shown))
			for _, i := range shown {
				cells = append(cells, cellText(row.Cells, i))
			}
			meta := row.Object.Metadata
			if domain.FieldString(meta, "name") == "" && len(cells) > 0 {
				meta = map[string]any{"name": cells[0]}
			}
			tbl.Rows = append(tbl.Rows, rowOf(kind, namespace, meta, cells))
		}
	}
	total := len(tbl.Rows)
	switch {
	case tj.Metadata.RemainingItemCount != nil:
		total += int(*tj.Metadata.RemainingItemCount)
	case tj.Metadata.Continue != "":
		total++ // at least one more
	}
	return tbl, total, nil
}

func cellText(cells []any, i int) string {
	if i >= len(cells) {
		return ""
	}
	switch v := cells[i].(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	b, _ := json.Marshal(cells[i])
	return string(b)
}

func rowOf(kind domain.ResourceKind, namespace string, meta map[string]any, cells []string) domain.ResourceRow {
	ns := domain.FieldString(meta, "namespace")
	if ns == "" {
		ns = namespace
	}
	return domain.ResourceRow{
		Ref:     domain.ObjectRef{Kind: kind, Namespace: ns, Name: domain.FieldString(meta, "name")},
		Cells:   cells,
		Created: domain.ParseTime(domain.FieldString(meta, "creationTimestamp")),
		Labels:  domain.FieldStrings(meta, "labels"),
		Owners:  domain.OwnersOf(meta),
	}
}

func (r *resourceReader) Metadata(ctx context.Context, scope ports.Scope, kind domain.ResourceKind) ([]domain.ObjectMeta, error) {
	t, err := r.transport(scope.Context)
	if err != nil {
		return nil, err
	}
	var out []domain.ObjectMeta
	var first error
	failed := 0
	namespaces := namespacesOf(kind, scope)
	for _, ns := range namespaces {
		body, err := t.Get(ctx, collectionPath(kind, ns), url.Values{"limit": {strconv.Itoa(metadataMax)}}, acceptMetadata)
		if err != nil {
			failed++
			if first == nil {
				first = mapErr(err)
			}
			continue
		}
		var list struct {
			Items []struct {
				Metadata map[string]any `json:"metadata"`
			} `json:"items"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("reading the %s metadata: %w", kind.Name, err)
		}
		for _, it := range list.Items {
			row := rowOf(kind, ns, it.Metadata, nil)
			out = append(out, domain.ObjectMeta{Ref: row.Ref, Labels: row.Labels, Owners: row.Owners, Created: row.Created})
		}
	}
	if failed == len(namespaces) && first != nil {
		return nil, first
	}
	return out, nil
}

// Objects implements ports.ResourceReader.
func (c *Client) Objects(ctx context.Context, scope ports.Scope, kind domain.ResourceKind, max int) ([]domain.Object, error) {
	return c.reader().Objects(ctx, scope, kind, max)
}

func (r *resourceReader) Objects(ctx context.Context, scope ports.Scope, kind domain.ResourceKind, max int) ([]domain.Object, error) {
	t, err := r.transport(scope.Context)
	if err != nil {
		return nil, err
	}
	if max <= 0 {
		max = defaultMaxRows
	}
	var out []domain.Object
	var first error
	failed := 0
	namespaces := namespacesOf(kind, scope)
	for _, ns := range namespaces {
		body, err := t.Get(ctx, collectionPath(kind, ns), url.Values{"limit": {strconv.Itoa(max)}}, acceptJSON)
		if err != nil {
			failed++
			if first == nil {
				first = mapErr(err)
			}
			continue
		}
		var list struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("reading the %s list: %w", kind.Name, err)
		}
		for _, it := range list.Items {
			if _, ok := it["kind"]; !ok { // items of a list do not repeat them
				it["kind"], it["apiVersion"] = kind.Kind, kind.APIVersion()
			}
			if meta := domain.FieldMap(it, "metadata"); meta != nil && domain.FieldString(it, "metadata", "namespace") == "" && ns != "" {
				meta["namespace"] = ns
			}
			domain.StripSensitive(kind, it)
			out = append(out, domain.ObjectFromFields(kind, it))
		}
	}
	if failed == len(namespaces) && first != nil {
		return nil, first
	}
	return out, nil
}

func (r *resourceReader) Get(ctx context.Context, scope ports.Scope, ref domain.ObjectRef) (domain.Object, error) {
	t, err := r.transport(scope.Context)
	if err != nil {
		return domain.Object{}, err
	}
	body, err := t.Get(ctx, collectionPath(ref.Kind, ref.Namespace)+"/"+url.PathEscape(ref.Name), nil, acceptJSON)
	if err != nil {
		return domain.Object{}, mapErr(err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]any
	if err := dec.Decode(&fields); err != nil {
		return domain.Object{}, fmt.Errorf("reading %s: %w", ref, err)
	}
	// What must not be shown goes before the object leaves the adapter.
	domain.StripSensitive(ref.Kind, fields)
	return domain.ObjectFromFields(ref.Kind, fields), nil
}

// selectorParam writes a label selector the way the API reads it:
// "app=x,tier=y", keys sorted so the request is stable.
func selectorParam(sel map[string]string) string {
	keys := make([]string, 0, len(sel))
	for k := range sel {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + sel[k]
	}
	return strings.Join(parts, ",")
}
