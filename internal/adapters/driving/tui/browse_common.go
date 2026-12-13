package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// Shared parts of the resource screens (docs/plan/M28-resource-browser.md):
// the list, the object, the overview, the dependency tree and the report.

// browseTimeout bounds one read of the cluster by a resource screen.
const browseTimeout = 30 * time.Second

// browseRefresh is how often an open resource screen reads again.
func (m *Model) browseRefresh() time.Duration {
	if d := m.opts.BrowseRefresh; d != 0 {
		return d
	}
	return 10 * time.Second
}

// barStyle is the style of the status bar the screen's status text sits on.
func (m *Model) barStyle() lipgloss.Style {
	if m.env.Production {
		return m.opts.Theme.StatusProd
	}
	return m.opts.Theme.Status
}

// chip is the mode chip of a screen at the start of the status bar; a
// production environment shows its own chip instead (see servicesScreen).
func (m *Model) chip(label string) string {
	if m.env.Production {
		return ""
	}
	return m.opts.Theme.Chip.Render(label) + m.barStyle().Render("  ")
}

// statusJoin writes the parts of a status text apart by a dot.
func (m *Model) statusJoin(parts ...string) string {
	bar := m.barStyle()
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, bar.Render("  ·  "))
}

// healthMark is the mark of a health, the same marks as a service's status.
func healthMark(h domain.Health) string {
	switch h {
	case domain.HealthBad:
		return "✗"
	case domain.HealthWarn:
		return "▲"
	case domain.HealthOK:
		return "✓"
	}
	return " "
}

// healthStyle is the style of a health: bad red, warn yellow, ok green.
func (t *Theme) healthStyle(h domain.Health) lipgloss.Style {
	switch h {
	case domain.HealthBad:
		return t.Bad
	case domain.HealthWarn:
		return t.Warn
	case domain.HealthOK:
		return t.Ok
	}
	return lipgloss.NewStyle()
}

// healthGroup is the title of the rows of one health, in the order the list
// puts them: what needs attention first.
var healthGroups = map[domain.Health]string{
	domain.HealthBad: "FAILING", domain.HealthWarn: "WARNING", domain.HealthUnknown: "OTHER", domain.HealthOK: "HEALTHY",
}

// healthRank orders the healths in a list: failing, warning, unknown, healthy.
func healthRank(h domain.Health) int {
	switch h {
	case domain.HealthBad:
		return 0
	case domain.HealthWarn:
		return 1
	case domain.HealthUnknown:
		return 2
	}
	return 3
}

// browseErrPanel is the screen of a kind that could not be read.
func browseErrPanel(m *Model, what string, err error, w, h int) string {
	t := &m.opts.Theme
	title := errTitle("Cannot read "+what+" of", m.env.Name, err)
	fix := errFix(t, err)
	switch {
	case errors.Is(err, domain.ErrForbidden):
		title = "No access to " + what
		fix = "Your role cannot read this here. Everything else still works: " + t.Key.Render(m.label(ActBack)) + " goes back."
	case errors.Is(err, domain.ErrNotFound):
		title = "Not found: " + what
		fix = ""
	}
	return errorPanel(t, title, err, fix, t.Dim.Render("press ")+t.Key.Render(m.label(ActRefresh))+t.Dim.Render(" to retry · ")+t.Key.Render(m.label(ActBack))+t.Dim.Render(" to go back"), w, h)
}

// loadingBody is the body of a screen waiting for its first read.
func loadingBody(m *Model, what string, w, h int) string {
	t := &m.opts.Theme
	return centered(t.Key.Render(m.spinner())+t.Dim.Render(" reading "+what+" of "+m.env.Name), w, h)
}

// cmdWithTimeout runs a read in the background and returns its result as a
// message.
func (m *Model) readCmd(f func(ctx context.Context) tea.Msg) tea.Cmd {
	parent := m.opts.Context
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, browseTimeout)
		defer cancel()
		return f(ctx)
	}
}

// browseTick schedules the next read of a screen; a negative interval
// (Options.BrowseRefresh) turns polling off, which tests use.
func browseTick(d time.Duration, msg tea.Msg) tea.Cmd {
	if d < 0 {
		return nil
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// browseEnabled reports whether the resource screens exist.
func (m *Model) browseEnabled() bool { return m.opts.Browse != nil }

// redactText hides what browse.yaml and ui.yaml redact, for what a resource
// screen shows or copies.
func (m *Model) redactText(s string) string {
	s = cleanText(s)
	if m.opts.BrowseRedactor.Active() {
		return m.opts.BrowseRedactor.Redact(s)
	}
	return s
}

// sinceShort is a short age for a time, "-" when unknown.
func sinceShort(now, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return shortAge(now.Sub(t))
}
