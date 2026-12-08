package domain

import (
	"regexp"
	"testing"
	"time"
)

func TestRouteOfTemplatesWhatLooksLikeAnIdentifier(t *testing.T) {
	for _, tc := range []struct{ target, want string }{
		{"/v1/payments/58", "/v1/payments/{id}"},
		{"/v1/payments/58?page=2", "/v1/payments/{id}"},
		{"/v1/payments/58/lines/3", "/v1/payments/{id}/lines/{id}"},
		{"/v1/accounts/3f2a9c1e-7b4d-4e0a-9d1c-5a6b7c8d9e0f", "/v1/accounts/{uuid}"},
		{"/v1/export/19d5d3b4cafe", "/v1/export/{hex}"},
		{"/v1/export/deadbeef", "/v1/export/deadbeef"}, // eight hex letters and no digit: a word, not an id
		{"/v1/payments", "/v1/payments"},
		{"/v1/v2/status", "/v1/v2/status"}, // v2 is not an identifier
		{"/", "/"},
		{"http://rates.internal:8080/v1/eur/2026?x=1", "/v1/eur/{id}"},
		{"http://rates.internal", "/"},
		{"not a path", "not a path"},
	} {
		if got := RouteOf(tc.target, nil); got != tc.want {
			t.Errorf("RouteOf(%q) = %q, want %q", tc.target, got, tc.want)
		}
	}
}

func TestRouteOfUsesTheRulesRoutesFirst(t *testing.T) {
	routes := []string{"/api/v1/repos/{owner}/{repo}/issues", "/api/v1/users/{name}"}
	for _, tc := range []struct{ target, want string }{
		{"/api/v1/repos/acme/billing/issues?state=open", "/api/v1/repos/{owner}/{repo}/issues"},
		{"/api/v1/repos/acme/billing/issues/58", "/api/v1/repos/acme/billing/issues/{id}"}, // longer: no template matches
		{"/api/v1/users/alice", "/api/v1/users/{name}"},
		{"/api/v1/users/", "/api/v1/users/"}, // an empty segment is no parameter
	} {
		if got := RouteOf(tc.target, routes); got != tc.want {
			t.Errorf("RouteOf(%q) = %q, want %q", tc.target, got, tc.want)
		}
	}
}

func TestRouteValidation(t *testing.T) {
	for _, ok := range []string{"/v1/users/{name}", "/", "/a/{b}/c/{d}"} {
		if err := validRoute(ok); err != nil {
			t.Errorf("%q should be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"v1/users", "/v1/*", "/v1/{", "/v1/{a}b", "/v1/{}", "/v1/{a{b}}", "/v1?x={y}"} {
		if validRoute(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestGroupEndpointsCountsAndRanks(t *testing.T) {
	var lines []*LogEntry
	n := 0
	add := func(method, uri, status string, extra ...*LogEntry) {
		n++
		corr := "c" + string(rune('a'+n))
		trace := "T" + corr
		ms := n * 100
		lines = append(lines, tl(ms, trace, in("request", corr, method, uri, ""), "", LevelInfo))
		for _, e := range extra {
			e.TraceID = trace
			lines = append(lines, e)
		}
		if status != "" {
			lines = append(lines, tl(ms+9, trace, in("response", corr, method, uri, status), "", LevelInfo))
		}
	}
	add("GET", "/orders/1", "200")
	add("GET", "/orders/2", "200")
	add("GET", "/orders/3", "404")
	add("GET", "/orders/4", "500")
	add("POST", "/orders", "201")
	add("POST", "/orders", "") // never answered
	add("POST", "/orders", "201", tl(0, "", nil, "constraint violated", LevelError))
	j := BuildJournal(lines)
	if len(j.Calls) != 7 {
		t.Fatalf("seven calls, got %d", len(j.Calls))
	}
	eps := GroupEndpoints(j.Calls)
	if len(eps) != 2 || eps[0].Key() != "GET /orders/{id}" || eps[1].Key() != "POST /orders" {
		t.Fatalf("two endpoints, the busiest first: %v", func() (ks []string) {
			for _, e := range eps {
				ks = append(ks, e.Key())
			}
			return
		}())
	}
	g, p := eps[0], eps[1]
	if len(g.Calls) != 4 || g.Class != [4]int{2, 0, 1, 1} || g.Failed != 1 || g.NoReply != 0 {
		t.Errorf("GET: %d calls, classes %v, failed %d", len(g.Calls), g.Class, g.Failed)
	}
	if g.LastFailed == nil || g.LastFailed.Target != "/orders/4" {
		t.Errorf("the last failure of GET is the 500: %+v", g.LastFailed)
	}
	if len(p.Calls) != 3 || p.Class != [4]int{2, 0, 0, 0} || p.NoReply != 1 || p.Failed != 2 {
		t.Errorf("POST: %d calls, classes %v, no reply %d, failed %d (a call never answered and one with an error line)", len(p.Calls), p.Class, p.NoReply, p.Failed)
	}
	if !g.HaveTook || g.P50 != 40*time.Millisecond || g.Slowest != 40*time.Millisecond {
		t.Errorf("GET logged 40 ms each: p50 %v slowest %v have %v", g.P50, g.Slowest, g.HaveTook)
	}
}

func TestPercentile(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	if p50, p95 := Percentile(d, 50), Percentile(d, 95); p50 != 50*time.Millisecond || p95 != 96*time.Millisecond {
		t.Errorf("p50 %v p95 %v", p50, p95)
	}
	if Percentile(nil, 95) != 0 || Percentile(d[:1], 95) != time.Millisecond {
		t.Error("an empty list is 0, a single value is every percentile")
	}
}

// ---- audit fields ------------------------------------------------------------------------------------------------

func extraRules() []ExchangeRule {
	rules := correlationRules()
	rules[0].Fields.Extra = []ExtraField{{"user", "userId"}, {"tenant", "tenantId"}}
	return rules
}

func TestExtraFieldsAreReadOffTheCallsOwnLines(t *testing.T) {
	rules := extraRules()
	reqF := in("request", "c1", "POST", "/orders", "")
	reqF["userId"] = "alice"
	repF := in("response", "c1", "POST", "/orders", "201")
	repF["userId"], repF["tenantId"] = "mallory", "acme" // the request's value wins; the reply adds the label it lacks
	lines := []*LogEntry{
		line(rules, 0, "pod-1", reqF, ""),
		line(rules, 9, "pod-1", repF, ""),
	}
	for i, e := range lines {
		e.Seq, e.TraceID = uint64(i+1), "T1"
	}
	c := BuildJournal(lines).Calls[0]
	got := c.Extras()
	if len(got) != 2 || got[0] != (ExtraValue{"user", "alice"}) || got[1] != (ExtraValue{"tenant", "acme"}) {
		t.Errorf("extras = %v", got)
	}
}

func TestExtraNamedGroupWinsAndAnAbsentFieldIsNotInvented(t *testing.T) {
	r := ExchangeRule{
		Name: "access", Direction: Inbound, Fields: ExchangeFields{Extra: []ExtraField{{"user", "userId"}, {"client", "clientId"}}},
		Line: ExchangeMatcher{Pattern: regexp.MustCompile(`^(?P<method>[A-Z]+) (?P<target>\S+) (?P<status>\d{3}) user=(?P<user>\S+)`)},
	}
	p := r.Match(func(string) (string, bool) { return "", false }, "GET /x 200 user=bob")
	if p == nil || len(p.Extra) != 1 || p.Extra[0] != (ExtraValue{"user", "bob"}) {
		t.Fatalf("the group named like the label gives the value; the missing client is absent: %+v", p)
	}
}

func TestExtraAndLinesByAndRoutesAreValidated(t *testing.T) {
	base := correlationRules()[0]
	for name, mut := range map[string]func(r *ExchangeRule){
		"five audit fields": func(r *ExchangeRule) {
			r.Fields.Extra = []ExtraField{{"a", "a"}, {"b", "b"}, {"c", "c"}, {"d", "d"}, {"e", "e"}}
		},
		"a label with no field":      func(r *ExchangeRule) { r.Fields.Extra = []ExtraField{{"user", ""}} },
		"a label twice":              func(r *ExchangeRule) { r.Fields.Extra = []ExtraField{{"u", "a"}, {"u", "b"}} },
		"lines_by nonsense":          func(r *ExchangeRule) { r.LinesBy = []string{"trace_id", "time"} },
		"lines_by without the trace": func(r *ExchangeRule) { r.LinesBy = []string{"thread"} },
		"a bad route":                func(r *ExchangeRule) { r.Routes = []string{"users/{n}"} },
	} {
		r := base
		mut(&r)
		if r.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	r := base
	r.Fields.Extra = []ExtraField{{"user", "userId"}}
	r.LinesBy = []string{"trace_id", "thread"}
	r.Routes = []string{"/v1/users/{name}"}
	if err := r.Validate(); err != nil {
		t.Errorf("a valid rule is refused: %v", err)
	}
}

// ---- lines by thread ---------------------------------------------------------------------------------------------

func threadRules() []ExchangeRule {
	rules := correlationRules()
	rules[0].LinesBy = []string{"trace_id", "thread"}
	return rules
}

// tt is a line of a service whose lines carry a thread and no trace.
func tt(rules []ExchangeRule, ms int, pod, thread string, fields map[string]string, msg string, level Level) *LogEntry {
	e := &LogEntry{Time: t0.Add(time.Duration(ms) * time.Millisecond), Pod: pod, Thread: thread, Message: msg, Fields: fields, Level: level, Seq: uint64(ms + 1)}
	get := func(k string) (string, bool) {
		if k == "thread" {
			return e.Thread, e.Thread != ""
		}
		v, ok := fields[k]
		return v, ok
	}
	for i := range rules {
		if p := rules[i].Match(get, msg); p != nil {
			e.Exchange = p
			break
		}
	}
	return e
}

func TestThreadAttributionGivesALoneCallTheLinesOfItsThread(t *testing.T) {
	r := threadRules()
	lines := []*LogEntry{
		tt(r, 0, "pod-1", "exec-1", in("request", "c1", "POST", "/orders", ""), "", LevelInfo),
		tt(r, 2, "pod-1", "exec-1", nil, "insert into orders", LevelDebug),
		tt(r, 3, "pod-1", "exec-2", nil, "another request's line", LevelInfo),
		tt(r, 4, "pod-2", "exec-1", nil, "the same thread name on another pod", LevelInfo),
		tt(r, 5, "pod-1", "exec-1", out("request", "o1", "GET", "http://rates/eur", ""), "", LevelInfo),
		tt(r, 7, "pod-1", "exec-1", out("response", "o1", "GET", "http://rates/eur", "200"), "", LevelInfo),
		tt(r, 8, "pod-1", "exec-1", nil, "order saved", LevelError),
		tt(r, 10, "pod-1", "exec-1", in("response", "c1", "POST", "/orders", "201"), "", LevelInfo),
		tt(r, 11, "pod-1", "exec-1", nil, "after the reply", LevelInfo),
	}
	c := BuildJournal(lines).Calls[0]
	if !c.ByThread || c.ThreadRefused != "" {
		t.Fatalf("by thread: %v refused %q", c.ByThread, c.ThreadRefused)
	}
	var msgs []string
	for _, e := range c.Lines {
		msgs = append(msgs, e.Message)
	}
	if len(c.Lines) != 6 || c.Lines[1].Message != "insert into orders" || c.Lines[4].Message != "order saved" {
		t.Errorf("the six lines of pod-1/exec-1 from request to reply, not the other thread's, the other pod's, nor the line after: %q", msgs)
	}
	if len(c.Outbound) != 1 || c.Outbound[0].Target != "http://rates/eur" {
		t.Errorf("the call it made on its thread: %+v", c.Outbound)
	}
	if c.Errors != 1 {
		t.Errorf("the error line is counted: %d", c.Errors)
	}
}

func TestThreadAttributionIsOffUnlessTheRuleAsks(t *testing.T) {
	r := correlationRules() // no lines_by
	lines := []*LogEntry{
		tt(r, 0, "pod-1", "exec-1", in("request", "c1", "GET", "/x", ""), "", LevelInfo),
		tt(r, 2, "pod-1", "exec-1", nil, "a line", LevelInfo),
		tt(r, 5, "pod-1", "exec-1", in("response", "c1", "GET", "/x", "200"), "", LevelInfo),
	}
	c := BuildJournal(lines).Calls[0]
	if c.ByThread || len(c.Lines) != 2 {
		t.Errorf("without lines_by thread a call without a trace has its request and reply only: %d lines", len(c.Lines))
	}
}

func TestThreadAttributionRefusesWhenItCannotBeSure(t *testing.T) {
	r := threadRules()
	t.Run("two calls at once on a thread", func(t *testing.T) {
		lines := []*LogEntry{
			tt(r, 0, "pod-1", "exec-1", in("request", "c1", "GET", "/a", ""), "", LevelInfo),
			tt(r, 3, "pod-1", "exec-1", in("request", "c2", "GET", "/b", ""), "", LevelInfo),
			tt(r, 4, "pod-1", "exec-1", nil, "whose line is this", LevelInfo),
			tt(r, 8, "pod-1", "exec-1", in("response", "c1", "GET", "/a", "200"), "", LevelInfo),
			tt(r, 9, "pod-1", "exec-1", in("response", "c2", "GET", "/b", "200"), "", LevelInfo),
		}
		for _, c := range BuildJournal(lines).Calls {
			if c.ByThread || c.ThreadRefused != "overlap" || len(c.Lines) != 2 {
				t.Errorf("%s: by thread %v, refused %q, %d lines", c.Target, c.ByThread, c.ThreadRefused, len(c.Lines))
			}
		}
	})
	t.Run("no reply", func(t *testing.T) {
		lines := []*LogEntry{
			tt(r, 0, "pod-1", "exec-1", in("request", "c1", "GET", "/a", ""), "", LevelInfo),
			tt(r, 2, "pod-1", "exec-1", nil, "a line", LevelInfo),
		}
		if c := BuildJournal(lines).Calls[0]; c.ByThread || c.ThreadRefused != "no reply" {
			t.Errorf("no reply: %v %q", c.ByThread, c.ThreadRefused)
		}
	})
	t.Run("no thread", func(t *testing.T) {
		lines := []*LogEntry{
			tt(r, 0, "pod-1", "", in("request", "c1", "GET", "/a", ""), "", LevelInfo),
			tt(r, 5, "pod-1", "", in("response", "c1", "GET", "/a", "200"), "", LevelInfo),
		}
		if c := BuildJournal(lines).Calls[0]; c.ByThread || c.ThreadRefused != "no thread" {
			t.Errorf("no thread: %v %q", c.ByThread, c.ThreadRefused)
		}
	})
	t.Run("back to back calls do not share their boundary lines", func(t *testing.T) {
		lines := []*LogEntry{
			tt(r, 0, "pod-1", "exec-1", in("request", "c1", "GET", "/a", ""), "", LevelInfo),
			tt(r, 5, "pod-1", "exec-1", in("response", "c1", "GET", "/a", "200"), "", LevelInfo),
			tt(r, 5, "pod-1", "exec-1", in("request", "c2", "GET", "/b", ""), "", LevelInfo),
			tt(r, 9, "pod-1", "exec-1", in("response", "c2", "GET", "/b", "200"), "", LevelInfo),
		}
		lines[2].Seq = 1000
		cs := BuildJournal(lines).Calls
		if len(cs) != 2 || !cs[0].ByThread || !cs[1].ByThread || len(cs[0].Lines) != 2 || len(cs[1].Lines) != 2 {
			t.Fatalf("each call has its own request and reply: %d calls", len(cs))
		}
	})
}

func TestAThreadIsNeverUsedForACallThatHasATrace(t *testing.T) {
	r := threadRules()
	lines := []*LogEntry{
		tt(r, 0, "pod-1", "exec-1", in("request", "c1", "GET", "/a", ""), "", LevelInfo),
		tt(r, 2, "pod-1", "exec-1", nil, "a line", LevelInfo),
		tt(r, 5, "pod-1", "exec-1", in("response", "c1", "GET", "/a", "200"), "", LevelInfo),
	}
	for _, e := range lines {
		e.TraceID = "T1"
	}
	c := BuildJournal(lines).Calls[0]
	if c.ByThread || len(c.Lines) != 3 {
		t.Errorf("a traced call has the trace's lines: by thread %v, %d lines", c.ByThread, len(c.Lines))
	}
}
