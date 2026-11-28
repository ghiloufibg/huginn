package tui

import (
	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// The graphic view of the usage screen: the state of each service beside a
// bar per resource (usagebar.go), a summary of the namespace under the
// cursor above the table, and a detail panel that says in words what each
// number means. The table of numbers stays one key away (v).
const (
	// graphicMinWidth is the narrowest terminal the graphic view is drawn
	// on: below it the numbers are.
	graphicMinWidth = 100
	// graphicBandRows is the least screen height (rows between the header and the
	// key bar) that leaves room for the summary and a table under it.
	graphicBandRows = 20
	// graphicDetailRows is the least height that leaves room for the long detail panel.
	graphicDetailRows = 22
	// usageBarWidth is the width of the bar of a row.
	usageBarWidth = 8
)

func graphicColumns() []column {
	barCol := usageBarWidth + 1 + barPctWidth
	return []column{
		{title: "NAMESPACE / SERVICE", width: 19, flex: true},
		{title: "STATE", width: 18},
		{title: "PODS", width: 5, right: true},
		{title: "CPU", width: 6, right: true},
		{title: "of limit", width: barCol},
		{title: "MEMORY", width: 7, right: true},
		{title: "of limit", width: barCol},
		{title: "TREND", width: trendWidth, drop: 1},
		{title: "NOTE", width: 20, fill: true, drop: 2},
	}
}

// statusSymbol is the symbol before a state word: the word carries the
// meaning, the symbol and its colour only make it quick to find.
func statusSymbol(s domain.ServiceStatus) string {
	switch s {
	case domain.StatusCrashLoopBackOff, domain.StatusOOMKilled, domain.StatusImagePullBackOff:
		return "✖"
	case domain.StatusProgressing, domain.StatusDegraded:
		return "▲"
	case domain.StatusPending, domain.StatusUnknown:
		return "◌"
	}
	return "●"
}

func stateCell(t *Theme, st domain.ServiceStatus, word string) cell {
	return cell{text: statusSymbol(st) + " " + word, style: t.statusStyle(st)}
}

// readStates keeps the status of each service of the catalog snapshot, for
// the STATE column; it is read once per frame.
func (s *usageScreen) readStates(m *Model) {
	if s.states != nil && s.statesFor == m.snap {
		return // the services change with the catalog, not at every frame
	}
	s.states, s.statesFor = make(map[string]domain.ServiceStatus, 64), m.snap
	if m.snap == nil {
		return
	}
	for _, svc := range m.snap.Services {
		s.states[svc.Repo] = svc.Status
	}
}

// state is the STATE cell of a row: a service's status, a pod's phase or
// waiting reason, a container that is not running.
func (s *usageScreen) state(r usageRow, t *Theme) cell {
	switch r.kind {
	case usageService:
		if st, ok := s.states[r.repo]; ok {
			return stateCell(t, st, st.String())
		}
	case usagePod:
		label, st := podLabel(r.pod.Pod)
		return stateCell(t, st, label)
	case usageContainer:
		if !r.ctr.Measured {
			return cell{text: "◌ not running", style: t.Dim}
		}
	}
	return cell{}
}

// graphicCells draws one row of the graphic view.
func (s *usageScreen) graphicCells(r usageRow, t *Theme, th domain.Thresholds) []cell {
	n := s.cells(r, t, th) // name, pods, cpu, %req, %lim, memory, %req, %lim, peak, trend, note
	if r.err != nil {      // the namespace says why in its note
		return []cell{n[0], {}, {}, {}, {}, {}, {}, {}, n[10]}
	}
	ro := r.r
	reporting := ro.Reporting > 0
	spec := func(use int64, req, lim int64, reqOK, limOK bool) barSpec {
		b := barSpec{Use: use, Reporting: reporting}
		if reqOK {
			b.Request = req
		}
		if limOK {
			b.Limit = lim
		}
		return b
	}
	bars := [2]cell{}
	for i, b := range []barSpec{
		spec(ro.Use.CPUMilli, ro.Request.CPUMilli, ro.Limit.CPUMilli, ro.RequestSet.CPU, ro.LimitSet.CPU),
		spec(ro.Use.MemBytes, ro.Request.MemBytes, ro.Limit.MemBytes, ro.RequestSet.Mem, ro.LimitSet.Mem),
	} {
		plain, styled := s.bars.bar(t, th, b, usageBarWidth)
		bars[i] = cell{text: plain, styled: styled, width: usageBarWidth + 1 + barPctWidth}
	}
	return []cell{n[0], s.state(r, t), n[1], n[2], bars[0], n[5], bars[1], n[9], n[10]}
}
