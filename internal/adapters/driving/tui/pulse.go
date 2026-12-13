package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// pulseScreen is the overview of the environment (key P): how many pods,
// workloads, volume claims and nodes are well, and what the events say
// (docs/plan/M28-resource-browser.md §6.6). Pods and workloads are counted
// from the services snapshot already in memory; the rest is read while the
// screen is open. Each line opens its list.
type pulseScreen struct {
	data    domain.Pulse
	have    bool
	err     error
	loading bool
	seq     int
	hist    []int // failing pods at each read, for the sparkline; never saved
	cursor  int
	height  int
}

type pulseMsg struct {
	s     *pulseScreen
	seq   int
	pulse domain.Pulse
	err   error
}

type pulseTickMsg struct {
	s   *pulseScreen
	seq int
}

// pulseHistory is how many reads the sparkline keeps.
const pulseHistory = 60

func newPulseScreen() *pulseScreen { return &pulseScreen{loading: true} }

func (s *pulseScreen) crumbs() []string { return []string{"services", "pulse"} }

func (s *pulseScreen) init(m *Model) tea.Cmd {
	return tea.Batch(s.fetch(m), browseTick(m.browseRefresh(), pulseTickMsg{s, s.seq}))
}

func (s *pulseScreen) close() { s.seq++ }

func (s *pulseScreen) fetch(m *Model) tea.Cmd {
	b, env, seq := m.opts.Browse, domain.Env(m.env.Name), s.seq
	return m.readCmd(func(ctx context.Context) tea.Msg {
		p, err := b.Pulse(ctx, env)
		return pulseMsg{s: s, seq: seq, pulse: p, err: err}
	})
}

// counts are the pods and the workloads of the environment, by health, from
// the services snapshot.
func (s *pulseScreen) counts(m *Model) (pods, workloads domain.HealthCount, ok bool) {
	if m.snap == nil {
		return pods, workloads, false
	}
	for _, r := range m.snap.Services {
		for _, p := range r.Pods {
			pods.Add(domain.PodHealth(p))
		}
		for _, w := range r.WorkloadStates {
			if h := domain.WorkloadHealth(w); h != domain.HealthUnknown {
				workloads.Add(h)
			}
		}
	}
	return pods, workloads, true
}

func (s *pulseScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case pulseMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		s.loading = false
		if msg.err != nil {
			s.err = msg.err
			return true, nil
		}
		s.err, s.data, s.have = nil, msg.pulse, true
		if pods, _, ok := s.counts(m); ok {
			s.hist = append(s.hist, pods.Bad)
			if len(s.hist) > pulseHistory {
				s.hist = s.hist[len(s.hist)-pulseHistory:]
			}
		}
		return true, nil
	case pulseTickMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		next := browseTick(m.browseRefresh(), pulseTickMsg{s, s.seq})
		if m.top() != s {
			return true, next
		}
		return true, tea.Batch(s.fetch(m), next)
	case tea.KeyPressMsg:
		return s.key(m, msg)
	}
	return false, nil
}

// pulseTargets are what each line opens, by line; "report" is the report.
var pulseTargets = []string{"pods", "deployments.apps", "events", "persistentvolumeclaims", "nodes", "report"}

func (s *pulseScreen) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	keys, key := m.opts.Keys, k.String()
	switch {
	case keys.Is(key, ActDown):
		s.cursor = min(s.cursor+1, len(pulseTargets)-1)
	case keys.Is(key, ActUp):
		s.cursor = max(s.cursor-1, 0)
	case keys.Is(key, ActTop):
		s.cursor = 0
	case keys.Is(key, ActBottom):
		s.cursor = len(pulseTargets) - 1
	case keys.Is(key, ActOpen):
		return true, m.openKindCmd(pulseTargets[s.cursor])
	case keys.Is(key, ActRefresh):
		s.loading, s.err = !s.have, nil
		return true, s.fetch(m)
	default:
		return false, nil
	}
	return true, nil
}

// spark draws a history of counts as blocks, scaled from zero to the largest.
func spark(h []int, width int) string {
	if len(h) < 2 || width < 1 {
		return ""
	}
	h = h[max(len(h)-width, 0):]
	top := 0
	for _, v := range h {
		top = max(top, v)
	}
	var b strings.Builder
	for _, v := range h {
		level := 0
		if top > 0 {
			level = max((v*len(sparkBlocks)+top-1)/top-1, 0)
		}
		b.WriteRune(sparkBlocks[min(level, len(sparkBlocks)-1)])
	}
	return b.String()
}

// countText writes "✓ 38 running  ▲ 2 starting  ✗ 3 failing" with the words of
// the kind.
func (m *Model) countText(c domain.HealthCount, ok, warn, bad string) (styled, plain string) {
	t := &m.opts.Theme
	var sp, pp []string
	add := func(n int, h domain.Health, word string) {
		if n > 0 {
			s := fmt.Sprintf("%s %d %s", healthMark(h), n, word)
			pp = append(pp, s)
			sp = append(sp, t.healthStyle(h).Render(s))
		}
	}
	add(c.OK, domain.HealthOK, ok)
	add(c.Warn, domain.HealthWarn, warn)
	add(c.Bad, domain.HealthBad, bad)
	if c.Unknown > 0 {
		s := fmt.Sprintf("%d other", c.Unknown)
		pp = append(pp, s)
		sp = append(sp, t.Dim.Render(s))
	}
	return strings.Join(sp, "  "), strings.Join(pp, "  ")
}

func (s *pulseScreen) view(m *Model, w, h int) string {
	s.height = h
	t := &m.opts.Theme
	switch {
	case s.loading && !s.have:
		return loadingBody(m, "the overview", w, h)
	case s.err != nil && !s.have:
		return browseErrPanel(m, "the overview", s.err, w, h)
	}
	pods, workloads, haveSnap := s.counts(m)
	d := s.data
	noAccess := func(err error) string { return t.Dim.Render("no access: " + errKind(err)) }
	type line struct{ label, text string }
	var lines []line
	podText, _ := m.countText(pods, "running", "starting", "failing")
	if !haveSnap {
		podText = t.Dim.Render("waiting for the services")
	} else if pods.Total() == 0 {
		podText = t.Dim.Render("none")
	} else if sp := spark(s.hist, 12); sp != "" {
		podText += "   " + t.Dim.Render(sp)
	}
	lines = append(lines, line{"PODS", podText})
	wlText, _ := m.countText(workloads, "ready", "degraded", "down")
	if !haveSnap {
		wlText = t.Dim.Render("waiting for the services")
	} else if workloads.Total() == 0 {
		wlText = t.Dim.Render("none")
	}
	lines = append(lines, line{"WORKLOADS", wlText})
	switch {
	case d.EventsErr != nil:
		lines = append(lines, line{"EVENTS", noAccess(d.EventsErr)})
	case d.Warnings == 0:
		lines = append(lines, line{"EVENTS", t.Ok.Render("no warnings")})
	default:
		var top []string
		for _, r := range d.Top {
			top = append(top, fmt.Sprintf("%s ×%d", cleanText(r.Reason), r.Count))
		}
		lines = append(lines, line{"EVENTS", t.Warn.Render(plural(d.Warnings, "warning")) + t.Dim.Render("   top: "+strings.Join(top, ", "))})
	}
	for _, c := range []struct {
		label string
		count domain.HealthCount
		words [3]string
	}{
		{"VOLUMES", d.PVCs, [3]string{"bound", "pending", "lost"}},
		{"NODES", d.Nodes, [3]string{"ready", "not ready", "down"}},
	} {
		if c.count.Err != nil {
			lines = append(lines, line{c.label, noAccess(c.count.Err)})
			continue
		}
		txt, _ := m.countText(c.count, c.words[0], c.words[1], c.words[2])
		if c.count.Total() == 0 {
			txt = t.Dim.Render("none")
		}
		lines = append(lines, line{c.label, txt})
	}
	report := t.Dim.Render("not run: enter runs it")
	if m.reportRun {
		report = plural(m.reportFindings, "finding") + t.Dim.Render(" at the last run, enter to see")
	}
	lines = append(lines, line{"REPORT", report})
	out := []string{headText(t, " OVERVIEW  "+m.env.Name, w)}
	for i, l := range lines {
		text := " " + t.Key.Render(fmt.Sprintf("%-10s", l.label)) + "  " + l.text
		text = ansi.Truncate(text, w, "…")
		pad := strings.Repeat(" ", max(w-textWidth(text), 0))
		if i == s.cursor {
			plain := ansi.Strip(text)
			text, pad = t.Selected.Render(plain+pad), ""
		}
		out = append(out, text+pad)
	}
	if s.err != nil {
		out = append(out, "", " "+t.Bad.Render("the last read failed: "+errKind(s.err)))
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	return strings.Join(out[:min(len(out), h)], "\n")
}

func (s *pulseScreen) statusLeft(m *Model) string {
	bar := m.barStyle()
	chip := m.chip("OVERVIEW")
	if s.loading && !s.have {
		return chip + bar.Render("reading")
	}
	return chip + bar.Render(m.env.Name+" · refreshes while open")
}

func (s *pulseScreen) hints(m *Model) []hint {
	return []hint{m.pair(ActDown, ActUp, "move"), m.h(ActOpen, "open the list"), m.h(ActRefresh, "reload"), m.h(ActBack, "back"), m.h(ActHelp, "help")}
}

func (s *pulseScreen) prompt(*Model) string { return "" }
