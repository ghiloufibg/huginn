package bootstrap

import (
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ghiloufibg/huginn/internal/adapters/driven/layout"
	"github.com/ghiloufibg/huginn/internal/adapters/driven/logformat"
	"github.com/ghiloufibg/huginn/internal/config"
	"github.com/ghiloufibg/huginn/internal/core/app"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// decoderRegistry lists the decoders selectable with formats/*.yaml
// decoder. Adding one is an adapter plus a line here.
func decoderRegistry() *ports.Registry[func(config.Format) ports.LogDecoder] {
	r := ports.NewRegistry[func(config.Format) ports.LogDecoder]("log decoder")
	r.Register("json", func(f config.Format) ports.LogDecoder {
		fm := f.Fields
		return logformat.NewJSON(logformat.Profile{
			Name: f.Name, Timestamp: fm.Time, Level: fm.Level, Logger: fm.Logger, Thread: fm.Thread, Message: fm.Message,
			Stack: fm.Stack, TraceID: fm.TraceID, App: fm.App, PID: fm.PID, LevelAliases: levelAliases(f), Hidden: f.Hidden,
			Transforms: transforms(f), LevelField: f.LevelFrom.Field, LevelRules: levelRules(f),
			Exchanges: exchangeRules(f),
		})
	})
	r.Register("regex", func(f config.Format) ports.LogDecoder {
		return logformat.NewRegex(logformat.RegexProfile{
			Name: f.Name, Pattern: regexp.MustCompile(f.Pattern), TimeFormat: f.TimeFormat,
			LevelAliases: levelAliases(f), LevelField: f.LevelFrom.Field, LevelRules: levelRules(f),
			Exchanges: exchangeRules(f),
		})
	})
	r.Register("plain", func(f config.Format) ports.LogDecoder { return logformat.NewPlain(f.Name) })
	return r
}

// exchangeRules turns the exchanges of a format into rules. The folder is
// validated, so they are valid.
func exchangeRules(f config.Format) []domain.ExchangeRule {
	var out []domain.ExchangeRule
	for _, x := range f.Exchanges {
		if r, err := x.Rule(); err == nil {
			out = append(out, r)
		}
	}
	return out
}

// levelRules turns level_from.map into rules, sorted by glob so that
// rules of the same length keep a stable order. The folder is validated,
// so levels parse.
func levelRules(f config.Format) []logformat.LevelRule {
	var out []logformat.LevelRule
	for glob, lvl := range f.LevelFrom.Map {
		l, _ := domain.ParseLevel(lvl)
		out = append(out, logformat.LevelRule{Glob: glob, Level: l})
	}
	slices.SortFunc(out, func(a, b logformat.LevelRule) int { return strings.Compare(a.Glob, b.Glob) })
	return out
}

// transformOrder is the order transforms apply in, whatever the order of
// the file.
var transformOrder = []string{"message", "logger", "thread", "trace_id", "app", "pid"}

// transforms compiles the transform section of a json format. The folder
// is validated, so the patterns compile.
func transforms(f config.Format) []logformat.FieldTransform {
	var out []logformat.FieldTransform
	for _, field := range transformOrder {
		if t, ok := f.Transform[field]; ok {
			ft := logformat.FieldTransform{
				Field: field, Pattern: regexp.MustCompile(t.Pattern), Pairs: t.Pairs, MaxBytes: t.MaxBytes, MaxFields: t.MaxFields,
			}
			if t.PairPattern != "" {
				ft.PairPattern = regexp.MustCompile(t.PairPattern)
			}
			out = append(out, ft)
		}
	}
	return out
}

// levelAliases turns the levels section (level → spellings) into the
// decoders' spelling → level map. The folder is validated, so levels parse.
func levelAliases(f config.Format) map[string]domain.Level {
	out := map[string]domain.Level{}
	for lvl, spellings := range f.Levels {
		l, _ := domain.ParseLevel(lvl)
		for _, s := range spellings {
			out[strings.ToLower(s)] = l
		}
	}
	return out
}

// loggerMute compiles the muted loggers of a format (nil: none). The
// folder is validated, so patterns and levels parse.
func loggerMute(f config.Format) *domain.LoggerMute {
	keep := make([]domain.Level, 0, len(f.Mute.Keep))
	for _, lvl := range f.Mute.Keep {
		l, _ := domain.ParseLevel(lvl)
		keep = append(keep, l)
	}
	m, _ := domain.NewLoggerMute(f.Mute.Loggers, keep)
	return m
}

// roles maps the role names of layouts/*.yaml to render roles.
var roles = map[string]ports.Role{
	"time": ports.RoleTimestamp, "level": ports.RoleLevel, "thread": ports.RoleThread, "logger": ports.RoleLogger,
	"pid": ports.RolePID, "dim": ports.RoleDim, "plain": ports.RolePlain,
}

func lineSpec(l config.Line) layout.LineSpec {
	s := layout.LineSpec{TimeFormat: l.TimeFormat, Separator: l.Separator.Text, SeparatorAfter: l.Separator.After}
	for _, c := range l.Columns {
		s.Columns = append(s.Columns, layout.ColumnSpec{
			Name: c.Name, Key: c.Key, Show: c.Show, Role: roles[c.Role], HideBelow: c.HideBelow, Visible: c.Visible == nil || *c.Visible,
			Width: c.Width, AlignRight: c.Align == "right",
		})
	}
	return s
}

// logging is what the log pipeline needs from the folder.
type logging struct {
	decoders ports.LogDecoders
	layouts  map[string]ports.LogLayout // by format name
	fallback ports.LogLayout
	columns  []ports.ColumnSpec
}

// compileLayouts compiles the layouts of the folder. Template errors are
// returned as problems located in the layout file.
func compileLayouts(c *config.Config) (map[string]*layout.Layout, []config.Problem) {
	var probs []config.Problem
	compiled := map[string]*layout.Layout{}
	for _, name := range slices.Sorted(maps.Keys(c.Layouts)) {
		l := c.Layouts[name]
		lo, errs := layout.New(layout.Spec{Stream: lineSpec(l.Stream), Zoom: lineSpec(l.Zoom), FrameworkPrefixes: l.Stack.FrameworkPrefixes})
		for _, e := range errs {
			if l.ZoomIsStream && strings.HasPrefix(e.Path, "zoom.") {
				continue // the same template, already reported for stream
			}
			probs = append(probs, c.Problem(l.File, e.Path, "%s", e.Msg))
		}
		compiled[name] = lo
	}
	return compiled, probs
}

// logParts builds the decoders and layouts of a valid folder.
func logParts(c *config.Config) (logging, []config.Problem) {
	compiled, probs := compileLayouts(c)
	if len(probs) > 0 {
		return logging{}, probs
	}
	lp := logging{layouts: map[string]ports.LogLayout{}}
	var sel logformat.Selector
	seen := map[string]bool{}
	decoders := decoderRegistry()
	for _, f := range c.Formats {
		newDecoder, err := decoders.Lookup(f.Decoder)
		if err != nil {
			probs = append(probs, c.Problem(f.File, "decoder", "%v", err))
			continue
		}
		sel.Rules = append(sel.Rules, logformat.Rule{Repos: f.Match.Repos, Containers: f.Match.Containers, Decoder: newDecoder(f), Mute: loggerMute(f)})
		lo := compiled[f.Layout]
		lp.layouts[f.Name] = lo
		if lp.fallback == nil {
			lp.fallback = lo
		}
		for _, col := range lo.Columns() {
			if !seen[col.Name] {
				seen[col.Name] = true
				lp.columns = append(lp.columns, col)
			}
		}
	}
	sel.Fallback = logformat.NewPlain("")
	lp.decoders = sel
	if len(probs) > 0 {
		return logging{}, probs
	}
	return lp, nil
}

func newLogSessions(c *config.Config, sc app.ScopeFunc, cluster Cluster, clock ports.Clock, filter domain.ContainerFilter, dec ports.LogDecoders, log *slog.Logger) *app.LogSessions {
	return &app.LogSessions{
		Standalone: c.Services.ShowStandalone(),
		Cluster:    cluster, Logs: cluster, Resolver: resolverChain(c, log), Scopes: sc,
		Filter: filter, Decoders: dec, Clock: clock, Log: log, MaxHistory: c.Huginn.Logs.BufferLines,
	}
}

// newCorrelation searches one correlation id across the namespaces of an
// environment, reading the logs through the cluster client.
func newCorrelation(c *config.Config, sc app.ScopeFunc, cluster Cluster, clk ports.Clock, filter domain.ContainerFilter, dec ports.LogDecoders, fields domain.CorrelationFields, log *slog.Logger) *app.CorrelationSearches {
	cc := c.Huginn.Correlation
	return &app.CorrelationSearches{
		Cluster: cluster, Logs: cluster, Resolver: resolverChain(c, log), Scopes: sc,
		Filter: filter, Decoders: dec, Fields: fields, Log: log, Clock: clk,
		MaxParallel: cc.MaxParallel, MaxLines: cc.MaxLinesPerContainer, MaxMatches: c.Huginn.Logs.BufferLines,
	}
}

// correlationFields finds the id in correlation.id_fields, plus extra
// names, with pattern replacing correlation.id_pattern when set.
func correlationFields(c *config.Config, extra []string, pattern string) (domain.CorrelationFields, error) {
	cc := c.Huginn.Correlation
	if pattern == "" {
		pattern = cc.IDPattern
	}
	f, err := domain.NewCorrelationFields(append(slices.Clone(cc.IDFields), extra...), pattern)
	if err != nil {
		return domain.CorrelationFields{}, fmt.Errorf("correlation fields: %w", err)
	}
	return f, nil
}

// correlationWindow is the history the correlation search reads by default.
func correlationWindow(c *config.Config) domain.TimeWindow {
	w, err := domain.ParseTimeWindow(c.Huginn.Correlation.DefaultWindow, 0, 0)
	if err != nil || w.Since <= 0 { // validated at load; a safe value for a Config built by hand
		return domain.TimeWindow{Since: time.Hour}
	}
	return w
}

// newPodEvents reads pod events on demand for the services preview.
func newPodEvents(sc app.ScopeFunc, cluster ports.ClusterClient) *app.PodEvents {
	return &app.PodEvents{Cluster: cluster, Scopes: sc}
}
