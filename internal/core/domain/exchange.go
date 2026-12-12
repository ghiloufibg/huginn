package domain

import (
	"cmp"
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
	// ExchangeComplete is a line that is a whole exchange: an access log that writes the method, the target, the
	// status and the duration of a call on one line, after it ended (M26).
	ExchangeComplete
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
	// Body is this line's body: the request's on a request line, the reply's on a reply or a whole-exchange line.
	// RequestBody is the request's body on a whole-exchange line (the same as Body when one field holds both).
	RequestBody string
	// Caller is who sent the request, as the rule's caller field says (a remote address, a client id).
	Caller string
	// Skip: the target matches one of the rule's skip globs (a health probe): the journal leaves it out.
	Skip bool
	// Query is the rule's query option for the journal: dim (default), hide or show.
	Query string
	// Unit is the unit of Duration when it is a bare number (the rule's).
	Unit string
	// Extra are the audit values of the rule's fields.extra that this line carries (a user, a tenant, a client).
	Extra []ExtraValue
	// ByThread: the rule allows the journal to attribute the lines of a call without a trace by thread (M26, phase 2).
	ByThread bool
	// Routes are the rule's route templates, for the journal's grouping by endpoint.
	Routes []string
}

// ExtraValue is one audit value of a call: a label the user chose and what the line says.
type ExtraValue struct{ Label, Value string }

// ExtraField maps an audit label to the field that holds its value.
type ExtraField struct{ Label, Field string }

// MaxExtra is the most audit fields a rule has: the call's header is one line.
const MaxExtra = 4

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
	// RequestBody and ResponseBody are the fields of the request's and the reply's bodies when the lines log
	// them apart (a whole-exchange line logging both). Body is the field of both; config refuses it with them.
	RequestBody, ResponseBody string
	// Caller is the field with who sent the request.
	Caller string
	// Extra are the audit fields, by label: at most MaxExtra. A named group of the matcher's pattern with the
	// label wins, as for the other fields.
	Extra []ExtraField
}

// ExchangeRule recognizes the lines of one kind of exchange.
type ExchangeRule struct {
	Name      string
	Direction ExchangeDirection
	Request   ExchangeMatcher
	Response  ExchangeMatcher
	// Line recognizes a line that is a whole exchange (an access log). A rule has either Line, or Request, Response
	// and PairBy, never both.
	Line   ExchangeMatcher
	Fields ExchangeFields
	// Skip are globs on the target (without its query string) of the calls the journal leaves out: /actuator/**.
	Skip []string
	// Query is what the journal does with the query string of a target: "dim" (the default), "hide" or "show".
	Query string
	// LinesBy says how the journal attributes lines to a call: ["trace_id"] (the default), or ["trace_id", "thread"],
	// which also gives a call that has no trace the lines of its thread between its request and its reply.
	LinesBy []string
	// Routes are templates of the targets of this rule, as /v1/users/{name}/orders, for the journal's grouping by
	// endpoint: a segment {x} matches any one segment. What no template matches is templated by its shape (RouteOf).
	Routes []string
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

// hasLine reports whether r describes one-line exchanges.
func (r ExchangeRule) hasLine() bool { return len(r.Line.When) > 0 || r.Line.Pattern != nil }

// Validate checks r: a name, a direction, then either a line matcher (an access log: the line is the whole
// exchange) or a request and a reply matcher that say something with a pairing key; valid globs and unit.
func (r ExchangeRule) Validate() error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("%w %q: %s", ErrExchangeRule, r.Name, fmt.Sprintf(format, a...))
	}
	hasRequest := len(r.Request.When) > 0 || r.Request.Pattern != nil
	hasResponse := len(r.Response.When) > 0 || r.Response.Pattern != nil
	switch {
	case strings.TrimSpace(r.Name) == "":
		return fmt.Errorf("%w: a rule has no name", ErrExchangeRule)
	case r.Direction != Inbound && r.Direction != Outbound:
		return fail("direction must be inbound or outbound")
	case r.hasLine() && (hasRequest || hasResponse || len(r.PairBy) > 0):
		return fail("line is a whole exchange on one line: it cannot be combined with request, response or pair_by")
	case !r.hasLine() && !hasRequest:
		return fail("request needs when or pattern (or describe one-line exchanges with line)")
	case !r.hasLine() && !hasResponse:
		return fail("response needs when or pattern")
	case !r.hasLine() && len(r.PairBy) == 0:
		return fail("pair_by needs at least one field: without it a reply cannot be paired with its request")
	}
	for _, m := range []ExchangeMatcher{r.Request, r.Response, r.Line} {
		for k, g := range m.When {
			if _, err := path.Match(g, ""); err != nil {
				return fail("invalid glob %q for %s", g, k)
			}
		}
	}
	for _, g := range r.Skip {
		if _, err := matchTarget(g, ""); err != nil {
			return fail("invalid skip glob %q", g)
		}
	}
	switch r.Query {
	case "", "dim", "hide", "show":
	default:
		return fail("query must be dim, hide or show")
	}
	if len(r.Fields.Extra) > MaxExtra {
		return fail("extra holds at most %d audit fields", MaxExtra)
	}
	seen := map[string]bool{}
	for _, x := range r.Fields.Extra {
		switch {
		case strings.TrimSpace(x.Label) == "" || strings.TrimSpace(x.Field) == "":
			return fail("an extra field needs a label and a field")
		case seen[x.Label]:
			return fail("extra label %q is used twice", x.Label)
		}
		seen[x.Label] = true
	}
	for _, l := range r.LinesBy {
		if l != "trace_id" && l != "thread" {
			return fail("lines_by holds trace_id and thread, not %q", l)
		}
	}
	if len(r.LinesBy) > 0 && !slices.Contains(r.LinesBy, "trace_id") {
		return fail("lines_by must keep trace_id: the thread only completes it")
	}
	for _, t := range r.Routes {
		if err := validRoute(t); err != nil {
			return fail("route %q: %v", t, err)
		}
	}
	switch r.DurationUnit {
	case "", "ns", "us", "ms", "s":
	default:
		return fail("duration_unit must be ns, us, ms or s")
	}
	return nil
}

// matchTarget reports whether target, without its query string, matches the skip glob g: a path glob (* does not
// cross a /), or a prefix written dir/** that matches dir and everything under it.
func matchTarget(g, target string) (bool, error) {
	target, _, _ = strings.Cut(target, "?")
	if prefix, ok := strings.CutSuffix(g, "/**"); ok {
		if prefix == "" {
			return true, nil // "/**" is every path
		}
		if _, err := path.Match(prefix, ""); err != nil {
			return false, err
		}
		for t := target; t != "" && t != "/" && t != "."; t = path.Dir(t) {
			if ok, _ := path.Match(prefix, t); ok {
				return true, nil
			}
		}
		return false, nil
	}
	return path.Match(g, target)
}

// Match returns what the line says of an exchange of r, or nil when it is
// neither its request nor its reply. get reads a field of the line;
// message is its message, read by the patterns.
func (r *ExchangeRule) Match(get func(string) (string, bool), message string) *ExchangePart {
	var role ExchangeRole
	var groups map[string]string
	var ok bool
	if r.hasLine() {
		role = ExchangeComplete
		if groups, ok = r.Line.match(get, message); !ok {
			return nil
		}
	} else {
		role = ExchangeRequest
		if groups, ok = r.Request.match(get, message); !ok {
			role = ExchangeResponse
			if groups, ok = r.Response.match(get, message); !ok {
				return nil
			}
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
		Unit:   r.DurationUnit,
		Caller: value("caller", r.Fields.Caller), Query: r.Query,
		ByThread: slices.Contains(r.LinesBy, "thread"), Routes: r.Routes,
	}
	body := value("body", r.Fields.Body)
	reqBody := cmp.Or(value("request_body", r.Fields.RequestBody), body)
	repBody := cmp.Or(value("response_body", r.Fields.ResponseBody), body)
	switch role {
	case ExchangeRequest:
		p.Body = reqBody
	case ExchangeComplete:
		p.Body, p.RequestBody = repBody, reqBody
	default:
		p.Body = repBody
	}
	for _, x := range r.Fields.Extra {
		if v := value(x.Label, x.Field); v != "" {
			p.Extra = append(p.Extra, ExtraValue{Label: x.Label, Value: v})
		}
	}
	for _, g := range r.Skip {
		if ok, _ := matchTarget(g, p.Target); ok {
			p.Skip = true
			break
		}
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
	// Complete: the exchange is one line (an access log), written when the call ended.
	Complete bool
}

// Start is when the exchange started: its request line, else its reply
// line less its duration.
func (x *Exchange) Start() time.Time {
	if x.Complete {
		return x.Response.Time.Add(-x.Took) // the line is written when the call ends
	}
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
	sorted := sortedByTime(entries)
	var t RequestTree
	for _, e := range sorted {
		if t.Start.IsZero() || e.Time.Before(t.Start) {
			t.Start = e.Time
		}
		if e.Time.After(t.End) {
			t.End = e.Time
		}
	}
	xs, others := pairExchanges(sorted, true)
	t.Lines = others
	for _, x := range xs {
		if x.Direction == Inbound {
			t.Inbound = append(t.Inbound, x)
		} else {
			t.Outbound = append(t.Outbound, x)
		}
		if s := x.Start(); s.Before(t.Start) {
			t.Start = s
		}
	}
	return t
}

// sortedByTime returns entries in time order: the slice itself when it is already (the log buffer's order, so the
// common case costs one pass and no copy), else a sorted copy.
func sortedByTime(entries []*LogEntry) []*LogEntry {
	if slices.IsSortedFunc(entries, func(a, b *LogEntry) int { return a.Time.Compare(b.Time) }) {
		return entries
	}
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b *LogEntry) int { return a.Time.Compare(b.Time) })
	return sorted
}

// pairExchanges pairs the request and reply lines of sorted, which must be in time order, and returns the exchanges
// in the order of their first line and, when others is true, the lines that are not part of an exchange. It is the
// only place that pairs: the request tree and the service journal both use it, so they cannot disagree.
func pairExchanges(sorted []*LogEntry, others bool) (xs []*Exchange, rest []*LogEntry) {
	type pairKey struct{ rule, pod, key string }
	open := map[pairKey][]*Exchange{}
	for _, e := range sorted {
		p := e.Exchange
		if p == nil {
			if others {
				rest = append(rest, e)
			}
			continue
		}
		if p.Role == ExchangeComplete {
			xs = append(xs, &Exchange{
				Rule: p.Rule, Direction: p.Direction, Request: e, Response: e, Complete: true,
				Method: p.Method, Target: p.Target, Status: p.Status, Duration: p.Duration,
				RequestBody: p.RequestBody, ResponseBody: p.Body,
			})
			continue
		}
		k := pairKey{p.Rule, e.Pod, p.Key}
		if p.Role == ExchangeRequest {
			x := &Exchange{
				Rule: p.Rule, Direction: p.Direction, Request: e,
				Method: p.Method, Target: p.Target, RequestBody: p.Body,
			}
			xs = append(xs, x)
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
			xs = append(xs, x)
		}
		x.Response, x.Status, x.Duration, x.ResponseBody = e, p.Status, p.Duration, p.Body
		if x.Method == "" {
			x.Method = p.Method
		}
		if x.Target == "" {
			x.Target = p.Target
		}
	}
	for _, x := range xs {
		unit := ""
		if x.Response != nil && x.Response.Exchange != nil {
			unit = x.Response.Exchange.Unit
		}
		x.Took, x.TookLogged = parseLoggedDuration(x.Duration, unit)
		if !x.TookLogged && x.Request != nil && x.Response != nil && !x.Complete {
			x.Took = max(x.Response.Time.Sub(x.Request.Time), 0)
		}
	}
	return xs, rest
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
