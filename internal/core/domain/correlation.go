package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// minCorrelationLen is the shortest id accepted: a shorter text would match
// unrelated lines.
const minCorrelationLen = 8

// CorrelationID is the identifier a search follows across services: a UUID
// or any opaque id. It is compared without regard to case, since the same
// UUID is written in either case, and the raw lines of a container are
// pre-filtered for it before they are decoded (MatchesRaw).
//
// The zero value is not a valid id; use ParseCorrelationID.
type CorrelationID struct {
	orig  string // as typed, braces and prefix removed
	lower string // lower-cased, the form compared
	upper string // upper-cased, for the raw pre-filter
}

// ParseCorrelationID validates what the user typed or a line carried: spaces
// around it, one pair of quotes (" ' or a backtick) with the comma a JSON field
// leaves after it, the braces of {uuid} and a urn:uuid: prefix are dropped. It
// rejects empty text, text with white space inside and text shorter than 8
// characters.
//
// The quotes are dropped because an id never holds one: searched with them, a
// pasted "3f2a..." could not match any line, and the person who copies an id
// out of a JSON line or a shell command means the id (M25 found the search
// finding nothing for a quoted paste).
func ParseCorrelationID(s string) (CorrelationID, error) {
	s = unquoteToken(strings.TrimSpace(s))
	const urn = "urn:uuid:"
	if len(s) >= len(urn) && strings.EqualFold(s[:len(urn)], urn) {
		s = strings.TrimSpace(s[len(urn):])
	}
	if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	switch {
	case s == "":
		return CorrelationID{}, errors.New("correlation id is empty")
	case strings.ContainsAny(s, " \t\r\n"):
		return CorrelationID{}, errors.New("correlation id must not contain spaces")
	case len(s) < minCorrelationLen:
		return CorrelationID{}, fmt.Errorf("correlation id %q is too short: at least %d characters", s, minCorrelationLen)
	}
	return CorrelationID{orig: s, lower: strings.ToLower(s), upper: strings.ToUpper(s)}, nil
}

// String returns the id in lower case.
func (id CorrelationID) String() string { return id.lower }

// IsZero reports whether id is the zero value.
func (id CorrelationID) IsZero() bool { return id.lower == "" }

// Equal reports whether value is this id, ignoring case.
func (id CorrelationID) Equal(value string) bool {
	return id.lower != "" && strings.EqualFold(strings.TrimSpace(value), id.lower)
}

// MatchesRaw reports whether a raw line may carry the id: it contains the id
// as typed, in lower case or in upper case. It is a cheap test to skip
// decoding, not a match: the decoded trace_id decides (Equal). An id written
// in mixed case that was typed differently is not seen.
func (id CorrelationID) MatchesRaw(line string) bool {
	if id.lower == "" {
		return false
	}
	return strings.Contains(line, id.lower) || strings.Contains(line, id.upper) || strings.Contains(line, id.orig)
}

// Origin says where an entry of an aggregated search came from. Pod names
// repeat across namespaces (a StatefulSet's "db-0"), so the namespace is part
// of it. Entries of one container share one Origin.
type Origin struct {
	Namespace string
	// Service is the repository the workload belongs to, else the
	// workload's name.
	Service string
	// Workload is the name of the workload owning the pod, "" when unknown.
	Workload string
}

// String renders the origin as namespace/service.
func (o Origin) String() string { return o.Namespace + "/" + o.Service }

// correlationTime is the time an entry is ordered by in an aggregated
// search: the application's own time (so a delta is the time between its
// steps, as in the trace view), else the time the source got the line.
func correlationTime(e *LogEntry) (t, tie int64) {
	t = e.Time.UnixNano()
	if e.Time.IsZero() {
		t = e.Received.UnixNano()
	}
	return t, e.Received.UnixNano()
}

// CompareCorrelated orders two entries of an aggregated search: by the
// application's time, then by the time the source received them. It returns
// 0 when both are equal, so a stable sort keeps the order they were found in.
func CompareCorrelated(a, b *LogEntry) int {
	ta, ra := correlationTime(a)
	tb, rb := correlationTime(b)
	if c := cmp.Compare(ta, tb); c != 0 {
		return c
	}
	return cmp.Compare(ra, rb)
}

// SortCorrelated sorts entries of an aggregated search with
// CompareCorrelated, keeping the order of equal ones.
func SortCorrelated(entries []LogEntry) {
	slices.SortStableFunc(entries, func(a, b LogEntry) int { return CompareCorrelated(&a, &b) })
}

// unquoteToken drops one pair of matching quotes around s, after a trailing
// comma or semicolon (a JSON field, a shell argument list), and the spaces
// inside the pair. Text with a quote that has no match is left alone.
func unquoteToken(s string) string {
	s = strings.TrimRight(s, ",;")
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if q := s[0]; (q == '"' || q == '\'' || q == '`') && s[len(s)-1] == q {
			return strings.TrimSpace(s[1 : len(s)-1])
		}
	}
	return s
}
