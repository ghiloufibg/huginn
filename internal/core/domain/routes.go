package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Routes: the journal's grouping of calls by endpoint (M26, D-094). A target such as /v1/payments/58 and
// /v1/payments/61 are one endpoint, /v1/payments/{id}; the shape of a segment says it is a parameter, and the rule's
// routes name the ones a shape cannot tell (a user name, a repository).

// validRoute checks a route template: an absolute path whose parameters are whole segments written {name}.
func validRoute(t string) error {
	if !strings.HasPrefix(t, "/") {
		return errors.New("a route starts with /")
	}
	if strings.ContainsAny(t, "?#*") {
		return errors.New("a route has no query string and no glob: a segment {name} matches any one segment")
	}
	for seg := range strings.SplitSeq(t, "/") {
		if !strings.ContainsAny(seg, "{}") {
			continue
		}
		name, ok := strings.CutSuffix(strings.TrimPrefix(seg, "{"), "}")
		if !ok || !strings.HasPrefix(seg, "{") || name == "" || strings.ContainsAny(name, "{}") {
			return errors.New("a parameter is a whole segment written {name}")
		}
	}
	return nil
}

// RouteOf is the endpoint a target belongs to: the first of routes that matches it, else the target with the
// segments that look like an identifier replaced: digits {id}, a UUID {uuid}, eight or more hexadecimal characters
// with a digit {hex}. The query string is not part of it. A target that is not a path is returned as it is.
func RouteOf(target string, routes []string) string {
	target, _, _ = strings.Cut(target, "?")
	target, _, _ = strings.Cut(target, "#")
	if i := strings.Index(target, "://"); i >= 0 { // a full URL: the path is the route
		if j := strings.Index(target[i+3:], "/"); j >= 0 {
			target = target[i+3+j:]
		} else {
			return "/"
		}
	}
	if !strings.HasPrefix(target, "/") {
		return target
	}
	segs := strings.Split(target, "/")
	for _, r := range routes {
		if routeMatches(strings.Split(r, "/"), segs) {
			return r
		}
	}
	for i, s := range segs {
		segs[i] = templateSegment(s)
	}
	return strings.Join(segs, "/")
}

func routeMatches(tmpl, segs []string) bool {
	if len(tmpl) != len(segs) {
		return false
	}
	for i, t := range tmpl {
		if strings.HasPrefix(t, "{") {
			if segs[i] == "" {
				return false
			}
			continue
		}
		if t != segs[i] {
			return false
		}
	}
	return true
}

func templateSegment(s string) string {
	switch {
	case s == "":
		return s
	case isDigits(s):
		return "{id}"
	case isUUID(s):
		return "{uuid}"
	case isHexID(s):
		return "{hex}"
	}
	return s
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func isHexChar(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch i {
		case 8, 13, 18, 23:
			if s[i] != '-' {
				return false
			}
		default:
			if !isHexChar(s[i]) {
				return false
			}
		}
	}
	return true
}

func isHexID(s string) bool {
	if len(s) < 8 {
		return false
	}
	digit := false
	for i := 0; i < len(s); i++ {
		if !isHexChar(s[i]) {
			return false
		}
		digit = digit || s[i] <= '9'
	}
	return digit
}

// Route is the endpoint of a call, by its rule's routes.
func (c *Call) Route() string {
	var routes []string
	for _, e := range []*LogEntry{c.Request, c.Response} {
		if e != nil && e.Exchange != nil {
			routes = e.Exchange.Routes
			break
		}
	}
	return RouteOf(c.Target, routes)
}

// An Endpoint is the calls of one verb on one route, and how they went.
type Endpoint struct {
	Method, Route string
	Calls         []*Call
	// Class counts the replies by class: 2xx, 3xx, 4xx, 5xx. Other counts the replies with another status, NoReply
	// the requests that were not answered.
	Class          [4]int
	Other, NoReply int
	// Failed counts the calls that failed: a 5xx, no reply, or an error line inside.
	Failed int
	// P50, P95 and Slowest are over the calls whose duration was logged; HaveTook is false when none was.
	P50, P95, Slowest time.Duration
	HaveTook          bool
	// LastFailed is the latest failed call, nil when none failed.
	LastFailed *Call
}

// Key identifies the endpoint in a list.
func (e *Endpoint) Key() string { return e.Method + " " + e.Route }

// Failing reports a call that went wrong: a 5xx, no reply, or an error line inside it.
func (c *Call) Failing() bool { return c.NoReply() || c.StatusCode() >= 500 || c.Errors > 0 }

// GroupEndpoints groups calls by verb and route, the busiest first. The calls are given in the order they are
// shown; LastFailed is the latest by start.
func GroupEndpoints(calls []*Call) []*Endpoint {
	by := map[string]*Endpoint{}
	var out []*Endpoint
	for _, c := range calls {
		route := c.Route()
		k := c.Method + " " + route
		e := by[k]
		if e == nil {
			e = &Endpoint{Method: c.Method, Route: route}
			by[k] = e
			out = append(out, e)
		}
		e.Calls = append(e.Calls, c)
		switch n := c.StatusCode(); {
		case c.NoReply():
			e.NoReply++
		case n >= 200 && n < 600:
			e.Class[n/100-2]++
		default:
			e.Other++
		}
		if c.Failing() {
			e.Failed++
			if e.LastFailed == nil || !c.Start().Before(e.LastFailed.Start()) {
				e.LastFailed = c
			}
		}
	}
	for _, e := range out {
		var tooks []time.Duration
		for _, c := range e.Calls {
			if c.TookLogged {
				tooks = append(tooks, c.Took)
			}
		}
		if len(tooks) > 0 {
			slices.Sort(tooks)
			e.HaveTook = true
			e.P50, e.P95, e.Slowest = Percentile(tooks, 50), Percentile(tooks, 95), tooks[len(tooks)-1]
		}
	}
	slices.SortStableFunc(out, func(a, b *Endpoint) int {
		if d := len(b.Calls) - len(a.Calls); d != 0 {
			return d
		}
		return strings.Compare(a.Key(), b.Key())
	})
	return out
}

// Percentile of sorted durations: the value at the p-th percent, by the nearest rank below.
func Percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 50 {
		return sorted[(len(sorted)-1)*p/100]
	}
	return sorted[min(len(sorted)-1, len(sorted)*p/100)]
}
