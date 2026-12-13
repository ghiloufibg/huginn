package tui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// browseScreen lists the objects of one kind, in the style of the services
// screen: a head band, a mark and a color by health, group titles alone on
// their line, the same keys (docs/plan/M28-resource-browser.md §6.1). The
// columns are the server's.
type browseScreen struct {
	kind   domain.ResourceKind
	target *domain.Target // a list reached from a link: the pods of a service

	data    domain.ResourceTable
	have    bool
	err     error // the last read failed (data, if any, is the last good one)
	loading bool
	seq     int // bumped on close: a late answer or tick is dropped
	at      time.Time
	version int // bumped by each read: invalidates the caches

	tbl      table
	filter   lineEdit
	editing  bool
	warn     bool // an events list shows warnings only
	sortMode int
	selected string // the row kept under the cursor across reads
	height   int

	cache struct {
		key  browseKey
		rows []domain.ResourceRow
		heal []domain.Health
	}
	colKey  browseColKey
	cols    []column
	flexLen int
}

type browseKey struct {
	version int
	filter  string
	warn    bool
	sort    int
}

type browseColKey struct {
	version, width int
	multi          bool
}

// Messages of the resource screens: a screen ignores those of another.
type (
	browseListMsg struct {
		s   *browseScreen
		seq int
		tbl domain.ResourceTable
		err error
	}
	browseTickMsg struct {
		s   *browseScreen
		seq int
	}
	// openTargetMsg is the answer to following a link from origin.
	openTargetMsg struct {
		origin screen
		tgt    domain.Target
		err    error
	}
)

// Sort modes of a list: by health (default), by name, as the server read them
// (newest first for events).
const (
	browseSortHealth = iota
	browseSortName
	browseSortRead
	browseSorts
)

var browseSortNames = [...]string{"status", "name", "as read"}

func newBrowseScreen(kind domain.ResourceKind) *browseScreen {
	s := &browseScreen{kind: cleanKind(kind), loading: true}
	if isEvents(kind) {
		s.sortMode = browseSortRead
	}
	return s
}

func newBrowseTarget(t domain.Target) *browseScreen {
	s := newBrowseScreen(t.Kind)
	t.Title = cleanText(t.Title)
	s.target = &t
	return s
}

func isEvents(k domain.ResourceKind) bool { return k.Kind == "Event" }

// wideKind says which kinds are listed with the server's secondary columns:
// a binding's whole point is who it grants to (users, groups, service
// accounts), which only the wide form prints.
func wideKind(k domain.ResourceKind) bool {
	return k.Group == "rbac.authorization.k8s.io" && (k.Kind == "RoleBinding" || k.Kind == "ClusterRoleBinding")
}

func (s *browseScreen) crumbs() []string {
	if s.target != nil {
		return []string{"services", s.target.Title}
	}
	return []string{"services", s.kind.Name}
}

func (s *browseScreen) init(m *Model) tea.Cmd {
	return tea.Batch(s.fetch(m), browseTick(m.browseRefresh(), browseTickMsg{s, s.seq}))
}

func (s *browseScreen) close() { s.seq++ }

// fetch reads the list in the background.
func (s *browseScreen) fetch(m *Model) tea.Cmd {
	b, env, seq, rows := m.opts.Browse, domain.Env(m.env.Name), s.seq, m.opts.BrowseRows
	kind, target := s.kind, s.target
	return m.readCmd(func(ctx context.Context) tea.Msg {
		var tbl domain.ResourceTable
		var err error
		if target != nil {
			tbl, err = b.ListTarget(ctx, env, *target)
		} else {
			tbl, err = b.List(ctx, env, kind, ports.ListOptions{MaxRows: rows, Wide: wideKind(kind)})
		}
		return browseListMsg{s: s, seq: seq, tbl: tbl, err: err}
	})
}

func (s *browseScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case browseListMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		s.loading = false
		if msg.err != nil {
			s.err = msg.err
			return true, nil
		}
		s.err, s.data, s.have, s.at = nil, cleanTable(msg.tbl), true, m.opts.Now()
		s.version++
		return true, nil
	case browseTickMsg:
		if msg.s != s || msg.seq != s.seq {
			return false, nil
		}
		next := browseTick(m.browseRefresh(), browseTickMsg{s, s.seq})
		if m.top() != s { // only the open screen reads
			return true, next
		}
		return true, tea.Batch(s.fetch(m), next)
	case openTargetMsg:
		if msg.origin != screen(s) {
			return false, nil
		}
		return true, m.openTarget(msg)
	case tea.MouseWheelMsg:
		rows, _ := s.visible(m)
		switch msg.Button {
		case tea.MouseWheelDown:
			s.move(rows, 3)
		case tea.MouseWheelUp:
			s.move(rows, -3)
		}
		return true, nil
	case tea.KeyPressMsg:
		if s.editing {
			return true, s.edit(msg)
		}
		return s.key(m, msg)
	}
	return false, nil
}

func (s *browseScreen) paste(_ *Model, text string) (bool, tea.Cmd) {
	if !s.editing {
		return false, nil
	}
	s.filter.insert(text)
	return true, nil
}

func (s *browseScreen) edit(k tea.KeyPressMsg) tea.Cmd {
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

func (s *browseScreen) move(rows []domain.ResourceRow, delta int) {
	s.tbl.cursor = max(min(s.tbl.cursor+delta, len(rows)-1), 0)
	s.selected = ""
	if len(rows) > 0 {
		s.selected = rows[s.tbl.cursor].Ref.String()
	}
}

func (s *browseScreen) key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	keys, key := m.opts.Keys, k.String()
	rows, _ := s.visible(m)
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
		if len(rows) == 0 {
			return true, nil
		}
		r := rows[s.tbl.cursor]
		if isEvents(s.kind) {
			return true, s.openInvolved(m, r)
		}
		return true, m.push(newObjectScreen(r.Ref))
	case keys.Is(key, ActXray):
		if len(rows) > 0 {
			return true, m.push(newXrayScreen(rows[s.tbl.cursor].Ref))
		}
	case keys.Is(key, ActFilter):
		s.editing = true
	case keys.Is(key, ActSort):
		s.sortMode = (s.sortMode + 1) % browseSorts
		m.flash("sort " + browseSortNames[s.sortMode])
	case keys.Is(key, ActWarnAndError):
		if isEvents(s.kind) {
			s.warn = true
			m.flash("warnings only")
		}
	case keys.Is(key, ActAllLevels):
		if isEvents(s.kind) {
			s.warn = false
			m.flash("all events")
		}
	case keys.Is(key, ActCopy):
		if len(rows) > 0 {
			return true, m.copyText(m.redactText(cleanText(strings.Join(rows[s.tbl.cursor].Cells, "  "))), "row", "text")
		}
	case keys.Is(key, ActRefresh):
		s.loading = !s.have
		s.err = nil
		return true, s.fetch(m)
	case keys.Is(key, ActBack) && s.filter.String() != "":
		s.filter.Clear()
	default:
		return false, nil
	}
	return true, nil
}

// openInvolved opens the object an event is about ("pod/payment-7d9f").
func (s *browseScreen) openInvolved(m *Model, r domain.ResourceRow) tea.Cmd {
	col := s.data.Column("Object")
	if col < 0 || col >= len(r.Cells) {
		return m.push(newObjectScreen(r.Ref))
	}
	word, name, ok := strings.Cut(r.Cells[col], "/")
	if !ok {
		m.flash("this event names no object")
		return nil
	}
	return m.resolveCmd(s, r.Ref, domain.Relation{Kind: word, Name: name, Namespace: r.Ref.Namespace})
}

// visible returns the rows shown (filtered, sorted) and their health. The
// result is kept until the data, the filter, the warnings or the sort change.
func (s *browseScreen) visible(m *Model) ([]domain.ResourceRow, []domain.Health) {
	key := browseKey{s.version, s.filter.String(), s.warn, s.sortMode}
	if s.cache.key == key && s.cache.rows != nil {
		return s.cache.rows, s.cache.heal
	}
	t := s.data
	if s.warn {
		t = domain.WarningRows(t)
	}
	q := strings.ToLower(strings.TrimSpace(s.filter.String()))
	nsOnly, name := "", q
	if rest, ok := strings.CutPrefix(q, "ns:"); ok {
		nsOnly, name, _ = strings.Cut(rest, " ")
		name = strings.TrimSpace(name)
	}
	type item struct {
		r domain.ResourceRow
		h domain.Health
	}
	var items []item
	for _, r := range t.Rows {
		if nsOnly != "" && !strings.Contains(strings.ToLower(r.Ref.Namespace), nsOnly) {
			continue
		}
		if name != "" && !strings.Contains(strings.ToLower(strings.Join(r.Cells, " ")), name) {
			continue
		}
		items = append(items, item{r, s.data.RowHealth(r)})
	}
	switch s.sortMode {
	case browseSortHealth:
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if healthRank(a.h) != healthRank(b.h) {
				return healthRank(a.h) < healthRank(b.h)
			}
			if a.r.Ref.Namespace != b.r.Ref.Namespace {
				return a.r.Ref.Namespace < b.r.Ref.Namespace
			}
			return a.r.Ref.Name < b.r.Ref.Name
		})
	case browseSortName:
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i].r.Ref, items[j].r.Ref
			if a.Namespace != b.Namespace {
				return a.Namespace < b.Namespace
			}
			return a.Name < b.Name
		})
	}
	// make, not a nil slice: an empty list is a computed one.
	rows, heal := make([]domain.ResourceRow, len(items)), make([]domain.Health, len(items))
	for i, it := range items {
		rows[i], heal[i] = it.r, it.h
	}
	s.cache.key, s.cache.rows, s.cache.heal = key, rows, heal
	return rows, heal
}

// sync keeps the cursor on the selected row after the rows changed.
func (s *browseScreen) sync(rows []domain.ResourceRow) {
	if s.selected != "" {
		for i, r := range rows {
			if r.Ref.String() == s.selected {
				s.tbl.cursor = i
				break
			}
		}
	}
	s.tbl.cursor = max(min(s.tbl.cursor, len(rows)-1), 0)
	if len(rows) > 0 {
		s.selected = rows[s.tbl.cursor].Ref.String()
	}
}

// columns lays the columns out for the rows: a mark, the namespace when the
// environment has several, then the server's, each as wide as its content
// (up to a cap), the last taking what is left. The rightmost go first when
// the terminal is narrow.
func (s *browseScreen) columns(m *Model, rows []domain.ResourceRow, w int) ([]column, int) {
	multi := s.kind.Namespaced && len(m.env.Namespaces) > 1
	key := browseColKey{s.version, w, multi}
	if s.colKey == key && s.cols != nil && len(rows) > 0 {
		return s.cols, s.flexLen
	}
	n := len(s.data.Columns)
	cols := []column{{title: "", width: 1}}
	if multi {
		wd := len("NAMESPACE")
		for _, r := range rows {
			wd = max(wd, textWidth(r.Ref.Namespace))
		}
		cols = append(cols, column{title: "NAMESPACE", width: min(wd, 30), drop: n + 1})
	}
	flex := 0
	for i, title := range s.data.Columns {
		wd := len(title)
		for _, r := range rows {
			if i < len(r.Cells) {
				wd = max(wd, textWidth(r.Cells[i]))
			}
		}
		c := column{title: strings.ToUpper(title), width: min(wd, 48)}
		c.drop = n - i // the rightmost columns go first on a narrow terminal
		if i == n-1 {
			c.fill, c.width, c.drop = true, min(wd, 90), 1
		}
		if i == 0 { // the name: never dropped, takes the room that is left
			c.flex, c.width, c.drop = true, max(min(wd, 48), 10), 0
			flex = wd
		}
		cols = append(cols, c)
	}
	s.cols, s.flexLen, s.colKey = cols, flex, key
	return cols, flex
}

// cells draws the cells of one row.
func (s *browseScreen) cells(m *Model, r domain.ResourceRow, h domain.Health) []cell {
	t := &m.opts.Theme
	multi := s.kind.Namespaced && len(m.env.Namespaces) > 1
	out := []cell{{text: healthMark(h), style: t.healthStyle(h)}}
	if multi {
		out = append(out, cell{text: cleanText(r.Ref.Namespace), style: t.Dim})
	}
	statusCol := -1
	for _, title := range statusColumns() {
		if i := s.data.Column(title); i >= 0 {
			statusCol = i
			break
		}
	}
	for i, text := range r.Cells {
		text = cleanText(text)
		c := cell{text: text}
		title := ""
		if i < len(s.data.Columns) {
			title = strings.ToLower(s.data.Columns[i])
		}
		switch {
		case i == 0 && (h == domain.HealthBad || h == domain.HealthWarn):
			c.style = t.Bold
		case i == statusCol && h != domain.HealthUnknown:
			c.style = t.healthStyle(h)
		case title == "age" || title == "last seen" || title == "created at":
			c.style = t.Dim
		case title == "type" && strings.EqualFold(text, "Warning"):
			c.style = t.Warn
		case (title == "restarts" || title == "count") && text != "0" && text != "1" && text != "":
			c.style = t.Warn
		}
		out = append(out, c)
	}
	return out
}

// statusColumns are the titles that say how an object is.
func statusColumns() []string {
	return []string{"status", "phase", "state", "ready", "available", "health", "condition"}
}

func (s *browseScreen) view(m *Model, w, h int) string {
	s.height = h
	t := &m.opts.Theme
	what := s.kind.Name
	if s.target != nil {
		what = s.target.Title
	}
	switch {
	case s.loading && !s.have:
		return loadingBody(m, what, w, h)
	case s.err != nil && !s.have:
		return browseErrPanel(m, what, s.err, w, h)
	}
	rows, heal := s.visible(m)
	if len(rows) == 0 {
		msg := "no " + s.kind.Name + " in " + m.env.Name
		switch {
		case s.filter.String() != "":
			msg = fmt.Sprintf("no %s matches %q", s.kind.Name, s.filter.String())
		case s.warn:
			msg = "no warning events in " + m.env.Name
		}
		return headBandOf(t, s.data.Columns, w) + "\n" + centered(t.Dim.Render(msg), w, h-1)
	}
	s.sync(rows)
	cols, flex := s.columns(m, rows, w)
	s.tbl.cols = cols
	s.tbl.sorted = 0
	s.tbl.titles, s.tbl.titleStyles = s.groups(rows, heal, t, h)
	get := func(i int) []cell {
		c := s.cells(m, rows[i], heal[i])
		if s.err != nil { // the last read failed: this is the last good state
			markStale(c, t)
		}
		return c
	}
	return s.tbl.render(len(rows), get, flex, w, h, t)
}

// headBandOf draws a head with only titles, for an empty list.
func headBandOf(t *Theme, titles []string, w int) string {
	var segs []headSeg
	segs = append(segs, headSeg{" ", 1, false})
	for _, title := range titles {
		segs = append(segs, headSeg{strings.ToUpper(title), len(title), false})
	}
	return headBand(t, segs, w)
}

// groups returns the health group titles ("FAILING 3") when the rows are
// sorted by health and some row has a health; the titles use the lines the
// rows leave.
func (s *browseScreen) groups(rows []domain.ResourceRow, heal []domain.Health, t *Theme, h int) (map[int]string, map[int]lipgloss.Style) {
	if s.sortMode != browseSortHealth {
		return nil, nil
	}
	known := false
	for _, x := range heal {
		if x != domain.HealthUnknown {
			known = true
			break
		}
	}
	if !known {
		return nil, nil
	}
	titles, styles := map[int]string{}, map[int]lipgloss.Style{}
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && heal[j] == heal[i] {
			j++
		}
		titles[i] = healthGroups[heal[i]] + " " + strconv.Itoa(j-i)
		st := t.healthStyle(heal[i]).Bold(true)
		if heal[i] == domain.HealthUnknown {
			st = t.TableHeader
		}
		styles[i] = st
		i = j
	}
	if len(rows)+len(titles)+1 > h {
		return nil, nil
	}
	return titles, styles
}

func (s *browseScreen) statusLeft(m *Model) string {
	bar := m.barStyle()
	t := &m.opts.Theme
	what := strings.ToUpper(s.kind.Name)
	if s.target != nil {
		what = strings.ToUpper(s.target.Kind.Name)
	}
	parts := []string{}
	switch {
	case s.loading && !s.have:
		return m.chip(what) + bar.Render("reading")
	case s.err != nil && !s.have:
		return m.chip(what) + t.Bad.Inherit(bar).Render(errKind(s.err))
	}
	rows, heal := s.visible(m)
	parts = append(parts, bar.Render(strconv.Itoa(len(rows))+" "+s.kind.Name))
	var bad, warn int
	for _, x := range heal {
		switch x {
		case domain.HealthBad:
			bad++
		case domain.HealthWarn:
			warn++
		}
	}
	if bad > 0 {
		parts = append(parts, t.Bad.Inherit(bar).Render(strconv.Itoa(bad)+" failing"))
	}
	if warn > 0 {
		parts = append(parts, t.Warn.Inherit(bar).Render(strconv.Itoa(warn)+" warning"))
	}
	parts = append(parts, bar.Render("sort "+browseSortNames[s.sortMode]))
	if f := s.filter.String(); f != "" {
		parts = append(parts, bar.Render("filter "+f))
	}
	if s.warn {
		parts = append(parts, bar.Render("warnings only"))
	}
	if s.data.Truncated() {
		parts = append(parts, t.Warn.Inherit(bar).Render(fmt.Sprintf("first %d of %d: filter to narrow", len(s.data.Rows), s.data.Total)))
	}
	if len(s.data.Errs) > 0 {
		var nss []string
		for ns, err := range s.data.Errs {
			nss = append(nss, ns+": "+errKind(err))
		}
		sort.Strings(nss)
		parts = append(parts, t.Warn.Inherit(bar).Render(strings.Join(nss, ", ")))
	}
	if s.err != nil {
		parts = append(parts, t.Bad.Inherit(bar).Render("stale since "+s.at.In(time.Local).Format("15:04")+": "+errKind(s.err)))
	}
	return m.chip(what) + m.statusJoin(parts...)
}

func (s *browseScreen) hints(m *Model) []hint {
	if s.editing {
		return []hint{{"enter", "keep"}, {"esc", "clear"}, {"ctrl+u", "erase"}}
	}
	hs := []hint{m.h(ActOpen, "open"), m.h(ActXray, "tree"), m.h(ActFilter, "filter"), m.h(ActSort, "sort")}
	if isEvents(s.kind) {
		hs = append(hs, m.h(ActWarnAndError, "warnings"), m.h(ActAllLevels, "all"))
	}
	return append(hs, m.h(ActCopy, "copy"), m.h(ActRefresh, "reload"), m.h(ActBack, "back"), m.h(ActHelp, "help"))
}

func (s *browseScreen) prompt(m *Model) string {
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

// resolveCmd follows a link from origin: the answer is an openTargetMsg.
func (m *Model) resolveCmd(origin screen, from domain.ObjectRef, rel domain.Relation) tea.Cmd {
	b, env := m.opts.Browse, domain.Env(m.env.Name)
	return m.readCmd(func(ctx context.Context) tea.Msg {
		tgt, err := b.Resolve(ctx, env, from, rel)
		return openTargetMsg{origin: origin, tgt: tgt, err: err}
	})
}

// openTarget opens what a link leads to: an object, or a list.
func (m *Model) openTarget(msg openTargetMsg) tea.Cmd {
	if msg.err != nil {
		m.flash("cannot open: " + errKind(msg.err))
		return nil
	}
	if msg.tgt.List {
		return m.push(newBrowseTarget(msg.tgt))
	}
	return m.push(newObjectScreen(msg.tgt.Ref))
}
