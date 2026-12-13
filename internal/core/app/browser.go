package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// Browser implements ports.ResourceBrowser over a ResourceReader
// (docs/plan/M28-resource-browser.md): it resolves kinds, reads lists and
// objects, follows links, builds the dependency tree, counts the pulse and
// runs the configuration report. It reads; it never writes.
type Browser struct {
	Reader ports.ResourceReader
	Scopes ScopeFunc
	// HideKinds are words naming kinds that never appear in the picker or
	// the tree.
	HideKinds []string
	// MaxRows bounds one list (default 2000).
	MaxRows int
	// Lint is the report's configuration.
	Lint domain.LintConfig
	// Relations are the links configured for kinds the core table does not
	// know (browse.yaml relations).
	Relations []domain.ConfiguredRelation
}

const (
	defaultListRows = 2000
	// treeDepth is how far the dependency tree goes from the object, up and
	// down; treeMaxNodes bounds its size.
	treeDepth    = 4
	treeMaxNodes = 200
)

func (b *Browser) rows(o ports.ListOptions) ports.ListOptions {
	if o.MaxRows <= 0 {
		o.MaxRows = b.MaxRows
	}
	if o.MaxRows <= 0 {
		o.MaxRows = defaultListRows
	}
	return o
}

// Kinds implements ports.ResourceBrowser.
func (b *Browser) Kinds(ctx context.Context, env domain.Env) ([]domain.ResourceKind, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return nil, err
	}
	return b.kinds(ctx, scope)
}

func (b *Browser) kinds(ctx context.Context, scope ports.Scope) ([]domain.ResourceKind, error) {
	all, err := b.Reader.Kinds(ctx, scope)
	if err != nil {
		return nil, err
	}
	if len(b.HideKinds) == 0 {
		return all, nil
	}
	return slices.DeleteFunc(all, func(k domain.ResourceKind) bool {
		for _, w := range b.HideKinds {
			if k.Is(w) {
				return true
			}
		}
		return false
	}), nil
}

// kindFor resolves a word among the kinds of a scope.
func (b *Browser) kindFor(ctx context.Context, scope ports.Scope, word string) (domain.ResourceKind, error) {
	kinds, err := b.kinds(ctx, scope)
	if err != nil {
		return domain.ResourceKind{}, err
	}
	k, ok := domain.ResolveKind(kinds, word)
	if !ok {
		return domain.ResourceKind{}, fmt.Errorf("no kind %q: %w", word, domain.ErrNotFound)
	}
	return k, nil
}

// List implements ports.ResourceBrowser.
func (b *Browser) List(ctx context.Context, env domain.Env, kind domain.ResourceKind, opt ports.ListOptions) (domain.ResourceTable, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return domain.ResourceTable{}, err
	}
	tbl, err := b.Reader.List(ctx, scope, kind, b.rows(opt))
	if err != nil {
		return tbl, err
	}
	if kind.Kind == "Event" {
		domain.SortEventRows(tbl)
	}
	return tbl, nil
}

// Open implements ports.ResourceBrowser. An object that cannot be read is an
// error; what comes with it (children, events) is best effort: a missing
// permission there leaves the section out and says why.
func (b *Browser) Open(ctx context.Context, env domain.Env, ref domain.ObjectRef) (domain.ObjectView, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return domain.ObjectView{}, err
	}
	obj, err := b.Reader.Get(ctx, scope, ref)
	if err != nil {
		return domain.ObjectView{}, err
	}
	v := domain.ObjectView{Object: obj, Relations: domain.RelationsWith(obj, b.Relations)}
	v.Children = b.children(ctx, scope, obj.Ref)
	v.Events, v.EventsErr = b.events(ctx, scope, obj)
	if obj.Kind == "RoleBinding" || obj.Kind == "ClusterRoleBinding" {
		v.RoleRules, v.RoleErr = b.roleRules(ctx, scope, obj)
	}
	return v, nil
}

// roleRules reads the role a binding grants and writes its rules in words.
func (b *Browser) roleRules(ctx context.Context, scope ports.Scope, binding domain.Object) ([]string, error) {
	ref := domain.FieldMap(binding.Fields, "roleRef")
	word, ns := "clusterroles", ""
	if domain.FieldString(ref, "kind") == "Role" {
		word, ns = "roles", binding.Ref.Namespace
	}
	k, err := b.kindFor(ctx, scope, word+".rbac.authorization.k8s.io")
	if err != nil {
		return nil, err
	}
	role, err := b.Reader.Get(ctx, scope, domain.ObjectRef{Kind: k, Namespace: ns, Name: domain.FieldString(ref, "name")})
	if err != nil {
		return nil, err
	}
	return domain.RuleLines(domain.FieldList(role.Fields, "rules")), nil
}

// children finds the objects that name ref as their owner, by reading the
// metadata of the kinds that are commonly owned.
func (b *Browser) children(ctx context.Context, scope ports.Scope, ref domain.ObjectRef) []domain.ObjectRef {
	if !ref.Kind.Namespaced {
		return nil
	}
	kinds, err := b.kinds(ctx, scope)
	if err != nil {
		return nil
	}
	s := scope
	s.Namespaces = []string{ref.Namespace}
	var out []domain.ObjectRef
	for _, word := range domain.OwnedKinds {
		k, ok := domain.ResolveKind(kinds, word)
		if !ok || (k.Group == ref.Kind.Group && k.Name == ref.Kind.Name) {
			continue
		}
		metas, err := b.Reader.Metadata(ctx, s, k)
		if err != nil {
			continue // no access to this kind: the section just lacks it
		}
		for _, m := range metas {
			if domain.OwnedBy(m, ref) {
				out = append(out, m.Ref)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// events reads the events about one object, newest first. A cluster-scoped
// object has none in the environment's namespaces.
func (b *Browser) events(ctx context.Context, scope ports.Scope, obj domain.Object) (domain.ResourceTable, error) {
	if !obj.Ref.Kind.Namespaced {
		return domain.ResourceTable{}, nil
	}
	k, err := b.kindFor(ctx, scope, "events")
	if err != nil {
		return domain.ResourceTable{}, err
	}
	s := scope
	s.Namespaces = []string{obj.Ref.Namespace}
	sel := "involvedObject.name=" + obj.Ref.Name + ",involvedObject.kind=" + obj.Kind
	tbl, err := b.Reader.List(ctx, s, k, ports.ListOptions{MaxRows: 100, Field: sel})
	if err != nil {
		return domain.ResourceTable{}, err
	}
	domain.SortEventRows(tbl)
	return tbl, nil
}

// Resolve implements ports.ResourceBrowser.
func (b *Browser) Resolve(ctx context.Context, env domain.Env, from domain.ObjectRef, rel domain.Relation) (domain.Target, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return domain.Target{}, err
	}
	k, err := b.kindFor(ctx, scope, rel.Kind)
	if err != nil {
		return domain.Target{}, err
	}
	if rel.Name != "" {
		ns := ""
		if k.Namespaced {
			ns = rel.Namespace
			if ns == "" {
				ns = from.Namespace
			}
		}
		return domain.Target{Ref: domain.ObjectRef{Kind: k, Namespace: ns, Name: rel.Name}}, nil
	}
	t := domain.Target{List: true, Kind: k, Selector: rel.Selector, OnNode: rel.OnNode}
	switch {
	case rel.OnNode != "":
		t.Title = k.Name + " on " + rel.OnNode
	default:
		t.Title = k.Name + " of " + from.Name
	}
	return t, nil
}

// ListTarget reads the list a Target stands for: the objects a selector
// selects, or the pods of a node (the list is read wide: the node is a
// secondary column, and pods of other nodes are dropped).
func (b *Browser) ListTarget(ctx context.Context, env domain.Env, t domain.Target) (domain.ResourceTable, error) {
	opt := ports.ListOptions{Selector: t.Selector, Wide: t.OnNode != ""}
	tbl, err := b.List(ctx, env, t.Kind, opt)
	if err != nil || t.OnNode == "" {
		return tbl, err
	}
	col := tbl.Column("Node")
	if col < 0 {
		return tbl, nil
	}
	out := tbl
	out.Rows = nil
	for _, r := range tbl.Rows {
		if col < len(r.Cells) && r.Cells[col] == t.OnNode {
			out.Rows = append(out.Rows, r)
		}
	}
	out.Total = len(out.Rows)
	return out, nil
}

// Pulse implements ports.ResourceBrowser. A kind that cannot be read is
// said, with its error, in the part it concerns; the others are counted.
func (b *Browser) Pulse(ctx context.Context, env domain.Env) (domain.Pulse, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return domain.Pulse{}, err
	}
	var p domain.Pulse
	if k, err := b.kindFor(ctx, scope, "events"); err != nil {
		p.EventsErr = err
	} else if tbl, err := b.Reader.List(ctx, scope, k, b.rows(ports.ListOptions{})); err != nil {
		p.EventsErr = err
	} else {
		p.Warnings, p.Top = domain.TopReasons(tbl, 3)
	}
	p.PVCs = b.count(ctx, scope, "persistentvolumeclaims")
	p.Nodes = b.count(ctx, scope, "nodes")
	return p, nil
}

func (b *Browser) count(ctx context.Context, scope ports.Scope, word string) domain.HealthCount {
	k, err := b.kindFor(ctx, scope, word)
	if err != nil {
		return domain.HealthCount{Err: err}
	}
	tbl, err := b.Reader.List(ctx, scope, k, b.rows(ports.ListOptions{}))
	if err != nil {
		return domain.HealthCount{Err: err}
	}
	return domain.CountTable(tbl)
}

// reportKinds are the kinds the report reads; a field says what its rules
// need.
var reportKinds = []struct {
	word string
	set  func(*domain.LintInput, []domain.Object)
}{
	{"pods", func(in *domain.LintInput, o []domain.Object) { in.Pods = o }},
	{"deployments.apps", func(in *domain.LintInput, o []domain.Object) { in.Workloads = append(in.Workloads, o...) }},
	{"statefulsets.apps", func(in *domain.LintInput, o []domain.Object) { in.Workloads = append(in.Workloads, o...) }},
	{"daemonsets.apps", func(in *domain.LintInput, o []domain.Object) { in.Workloads = append(in.Workloads, o...) }},
	{"jobs.batch", func(in *domain.LintInput, o []domain.Object) { in.Workloads = append(in.Workloads, o...) }},
	{"cronjobs.batch", func(in *domain.LintInput, o []domain.Object) { in.Workloads = append(in.Workloads, o...) }},
	{"services", func(in *domain.LintInput, o []domain.Object) { in.Services = o }},
	{"endpoints", func(in *domain.LintInput, o []domain.Object) { in.Endpoints = o }},
	{"ingresses.networking.k8s.io", func(in *domain.LintInput, o []domain.Object) { in.Ingresses = o }},
	{"persistentvolumeclaims", func(in *domain.LintInput, o []domain.Object) { in.PVCs = o }},
	{"configmaps", func(in *domain.LintInput, o []domain.Object) { in.ConfigMaps = o }},
	{"secrets", func(in *domain.LintInput, o []domain.Object) { in.Secrets = o }},
}

// Report implements ports.ResourceBrowser. It reads the kinds the rules
// need; one that cannot be read is listed as unread and its rules do not
// run. It fails only when nothing at all could be read.
func (b *Browser) Report(ctx context.Context, env domain.Env) (domain.Report, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return domain.Report{}, err
	}
	kinds, err := b.kinds(ctx, scope)
	if err != nil {
		return domain.Report{}, err
	}
	in := domain.LintInput{Unread: map[string]error{}}
	read := 0
	for _, rk := range reportKinds {
		k, ok := domain.ResolveKind(kinds, rk.word)
		if !ok {
			continue // the cluster does not serve it (or it is hidden)
		}
		objs, err := b.Reader.Objects(ctx, scope, k, b.rows(ports.ListOptions{}).MaxRows)
		if err != nil {
			in.Unread[k.Qualified()] = err
			continue
		}
		read++
		if objs == nil {
			objs = []domain.Object{}
		}
		rk.set(&in, objs)
	}
	if read == 0 {
		var first error
		for _, e := range in.Unread {
			first = e
			break
		}
		if first == nil {
			first = errors.New("no kind to read")
		}
		return domain.Report{}, first
	}
	return domain.Lint(in, b.Lint), nil
}

// Tree implements ports.ResourceBrowser: the dependency tree of an object.
func (b *Browser) Tree(ctx context.Context, env domain.Env, ref domain.ObjectRef) (domain.TreeNode, error) {
	scope, err := b.Scopes(ctx, env)
	if err != nil {
		return domain.TreeNode{}, err
	}
	obj, err := b.Reader.Get(ctx, scope, ref)
	if err != nil {
		return domain.TreeNode{}, err
	}
	tb := &treeBuilder{b: b, ctx: ctx, scope: scope, metas: map[string][]domain.ObjectMeta{}}
	if kinds, err := b.kinds(ctx, scope); err == nil {
		tb.kinds = kinds
	}
	tb.loadPods(ref)
	return tb.build(obj), nil
}
