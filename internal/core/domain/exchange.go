package domain

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// An exchange is a request a service received or sent, and its reply, as
// its logs tell them (D-090): an HTTP filter logging the requests the
// service receives, a client logging the calls it makes. Which lines are
// requests and replies, and where their method, target, status, duration,
// body and pairing key are, is the user's (the config folder's formats):
// nothing here knows a logging library.

// ExchangeRole tells a request line from a reply line.
type ExchangeRole uint8

// The roles of a line in an exchange.
const (
	ExchangeRequest ExchangeRole = iota + 1
	ExchangeResponse
)

// ExchangeDirection tells a request the service received (inbound) from
// one it sent (outbound).
type ExchangeDirection uint8

// The directions of an exchange.
const (
	Inbound ExchangeDirection = iota + 1
	Outbound
)

func (d ExchangeDirection) String() string {
	if d == Inbound {
		return "in"
	}
	return "out"
}

// ExchangePart is what a log line says of an exchange: it is the request
// or the reply of one, and carries some of its values, as logged.
type ExchangePart struct {
	Rule      string // the name of the rule that recognized the line
	Role      ExchangeRole
	Direction ExchangeDirection
	// Key pairs a reply with its request: the values of the rule's
	// pair_by fields. Empty when one of them is missing: the line is
	// never paired.
	Key                                    string
	Method, Target, Status, Duration, Body string
	// Unit is the unit of Duration when it is a bare number (the rule's).
	Unit string
}

// ExchangeMatcher recognizes the request or the reply lines of a rule:
// every field of When has a value matching its glob, and Pattern, when
// set, matches the message.
type ExchangeMatcher struct {
	When    map[string]string
	Pattern *regexp.Regexp
}

// ExchangeFields name where the values of an exchange are: a field of the
// line (a JSON path, a regex group, an extracted field) or, with the same
// name, a group of the matcher's pattern, which wins.
type ExchangeFields struct {
	Method, Target, Status, Duration, Body string
}

// ExchangeRule recognizes the lines of one kind of exchange.
type ExchangeRule struct {
	Name      string
	Direction ExchangeDirection
	Request   ExchangeMatcher
	Response  ExchangeMatcher
	Fields    ExchangeFields
	// PairBy are the fields whose values are the same on a request and
	// its reply, and identify the exchange among those in flight: an id
	// the library writes on both, or the thread of a client that makes
	// one call at a time.
	PairBy []string
	// DurationUnit is the unit of a duration logged as a bare number:
	// ns, us, ms (default) or s.
	DurationUnit string
}

// ErrExchangeRule reports an invalid rule.
var ErrExchangeRule = errors.New("invalid exchange rule")

// Validate checks r: a name, a direction, a request and a reply matcher
// that say something, a pairing key, valid globs and unit.
func (r ExchangeRule) Validate() error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("%w %q: %s", ErrExchangeRule, r.Name, fmt.Sprintf(format, a...))
	}
	switch {
	case strings.TrimSpace(r.Name) == "":
		return fmt.Errorf("%w: a rule has no name", ErrExchangeRule)
	case r.Direction != Inbound && r.Direction != Outbound:
		return fail("direction must be inbound or outbound")
	case len(r.Request.When) == 0 && r.Request.Pattern == nil:
		return fail("request needs when or pattern")
	case len(r.Response.When) == 0 && r.Response.Pattern == nil:
		return fail("response needs when or pattern")
	case len(r.PairBy) == 0:
		return fail("pair_by needs at least one field: without it a reply cannot be paired with its request")
	}
	for _, m := range []ExchangeMatcher{r.Request, r.Response} {
		for k, g := range m.When {
			if _, err := path.Match(g, ""); err != nil {
				return fail("invalid glob %q for %s", g, k)
			}
		}
	}
	switch r.DurationUnit {
	case "", "ns", "us", "ms", "s":
	default:
		return fail("duration_unit must be ns, us, ms or s")
	}
	return nil
}

// Match returns what the line says of an exchange of r, or nil when it is
// neither its request nor its reply. get reads a field of the line;
// message is its message, read by the patterns.
func (r *ExchangeRule) Match(get func(string) (string, bool), message string) *ExchangePart {
	role := ExchangeRequest
	groups, ok := r.Request.match(get, message)
	if !ok {
		role = ExchangeResponse
		if groups, ok = r.Response.match(get, message); !ok {
			return nil
		}
	}
	value := func(name, field string) string {
		if v, ok := groups[name]; ok {
			return v
		}
		if field == "" {
			return ""
		}
		v, _ := get(field)
		return v
	}
	p := &ExchangePart{
		Rule: r.Name, Role: role, Direction: r.Direction,
		Method: value("method", r.Fields.Method), Target: value("target", r.Fields.Target),
		Status: value("status", r.Fields.Status), Duration: value("duration", r.Fields.Duration),
		Body: value("body", r.Fields.Body), Unit: r.DurationUnit,
	}
	keys := make([]string, 0, len(r.PairBy))
	for _, f := range r.PairBy {
		v := value(f, f)
		if v == "" {
			return p // no key: never paired, never paired wrongly
		}
		keys = append(keys, v)
	}
	p.Key = strings.Join(keys, "\x00")
	return p
}

// match reports whether a line is one of m's, with the named groups of
// its pattern.
func (m ExchangeMatcher) match(get func(string) (string, bool), message string) (map[string]string, bool) {
	if len(m.When) == 0 && m.Pattern == nil {
		return nil, false
	}
	for field, glob := range m.When {
		v, ok := get(field)
		if !ok {
			return nil, false
		}
		if matched, _ := path.Match(glob, v); !matched {
			return nil, false
		}
	}
	if m.Pattern == nil {
		return nil, true
	}
	sub := m.Pattern.FindStringSubmatch(message)
	if sub == nil {
		return nil, false
	}
	groups := map[string]string{}
	for i, name := range m.Pattern.SubexpNames() {
		if name != "" && i < len(sub) && sub[i] != "" {
			groups[name] = sub[i]
		}
	}
	return groups, true
}

// Exchange is a request and its reply, either of which may be missing
// from the lines: a request whose reply was not logged (yet), a reply
// whose request is before the lines read.
type Exchange struct {
	Rule      string
	Direction ExchangeDirection
	Request   *LogEntry
	Response  *LogEntry
	// Values as logged: the request's method, target and body, the
	// reply's status, duration and body (a value missing from one line
	// is taken from the other).
	Method, Target, Status, Duration string
	RequestBody, ResponseBody        string
	// Took is the duration of the exchange: the one logged, else the
	// time between the request and the reply lines; 0 when unknown.
	Took time.Duration
	// TookLogged tells a logged duration from one measured between
	// lines.
	TookLogged bool
}

// Start is when the exchange started: its request line, else its reply
// line less its duration.
func (x *Exchange) Start() time.Time {
	if x.Request != nil {
		return x.Request.Time
	}
	return x.Response.Time.Add(-x.Took)
}

// End is when it ended, its reply line; zero without a reply.
func (x *Exchange) End() time.Time {
	if x.Response == nil {
		return time.Time{}
	}
	return x.Response.Time
}

// Failed reports a reply with a server error status (5xx), or logged as
// an error.
func (x *Exchange) Failed() bool {
	if x.Response != nil && x.Response.Level == LevelError {
		return true
	}
	n, err := strconv.Atoi(x.Status)
	return err == nil && n >= 500 && n <= 599
}

// Rejected reports a client error status (4xx).
func (x *Exchange) Rejected() bool {
	n, err := strconv.Atoi(x.Status)
	return err == nil && n >= 400 && n <= 499
}

// RequestTree is one request as one service logged it: the requests it
// received for a trace, the calls it made, and its other lines.
type RequestTree struct {
	Inbound  []*Exchange
	Outbound []*Exchange
	// Lines are the trace's lines that are not part of an exchange, in
	// time order.
	Lines []*LogEntry
	// Start and End bound every line of the tree.
	Start, End time.Time
}

// Attributed reports whether the outbound calls are known to be caused by
// the inbound request: the service received the trace once, so every call
// it made for the trace was for that request. Received twice, or not at
// all in the lines, they are listed without a parent.
func (t *RequestTree) Attributed() bool { return len(t.Inbound) == 1 }

// BuildRequestTree builds the tree of the lines of one trace in one
// service. A reply is paired with the latest request before it of the
// same rule, pod and key, not yet paired: with a key that identifies one
// exchange, its request; with the thread of a client making one call at a
// time, the call it answers. Nothing else is guessed: a line without a key
// stays alone.
func BuildRequestTree(entries []*LogEntry) RequestTree {
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b *LogEntry) int { return a.Time.Compare(b.Time) })
	var t RequestTree
	type pairKey struct{ rule, pod, key string }
	open := map[pairKey][]*Exchange{}
	add := func(x *Exchange) {
		if x.Direction == Inbound {
			t.Inbound = append(t.Inbound, x)
		} else {
			t.Outbound = append(t.Outbound, x)
		}
	}
	for _, e := range sorted {
		if t.Start.IsZero() || e.Time.Before(t.Start) {
			t.Start = e.Time
		}
		if e.Time.After(t.End) {
			t.End = e.Time
		}
		p := e.Exchange
		if p == nil {
			t.Lines = append(t.Lines, e)
			continue
		}
		k := pairKey{p.Rule, e.Pod, p.Key}
		if p.Role == ExchangeRequest {
			x := &Exchange{
				Rule: p.Rule, Direction: p.Direction, Request: e,
				Method: p.Method, Target: p.Target, RequestBody: p.Body,
			}
			add(x)
			if p.Key != "" {
				open[k] = append(open[k], x)
			}
			continue
		}
		var x *Exchange
		if q := open[k]; p.Key != "" && len(q) > 0 {
			x, open[k] = q[len(q)-1], q[:len(q)-1]
		} else {
			x = &Exchange{Rule: p.Rule, Direction: p.Direction}
			add(x)
		}
		x.Response, x.Status, x.Duration, x.ResponseBody = e, p.Status, p.Duration, p.Body
		if x.Method == "" {
			x.Method = p.Method
		}
		if x.Target == "" {
			x.Target = p.Target
		}
	}
	for _, x := range append(slices.Clone(t.Inbound), t.Outbound...) {
		unit := ""
		if x.Response != nil && x.Response.Exchange != nil {
			unit = x.Response.Exchange.Unit
		}
		x.Took, x.TookLogged = parseLoggedDuration(x.Duration, unit)
		if !x.TookLogged && x.Request != nil && x.Response != nil {
			x.Took = max(x.Response.Time.Sub(x.Request.Time), 0)
		}
		if s := x.Start(); s.Before(t.Start) {
			t.Start = s
		}
	}
	return t
}

// parseLoggedDuration reads a logged duration: a Go duration ("148ms", "1.2s"),
// or a bare number in unit (default ms). ok is false when it is empty or
// cannot be read.
func parseLoggedDuration(v, unit string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if d, err := time.ParseDuration(strings.ReplaceAll(v, " ", "")); err == nil {
		return d, true
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	scale := map[string]time.Duration{"ns": time.Nanosecond, "us": time.Microsecond, "s": time.Second}[unit]
	if scale == 0 {
		scale = time.Millisecond
	}
	return time.Duration(n * float64(scale)), true
}
