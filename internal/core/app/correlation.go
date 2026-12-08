package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// lineFlush is how many lines a worker reads between two updates of the
// shared count.
const lineFlush = 64

const (
	defaultCorrelationParallel = 16
	defaultCorrelationLines    = 200_000
	defaultCorrelationMatches  = 50_000
)

// CorrelationSearches implements ports.CorrelationSearch: it finds the lines
// of one correlation id across the pods of an environment by reading the
// logs of every application container and keeping the lines whose decoded
// trace_id is the id. The Kubernetes log API has no content search, so the
// cost is the volume of the window: it is bounded (parallelism, lines per
// container, matches) and reported (progress, truncation notices).
//
// A raw-text test for the id skips decoding for almost every line.
type CorrelationSearches struct {
	Cluster  ports.ClusterClient
	Logs     ports.LogSource
	Resolver ports.RepoResolver
	Scopes   ScopeFunc
	Filter   domain.ContainerFilter
	// Decoders picks each container's decoder (its format maps trace_id).
	Decoders ports.LogDecoders
	// Fields finds the id in other fields of a line than its trace_id
	// (correlation.id_fields); the zero value searches trace_id only.
	Fields domain.CorrelationFields
	// MaxParallel is the most containers read at once (default 16). With a
	// Clock the search starts with fewer and adds workers while they make
	// it faster (D-087); without, it reads MaxParallel at once.
	MaxParallel int
	// Clock paces the growth of the workers.
	Clock ports.Clock
	// MaxLines is the most lines read of one container (default 200 000):
	// the newest of a relative window or tail, the oldest of a range.
	MaxLines int
	// MaxMatches is the most matching lines kept (default 50 000, the
	// default size of the logs view's buffer).
	MaxMatches int
	Log        *slog.Logger
}

func (s *CorrelationSearches) parallel() int {
	if s.MaxParallel > 0 {
		return s.MaxParallel
	}
	return defaultCorrelationParallel
}

func (s *CorrelationSearches) maxLines() int {
	if s.MaxLines > 0 {
		return s.MaxLines
	}
	return defaultCorrelationLines
}

func (s *CorrelationSearches) maxMatches() int {
	if s.MaxMatches > 0 {
		return s.MaxMatches
	}
	return defaultCorrelationMatches
}

func (s *CorrelationSearches) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.New(slog.DiscardHandler)
}

// corrPlan is what a search reads.
type corrPlan struct {
	scope      ports.Scope
	namespaces []string
	targets    []ports.CorrelationTarget
	pods       int
	services   int
	notices    []ports.LogNotice
}

// Plan implements ports.CorrelationSearch.
func (s *CorrelationSearches) Plan(ctx context.Context, q ports.CorrelationQuery) (ports.CorrelationPlan, error) {
	p, err := s.plan(ctx, q)
	if err != nil {
		return ports.CorrelationPlan{}, err
	}
	return ports.CorrelationPlan{
		Query: q, Scope: p.scope,
		Namespaces: p.namespaces, Pods: p.pods, Containers: len(p.targets), Services: p.services, Notices: p.notices,
		Targets: p.targets,
	}, nil
}

// Open implements ports.CorrelationSearch: it reads the plan as it was
// confirmed, without listing the cluster again (D-085).
func (s *CorrelationSearches) Open(ctx context.Context, plan ports.CorrelationPlan) (<-chan ports.CorrelationBatch, error) {
	if err := validateCorrelation(plan.Query); err != nil {
		return nil, err
	}
	if len(plan.Targets) != plan.Containers {
		return nil, fmt.Errorf("correlation plan lists %d containers but holds %d: open a plan Plan returned", plan.Containers, len(plan.Targets))
	}
	// The plan's notices were the caller's with the plan: not repeated.
	p := &corrPlan{scope: plan.Scope, targets: plan.Targets}
	out := make(chan ports.CorrelationBatch, 1)
	go s.run(ctx, plan.Query, p, out)
	return out, nil
}

func validateCorrelation(q ports.CorrelationQuery) error {
	w := q.Window
	switch {
	case q.ID.IsZero():
		return errors.New("a correlation id is required")
	case w.IsHead():
		return errors.New("a head window cannot search an id: use a time window, a tail or a range")
	case !w.IsTail() && !w.IsRange() && w.Since <= 0:
		return errors.New("a time window is required: a search never reads everything")
	}
	return nil
}

// correlationNamespaces returns the namespaces to read: those of the
// environment, narrowed to the ones asked for. An environment without a
// namespace list reads the whole cluster, as the services screen does.
// A namespace named twice is read once: its lines would come twice.
func correlationNamespaces(scope ports.Scope, asked []string) ([]string, error) {
	if len(scope.Namespaces) == 0 {
		if len(asked) == 0 {
			return []string{""}, nil
		}
		return distinct(asked), nil
	}
	if len(asked) == 0 {
		return distinct(scope.Namespaces), nil
	}
	for _, ns := range asked {
		if !slices.Contains(scope.Namespaces, ns) {
			return nil, fmt.Errorf("namespace %q is not in environment %s: %w", ns, scope.Env, domain.ErrNotFound)
		}
	}
	return distinct(asked), nil
}

// distinct returns the values of s once each, in their first order.
func distinct(s []string) []string {
	seen := make(map[string]bool, len(s))
	out := make([]string, 0, len(s))
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// plan lists the containers a search reads, namespace by namespace and
// concurrently: a namespace the user cannot read gives a notice and does not
// hide the others.
func (s *CorrelationSearches) plan(ctx context.Context, q ports.CorrelationQuery) (*corrPlan, error) {
	if err := validateCorrelation(q); err != nil {
		return nil, err
	}
	scope, err := s.Scopes(ctx, q.Env)
	if err != nil {
		return nil, err
	}
	namespaces, err := correlationNamespaces(scope, q.Namespaces)
	if err != nil {
		return nil, err
	}
	type nsResult struct {
		workloads []domain.Workload
		pods      []domain.Pod
		wlErr     error
		err       error
	}
	results := make([]nsResult, len(namespaces))
	var wg sync.WaitGroup
	for i, ns := range namespaces {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sc := scope
			sc.Namespaces = []string{ns}
			pods, err := s.Cluster.ListPods(ctx, sc, nil)
			if err != nil {
				results[i].err = err
				return
			}
			results[i].pods = pods
			// Workloads only name the services: without them the pods are
			// named after their owner.
			results[i].workloads, results[i].wlErr = s.Cluster.ListWorkloads(ctx, sc)
		}()
	}
	wg.Wait()

	p := &corrPlan{scope: scope}
	var workloads []domain.Workload
	var pods []domain.Pod
	var failed error
	for i, r := range results {
		ns := namespaces[i]
		if r.err != nil {
			failed = errors.Join(failed, r.err)
			p.notices = append(p.notices, ports.LogNotice{Text: fmt.Sprintf("namespace %s not searched: %v", nsLabel(ns), r.err), Unread: true, Name: nsLabel(ns)})
			continue
		}
		p.namespaces = append(p.namespaces, ns)
		if r.wlErr != nil {
			p.notices = append(p.notices, ports.LogNotice{Text: fmt.Sprintf("workloads of %s not readable, services are named after pod owners: %v", nsLabel(ns), r.wlErr)})
		}
		workloads = append(workloads, r.workloads...)
		pods = append(pods, r.pods...)
	}
	if len(p.namespaces) == 0 {
		return nil, failed
	}
	repoOf, err := s.repoNames(ctx, q.Env, workloads)
	if err != nil {
		return nil, err
	}
	p.addTargets(s.Filter, q.Containers, pods, workloads, repoOf, q.Repo)
	return p, nil
}

func nsLabel(ns string) string {
	if ns == "" {
		return "(cluster)"
	}
	return ns
}

// repoNames maps each workload to the repository that owns it; a workload no
// resolver claims keeps its own name.
func (s *CorrelationSearches) repoNames(ctx context.Context, env domain.Env, ws []domain.Workload) (map[domain.WorkloadRef]string, error) {
	out := map[domain.WorkloadRef]string{}
	if len(ws) == 0 {
		return out, nil
	}
	repos, _, err := s.Resolver.Resolve(ctx, env, ws)
	if err != nil {
		return nil, err
	}
	for _, r := range repos {
		for _, ref := range r.Workloads {
			ref.Env = ""
			out[ref] = r.Name
		}
	}
	return out, nil
}

// addTargets turns the pods into the containers to read, each with the
// service it belongs to.
// only, when set, keeps the pods of that service (the repository name the logs screens use): the fetch of one
// call of the service journal reads its service and no other (M26 phase 3).
func (p *corrPlan) addTargets(f domain.ContainerFilter, mode domain.ContainerMode, pods []domain.Pod, ws []domain.Workload, repoOf map[domain.WorkloadRef]string, only string) {
	slices.SortFunc(pods, func(a, b domain.Pod) int {
		if a.Namespace != b.Namespace {
			return cmpString(a.Namespace, b.Namespace)
		}
		return cmpString(a.Name, b.Name)
	})
	origins := map[domain.Origin]*domain.Origin{} // one value per service, shared by its entries
	services := map[string]bool{}
	// A container is read once, however its pod was listed: each line of
	// the search comes once.
	pods = slices.CompactFunc(pods, func(a, b domain.Pod) bool { return a.Namespace == b.Namespace && a.Name == b.Name })
	for _, pod := range pods {
		service, workload := pod.OwnerName, pod.OwnerName
		if i := slices.IndexFunc(ws, func(w domain.Workload) bool { return w.Owns(pod) }); i >= 0 {
			ref := ws[i].Ref
			workload = ref.Name
			ref.Env = ""
			if repo, ok := repoOf[ref]; ok {
				service = repo
			} else {
				service = workload
			}
		}
		if service == "" {
			service = pod.Name
		}
		if only != "" && service != only {
			continue
		}
		key := domain.Origin{Namespace: pod.Namespace, Service: service, Workload: workload}
		origin := origins[key]
		if origin == nil {
			o := key
			origin = &o
			origins[key] = origin
		}
		containers := f.StreamContainers(pod, mode)
		if len(containers) == 0 {
			continue
		}
		p.pods++
		services[service+"\x00"+pod.Namespace] = true
		for _, c := range containers {
			p.targets = append(p.targets, ports.CorrelationTarget{Pod: pod, Container: c.Name, Service: service, Origin: origin})
		}
	}
	p.services = len(services)
}

func cmpString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// corrResult is what reading one container found.
type corrResult struct {
	target   ports.CorrelationTarget
	entries  []domain.LogEntry
	lines    uint64
	unmapped int // lines that mention the id but have no trace_id
	notices  []ports.LogNotice
}

func (s *CorrelationSearches) run(ctx context.Context, q ports.CorrelationQuery, p *corrPlan, out chan<- ports.CorrelationBatch) {
	defer close(out)
	total := len(p.targets)
	results := make(chan corrResult, total) // never blocks a worker
	jobs := make(chan ports.CorrelationTarget)
	var wg sync.WaitGroup
	var read atomic.Uint64   // lines read by every worker, live
	var started atomic.Int64 // containers a worker has taken
	spawn := func(n int) {
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for t := range jobs {
					started.Add(1)
					results <- s.scan(ctx, q, p.scope, t, &read)
				}
			}()
		}
	}
	most := min(s.parallel(), max(total, 1))
	var growth *workerGrowth
	var tick <-chan time.Time
	lastAt, lastRead := time.Time{}, uint64(0)
	if s.Clock != nil && min(correlationStartWorkers, most) < most {
		growth = &workerGrowth{limit: correlationStartWorkers, max: most}
		t := s.Clock.NewTicker(correlationGrowEvery)
		defer t.Stop()
		tick, lastAt = t.C(), s.Clock.Now()
		spawn(growth.limit)
	} else {
		spawn(most)
	}
	go func() {
		defer close(jobs)
		for _, t := range p.targets {
			select {
			case jobs <- t:
			case <-ctx.Done():
				return
			}
		}
	}()

	prog := ports.CorrelationProgress{Containers: total}
	pending := ports.CorrelationBatch{Progress: prog, Notices: slices.Clone(p.notices)}
	// The first batch goes out at once: reading a container can take long,
	// and the view shows scanning 0/n rather than nothing until then.
	dirty := true
	unmapped := map[string]int{}
	kept, capped := 0, false
	var unread []string // containers (and namespaces) whose lines are missing from the result
	for _, n := range p.notices {
		if n.Unread {
			unread = append(unread, n.Name)
		}
	}
	for prog.ContainersDone < total {
		var send chan<- ports.CorrelationBatch
		if dirty {
			send = out
		}
		select {
		case <-ctx.Done():
			return
		case at := <-tick:
			// The rate over the time the tick says, not the nominal
			// interval: a tick the loop missed covers two.
			n := read.Load()
			if elapsed := at.Sub(lastAt).Seconds(); elapsed > 0 {
				rate := float64(n-lastRead) / elapsed
				if add := growth.next(rate, total-int(started.Load())); add > 0 {
					spawn(add)
					s.logger().Debug("correlation workers", "workers", growth.limit, "lines/s", int(rate))
				}
			}
			lastAt, lastRead = at, n
			prog.Lines = n // live: the view shows the search moving
			pending.Progress = prog
			dirty = true
		case r := <-results:
			prog.ContainersDone++
			prog.Lines = read.Load() // with r's lines: added before r was sent
			if room := s.maxMatches() - kept; len(r.entries) > room {
				r.entries = r.entries[:max(room, 0)]
				if !capped {
					capped = true
					pending.Notices = append(pending.Notices, ports.LogNotice{Text: fmt.Sprintf("stopped keeping lines at %d matches: narrow the window or the namespaces", s.maxMatches())})
				}
			}
			kept += len(r.entries)
			prog.Matches = uint64(kept)
			pending.Entries = append(pending.Entries, r.entries...)
			pending.Notices = append(pending.Notices, r.notices...)
			for _, n := range r.notices {
				if n.Unread {
					unread = append(unread, n.Name)
				}
			}
			pending.Progress = prog
			if r.unmapped > 0 {
				unmapped[r.target.Origin.String()] += r.unmapped
			}
			dirty = true
		case send <- pending:
			pending = ports.CorrelationBatch{Progress: prog}
			dirty = false
		}
	}
	for _, key := range slices.Sorted(mapsKeys(unmapped)) {
		pending.Notices = append(pending.Notices, ports.LogNotice{
			Text: fmt.Sprintf("%d lines of %s mention the id but no field maps it (fields.trace_id in its format, or correlation.id_fields)", unmapped[key], key),
		})
	}
	if len(unread) > 0 {
		pending.Notices = append(pending.Notices, ports.LogNotice{Text: PartialSummary(len(unread), total, unread)})
	}
	pending.Progress, pending.Done = prog, true
	select {
	case out <- pending:
	case <-ctx.Done():
	}
	wg.Wait()
}

func mapsKeys(m map[string]int) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// scan reads one container's window and keeps the lines of the id.
// scan adds the lines it reads to read as it goes, every lineFlush lines,
// so that the workers rarely write the shared counter.
func (s *CorrelationSearches) scan(ctx context.Context, q ports.CorrelationQuery, scope ports.Scope, t ports.CorrelationTarget, read *atomic.Uint64) (res corrResult) {
	res.target = t
	var counted uint64
	defer func() { read.Add(res.lines - counted) }()
	defer recovered(s.logger(), "correlation scan of "+t.Pod.Name+"/"+t.Container, func(err error) {
		res.notices = append(res.notices, ports.LogNotice{Pod: t.Pod.Name, Text: err.Error(), Unread: true, Name: t.Pod.Namespace + "/" + t.Pod.Name + "/" + t.Container})
	})
	limit := s.maxLines()
	req := ports.LogRequest{Scope: scope, Namespace: t.Pod.Namespace, Pod: t.Pod.Name, Container: t.Container, Window: q.Window}
	rng := q.Window.IsRange()
	if !rng { // a range is oldest first and cut here: tailLines would cut its old end
		req.Limit = limit
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	st, err := s.Logs.Stream(sctx, req)
	if err != nil {
		res.addReadError(t, err)
		return res
	}
	format := s.Decoders.For(t.Service, t.Container)
	from, to := q.Window.From, q.Window.To
	stopped, truncated := false, false
	for l := range st.Lines() {
		if ctx.Err() != nil {
			return res
		}
		if rng && !l.Time.IsZero() {
			if l.Time.Before(from) { // the source honors the start to the second only
				continue
			}
			if !to.IsZero() && !l.Time.Before(to) {
				stopped = true // lines are in time order: the rest is past the range
				break
			}
		}
		res.lines++
		if res.lines-counted == lineFlush {
			read.Add(lineFlush)
			counted = res.lines
		}
		if q.ID.MatchesRaw(l.Text) {
			e := safeDecode(format.Decoder, l)
			// One entry per line, whether its trace_id, a field of
			// correlation.id_fields, or both carry the id.
			switch {
			case q.ID.Equal(e.TraceID) || s.Fields.Matches(l.Text, q.ID):
				e.Origin = t.Origin
				if e.Pod == "" {
					e.Pod = t.Pod.Name
				}
				if e.Container == "" {
					e.Container = t.Container
				}
				res.entries = append(res.entries, e)
			case e.TraceID == "":
				res.unmapped++
			}
		}
		if len(res.entries) >= s.maxMatches() || res.lines >= uint64(limit) {
			truncated = true
			break
		}
	}
	switch {
	case truncated && rng:
		res.notices = append(res.notices, ports.LogNotice{Pod: t.Pod.Name, Text: fmt.Sprintf("read only the first %d lines of the range of %s/%s/%s", res.lines, t.Pod.Namespace, t.Pod.Name, t.Container)})
	case truncated:
		res.notices = append(res.notices, ports.LogNotice{Pod: t.Pod.Name, Text: fmt.Sprintf("read only the newest %d lines of %s/%s/%s: the window may hold more", res.lines, t.Pod.Namespace, t.Pod.Name, t.Container)})
	case !stopped:
		if err := st.Err(); err != nil && ctx.Err() == nil {
			res.addReadError(t, err)
		}
	}
	return res
}

// addReadError notes why a container could not be read. A container that has
// no logs (not started, gone) is not a problem of the search.
func (r *corrResult) addReadError(t ports.CorrelationTarget, err error) {
	if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrNotStarted) {
		return
	}
	r.notices = append(r.notices, ports.LogNotice{Pod: t.Pod.Name, Text: fmt.Sprintf("%s/%s/%s not read: %v", t.Pod.Namespace, t.Pod.Name, t.Container, err), Unread: true, Name: t.Pod.Namespace + "/" + t.Pod.Name + "/" + t.Container})
}

// PartialSummary says how many of the containers a search could not read, and which: the lines of those are not in
// the result, so a line that is not found there may be in one of them. At most five are named; the notices before
// it name every one with its reason (M25 F-10: the exit code and the view used to hide the share).
func PartialSummary(unread, total int, names []string) string {
	shown := slices.Clone(names)
	slices.Sort(shown)
	more := ""
	if len(shown) > 5 {
		more = fmt.Sprintf(", +%d more", len(shown)-5)
		shown = shown[:5]
	}
	return fmt.Sprintf("%s%d of %d containers not read (%s%s): the lines of these are missing", ports.PartialPrefix, unread, total, strings.Join(shown, ", "), more)
}
