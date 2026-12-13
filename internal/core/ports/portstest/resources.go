package portstest

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"testing"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// FakeResources is an in-memory ports.ResourceReader whose content tests set
// directly. A kind with a Table set is listed from it (filtered by the
// options); otherwise a table of names is made from its objects.
type FakeResources struct {
	mu sync.Mutex
	// KindList is what Kinds returns.
	KindList []domain.ResourceKind
	// Objs are the objects by qualified kind name.
	Objs map[string][]domain.Object
	// Tables override the table of a kind (by qualified name).
	Tables map[string]domain.ResourceTable
	// Errs fail every read of a kind (by qualified name).
	Errs map[string]error
	// Reads counts the calls, by method, for tests of caching and of what is
	// read.
	Reads map[string]int
	// Fields records the field selectors of List calls.
	Fields []string
}

// NewFakeResources returns an empty fake.
func NewFakeResources() *FakeResources {
	return &FakeResources{Objs: map[string][]domain.Object{}, Tables: map[string]domain.ResourceTable{}, Errs: map[string]error{}, Reads: map[string]int{}}
}

// Add stores objects of a kind and makes the kind known.
func (f *FakeResources) Add(k domain.ResourceKind, objs ...domain.Object) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.KindList, func(x domain.ResourceKind) bool { return x.Qualified() == k.Qualified() }) {
		if len(k.Verbs) == 0 {
			k.Verbs = []string{"get", "list", "watch"}
		}
		f.KindList = append(f.KindList, k)
	}
	f.Objs[k.Qualified()] = append(f.Objs[k.Qualified()], objs...)
}

func (f *FakeResources) read(method string, k domain.ResourceKind) error {
	f.Reads[method]++
	return f.Errs[k.Qualified()]
}

func inNamespaces(scope ports.Scope, k domain.ResourceKind, ns string) bool {
	return !k.Namespaced || ns == "" || len(scope.Namespaces) == 0 || slices.Contains(scope.Namespaces, ns)
}

// Kinds implements ports.ResourceReader.
func (f *FakeResources) Kinds(context.Context, ports.Scope) ([]domain.ResourceKind, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reads["Kinds"]++
	return slices.Clone(f.KindList), nil
}

func selects(sel, labels map[string]string) bool {
	for k, v := range sel {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// List implements ports.ResourceReader.
func (f *FakeResources) List(_ context.Context, scope ports.Scope, k domain.ResourceKind, opt ports.ListOptions) (domain.ResourceTable, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Fields = append(f.Fields, opt.Field)
	if err := f.read("List", k); err != nil {
		return domain.ResourceTable{}, err
	}
	var t domain.ResourceTable
	if tt, ok := f.Tables[k.Qualified()]; ok {
		t = tt
		t.Rows = nil
		for _, r := range tt.Rows {
			if inNamespaces(scope, k, r.Ref.Namespace) && selects(opt.Selector, r.Labels) {
				t.Rows = append(t.Rows, r)
			}
		}
	} else {
		t = domain.ResourceTable{Kind: k, Columns: []string{"Name"}}
		for _, o := range f.Objs[k.Qualified()] {
			if inNamespaces(scope, k, o.Ref.Namespace) && selects(opt.Selector, o.Labels) {
				t.Rows = append(t.Rows, domain.ResourceRow{Ref: o.Ref, Cells: []string{o.Ref.Name}, Labels: o.Labels, Owners: o.Owners, Created: o.Created})
			}
		}
	}
	t.Kind, t.Total = k, len(t.Rows)
	if opt.MaxRows > 0 && len(t.Rows) > opt.MaxRows {
		t.Rows = t.Rows[:opt.MaxRows]
	}
	return t, nil
}

// Metadata implements ports.ResourceReader.
func (f *FakeResources) Metadata(_ context.Context, scope ports.Scope, k domain.ResourceKind) ([]domain.ObjectMeta, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.read("Metadata", k); err != nil {
		return nil, err
	}
	var out []domain.ObjectMeta
	for _, o := range f.Objs[k.Qualified()] {
		if inNamespaces(scope, k, o.Ref.Namespace) {
			out = append(out, domain.ObjectMeta{Ref: o.Ref, Labels: o.Labels, Owners: o.Owners, Created: o.Created})
		}
	}
	return out, nil
}

// Objects implements ports.ResourceReader.
func (f *FakeResources) Objects(_ context.Context, scope ports.Scope, k domain.ResourceKind, _ int) ([]domain.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.read("Objects", k); err != nil {
		return nil, err
	}
	out := []domain.Object{}
	for _, o := range f.Objs[k.Qualified()] {
		if inNamespaces(scope, k, o.Ref.Namespace) {
			out = append(out, o)
		}
	}
	return out, nil
}

// Get implements ports.ResourceReader.
func (f *FakeResources) Get(_ context.Context, _ ports.Scope, ref domain.ObjectRef) (domain.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.read("Get", ref.Kind); err != nil {
		return domain.Object{}, err
	}
	for _, o := range f.Objs[ref.Kind.Qualified()] {
		if o.Ref.Name == ref.Name && o.Ref.Namespace == ref.Namespace {
			return o, nil
		}
	}
	return domain.Object{}, domain.KindError(domain.ErrNotFound, ref.Kind.Name+" "+ref.Name+" not found")
}

// ResourceFixture is what the contract needs from an implementation: a
// reader, the scope to read in, and words naming what the reader holds.
type ResourceFixture struct {
	Reader ports.ResourceReader
	Scope  ports.Scope
	// Kind is a namespaced kind with at least one object in Scope
	// (for example "pods").
	Kind string
	// Secrets, when set, is a kind of secrets with at least one object: the
	// contract checks that no value of it can be read.
	Secrets string
	// Forbidden, when set, is a kind the reader refuses to list.
	Forbidden string
}

// RunResourceReaderContract checks the behavior every ports.ResourceReader
// shares: kinds resolve, lists name their objects, an object read is the
// object listed, a missing object is domain.ErrNotFound, secrets show no
// value, and a refused kind is domain.ErrForbidden.
func RunResourceReaderContract(t *testing.T, newFixture func(t *testing.T) ResourceFixture) {
	ctx := context.Background()
	t.Run("kinds resolve", func(t *testing.T) {
		fx := newFixture(t)
		kinds, err := fx.Reader.Kinds(ctx, fx.Scope)
		if err != nil || len(kinds) == 0 {
			t.Fatalf("kinds: %v %v", len(kinds), err)
		}
		if _, ok := domain.ResolveKind(kinds, fx.Kind); !ok {
			t.Fatalf("%q does not resolve among %d kinds", fx.Kind, len(kinds))
		}
	})
	t.Run("a list names its objects and a get reads the same", func(t *testing.T) {
		fx := newFixture(t)
		kinds, _ := fx.Reader.Kinds(ctx, fx.Scope)
		k, _ := domain.ResolveKind(kinds, fx.Kind)
		tbl, err := fx.Reader.List(ctx, fx.Scope, k, ports.ListOptions{})
		if err != nil || len(tbl.Rows) == 0 || len(tbl.Columns) == 0 {
			t.Fatalf("list: %d rows, %d columns, %v", len(tbl.Rows), len(tbl.Columns), err)
		}
		if tbl.Total < len(tbl.Rows) {
			t.Errorf("total %d < rows %d", tbl.Total, len(tbl.Rows))
		}
		for _, r := range tbl.Rows {
			if r.Ref.Name == "" || len(r.Cells) != len(tbl.Columns) {
				t.Fatalf("row %+v with %d columns", r, len(tbl.Columns))
			}
			if k.Namespaced && !slices.Contains(fx.Scope.Namespaces, r.Ref.Namespace) {
				t.Errorf("%s is outside the scope %v", r.Ref, fx.Scope.Namespaces)
			}
		}
		first := tbl.Rows[0]
		obj, err := fx.Reader.Get(ctx, fx.Scope, first.Ref)
		if err != nil || obj.Ref.Name != first.Ref.Name || obj.Kind != k.Kind || len(obj.Fields) == 0 {
			t.Fatalf("get %s: %+v %v", first.Ref, obj.Ref, err)
		}
		if obj.YAML() == "" {
			t.Error("an object has no YAML")
		}
		metas, err := fx.Reader.Metadata(ctx, fx.Scope, k)
		if err != nil || len(metas) != len(tbl.Rows) {
			t.Errorf("metadata: %d for %d rows, %v", len(metas), len(tbl.Rows), err)
		}
		objs, err := fx.Reader.Objects(ctx, fx.Scope, k, 0)
		if err != nil || len(objs) != len(tbl.Rows) {
			t.Errorf("objects: %d for %d rows, %v", len(objs), len(tbl.Rows), err)
		}
		capped, err := fx.Reader.List(ctx, fx.Scope, k, ports.ListOptions{MaxRows: 1})
		if err != nil || len(capped.Rows) != 1 || capped.Total < 1 {
			t.Errorf("a list capped at one row: %d rows, total %d, %v", len(capped.Rows), capped.Total, err)
		}
		if len(tbl.Rows) > 1 && !capped.Truncated() {
			t.Error("a capped list says it is cut")
		}
	})
	t.Run("a missing object is not found", func(t *testing.T) {
		fx := newFixture(t)
		kinds, _ := fx.Reader.Kinds(ctx, fx.Scope)
		k, _ := domain.ResolveKind(kinds, fx.Kind)
		ns := ""
		if k.Namespaced {
			ns = fx.Scope.Namespaces[0]
		}
		_, err := fx.Reader.Get(ctx, fx.Scope, domain.ObjectRef{Kind: k, Namespace: ns, Name: "no-such-object-xyz"})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("secrets show no value", func(t *testing.T) {
		fx := newFixture(t)
		if fx.Secrets == "" {
			t.Skip("no secrets in this fixture")
		}
		kinds, _ := fx.Reader.Kinds(ctx, fx.Scope)
		k, _ := domain.ResolveKind(kinds, fx.Secrets)
		objs, err := fx.Reader.Objects(ctx, fx.Scope, k, 0)
		if err != nil || len(objs) == 0 {
			t.Fatalf("objects: %d %v", len(objs), err)
		}
		for _, o := range objs {
			one, err := fx.Reader.Get(ctx, fx.Scope, o.Ref)
			if err != nil {
				t.Fatal(err)
			}
			for _, obj := range []domain.Object{o, one} {
				for key, v := range domain.FieldMap(obj.Fields, "data") {
					if s, _ := v.(string); len(s) < 8 || s[0] != '<' {
						t.Errorf("%s: the value of %q is shown: %q", obj.Ref, key, s)
					}
				}
			}
		}
	})
	t.Run("a refused kind is forbidden", func(t *testing.T) {
		fx := newFixture(t)
		if fx.Forbidden == "" {
			t.Skip("every kind is readable in this fixture")
		}
		kinds, _ := fx.Reader.Kinds(ctx, fx.Scope)
		k, ok := domain.ResolveKind(kinds, fx.Forbidden)
		if !ok {
			t.Fatalf("%q does not resolve", fx.Forbidden)
		}
		if _, err := fx.Reader.List(ctx, fx.Scope, k, ports.ListOptions{}); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("err = %v", err)
		}
	})
}

// SortedNames lists the names of a table's rows, for assertions.
func SortedNames(t domain.ResourceTable) []string {
	var out []string
	for _, r := range t.Rows {
		out = append(out, r.Ref.Name)
	}
	sort.Strings(out)
	return out
}
