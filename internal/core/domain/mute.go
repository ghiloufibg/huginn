package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// LoggerMute hides the entries of chosen loggers (connection pool state,
// resource snapshots…) before they reach the view. A pattern is a logger
// name, matched exactly, or a name ending in "*", matched as a prefix
// ("com.example.pool.*"). Names are compared as the line writes them,
// case-sensitively. Entries without a logger are never muted.
//
// It is immutable and safe for concurrent use; a nil *LoggerMute mutes
// nothing.
type LoggerMute struct {
	patterns []string // as configured
	exact    map[string]struct{}
	// prefixes maps each prefix (a pattern without its "*") to its
	// pattern; lengths lists their distinct lengths, longest first. A
	// logger is checked with one lookup per length, however many
	// patterns there are.
	prefixes map[string]string
	lengths  []int
	keep     LevelSet // levels shown even from a muted logger
	// callsOnly hides every line that is not an inbound exchange: the calls-only session of the service journal
	// (M26 phase 3), which keeps the calls and not the lines they caused.
	callsOnly bool
}

// CallsOnlyPattern is what the lines hidden by a calls-only session are counted under.
const CallsOnlyPattern = "(not a call)"

// Budgets: how many times the buffer's lines a container is read when its format hides some. Muted lines are
// known only once decoded, and they must not use up the room of the lines shown; a calls-only session hides most
// of what it reads (a call is a dozen lines), so it reads more. Four, not more: the history holds what it reads
// undecoded, about 350 bytes a line, so the budget bounds the memory of the first load (8 times held 135 MB at the
// default buffer, 4 times about 70 MB).
const (
	MuteBudget      = 2
	CallsOnlyBudget = 4
)

// WithCallsOnly returns m that also hides every line that is not an inbound exchange (a nil m is a mute of
// nothing else). m is not changed.
func (m *LoggerMute) WithCallsOnly() *LoggerMute {
	if m == nil {
		return &LoggerMute{callsOnly: true}
	}
	c := *m
	c.callsOnly = true
	return &c
}

// CallsOnly reports a mute that keeps only the calls.
func (m *LoggerMute) CallsOnly() bool { return m != nil && m.callsOnly }

// Budget is how many times the lines of the buffer a container with this mute is read: 1 for none.
func (m *LoggerMute) Budget() int {
	switch {
	case m == nil:
		return 1
	case m.callsOnly:
		return CallsOnlyBudget
	}
	return MuteBudget
}

// NewLoggerMute compiles patterns; entries of a level in keep are never
// muted. It returns nil (mute nothing) when there are no patterns.
func NewLoggerMute(patterns []string, keep []Level) (*LoggerMute, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	m := &LoggerMute{patterns: slices.Clone(patterns), exact: map[string]struct{}{}, prefixes: map[string]string{}, keep: LevelSet{}}
	var errs []error
	for _, p := range patterns {
		if err := CheckMutePattern(p); err != nil {
			errs = append(errs, err)
			continue
		}
		if prefix, ok := strings.CutSuffix(p, "*"); ok {
			if !slices.Contains(m.lengths, len(prefix)) {
				m.lengths = append(m.lengths, len(prefix))
			}
			m.prefixes[prefix] = p
		} else {
			m.exact[p] = struct{}{}
		}
	}
	slices.SortFunc(m.lengths, func(a, b int) int { return b - a })
	for _, l := range keep {
		m.keep[l] = true
	}
	return m, errors.Join(errs...)
}

// CheckMutePattern tells whether p is a valid logger pattern: a non-empty
// name without spaces, with at most one "*", at the end, after at least
// one character.
func CheckMutePattern(p string) error {
	switch body := strings.TrimSuffix(p, "*"); {
	case p == "" || body == "":
		return fmt.Errorf("logger pattern %q matches every logger; name a logger or a prefix such as com.example.*", p)
	case strings.ContainsAny(p, " \t"):
		return fmt.Errorf("logger pattern %q contains a space", p)
	case strings.Contains(body, "*"):
		return fmt.Errorf("logger pattern %q: * is only allowed at the end (a prefix)", p)
	}
	return nil
}

// Patterns returns the patterns, as configured (nil for a nil mute).
func (m *LoggerMute) Patterns() []string {
	if m == nil {
		return nil
	}
	return m.patterns
}

// Mutes reports whether the entry is hidden: its logger matches a pattern
// and its level is not kept.
func (m *LoggerMute) Mutes(e *LogEntry) bool {
	_, ok := m.Match(e)
	return ok
}

// Match is Mutes, also returning the pattern that hides the entry, as
// configured. An exact name wins over a prefix, and a longer prefix over
// a shorter one.
func (m *LoggerMute) Match(e *LogEntry) (pattern string, ok bool) {
	if m != nil && m.callsOnly && (e.Exchange == nil || e.Exchange.Direction != Inbound) {
		return CallsOnlyPattern, true
	}
	if m == nil || e.Logger == "" || m.keep[e.Level] {
		return "", false
	}
	if _, ok := m.exact[e.Logger]; ok {
		return e.Logger, true
	}
	for _, n := range m.lengths {
		if n > len(e.Logger) {
			continue
		}
		if p, ok := m.prefixes[e.Logger[:n]]; ok {
			return p, true
		}
	}
	return "", false
}
