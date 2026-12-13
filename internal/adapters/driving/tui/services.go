package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// servicesScreen is the home screen: one row per repository.
type servicesScreen struct {
	tbl      table
	sort     domain.SortKey
	filter   lineEdit
	editing  bool
	selected string // repo kept selected across updates and re-sorts
	openRepo string // --repo: open once it appears
	missing  string // --repo that did not appear
	height   int    // last body height, for paging
	preview  preview
	cacheKey rowsKey
	cache    []domain.ServiceSummary
	changes  statusChanges
}

func newServicesScreen(openRepo string) *servicesScreen {
	return &servicesScreen{
		openRepo: openRepo,
		tbl: table{cols: []column{
			{title: "REPO", width: 16, flex: true},
			{title: "WL", width: 2, drop: 4},
			{title: "PODS", width: 5},
			{title: "STATUS", width: 18},
			{title: "RST", width: 3},
			{title: "LAST", width: 4, drop: 3},
			{title: "VERSION", width: 13, drop: 5},
			{title: "AGE", width: 4, drop: 2},
			{title: "WHY", width: 24, fill: true, drop: 1},
		}},
	}
}

func (s *servicesScreen) crumbs() []string { return []string{"services"} }

// rows returns the visible services: filtered by name, sorted, repositories
// before unassigned workloads. The result is cached until the snapshot,
// the sort or the filter changes: a frame asks for it several times.
func (s *servicesScreen) rows(m *Model) []domain.ServiceSummary {
	if m.snap == nil {
		return nil
	}
	key := rowsKey{snap: m.snap, sort: s.sort, filter: s.filter.String()}
	if s.cacheKey == key {
		return s.cache
	}
	s.cacheKey, s.cache = key, s.sortedRows(m)
	return s.cache
}

type rowsKey struct {
	snap   *ports.CatalogSnapshot
	sort   domain.SortKey
	filter string
}

func (s *servicesScreen) sortedRows(m *Model) []domain.ServiceSummary {
	q := strings.ToLower(s.filter.String())
	var repos, orphans []domain.ServiceSummary
	for _, r := range m.snap.Services {
		if q != "" && !strings.Contains(strings.ToLower(r.Repo), q) {
			continue
		}
		if r.Unassigned {
			orphans = append(orphans, r)
		} else {
			repos = append(repos, r)
		}
	}
	domain.SortServices(repos, s.sort)
	domain.SortServices(orphans, s.sort)
	return append(repos, orphans...)
}

// sync points the cursor at the selected repository after rows changed.
func (s *servicesScreen) sync(rows []domain.ServiceSummary) {
	if i := slices.IndexFunc(rows, func(r domain.ServiceSummary) bool { return r.Repo == s.selected }); i >= 0 {
		s.tbl.cursor = i
	}
	s.tbl.cursor = max(min(s.tbl.cursor, len(rows)-1), 0)
	if len(rows) > 0 {
		s.selected = rows[s.tbl.cursor].Repo
	}
}

func (s *servicesScreen) move(rows []domain.ServiceSummary, delta int) {
	s.tbl.cursor += delta
	s.selected = ""
	s.tbl.cursor = max(min(s.tbl.cursor, len(rows)-1), 0)
	if len(rows) > 0 {
		s.selected = rows[s.tbl.cursor].Repo
	}
}

func (s *servicesScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case eventsRestMsg:
		return true, s.preview.rest(m, msg)
	case eventsMsg:
		s.preview.store(m, msg)
		return true, nil
	case releasesRestMsg:
		return true, s.preview.rel.rest(m, msg)
	case releasesMsg:
		s.preview.rel.store(m, msg)
		return true, nil
	}
	used, cmd := s.handle(m, msg)
	cur := s.current(m)
	return used, tea.Batch(cmd, s.preview.watch(m, cur), s.preview.rel.watch(m, cur))
}

// current returns the selected service, nil when there is none.
func (s *servicesScreen) current(m *Model) *domain.ServiceSummary {
	rows := s.rows(m)
	s.sync(rows)
	if len(rows) == 0 {
		return nil
	}
	return &rows[s.tbl.cursor]
}

func (s *servicesScreen) handle(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	rows := s.rows(m)
	s.sync(rows)
	switch msg := msg.(type) {
	case snapshotMsg:
		s.changes.observe(msg.snap, m.opts.Now())
		return false, s.openRequested(m)
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelDown:
			s.move(rows, 3)
		case tea.MouseWheelUp:
			s.move(rows, -3)
		}
	case tea.KeyPressMsg:
		if s.editing {
			return true, s.edit(msg)
		}
		return s.key(m, msg, rows)
	}
	return false, nil
}

// openRequested opens the --repo screen once the repo shows up.
func (s *servicesScreen) openRequested(m *Model) tea.Cmd {
	if s.openRepo == "" || m.snap == nil || !m.snap.Synced {
		return nil
	}
	repo := s.openRepo
	s.openRepo = ""
	if _, ok := m.findService(repo); !ok {
		s.missing = repo
		return nil
	}
	s.selected = repo
	return m.push(newLogsScreen(m, repo))
}

// paste puts pasted text in the filter being typed.
func (s *servicesScreen) paste(_ *Model, text string) (bool, tea.Cmd) {
	if !s.editing {
		return false, nil
	}
	s.filter.insert(text)
	return true, nil
}

func (s *servicesScreen) edit(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "enter":
		s.editing = false
	case "esc":
		s.editing = false
		s.filter.Clear()
	default:
		s.filter.handle(k)
	}
	return nil
}

func (s *servicesScreen) key(m *Model, k tea.KeyPressMsg, rows []domain.ServiceSummary) (bool, tea.Cmd) {
	keys, key := m.opts.Keys, k.String()
	page := max(s.height-2, 1)
	switch {
	case keys.Is(key, ActDown):
		s.move(rows, 1)
	case keys.Is(key, ActUp):
		s.move(rows, -1)
	case keys.Is(key, ActPageDown):
		s.move(rows, page)
	case keys.Is(key, ActPageUp):
		s.move(rows, -page)
	case keys.Is(key, ActTop):
		s.move(rows, -len(rows))
	case keys.Is(key, ActBottom):
		s.move(rows, len(rows))
	case keys.Is(key, ActOpen):
		if len(rows) > 0 {
			return true, m.push(newLogsScreen(m, rows[s.tbl.cursor].Repo))
		}
	case keys.Is(key, ActKafka):
		if len(rows) > 0 && m.kafkaRepos[rows[s.tbl.cursor].Repo] {
			return true, m.push(newKafkaTopicsScreen(rows[s.tbl.cursor].Repo))
		}
	case keys.Is(key, ActJournal):
		if len(rows) > 0 {
			l := newLogsScreen(m, rows[s.tbl.cursor].Repo)
			return true, tea.Batch(m.push(l), m.push(newJournalScreen(l)))
		}
	case keys.Is(key, ActUsage):
		if m.opts.Usage == nil {
			m.flash("no usage metrics for this cluster")
			return true, nil
		}
		repo := ""
		if len(rows) > 0 {
			repo = rows[s.tbl.cursor].Repo
		}
		return true, m.push(newUsageScreen(m, repo))
	case keys.Is(key, ActPulse) && m.browseEnabled():
		return true, m.push(newPulseScreen())
	case keys.Is(key, ActSanitize) && m.browseEnabled():
		return true, m.push(newSanitizeScreen())
	case keys.Is(key, ActFilter):
		s.editing = true
	case keys.Is(key, ActSort):
		s.sort = s.sort.Next()
		m.flash("sort " + s.sort.String())
	case keys.Is(key, ActPreview):
		m.flash(s.preview.toggle())
	case keys.Is(key, ActBack) && s.filter.String() != "":
		s.filter.Clear()
	default:
		return false, nil
	}
	return true, nil
}

func (s *servicesScreen) view(m *Model, w, h int) string {
	s.height = h
	t := &m.opts.Theme
	switch {
	case m.watchErr != nil:
		// The watch did not start: nothing retries it.
		return errorPanel(t, errTitle("Cannot watch", m.env.Name, m.watchErr), m.watchErr, errFix(t, m.watchErr),
			t.Dim.Render("press ")+t.Key.Render(m.label(ActRefresh))+t.Dim.Render(" to retry"), w, h)
	case m.snap == nil:
		msg := " connecting to " + m.env.Name
		// A cluster that does not answer takes a while to time out: the
		// elapsed time shows that something is going on.
		if d := m.opts.Now().Sub(m.watchStart); d >= 2*time.Second {
			msg += fmt.Sprintf(" · %ds", int(d.Seconds()))
		}
		return centered(t.Key.Render(m.spinner())+t.Dim.Render(msg), w, h)
	case m.snap.Err != nil && len(m.snap.Services) == 0:
		return errorPanel(t, errTitle("Cannot reach", m.env.Name, m.snap.Err), m.snap.Err, errFix(t, m.snap.Err), m.retryKeys(m.snap.Err), w, h)
	}
	rows := s.rows(m)
	if len(rows) == 0 {
		msg := "no services in " + m.env.Name
		if s.filter.String() != "" {
			msg = fmt.Sprintf("no service matches %q", s.filter.String())
		}
		return s.tbl.render(0, nil, 0, w, 1, t) + "\n" + centered(t.Dim.Render(msg), w, h-1)
	}
	s.sync(rows)
	now := m.opts.Now()
	get := func(i int) []cell {
		c := s.cells(rows[i], now, t, m.opts.Filter, m.kafkaRepos[rows[i].Repo])
		if stale(m.snap, rows[i]) {
			markStale(c, t)
		}
		return c
	}
	flex := 0
	for _, r := range rows {
		n := len(r.Repo)
		if r.Unassigned {
			n += len(" (no repo)")
		}
		if m.kafkaRepos[r.Repo] {
			n += len(kafkaMark)
		}
		flex = max(flex, n)
	}
	s.tbl.titles = nil
	s.tbl.sorted = sortColumn[s.sort]
	side, bottom := s.preview.place(w, h, len(rows))
	if titles := s.groupTitles(rows); titles != nil && len(rows)+len(titles)+1 <= h {
		// Group titles only use lines nothing else needs: they never
		// hide the preview.
		gs, gb := s.preview.place(w, h, len(rows)+len(titles))
		if gs > 0 || gb > 0 || (side == 0 && bottom == 0) {
			s.tbl.titles, s.tbl.titleStyles, side, bottom = titles, s.groupStyles(rows, t), gs, gb
		}
	}
	s.preview.shown = side > 0 || bottom > 0
	switch {
	case side > 0:
		tbl := strings.Split(s.tbl.render(len(rows), get, flex, w-side, h, t), "\n")
		pane := strings.Split(s.preview.render(m, rows[s.tbl.cursor], side-1, h), "\n")
		for i := range tbl {
			tbl[i] += t.Dim.Render("│") + pane[i]
		}
		return strings.Join(tbl, "\n")
	case bottom > 0:
		s.height = h - bottom
		return s.tbl.render(len(rows), get, flex, w, h-bottom, t) + "\n" + s.preview.render(m, rows[s.tbl.cursor], w, bottom)
	}
	return s.tbl.render(len(rows), get, flex, w, h, t)
}

// groupTitles returns the status group titles by first row index when
// sorted by status: "FAILING 3", "HEALTHY 8"…; nil otherwise.
func (s *servicesScreen) groupTitles(rows []domain.ServiceSummary) map[int]string {
	if s.sort != domain.SortByStatus || len(rows) == 0 {
		return nil
	}
	name := func(r domain.ServiceSummary) string {
		if r.Unassigned {
			return "WITHOUT REPO"
		}
		return strings.ToUpper(statusGroups[statusGroup(r.Status)])
	}
	titles := map[int]string{}
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && name(rows[j]) == name(rows[i]) {
			j++
		}
		titles[i] = fmt.Sprintf("%s %d", name(rows[i]), j-i)
		i = j
	}
	return titles
}

// sortColumn is the column (1-based, for table.sorted) of each sort key.
var sortColumn = map[domain.SortKey]int{
	domain.SortByStatus: 4, domain.SortByName: 1, domain.SortByRestarts: 5, domain.SortByAge: 8,
}

// groupStyles colors each group title as its status: a failing group
// stands out before its rows are read.
func (s *servicesScreen) groupStyles(rows []domain.ServiceSummary, t *Theme) map[int]lipgloss.Style {
	styles := map[int]lipgloss.Style{}
	for i := range rows {
		if i == 0 || rows[i].Unassigned != rows[i-1].Unassigned || statusGroup(rows[i].Status) != statusGroup(rows[i-1].Status) {
			st := t.statusStyle(rows[i].Status).Bold(true)
			if rows[i].Unassigned {
				st = t.TableHeader
			}
			styles[i] = st
		}
	}
	return styles
}

// kafkaMark follows the name of a repository with a Kafka screen.
const kafkaMark = " K"

func (s *servicesScreen) cells(r domain.ServiceSummary, now time.Time, t *Theme, filter domain.ContainerFilter, kafka bool) []cell {
	// Names are bold only on rows that need attention: the eye goes to
	// them, the healthy rest stays calm.
	name := cell{text: r.Repo}
	if statusGroup(r.Status) < 2 {
		name.style = t.Bold
	}
	if kafka {
		name.text += kafkaMark
		name.styled = name.style.Render(r.Repo) + t.Info.Render(kafkaMark)
	}
	if r.Unassigned {
		name = cell{text: r.Repo + " (no repo)", style: t.Dim}
		if len(r.WorkloadStates) > 0 && r.WorkloadStates[0].Standalone {
			// a pod group no workload owns: say what it is
			name.text = r.Repo + " (" + string(r.WorkloadStates[0].Ref.Kind) + ")"
		}
	}
	status := cell{text: statusMark(r.Status) + " " + r.Status.String(), style: t.statusStyle(r.Status)}
	if s.changes.recent(r.Repo, now) {
		// Just changed: stand out until the eye finds it, even after a
		// re-sort moved the row.
		status.style = status.style.Reverse(true)
	}
	if r.Status == domain.StatusUnknown && r.DesiredPods == 0 {
		status.text = "○ scaled to 0"
	}
	// Zeros and dashes are dim: the numbers that matter stand out.
	restarts := cell{text: strconv.Itoa(r.Restarts), style: t.Dim}
	switch {
	case r.Restarts >= 5:
		restarts.style = t.Bad
	case r.Restarts > 0:
		restarts.style = t.Warn
	}
	pods := cell{text: fmt.Sprintf("%d/%d", r.ReadyPods, r.DesiredPods)}
	switch {
	case r.DesiredPods > 0 && r.ReadyPods == 0:
		pods.style = t.Bad
	case r.ReadyPods < r.DesiredPods:
		pods.style = t.Warn
	}
	last := cell{text: since(now, r.LastRestart)}
	if last.text == "-" {
		last.style = t.Dim
	}
	why := cell{text: domain.Explain(r, filter, now), style: t.Dim}
	if r.Status < domain.StatusProgressing {
		why.style = lipgloss.NewStyle()
	}
	return []cell{
		name,
		{text: strconv.Itoa(r.Workloads), style: t.Dim},
		pods,
		status,
		restarts,
		last,
		{text: r.Version},
		{text: since(now, r.Created), style: t.Dim},
		why,
	}
}

// stale tells a row whose namespace lost its watch: it shows the service
// as last seen, which may be out of date.
func stale(snap *ports.CatalogSnapshot, r domain.ServiceSummary) bool {
	for _, ref := range r.Refs {
		if _, ok := snap.NamespaceErrs[ref.Namespace]; ok {
			return true
		}
	}
	return false
}

// markStale dims a stale row and says so in words, which also reads
// without colors.
func markStale(cells []cell, t *Theme) {
	for i := range cells {
		cells[i].style, cells[i].styled = t.Dim, ""
	}
	last := &cells[len(cells)-1]
	last.text = strings.TrimSuffix("stale · "+last.text, " · ")
}

func (s *servicesScreen) statusLeft(m *Model) string {
	t := &m.opts.Theme
	bar := t.Status
	if m.env.Production {
		bar = t.StatusProd
	}
	chip := t.Chip.Render("SERVICES") + bar.Render("  ")
	if m.env.Production {
		chip = ""
	}
	if m.snap == nil {
		return chip + bar.Render("loading")
	}
	// First, so that a narrow terminal never cuts it: the rows below may
	// be out of date.
	stalePart := ""
	if since := m.snap.StaleSince; !since.IsZero() && len(m.snap.Services) > 0 {
		stalePart = t.Warn.Inherit(bar).Render(fmt.Sprintf("stale since %s (%s)",
			since.In(time.Local).Format("15:04"), shortAge(m.opts.Now().Sub(since)))) + bar.Render("  ·  ")
	}
	var parts []string
	if s.missing != "" {
		parts = append(parts, bar.Render(fmt.Sprintf("repo %q not found in %s", s.missing, m.env.Name)))
	}
	// The group counts keep their status colors on the bar.
	groupStyle := [len(statusGroups)]lipgloss.Style{t.Bad, t.Warn, t.Info, t.Ok}
	parts = append(parts, statusCounts(s.rows(m), func(g int, text string) string {
		if g < 0 {
			return bar.Render(text)
		}
		return groupStyle[g].Inherit(bar).Render(text)
	}, bar.Render(" · ")), bar.Render("sort "+s.sort.String()))
	var more []string
	if f := s.filter.String(); f != "" {
		more = append(more, "filter "+f)
	}
	if n := len(m.snap.NamespaceErrs); n > 0 {
		var nss []string
		for ns, err := range m.snap.NamespaceErrs {
			nss = append(nss, ns+": "+errKind(err))
		}
		slices.Sort(nss)
		more = append(more, "namespace "+strings.Join(nss, ", "))
	}
	for _, p := range append(more, m.snap.Warnings...) {
		parts = append(parts, bar.Render(p))
	}
	return chip + stalePart + strings.Join(parts, bar.Render("  ·  "))
}

func (s *servicesScreen) hints(m *Model) []hint {
	if s.editing {
		return []hint{{"enter", "keep"}, {"esc", "clear"}, {"ctrl+u", "erase"}}
	}
	hs := []hint{m.h(ActOpen, "logs")}
	if s.kafka(m) {
		hs = append(hs, m.h(ActKafka, "kafka"))
	}
	if m.opts.Usage != nil {
		hs = append(hs, m.h(ActUsage, "usage"))
		hs = append(hs, m.h(ActJournal, "journal"))
	}
	return append(hs,
		m.h(ActFilter, "filter"), m.h(ActSort, "sort"), m.h(ActPreview, "preview"), m.h(ActRefresh, "resync"),
		m.h(ActSwitchEnv, "env"), m.h(ActKeyBar, "keys"), m.h(ActQuit, "quit"), m.h(ActHelp, "help"),
	)
}

// kafka reports whether the selected repository has a Kafka screen.
func (s *servicesScreen) kafka(m *Model) bool {
	r := s.current(m)
	return r != nil && m.kafkaRepos[r.Repo]
}

func (s *servicesScreen) fullHints(m *Model) []hint {
	if s.editing {
		return s.hints(m)
	}
	hs := []hint{
		m.pair(ActDown, ActUp, "move"), m.pair(ActTop, ActBottom, "top/bottom"), m.pair(ActPageDown, ActPageUp, "page"),
		m.h(ActOpen, "logs"), m.h(ActFilter, "filter by name"), m.h(ActSort, "sort: status, name, restarts, age"),
		m.h(ActPreview, "preview on/off"), m.h(ActRefresh, "resync"), m.h(ActSwitchEnv, "switch env"), m.h(ActBack, "clear filter"),
		m.h(ActKeyBar, "keys"), m.h(ActQuit, "quit"), m.h(ActHelp, "help"),
	}
	if m.opts.Usage != nil {
		hs = append([]hint{m.h(ActUsage, "resource usage per namespace and service")}, hs...)
	}
	if s.kafka(m) {
		hs = append([]hint{m.h(ActKafka, "kafka topics, read only")}, hs...)
	}
	return hs
}

func (s *servicesScreen) prompt(m *Model) string {
	if !s.editing && s.filter.String() == "" {
		return ""
	}
	t := &m.opts.Theme
	text := " " + s.filter.String()
	if s.editing {
		text += "_"
	}
	return t.Prompt.Render("/") + t.Bold.Inherit(t.Status).Render(text)
}
