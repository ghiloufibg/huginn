package ports

import (
	"context"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// ListOptions bound one list.
type ListOptions struct {
	// MaxRows cuts the list; zero means the reader's default (2000). The
	// table says how many objects exist when it is cut.
	MaxRows int
	// Selector keeps the objects whose labels have all these values; the
	// server applies it.
	Selector map[string]string
	// Field is a field selector, "involvedObject.name=p"; the server applies it.
	Field string
	// Wide adds the columns the server marks as secondary (a pod's node and
	// IP): they are what `kubectl get -o wide` adds.
	Wide bool
}

// ResourceReader reads any kind of object, strictly read-only
// (docs/plan/M28-resource-browser.md). Kinds come from the server, not from
// Huginn. A namespaced kind is read in each namespace of the scope; a
// cluster-scoped kind is read once. Errors are mapped to domain error
// kinds: a kind the role cannot read is domain.ErrForbidden, and breaks
// nothing else.
//
// Secret values never leave an implementation: Get on a Secret returns its
// keys and the size of each value (domain.StripSensitive).
type ResourceReader interface {
	// Kinds lists the kinds the server serves for scope's context.
	Kinds(ctx context.Context, scope Scope) ([]domain.ResourceKind, error)
	// List reads a kind as the server prints it. A namespace that fails is
	// in the table's Errs; the call fails only when no namespace could be
	// read.
	List(ctx context.Context, scope Scope, kind domain.ResourceKind, opt ListOptions) (domain.ResourceTable, error)
	// Metadata lists the labels and owners of a kind, without its content:
	// cheap, for relations and the dependency tree.
	Metadata(ctx context.Context, scope Scope, kind domain.ResourceKind) ([]domain.ObjectMeta, error)
	// Objects reads every object of a kind whole (secret values removed), up
	// to max (default 2000): what the configuration report runs over.
	Objects(ctx context.Context, scope Scope, kind domain.ResourceKind, max int) ([]domain.Object, error)
	// Get reads one object whole.
	Get(ctx context.Context, scope Scope, ref domain.ObjectRef) (domain.Object, error)
}
