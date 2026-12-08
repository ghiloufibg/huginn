package domain

import (
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"
)

// A service that logs the requests it receives and the calls it makes (the correlation rules), and a trace id on
// every line of a request.
func tl(ms int, trace string, fields map[string]string, msg string, level Level) *LogEntry {
	e := line(correlationRules(), ms, "pod-1", fields, msg)
	e.TraceID, e.Level = trace, level
	e.Seq = uint64(ms + 1)
	return e
}

func in(kind, corr, method, uri, status string) map[string]string {
	f := map[string]string{"origin": "remote", "correlation": corr, "method": method, "uri": uri}
	if kind == "request" {
		f["type"] = "request"
		return f
	}
	f["type"], f["origin"], f["status"], f["duration"] = "response", "local", status, "40"
	return f
}

func out(kind, corr, method, uri, status string) map[string]string {
	f := map[string]string{"origin": "local", "correlation": corr, "method": method, "uri": uri}
	if kind == "request" {
		f["type"] = "request"
		return f
	}
	f["type"], f["origin"], f["status"], f["duration"] = "response", "remote", status, "12"
	return f
}

func TestJournalListsTheInboundCallsWithTheirLines(t *testing.T) {
	lines := []*LogEntry{
		tl(0, "T1", in("request", "c1", "POST", "/orders", ""), "", LevelInfo),
		tl(3, "T1", nil, "insert into orders", LevelDebug),
		tl(5, "T1", out("request", "c2", "POST", "http://payment/charge", ""), "", LevelInfo),
		tl(9, "T1", out("response", "c2", "POST", "http://payment/charge", "502"), "", LevelInfo),
		tl(10, "T1", nil, "payment answered 502", LevelError),
		tl(11, "T1", nil, "retrying later", LevelWarn),
		tl(12, "T1", in("response", "c1", "POST", "/orders", "502"), "", LevelError),
		tl(20, "T2", in("request", "c3", "GET", "/orders/58", ""), "", LevelInfo),
		tl(24, "T2", in("response", "c3", "GET", "/orders/58", "200"), "", LevelInfo),
	}
	j := BuildJournal(lines)
	if len(j.Calls) != 2 {
		t.Fatalf("two inbound calls, got %d", len(j.Calls))
	}
	post, get := j.Calls[0], j.Calls[1]
	if post.Method != "POST" || post.Target != "/orders" || post.Status != "502" || post.TraceID != "T1" || post.Shared {
		t.Errorf("post = %+v", post.Exchange)
	}
	if len(post.Lines) != 7 || len(post.Outbound) != 1 || post.Outbound[0].Status != "502" {
		t.Errorf("post: %d lines, %d outbound; want 7 lines (every line of T1) and the one call it made", len(post.Lines), len(post.Outbound))
	}
	if post.Errors != 1 || post.Warns != 1 {
		t.Errorf("errors %d warns %d: the ERROR and WARN lines, not the reply logged as an error", post.Errors, post.Warns)
	}
	if get.Status != "200" || len(get.Lines) != 2 || len(get.Outbound) != 0 {
		t.Errorf("get = %+v, %d lines", get.Exchange, len(get.Lines))
	}
	if post.NoReply() || post.Partial() {
		t.Error("the post has its request and its reply")
	}
}

func TestJournalSaysWhatIsMissing(t *testing.T) {
	lines := []*LogEntry{
		tl(0, "T1", in("request", "c1", "POST", "/slow", ""), "", LevelInfo),    // no reply: not logged yet
		tl(30, "T2", in("response", "c9", "GET", "/old", "200"), "", LevelInfo), // its request is before the lines
	}
	j := BuildJournal(lines)
	if len(j.Calls) != 2 {
		t.Fatalf("%d calls", len(j.Calls))
	}
	var noReply, partial *Call
	for _, c := range j.Calls {
		switch c.Target {
		case "/slow":
			noReply = c
		case "/old":
			partial = c
		}
	}
	if noReply == nil || !noReply.NoReply() || noReply.Status != "" {
		t.Errorf("a request without a reply is shown as such: %+v", noReply)
	}
	if partial == nil || !partial.Partial() || partial.Status != "200" {
		t.Errorf("a reply without its request is shown as such: %+v", partial)
	}
}

func TestJournalNeverGivesLinesToACallWithoutATrace(t *testing.T) {
	lines := []*LogEntry{
		tl(0, "", in("request", "c1", "GET", "/a", ""), "", LevelInfo),
		tl(2, "", nil, "a line of some other request", LevelInfo),
		tl(4, "", in("response", "c1", "GET", "/a", "200"), "", LevelInfo),
	}
	j := BuildJournal(lines)
	if len(j.Calls) != 1 {
		t.Fatalf("%d calls", len(j.Calls))
	}
	c := j.Calls[0]
	if c.TraceID != "" || len(c.Lines) != 2 {
		t.Errorf("only its own request and reply, nothing attributed by time: %d lines", len(c.Lines))
	}
}

func TestJournalSharesATraceReceivedTwice(t *testing.T) {
	lines := []*LogEntry{
		tl(0, "T1", in("request", "c1", "POST", "/orders", ""), "", LevelInfo),
		tl(2, "T1", out("request", "c2", "POST", "http://payment/charge", ""), "", LevelInfo),
		tl(5, "T1", in("response", "c1", "POST", "/orders", "502"), "", LevelInfo),
		tl(8, "T1", in("request", "c3", "POST", "/orders", ""), "", LevelInfo), // the client retried under the same trace
		tl(12, "T1", in("response", "c3", "POST", "/orders", "201"), "", LevelInfo),
	}
	j := BuildJournal(lines)
	if len(j.Calls) != 2 {
		t.Fatalf("%d calls", len(j.Calls))
	}
	for _, c := range j.Calls {
		if !c.Shared {
			t.Errorf("a trace received twice is shared: %+v", c.Exchange)
		}
		if len(c.Outbound) != 0 {
			t.Errorf("a call made for a shared trace is given to neither request (D-090): %d", len(c.Outbound))
		}
		if len(c.Lines) != 5 {
			t.Errorf("each call lists the lines of the trace: %d", len(c.Lines))
		}
	}
}

func TestJournalSkipsWhatARuleSkips(t *testing.T) {
	rules := []ExchangeRule{{
		Name: "access", Direction: Inbound, Skip: []string{"/actuator/**", "/health"},
		Line:   ExchangeMatcher{Pattern: regexp.MustCompile(`^(?P<method>[A-Z]+) (?P<target>\S+) (?P<status>\d{3}) (?P<duration>\d+)ms$`)},
		Fields: ExchangeFields{},
	}}
	mk := func(ms int, msg string) *LogEntry {
		e := line(rules, ms, "pod-1", nil, msg)
		e.Seq = uint64(ms + 1)
		return e
	}
	j := BuildJournal([]*LogEntry{
		mk(0, "GET /orders 200 40ms"),
		mk(10, "GET /actuator/health/liveness 200 1ms"),
		mk(20, "GET /health 200 1ms"),
		mk(30, "GET /actuator 200 1ms"),
		mk(40, "GET /healthcheck 200 1ms"),
	})
	var targets []string
	for _, c := range j.Calls {
		targets = append(targets, c.Target)
	}
	if !slices.Equal(targets, []string{"/orders", "/healthcheck"}) || j.Skipped != 3 {
		t.Errorf("calls %v, skipped %d: /actuator/** takes /actuator and what is under it, /health only /health", targets, j.Skipped)
	}
}

func TestOneLineExchangeIsACompleteCallStartedBeforeItsLine(t *testing.T) {
	rules := []ExchangeRule{{
		Name: "access", Direction: Inbound,
		Line:   ExchangeMatcher{Pattern: regexp.MustCompile(`^completed (?P<method>[A-Z]+) (?P<target>\S+) for (?P<caller>\S+), (?P<status>\d{3}) .* in (?P<duration>[\d.]+ms)`)},
		Fields: ExchangeFields{Caller: "caller"},
	}}
	e := line(rules, 5000, "gitea-0", nil, "completed GET /api/v1/repos/search for 172.18.0.1:51824, 200 OK in 1076.2ms @ repo/repo.go:43")
	e.Seq = 1
	c := BuildJournal([]*LogEntry{e}).Calls
	if len(c) != 1 {
		t.Fatalf("%d calls", len(c))
	}
	x := c[0]
	if x.Method != "GET" || x.Target != "/api/v1/repos/search" || x.Status != "200" || x.Request.Exchange.Caller != "172.18.0.1:51824" {
		t.Errorf("the line says everything: %+v / %+v", x.Exchange, e.Exchange)
	}
	if x.NoReply() || x.Partial() || !x.TookLogged || x.Took != 1076200*time.Microsecond {
		t.Errorf("a one-line exchange has its reply and its duration: took %v logged %v", x.Took, x.TookLogged)
	}
	if want := e.Time.Add(-x.Took); !x.Start().Equal(want) {
		t.Errorf("the call started when the line less its duration: %v, want %v", x.Start(), want)
	}
}

func TestMatchTarget(t *testing.T) {
	for _, tc := range []struct {
		glob, target string
		want         bool
	}{
		{"/health", "/health", true},
		{"/health", "/health?deep=1", true},
		{"/health", "/healthz", false},
		{"/actuator/**", "/actuator", true},
		{"/actuator/**", "/actuator/health/liveness", true},
		{"/actuator/**", "/actuatorx", false},
		{"/api/*/ping", "/api/v1/ping", true},
		{"/api/*/ping", "/api/v1/x/ping", false},
		{"/**", "/anything/at/all", true},
	} {
		got, err := matchTarget(tc.glob, tc.target)
		if err != nil || got != tc.want {
			t.Errorf("matchTarget(%q, %q) = %v, %v; want %v", tc.glob, tc.target, got, err, tc.want)
		}
	}
	if _, err := matchTarget("[", ""); err == nil {
		t.Error("a bad glob is an error")
	}
}

func TestRuleValidationOfLineRules(t *testing.T) {
	line1 := ExchangeMatcher{Pattern: regexp.MustCompile(`x`)}
	req := ExchangeMatcher{When: map[string]string{"t": "request"}}
	for _, tc := range []struct {
		name string
		r    ExchangeRule
		ok   bool
	}{
		{"a line rule", ExchangeRule{Name: "a", Direction: Inbound, Line: line1}, true},
		{"a line rule with a request", ExchangeRule{Name: "a", Direction: Inbound, Line: line1, Request: req}, false},
		{"a line rule with pair_by", ExchangeRule{Name: "a", Direction: Inbound, Line: line1, PairBy: []string{"id"}}, false},
		{"a pair rule", ExchangeRule{Name: "a", Direction: Inbound, Request: req, Response: req, PairBy: []string{"id"}}, true},
		{"neither", ExchangeRule{Name: "a", Direction: Inbound}, false},
		{"bad query option", ExchangeRule{Name: "a", Direction: Inbound, Line: line1, Query: "loud"}, false},
		{"good query option", ExchangeRule{Name: "a", Direction: Inbound, Line: line1, Query: "hide"}, true},
		{"bad skip glob", ExchangeRule{Name: "a", Direction: Inbound, Line: line1, Skip: []string{"["}}, false},
	} {
		if err := tc.r.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

// The journal and the request tree pair with one function: for every generated buffer they agree on every exchange.
func TestJournalAndRequestTreeAgree(t *testing.T) {
	for seed := range 40 {
		var lines []*LogEntry
		n := 3 + seed%7
		for i := range n {
			corr, trace := fmt.Sprintf("c%d", i), fmt.Sprintf("T%d", i%3)
			base := i * 100
			lines = append(lines, tl(base, trace, in("request", corr, "GET", fmt.Sprintf("/r/%d", i), ""), "", LevelInfo))
			if (seed+i)%4 != 0 { // some requests get no reply
				lines = append(lines, tl(base+50, trace, in("response", corr, "GET", fmt.Sprintf("/r/%d", i), "200"), "", LevelInfo))
			}
		}
		j := BuildJournal(lines)
		var want []*Exchange
		for _, tr := range []string{"T0", "T1", "T2"} {
			var of []*LogEntry
			for _, e := range lines {
				if e.TraceID == tr {
					of = append(of, e)
				}
			}
			want = append(want, BuildRequestTree(of).Inbound...)
		}
		if len(j.Calls) != len(want) {
			t.Fatalf("seed %d: journal has %d calls, the trees %d", seed, len(j.Calls), len(want))
		}
		got := map[uint64]string{}
		for _, c := range j.Calls {
			got[c.Key()] = c.Target + "|" + c.Status
		}
		for _, x := range want {
			if got[ExchangeKey(x)] != x.Target+"|"+x.Status {
				t.Errorf("seed %d: call %d is %q in the journal, %q in the tree", seed, ExchangeKey(x), got[ExchangeKey(x)], x.Target+"|"+x.Status)
			}
		}
	}
}
