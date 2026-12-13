package tui

import (
	"fmt"
	"strings"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// usageLegend is the line under the table: how to read a bar.
func usageLegend(th domain.Thresholds) string {
	return fmt.Sprintf("bar = use ÷ limit  %c = request  %c = no limit  ·  yellow from %.0f%%, red from %.0f%% of the limit  ·  averages, not peaks",
		barTick, barOpen, th.Warn, th.Crit)
}

// namespace returns the usage of a namespace of the snapshot.
func (s *usageScreen) namespace(name string) (domain.NamespaceUsage, bool) {
	if s.snap == nil {
		return domain.NamespaceUsage{}, false
	}
	for _, ns := range s.snap.Namespaces {
		if ns.Name == name {
			return ns, true
		}
	}
	return domain.NamespaceUsage{}, false
}

// stateCounts counts the pods of a namespace's services by what they do:
// working, starting or rolling out, failing.
func stateCounts(ns domain.NamespaceUsage) (healthy, starting, failing int) {
	for _, svc := range ns.Services {
		for _, p := range svc.PodRows {
			if p.Pod.Phase == domain.PodSucceeded {
				continue
			}
			switch _, st := podLabel(p.Pod); st {
			case domain.StatusHealthy:
				healthy++
			case domain.StatusProgressing, domain.StatusPending, domain.StatusUnknown:
				starting++
			default:
				failing++
			}
		}
	}
	return healthy, starting, failing
}

// podStates is stateCounts of ns, computed once per usage snapshot.
func (s *usageScreen) podStates(ns domain.NamespaceUsage) (healthy, starting, failing int) {
	c := &s.counts
	if c.snap != s.snap || c.ns != ns.Name {
		c.healthy, c.starting, c.failing = stateCounts(ns)
		c.snap, c.ns = s.snap, ns.Name
	}
	return c.healthy, c.starting, c.failing
}

// band is the summary above the table: the namespace under the cursor, its
// pods by state, and its CPU and memory as bars. It always has graphicBand
// lines, so the table does not jump when the cursor changes namespace.
func (s *usageScreen) band(m *Model, th domain.Thresholds, w int) []string {
	r := s.current()
	if r == nil {
		return nil
	}
	ns, ok := s.namespace(r.ns)
	if !ok {
		return nil
	}
	t := &m.opts.Theme
	rule := sectionRule(t, t.TableHeader, "", w)
	if ns.Err != nil {
		return []string{" " + t.Bold.Render(ns.Name) + "  " + t.Warn.Render(usageErrNote(ns.Err)), "", "", rule}
	}
	healthy, starting, failing := s.podStates(ns)
	counts := []string{
		t.Ok.Render(fmt.Sprintf("%s %d healthy", statusMark(domain.StatusHealthy), healthy)),
		t.Info.Render(fmt.Sprintf("%s %d starting", statusMark(domain.StatusProgressing), starting)),
	}
	if failing > 0 {
		counts = append(counts, t.Bad.Render(fmt.Sprintf("%s %d failing", statusMark(domain.StatusCrashLoopBackOff), failing)))
	} else {
		counts = append(counts, t.Dim.Render(statusMark(domain.StatusCrashLoopBackOff)+" 0 failing"))
	}
	if others := ns.Total.Pods - healthy - starting - failing; others > 0 {
		counts = append(counts, t.Dim.Render(fmt.Sprintf("%d not in the catalog", others)))
	}
	head := " " + t.Bold.Render(ns.Name) + "  " + plural(ns.Total.Pods, "pod") + ":  " + strings.Join(counts, "   ")
	ro := ns.Total
	line := func(label string, b barSpec, use, req, lim string) string {
		_, styled := bar(t, th, b, bandBarWidth(w))
		text := use + " used"
		if req != "" {
			text += " · " + req + " requested"
		}
		if lim != "" {
			text += " · " + lim + " limit"
		}
		return " " + t.Dim.Render(fmt.Sprintf("%-7s", label)) + styled + "  " + t.Dim.Render(text)
	}
	cpu := barSpec{Use: ro.Use.CPUMilli, Reporting: ro.Reporting > 0}
	mem := barSpec{Use: ro.Use.MemBytes, Reporting: ro.Reporting > 0}
	var rq, lm [2]string
	if ro.RequestSet.CPU {
		cpu.Request, rq[0] = ro.Request.CPUMilli, formatCPU(ro.Request.CPUMilli)
	}
	if ro.LimitSet.CPU {
		cpu.Limit, lm[0] = ro.Limit.CPUMilli, formatCPU(ro.Limit.CPUMilli)
	}
	if ro.RequestSet.Mem {
		mem.Request, rq[1] = ro.Request.MemBytes, formatMemory(ro.Request.MemBytes)
	}
	if ro.LimitSet.Mem {
		mem.Limit, lm[1] = ro.Limit.MemBytes, formatMemory(ro.Limit.MemBytes)
	}
	return []string{
		head,
		line("CPU", cpu, formatCPU(ro.Use.CPUMilli), rq[0], lm[0]),
		line("MEMORY", mem, formatMemory(ro.Use.MemBytes), rq[1], lm[1]),
		rule,
	}
}

// bandBarWidth is the width of the bars of the summary.
func bandBarWidth(w int) int { return max(min(w/4, 40), usageBarWidth) }

// detailLines is the detail panel of the graphic view: for a service, a pod
// or a container, each resource against its request and its limit, then
// what stands out and what it means. Other rows keep the plain lines.
func (s *usageScreen) detailLines(m *Model, r usageRow, th domain.Thresholds, w int) []string {
	switch r.kind {
	case usageService, usagePod, usageContainer:
	default:
		return s.previewLines(m, r, th)
	}
	t := &m.opts.Theme
	ro := r.r
	if r.kind == usageContainer {
		ro = containerRollup(r.ctr)
	}
	head := s.previewLines(m, r, th)
	lines := []string{" " + t.Bold.Render(head[0])}
	if len(head) > 1 && r.kind == usageService {
		lines = append(lines, " "+t.Dim.Render(head[1]))
	}
	if ro.Reporting == 0 {
		return append(lines, " "+t.Dim.Render("no sample yet: metrics-server has not measured this one"))
	}
	barW := max(min(w/4, 30), usageBarWidth)
	row := func(name string, use, ref int64, set bool, show func(int64) string, mean string, plain bool) string {
		if !set || ref == 0 {
			return "   " + t.Dim.Render(fmt.Sprintf("%-8s —  not set", name))
		}
		_, styled := bar(t, th, barSpec{Use: use, Limit: ref, Reporting: true, Plain: plain}, barW)
		return fmt.Sprintf("   %s %7s  %s  %s", t.Dim.Render(fmt.Sprintf("%-8s", name)), show(ref), styled, t.Dim.Render(mean))
	}
	mem := func(v int64) string { return formatMemory(v) }
	cpu := func(v int64) string { return formatCPU(v) }
	lines = append(lines,
		" "+t.Bold.Render("MEMORY")+"  "+formatMemory(ro.Use.MemBytes)+" in use",
		row("request", ro.Use.MemBytes, ro.Request.MemBytes, ro.RequestSet.Mem, mem, "reserved for it by Kubernetes", true),
		row("limit", ro.Use.MemBytes, ro.Limit.MemBytes, ro.LimitSet.Mem, mem, "the container is killed above this", false),
		" "+t.Bold.Render("CPU")+"  "+formatCPU(ro.Use.CPUMilli)+" in use",
		row("request", ro.Use.CPUMilli, ro.Request.CPUMilli, ro.RequestSet.CPU, cpu, "reserved for it by Kubernetes", true),
		row("limit", ro.Use.CPUMilli, ro.Limit.CPUMilli, ro.LimitSet.CPU, cpu, "slowed down (throttled) above this", false),
	)
	if why := usageWhy(ro, th); why != "" {
		lines = append(lines, " "+t.Dim.Render("→ "+why))
	}
	return lines
}

// usageWhy says in words what stands out in a rollup, and what it means.
func usageWhy(ro domain.Rollup, th domain.Thresholds) string {
	var out []string
	if p, ok := domain.Pct(ro.Use.MemBytes, ro.Limit.MemBytes); ok && ro.LimitSet.Mem && th.Severity(p) > domain.SeverityOK {
		out = append(out, fmt.Sprintf("memory is at %.0f%% of its limit: the container is killed (OOMKilled) if it goes past", p))
	}
	if p, ok := domain.Pct(ro.Use.CPUMilli, ro.Limit.CPUMilli); ok && ro.LimitSet.CPU && th.Severity(p) > domain.SeverityOK {
		out = append(out, fmt.Sprintf("CPU is at %.0f%% of its limit: it is slowed down, not killed, at the limit", p))
	}
	if !ro.LimitSet.Mem {
		out = append(out, "no memory limit: nothing stops it from using all the memory of its node")
	}
	if ro.Provision(th) == domain.ProvisioningOver {
		out = append(out, fmt.Sprintf("it uses under %d%% of what it requested: the reservation could be lowered", domain.OverProvisionedBelow))
	}
	return strings.Join(out, " · ")
}

// usageGlossary is what the help screen says of the usage screen: the words
// of the table and the symbols of the graphic view.
func usageGlossary(m *Model, th domain.Thresholds) []helpLine {
	return []helpLine{
		{},
		{section: "WHAT THE SCREEN SHOWS"},
		{keys: "request", desc: "what Kubernetes reserves for a container: it is scheduled on a node that has this much free"},
		{keys: "limit", desc: "the cap: a container above its memory limit is killed (OOMKilled), above its CPU limit it is slowed down"},
		{keys: "bar", desc: "the use, scaled to the limit: the fuller it is, the closer to the cap"},
		{keys: string(barTick), desc: "the request, on the bar: a fill past it uses more than was reserved, a fill far short of it wastes the reservation"},
		{keys: string(barOpen) + " open end", desc: "no limit is set (the figure beside the bar is blank): there is no cap to scale to, so the bar is dim"},
		{keys: "colours", desc: fmt.Sprintf("green below %.0f%% of the limit, yellow from %.0f%%, red from %.0f%% (ui.yaml usage.thresholds)", th.Warn, th.Warn, th.Crit)},
		{keys: "STATE", desc: "✓ healthy  ↻ starting or rolling out  ▲ degraded  ○ pending or unknown  ✗ crash-looping, killed or cannot pull its image"},
		{keys: "PODS 2/3", desc: "pods with a metrics sample out of the pods counted; a missing one is a pod metrics-server has not measured yet"},
		{keys: "averages", desc: "usage is an average over the metrics window (about a minute): a peak between two samples is not seen"},
		{keys: "over-provisioned", desc: fmt.Sprintf("uses under %d%% of what it requested: the reservation could be lowered", domain.OverProvisionedBelow)},
		{keys: "hottest pod", desc: "numbers view: the pod of a service using the largest share of its memory limit (PEAK POD)"},
		{keys: m.label(ActUsageView), desc: "switch between the graphic view and the table of numbers"},
	}
}
