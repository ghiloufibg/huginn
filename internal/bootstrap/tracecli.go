package bootstrap

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/ghiloufibg/huginn/internal/adapters/driven/clock"
	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
	"github.com/ghiloufibg/huginn/internal/config"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/diag"
)

// traceGuard says when a search is refused without --yes: the questions the
// TUI asks in a popup (docs/plan/M24-correlation-search.md, D-081).
type traceGuard struct {
	production bool
	above      int // containers over which the search is confirmed
}

func traceCommand(ctx context.Context, o cli.TraceOptions, w io.Writer) error {
	log, closer, _, err := diag.Open(diag.Options{Level: o.LogLevel, Debug: os.Getenv(diag.EnvDebug), Dir: cacheDir()})
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	return traceRun(ctx, o, SystemEnv(), log, w, os.Stderr, term.IsTerminal(int(os.Stdout.Fd())))
}

// traceRun builds the search the way the TUI does, without the TUI.
func traceRun(ctx context.Context, o cli.TraceOptions, e Env, log *slog.Logger, w, errw io.Writer, terminal bool) error {
	id, err := domain.ParseCorrelationID(o.ID)
	if err != nil {
		return err
	}
	c, err := LoadConfig(o.Options, e)
	if err != nil {
		return err
	}
	lp, probs := logParts(c)
	if len(probs) > 0 {
		return &config.Error{Dir: c.Dir, Problems: probs}
	}
	env, err := ResolveEnv(o.Options, e.Getenv, c)
	if err != nil {
		return err
	}
	window, err := traceWindow(c, o)
	if err != nil {
		return err
	}
	mode, err := domain.ParseContainerMode(c.Containers.DefaultMode)
	if err != nil {
		return err
	}
	if o.Containers != "" {
		if mode, err = domain.ParseContainerMode(o.Containers); err != nil {
			return fmt.Errorf("--containers: %w", err)
		}
	}
	clientName := "kubernetes"
	if o.Demo {
		clientName = "demo"
	}
	factory, err := clusterRegistry().Lookup(clientName)
	if err != nil {
		return err
	}
	cluster, err := factory(c, clock.New(), log)
	if err != nil {
		return err
	}
	redactor, err := domain.NewRedactor(c.UI.Redact) // validated with the folder
	if err != nil {
		return err
	}
	fields, err := correlationFields(c, o.IDFields, o.IDPattern)
	if err != nil {
		return err
	}
	search := newCorrelation(c, scopes(c, nil), cluster, clock.New(), containerFilter(c), lp.decoders, fields, log)
	guard := traceGuard{production: c.Environments.ByName[env.String()].Production, above: c.Huginn.Correlation.ConfirmAboveContainers}
	q := ports.CorrelationQuery{Env: env, ID: id, Window: window, Namespaces: o.Namespaces, Containers: mode}
	return traceCorrelation(ctx, search, q, guard, o.Yes, o.Raw, redactor, terminal, w, errw)
}

// traceWindow is the history to read: --since or --from/--to, else the
// default window of the correlation section.
func traceWindow(c *config.Config, o cli.TraceOptions) (domain.TimeWindow, error) {
	switch {
	case o.From != "": // an absolute range, typed in the machine's time zone
		tw, err := domain.ParseTimeRange(o.From, o.To, clock.New().Now(), time.Local)
		if err != nil {
			return domain.TimeWindow{}, fmt.Errorf("--from/--to: %w", err)
		}
		return tw, nil
	case o.Since != "":
		tw, err := domain.ParseTimeWindow(o.Since, 0, 0)
		if err != nil || tw.Since <= 0 {
			return domain.TimeWindow{}, fmt.Errorf("--since %q: a duration such as 15m, 1h or 2d", o.Since)
		}
		return tw, nil
	}
	return correlationWindow(c), nil
}

// traceCorrelation plans the search, refuses it when it needs a
// confirmation that was not given, reads it to its end and prints the lines
// in time order. Notices go to errw; nothing found is an error, as for grep.
func traceCorrelation(ctx context.Context, search ports.CorrelationSearch, q ports.CorrelationQuery, g traceGuard, yes, raw bool, redact domain.Redactor, terminal bool, w, errw io.Writer) error {
	plan, err := search.Plan(ctx, q)
	if err != nil {
		return err
	}
	noticed := len(plan.Notices)
	var unread []string // the containers whose lines are missing: the result is partial (exit 3)
	for _, n := range plan.Notices {
		if n.Unread {
			unread = append(unread, n.Name)
		}
		fmt.Fprintln(errw, "huginn: notice:", domain.EscapeControls(n.Text))
	}
	if plan.Containers > 0 && !yes && (g.production || plan.Containers > g.above) {
		why := fmt.Sprintf("%d containers", plan.Containers)
		if g.production {
			why = "a production environment, " + why
		}
		return fmt.Errorf("reading %s of %d namespaces and %d services: give --yes to confirm", why, len(plan.Namespaces), plan.Services)
	}
	ch, err := search.Open(ctx, plan) // what was planned, not listed again
	if err != nil {
		return err
	}
	var entries []domain.LogEntry
	for b := range ch {
		entries = append(entries, b.Entries...)
		noticed += len(b.Notices)
		for _, n := range b.Notices {
			if n.Unread {
				unread = append(unread, n.Name)
			}
			fmt.Fprintln(errw, "huginn: notice:", domain.EscapeControls(n.Text))
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		hint := "the id must be mapped by trace_id in the log format, or be in a field of correlation.id_fields"
		if noticed > 0 {
			hint = "see the notices above; " + hint
		}
		if len(unread) > 0 {
			// Nothing found, but not everything was read: the id may be in a container that could not be.
			return &PartialError{Unread: len(unread), Total: plan.Containers, Lines: 0}
		}
		return fmt.Errorf("no line carries the id %s in the last %s (%s)", q.ID, q.Window.Label(), hint)
	}
	domain.SortCorrelated(entries)
	for i := range entries {
		var line string
		if raw {
			line = entries[i].Raw
			if terminal {
				line = domain.EscapeControls(line)
			}
		} else {
			line = traceLine(&entries[i])
		}
		if _, err := io.WriteString(w, redact.Redact(line)+"\n"); err != nil {
			return err
		}
	}
	if len(unread) > 0 {
		// The lines found are printed; the exit code says that others may be missing.
		return &PartialError{Unread: len(unread), Total: plan.Containers, Lines: len(entries)}
	}
	return nil
}

// PartialError ends a search that read only part of its containers: the lines found were printed, and the lines of
// the containers that could not be read are missing, so a script must not take the output for the whole answer
// (exit code ExitPartial). The notices above name each container and say why.
type PartialError struct {
	Unread, Total, Lines int
}

func (e *PartialError) Error() string {
	if e.Lines == 0 {
		return fmt.Sprintf("partial result: no line found, but %d of %d containers could not be read (see the notices above), so the id may be in one of them", e.Unread, e.Total)
	}
	return fmt.Sprintf("partial result: %d of %d containers could not be read (see the notices above); the %d lines printed are those of the others", e.Unread, e.Total, e.Lines)
}

// traceLine is one line of the text output: time, namespace/service, pod,
// level and message, then the stack trace. Log text is untrusted (D-037):
// control characters are written escaped.
func traceLine(e *domain.LogEntry) string {
	at := e.Time
	if at.IsZero() {
		at = e.Received
	}
	origin := ""
	if e.Origin != nil {
		origin = e.Origin.String()
	}
	line := fmt.Sprintf("%s  %s  %s  %-5s  %s", at.UTC().Format("2006-01-02T15:04:05.000Z"), origin, e.Pod, e.Level, domain.EscapeControls(e.Message))
	if e.Stack != "" {
		for _, s := range strings.Split(strings.TrimRight(e.Stack, "\n"), "\n") {
			line += "\n" + domain.EscapeControls(s)
		}
	}
	return line
}
