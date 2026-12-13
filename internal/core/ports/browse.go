package ports

import (
	"context"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// ResourceBrowser is the driving port behind the resource screens
// (docs/plan/M28-resource-browser.md): what the TUI asks, in terms of an
// environment, without knowing scopes, namespaces or the cluster client.
// It is read-only.
type ResourceBrowser interface {
	// Kinds lists the kinds the environment's cluster serves, without the
	// ones hidden by configuration, sorted by name.
	Kinds(ctx context.Context, env domain.Env) ([]domain.ResourceKind, error)
	// List reads a kind in the environment's namespaces. Events come newest
	// first.
	List(ctx context.Context, env domain.Env, kind domain.ResourceKind, opt ListOptions) (domain.ResourceTable, error)
	// Open reads one object with its links and its events.
	Open(ctx context.Context, env domain.Env, ref domain.ObjectRef) (domain.ObjectView, error)
	// Resolve turns a link into what to open: one object, or a list.
	Resolve(ctx context.Context, env domain.Env, from domain.ObjectRef, rel domain.Relation) (domain.Target, error)
	// ListTarget reads the list a link to several objects stands for (the
	// pods a service selects, the pods of a node).
	ListTarget(ctx context.Context, env domain.Env, t domain.Target) (domain.ResourceTable, error)
	// Tree builds the dependency tree of an object: what it belongs to above
	// it, what it owns and selects below it.
	Tree(ctx context.Context, env domain.Env, ref domain.ObjectRef) (domain.TreeNode, error)
	// Pulse counts what the environment holds, by health.
	Pulse(ctx context.Context, env domain.Env) (domain.Pulse, error)
	// Report runs the configuration rules over the environment's objects.
	Report(ctx context.Context, env domain.Env) (domain.Report, error)
}
