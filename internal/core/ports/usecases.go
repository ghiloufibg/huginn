package ports

import (
	"context"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// CatalogSnapshot is the state of the services of one environment.
type CatalogSnapshot struct {
	Env domain.Env
	// Services holds one row per repository, then one per unassigned
	// workload (Unassigned set), ordered by name.
	Services []domain.ServiceSummary
	// UpdatedAt is when the state last changed.
	UpdatedAt time.Time
	// Synced is true once every namespace is being watched successfully.
	Synced bool
	// NamespaceErrs holds the namespaces that cannot be watched and why;
	// other namespaces are unaffected.
	NamespaceErrs map[string]error
	// Warnings says where the view is incomplete although the watch works
	// (e.g. "cronjobs not readable in app-rec"), sorted.
	Warnings []string
	// Err is set when nothing can be watched at all.
	Err error
	// StaleSince is when the oldest namespace in NamespaceErrs lost its
	// watch, zero when every namespace is watched. The services of those
	// namespaces are kept as last seen, so they may be out of date.
	StaleSince time.Time
}

// ServiceCatalog is the driving port behind the services screen.
type ServiceCatalog interface {
	// Watch streams a snapshot of the services of env each time they
	// change, coalescing bursts. Only the latest snapshot matters: a slow
	// reader skips intermediate ones. The channel closes when ctx is
	// cancelled.
	Watch(ctx context.Context, env domain.Env) (<-chan CatalogSnapshot, error)
}

// LogQuery describes what the logs screen wants to see. Pod scope, levels
// and text filters are view concerns applied without reloading.
type LogQuery struct {
	Env  domain.Env
	Repo string
	// Window is what history to load; a head window and a closed range never
	// follow. A range larger than the view's buffer is read in pages: the
	// first page holds the oldest lines, and LogBatch.More says where it
	// ended.
	Window domain.TimeWindow
	// Page, when set, starts a later page of a range: Window.From is the
	// cursor's time, and the lines the previous page already delivered at
	// that instant are skipped.
	Page   *domain.PageCursor
	Follow bool
	// Containers says which containers of the pods are followed:
	// application containers (default) or all of them.
	Containers domain.ContainerMode
	// Previous reads the previous instance of the containers that
	// restarted (what explains a crash), whole up to the history limit;
	// Window and Follow do not apply, except a head window, which reads
	// the first lines of that instance.
	Previous bool
	// NoMute shows the lines of the loggers the log formats mute.
	NoMute bool
	// CallsOnly keeps only the lines an inbound exchange rule of the format recognizes (the service journal over
	// a long window, M26 phase 3): the rest is counted as muted, not kept. A container is then read up to
	// domain.CallsOnlyBudget times the buffer's lines, so the buffer holds calls and not the lines they caused.
	CallsOnly bool
}

// PodState is a pod of a log session as the pod strip shows it.
type PodState struct {
	Pod domain.Pod
	// Containers are the containers streamed, and Roles what each is.
	Containers []string
	Roles      map[string]domain.ContainerRole
	// New marks a pod that appeared during the session (a rollout).
	New bool
	// Terminated marks a pod that disappeared; its lines are kept.
	Terminated bool
	// Err is why the pod's logs cannot be read right now, if they cannot.
	Err error
}

// LogNotice is a message about the session, shown in the status bar.
type LogNotice struct {
	Pod  string
	Text string
	// Unread marks a notice of a correlation search that a container, or a whole namespace, could not be read: its
	// lines are missing from the result, which is then partial. A container cut at its line limit is not unread (it was
	// read, up to the limit), and neither is one that is gone.
	// Name is what was not read, "namespace/pod/container" or "namespace".
	Unread bool
	Name   string
}

// PartialPrefix starts the summary notice of a correlation search some containers of which could not be read: the
// views show it first, since it says that the result is not the whole answer.
const PartialPrefix = "partial result: "

// LogBatch is what a log session delivers, at most about 30 times a
// second. Entries are ordered by domain.LogEntry.OrderTime and follow the
// entries of earlier batches; Late entries belong before some of them.
type LogBatch struct {
	Entries []domain.LogEntry
	// Late are entries older than entries already delivered (a stream
	// recovered after an outage): the view places them by time.
	Late []domain.LogEntry
	// Pods is the full pod list when it changed, nil otherwise.
	Pods []PodState
	// Notices are new messages since the previous batch.
	Notices []LogNotice
	// HistoryDone is set on the batch carrying the end of the window's
	// history; later entries are live.
	HistoryDone bool
	// More, set with HistoryDone, says the range holds lines after the last
	// entry delivered: it is the cursor to open the next page with. The page
	// is then not live: the session does not follow, however Follow is set.
	More *domain.PageCursor
	// Muted is the number of lines hidden by the muted loggers of the
	// log formats since the previous batch.
	Muted uint64
	// MutedBy is, when Muted is not zero or patterns became known, the
	// lines hidden since the session opened per pattern of mute.loggers
	// that applies to its containers (0 for a pattern that muted
	// nothing yet), as configured.
	MutedBy map[string]uint64
	// Skipped is the number of entries left out because more arrived
	// than the view keeps (its buffer size) before it took them: the view
	// would have evicted them on arrival.
	Skipped uint64
}

// LogSession is the driving port behind the logs screen.
type LogSession interface {
	// Open streams the logs of a repository's application containers.
	// The channel closes when ctx is cancelled.
	Open(ctx context.Context, q LogQuery) (<-chan LogBatch, error)
}

// PodDiagnostics is what the diagnostics panel shows for one pod.
type PodDiagnostics struct {
	Pod    domain.Pod
	Events []domain.Event
}

// Diagnostics is the driving port behind the diagnostics panel.
type Diagnostics interface {
	Pod(ctx context.Context, env domain.Env, namespace, pod string) (PodDiagnostics, error)
}

// PodEvents is the driving port behind the services preview: the recent
// events of one pod, read on demand when the cursor rests on a service —
// never watched continuously (docs/DECISIONS.md D-004).
type PodEvents interface {
	// Recent returns the pod's events, most recently seen first.
	Recent(ctx context.Context, env domain.Env, namespace, pod string) ([]domain.Event, error)
}

// CorrelationQuery asks for every line carrying one correlation id in the
// namespaces of an environment (docs/plan/M24-correlation-search.md).
type CorrelationQuery struct {
	Env domain.Env
	ID  domain.CorrelationID
	// Window is the history to read of every container. It is required: a
	// search never reads "everything". A relative window, a tail (the last
	// lines of each container) or a range is accepted; a head is not. The
	// search never follows.
	Window domain.TimeWindow
	// Namespaces narrows the search to some namespaces of the environment;
	// empty means all of them. Namespaces outside the environment are an
	// error: a search never reads another environment.
	Namespaces []string
	// Repo, when set, restricts the search to the pods of that service (the repository name of the services
	// screen): the lines of one call in the service journal are read from its own service, not from the
	// environment. Empty: every service.
	Repo string
	// Containers says which containers are read: application containers
	// (default) or all of them.
	Containers domain.ContainerMode
}

// CorrelationPlan is what a search will read, known before any log is
// read, so the view can ask for confirmation. Open reads exactly it.
type CorrelationPlan struct {
	// Query is the query planned.
	Query CorrelationQuery
	// Scope is the cluster scope of the environment, for reading the logs.
	Scope Scope
	// Namespaces are the namespaces that will be read.
	Namespaces []string
	Pods       int
	Containers int
	// Services is the number of distinct services among the pods.
	Services int
	// Notices say what could not be planned (a namespace the user cannot
	// read).
	Notices []LogNotice
	// Targets are the containers to read, Containers of them.
	Targets []CorrelationTarget
}

// CorrelationTarget is one container a search reads.
type CorrelationTarget struct {
	Pod       domain.Pod
	Container string
	// Service names the repository of the pod, which picks its log format.
	Service string
	// Origin is shared by the entries of one service.
	Origin *domain.Origin
}

// CorrelationProgress says how far a search is.
type CorrelationProgress struct {
	// Containers is the number to read, ContainersDone those finished.
	Containers, ContainersDone int
	// Lines is the number of lines read so far, Matches those with the id.
	Lines, Matches uint64
}

// CorrelationBatch is what a search delivers.
type CorrelationBatch struct {
	// Entries are the lines with the id found since the previous batch, in
	// no particular order (domain.SortCorrelated). Each carries its Origin.
	Entries []domain.LogEntry
	// Progress is cumulative.
	Progress CorrelationProgress
	// Notices are new messages since the previous batch: an unreadable
	// container, a truncated one, lines that mention the id but no field
	// maps it.
	Notices []LogNotice
	// Done is set on the last batch.
	Done bool
}

// CorrelationSearch is the driving port behind the aggregated view: it finds
// the lines of one correlation id across the pods of an environment.
type CorrelationSearch interface {
	// Plan lists what a search reads, without reading any log.
	Plan(ctx context.Context, q CorrelationQuery) (CorrelationPlan, error)
	// Open reads the containers of a plan Plan returned, and no other (the
	// cluster is not listed again), and streams the matching lines. The
	// channel closes after the batch with Done, or when ctx is cancelled.
	Open(ctx context.Context, p CorrelationPlan) (<-chan CorrelationBatch, error)
}
