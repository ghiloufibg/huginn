package app

import (
	"context"
	"sort"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// treeBuilder builds the dependency tree of one object. It reads each kind
// at most once: metadata lists for owners and labels, one wide list of pods
// for their health and node.
type treeBuilder struct {
	b     *Browser
	ctx   context.Context
	scope ports.Scope
	kinds []domain.ResourceKind

	metas     map[string][]domain.ObjectMeta // by kind and namespace
	podHealth map[string]domain.Health       // "namespace/name"
	podNode   map[string]string
	nodes     int
}

func (t *treeBuilder) kind(word string) (domain.ResourceKind, bool) {
	return domain.ResolveKind(t.kinds, word)
}

// nsScope narrows the scope to one namespace (all of it for a cluster kind).
func (t *treeBuilder) nsScope(ns string) ports.Scope {
	s := t.scope
	if ns != "" {
		s.Namespaces = []string{ns}
	}
	return s
}

// loadPods reads the pods once, wide: their health and the node of each.
func (t *treeBuilder) loadPods(ref domain.ObjectRef) {
	t.podHealth, t.podNode = map[string]domain.Health{}, map[string]string{}
	k, ok := t.kind("pods")
	if !ok {
		return
	}
	tbl, err := t.b.Reader.List(t.ctx, t.nsScope(ref.Namespace), k, ports.ListOptions{MaxRows: 5000, Wide: true})
	if err != nil {
		return
	}
	node := tbl.Column("Node")
	for _, r := range tbl.Rows {
		id := r.Ref.Namespace + "/" + r.Ref.Name
		t.podHealth[id] = tbl.RowHealth(r)
		if node >= 0 && node < len(r.Cells) && r.Cells[node] != "<none>" {
			t.podNode[id] = r.Cells[node]
		}
	}
}

// metadata returns the metadata of a kind in a namespace, read once; a kind
// that cannot be read or does not exist has none.
func (t *treeBuilder) metadata(word, ns string) []domain.ObjectMeta {
	key := word + "|" + ns
	if m, ok := t.metas[key]; ok {
		return m
	}
	var out []domain.ObjectMeta
	if k, ok := t.kind(word); ok {
		if m, err := t.b.Reader.Metadata(t.ctx, t.nsScope(ns), k); err == nil {
			out = m
		}
	}
	t.metas[key] = out
	return out
}

// healthOf says how an object is, from what is known without another read.
func (t *treeBuilder) healthOf(ref domain.ObjectRef, obj *domain.Object) domain.Health {
	if ref.Kind.Kind == "Pod" {
		return t.podHealth[ref.Namespace+"/"+ref.Name]
	}
	if obj == nil {
		return domain.HealthUnknown
	}
	switch obj.Kind {
	case "Deployment", "StatefulSet", "ReplicaSet":
		want := int64(1)
		if domain.Field(obj.Fields, "spec", "replicas") != nil {
			want = domain.FieldInt(obj.Fields, "spec", "replicas")
		}
		ready := domain.FieldInt(obj.Fields, "status", "readyReplicas")
		switch {
		case want == 0:
			return domain.HealthUnknown
		case ready >= want:
			return domain.HealthOK
		case ready == 0:
			return domain.HealthBad
		}
		return domain.HealthWarn
	}
	return domain.HealthUnknown
}

// build puts the object in its tree: what it owns and selects below it, its
// owners and what points at it above.
func (t *treeBuilder) build(obj domain.Object) domain.TreeNode {
	node := t.down(obj.Ref, &obj, treeDepth)
	node = t.mounts(node, obj)
	top, topObj := node, obj
	// Owners above, a few levels.
	for i := 0; i < treeDepth; i++ {
		owner, ok := controllerOf(topObj)
		if !ok {
			break
		}
		word := owner.Kind + "." + groupOf(owner.APIVersion)
		if groupOf(owner.APIVersion) == "" {
			word = owner.Kind
		}
		k, found := t.kind(word)
		if !found {
			break
		}
		ref := domain.ObjectRef{Kind: k, Namespace: topObj.Ref.Namespace, Name: owner.Name}
		parent := domain.TreeNode{Ref: ref, Via: "", Children: []domain.TreeNode{withVia(top, "owns")}}
		po, err := t.b.Reader.Get(t.ctx, t.scope, ref)
		if err != nil {
			parent.Note = "no access"
			top = parent
			break
		}
		parent.Health = t.healthOf(ref, &po)
		top, topObj = parent, po
	}
	return t.above(top, topObj, obj)
}

// above adds the services that select the pods of the top object, and the
// ingresses that lead to them. With several, the first carries the tree and
// the others are listed beside it.
func (t *treeBuilder) above(top domain.TreeNode, topObj, focus domain.Object) domain.TreeNode {
	ns := focus.Ref.Namespace
	if ns == "" {
		return top
	}
	var svcs []domain.Object
	switch focus.Kind {
	case "Ingress":
		return top
	case "Service":
		svcs = nil // the service is the focus: only ingresses above it
	default:
		labels := podLabels(topObj)
		if len(labels) == 0 {
			labels = podLabels(focus)
		}
		if len(labels) == 0 {
			break
		}
		if k, ok := t.kind("services"); ok {
			if all, err := t.b.Reader.Objects(t.ctx, t.nsScope(ns), k, 1000); err == nil {
				for _, s := range all {
					sel := domain.FieldStrings(s.Fields, "spec", "selector")
					if len(sel) > 0 && subset(sel, labels) {
						svcs = append(svcs, s)
					}
				}
			}
		}
	}
	var roots []domain.TreeNode
	if focus.Kind == "Service" {
		roots = t.withIngresses(top, focus)
	}
	for i, s := range svcs {
		n := domain.TreeNode{Ref: s.Ref, Via: ""}
		if i == 0 {
			n.Children = []domain.TreeNode{withVia(top, "selects")}
			roots = append(roots, t.withIngresses(n, s)...)
		} else {
			n.Note = "also selects"
			roots = append(roots, n)
		}
	}
	switch len(roots) {
	case 0:
		return top
	case 1:
		return roots[0]
	}
	return domain.TreeNode{Children: roots} // a virtual root: several tops
}

// withIngresses wraps a node in the ingresses that lead to its service.
func (t *treeBuilder) withIngresses(n domain.TreeNode, svc domain.Object) []domain.TreeNode {
	k, ok := t.kind("ingresses.networking.k8s.io")
	if !ok {
		return []domain.TreeNode{n}
	}
	all, err := t.b.Reader.Objects(t.ctx, t.nsScope(svc.Ref.Namespace), k, 1000)
	if err != nil {
		return []domain.TreeNode{n}
	}
	var out []domain.TreeNode
	for _, ing := range all {
		for _, r := range domain.Relations(ing) {
			if r.Kind == "services" && r.Name == svc.Ref.Name {
				out = append(out, domain.TreeNode{Ref: ing.Ref, Children: []domain.TreeNode{withVia(n, "routes to")}})
				break
			}
		}
	}
	if len(out) == 0 {
		return []domain.TreeNode{n}
	}
	return out
}

func withVia(n domain.TreeNode, via string) domain.TreeNode {
	n.Via = via
	return n
}

// down builds the subtree of an object: what it owns, what it selects.
func (t *treeBuilder) down(ref domain.ObjectRef, obj *domain.Object, depth int) domain.TreeNode {
	n := domain.TreeNode{Ref: ref, Health: t.healthOf(ref, obj)}
	t.nodes++
	if depth == 0 {
		return n
	}
	add := func(c domain.TreeNode, via string) {
		if t.nodes >= treeMaxNodes {
			n.Note = "more"
			return
		}
		n.Children = append(n.Children, withVia(c, via))
	}
	// Owned objects: the kinds that point at this one as their owner.
	for _, word := range domain.OwnedKinds {
		k, ok := t.kind(word)
		if !ok || (k.Group == ref.Kind.Group && k.Name == ref.Kind.Name) {
			continue
		}
		for _, m := range t.metadata(word, ref.Namespace) {
			if domain.OwnedBy(m, ref) {
				add(t.down(m.Ref, nil, depth-1), "owns")
			}
		}
	}
	// Selected pods (a service), pods on a node, and what an ingress routes to.
	if obj != nil {
		switch obj.Kind {
		case "Service":
			sel := domain.FieldStrings(obj.Fields, "spec", "selector")
			for _, c := range t.selected(ref.Namespace, sel, depth-1) {
				add(c, "selects")
			}
		case "Ingress":
			for _, r := range domain.Relations(*obj) {
				if r.Kind != "services" {
					continue
				}
				k, ok := t.kind("services")
				if !ok {
					continue
				}
				sref := domain.ObjectRef{Kind: k, Namespace: ref.Namespace, Name: r.Name}
				so, err := t.b.Reader.Get(t.ctx, t.scope, sref)
				if err != nil {
					add(domain.TreeNode{Ref: sref, Note: "no access"}, "routes to")
					continue
				}
				add(t.down(sref, &so, depth-1), "routes to")
			}
		case "Node":
			var ids []string
			for id, node := range t.podNode {
				if node == ref.Name {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			if k, ok := t.kind("pods"); ok {
				for _, id := range ids {
					ns, name := splitID(id)
					add(domain.TreeNode{Ref: domain.ObjectRef{Kind: k, Namespace: ns, Name: name}, Health: t.podHealth[id]}, "runs")
				}
			}
		}
	}
	// A pod runs on a node.
	if ref.Kind.Kind == "Pod" {
		if node := t.podNode[ref.Namespace+"/"+ref.Name]; node != "" {
			if k, ok := t.kind("nodes"); ok {
				n.Children = append(n.Children, domain.TreeNode{Ref: domain.ObjectRef{Kind: k, Name: node}, Via: "runs on"})
			}
		}
	}
	return n
}

// mounts adds what the focus object uses: its config maps, secrets, claims
// and service account, as leaves.
func (t *treeBuilder) mounts(n domain.TreeNode, obj domain.Object) domain.TreeNode {
	var rels []domain.Relation
	if obj.Kind == "Pod" {
		rels = domain.Relations(obj)
	} else if spec := podSpecOf(obj); spec != nil {
		rels = domain.Relations(domain.Object{Ref: domain.ObjectRef{Kind: domain.ResourceKind{Kind: "Pod"}}, Kind: "Pod", Fields: map[string]any{"spec": spec}})
	}
	for _, r := range rels {
		switch r.Kind {
		case "configmaps", "secrets", "persistentvolumeclaims", "serviceaccounts":
			if k, ok := t.kind(r.Kind); ok {
				n.Children = append(n.Children, domain.TreeNode{
					Ref: domain.ObjectRef{Kind: k, Namespace: obj.Ref.Namespace, Name: r.Name}, Via: "uses",
				})
			}
		}
	}
	return n
}

func podSpecOf(o domain.Object) map[string]any {
	switch o.Kind {
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job":
		return domain.FieldMap(o.Fields, "spec", "template", "spec")
	case "CronJob":
		return domain.FieldMap(o.Fields, "spec", "jobTemplate", "spec", "template", "spec")
	}
	return nil
}

// podLabels are the labels of the pods an object makes: its template's, or
// its own when it is a pod.
func podLabels(o domain.Object) map[string]string {
	if o.Kind == "Pod" {
		return o.Labels
	}
	if l := domain.FieldStrings(o.Fields, "spec", "template", "metadata", "labels"); len(l) > 0 {
		return l
	}
	return domain.FieldStrings(o.Fields, "spec", "jobTemplate", "spec", "template", "metadata", "labels")
}

func controllerOf(o domain.Object) (domain.OwnerRef, bool) {
	for _, ow := range o.Owners {
		if ow.Controller {
			return ow, true
		}
	}
	if len(o.Owners) > 0 {
		return o.Owners[0], true
	}
	return domain.OwnerRef{}, false
}

func groupOf(apiVersion string) string {
	for i := 0; i < len(apiVersion); i++ {
		if apiVersion[i] == '/' {
			return apiVersion[:i]
		}
	}
	return ""
}

func subset(sel, labels map[string]string) bool {
	for k, v := range sel {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func splitID(id string) (ns, name string) {
	for i := 0; i < len(id); i++ {
		if id[i] == '/' {
			return id[:i], id[i+1:]
		}
	}
	return "", id
}

// selected builds what a service selects: its pods grouped under the
// workload that makes them, as the owners say (service → deployment →
// replica set → pods). A pod no controller owns hangs from the service.
func (t *treeBuilder) selected(ns string, sel map[string]string, depth int) []domain.TreeNode {
	if len(sel) == 0 {
		return nil
	}
	var pods []domain.ObjectMeta
	for _, m := range t.metadata("pods", ns) {
		if subset(sel, m.Labels) {
			pods = append(pods, m)
		}
	}
	replicaSets := map[string]domain.ObjectMeta{}
	for _, rs := range t.metadata("replicasets.apps", ns) {
		replicaSets[rs.Ref.Name] = rs
	}
	type chain struct{ top, mid *domain.OwnerRef }
	chainOf := func(p domain.ObjectMeta) chain {
		o, ok := controllerOfMeta(p.Owners)
		if !ok {
			return chain{}
		}
		if o.Kind == "ReplicaSet" {
			if rs, found := replicaSets[o.Name]; found {
				if top, has := controllerOfMeta(rs.Owners); has {
					return chain{top: &top, mid: &o}
				}
			}
			return chain{top: &o} // a replica set no deployment owns
		}
		return chain{top: &o}
	}
	// Nodes are built as pointers so that a late child never lands in a copy.
	type pnode struct {
		node domain.TreeNode
		kids []*pnode
	}
	var toTree func(p *pnode) domain.TreeNode
	toTree = func(p *pnode) domain.TreeNode {
		n := p.node
		for _, k := range p.kids {
			n.Children = append(n.Children, toTree(k))
		}
		return n
	}
	refOf := func(o domain.OwnerRef) domain.ObjectRef {
		ref := domain.ObjectRef{Namespace: ns, Name: o.Name}
		if k, ok := t.kind(ownerWordOf(o)); ok {
			ref.Kind = k
		} else {
			ref.Kind = domain.ResourceKind{Kind: o.Kind}
		}
		return ref
	}
	var loose []*pnode
	tops, mids := map[string]*pnode{}, map[string]*pnode{}
	var topOrder []string
	podNode := func(p domain.ObjectMeta) *pnode {
		return &pnode{node: domain.TreeNode{Ref: p.Ref, Health: t.podHealth[p.Ref.Namespace+"/"+p.Ref.Name], Via: "owns"}}
	}
	for _, p := range pods {
		c := chainOf(p)
		if c.top == nil {
			loose = append(loose, podNode(p))
			continue
		}
		key := c.top.Kind + "/" + c.top.Name
		top := tops[key]
		if top == nil {
			ref := refOf(*c.top)
			top = &pnode{node: domain.TreeNode{Ref: ref}}
			if obj, err := t.b.Reader.Get(t.ctx, t.scope, ref); err == nil {
				top.node.Health = t.healthOf(ref, &obj)
			}
			tops[key] = top
			topOrder = append(topOrder, key)
			t.nodes++
		}
		if c.mid == nil {
			top.kids = append(top.kids, podNode(p))
			continue
		}
		mkey := key + "/" + c.mid.Name
		mid := mids[mkey]
		if mid == nil {
			mid = &pnode{node: domain.TreeNode{Ref: refOf(*c.mid), Via: "owns"}}
			top.kids = append(top.kids, mid)
			mids[mkey] = mid
			t.nodes++
		}
		mid.kids = append(mid.kids, podNode(p))
	}
	var out []domain.TreeNode
	sort.Strings(topOrder)
	for _, k := range topOrder {
		out = append(out, toTree(tops[k]))
	}
	for _, l := range loose {
		out = append(out, toTree(l))
	}
	_ = depth
	return out
}

// controllerOfMeta is the controller among owner references, else the first.
func controllerOfMeta(owners []domain.OwnerRef) (domain.OwnerRef, bool) {
	for _, o := range owners {
		if o.Controller {
			return o, true
		}
	}
	if len(owners) > 0 {
		return owners[0], true
	}
	return domain.OwnerRef{}, false
}

func ownerWordOf(o domain.OwnerRef) string {
	if g := groupOf(o.APIVersion); g != "" {
		return o.Kind + "." + g
	}
	return o.Kind
}
