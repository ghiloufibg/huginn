package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"
)

// A library that logs both directions with a type, an origin and a
// correlation id on every line, the body as a nested object.
func correlationRules() []ExchangeRule {
	fields := ExchangeFields{Method: "method", Target: "uri", Status: "status", Duration: "duration", Body: "body"}
	return []ExchangeRule{
		{
			Name: "inbound", Direction: Inbound, Fields: fields, PairBy: []string{"correlation"},
			Request:  ExchangeMatcher{When: map[string]string{"type": "request", "origin": "remote"}},
			Response: ExchangeMatcher{When: map[string]string{"type": "response", "origin": "local"}},
		},
		{
			Name: "outbound", Direction: Outbound, Fields: fields, PairBy: []string{"correlation"},
			Request:  ExchangeMatcher{When: map[string]string{"type": "request", "origin": "local"}},
			Response: ExchangeMatcher{When: map[string]string{"type": "response", "origin": "remote"}},
		},
	}
}

var t0 = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

// line decodes a line of fields with rules, as a decoder does.
func line(rules []ExchangeRule, ms int, pod string, fields map[string]string, msg string) *LogEntry {
	e := &LogEntry{Time: t0.Add(time.Duration(ms) * time.Millisecond), Pod: pod, Message: msg, Fields: fields}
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

func TestBuildRequestTreePairsByKey(t *testing.T) {
	r := correlationRules()
	lines := []*LogEntry{
		line(r, 0, "a", map[string]string{"type": "request", "origin": "remote", "correlation": "c1", "method": "POST", "uri": "/v1/payments", "body": `{"amount":12}`}, ""),
		line(r, 5, "a", map[string]string{"type": "request", "origin": "local", "correlation": "c2", "method": "POST", "uri": "http://vault/tokens", "body": `{"card":"x"}`}, ""),
		line(r, 7, "a", map[string]string{"type": "request", "origin": "local", "correlation": "c3", "method": "GET", "uri": "http://rates/eur"}, ""),
		line(r, 20, "a", nil, "token created"),
		// Replies in another order than their requests.
		line(r, 30, "a", map[string]string{"type": "response", "origin": "remote", "correlation": "c3", "status": "200", "duration": "23"}, ""),
		line(r, 28, "a", map[string]string{"type": "response", "origin": "remote", "correlation": "c2", "status": "504", "duration": "23", "body": `{"error":"timeout"}`}, ""),
		line(r, 40, "a", map[string]string{"type": "request", "origin": "local", "correlation": "c4", "method": "POST", "uri": "http://ledger/entries"}, ""),
		line(r, 50, "a", map[string]string{"type": "response", "origin": "local", "correlation": "c1", "status": "201", "duration": "50"}, ""),
	}
	tree := BuildRequestTree(lines)
	if len(tree.Inbound) != 1 || len(tree.Outbound) != 3 || len(tree.Lines) != 1 || !tree.Attributed() {
		t.Fatalf("tree: %d in, %d out, %d lines", len(tree.Inbound), len(tree.Outbound), len(tree.Lines))
	}
	in := tree.Inbound[0]
	if in.Method != "POST" || in.Target != "/v1/payments" || in.Status != "201" || in.RequestBody != `{"amount":12}` || in.Took != 50*time.Millisecond || !in.TookLogged {
		t.Errorf("inbound %+v", in)
	}
	vault, rates, ledger := tree.Outbound[0], tree.Outbound[1], tree.Outbound[2]
	if vault.Target != "http://vault/tokens" || vault.Status != "504" || vault.ResponseBody != `{"error":"timeout"}` || !vault.Failed() {
		t.Errorf("vault %+v", vault)
	}
	if rates.Target != "http://rates/eur" || rates.Status != "200" || rates.Failed() {
		t.Errorf("rates %+v", rates)
	}
	if ledger.Response != nil || ledger.Status != "" || ledger.Took != 0 {
		t.Errorf("ledger has no reply: %+v", ledger)
	}
}

func TestBuildRequestTreeNeverGuesses(t *testing.T) {
	r := correlationRules()
	lines := []*LogEntry{
		// A reply whose request is before the lines read.
		line(r, 0, "a", map[string]string{"type": "response", "origin": "remote", "correlation": "c0", "status": "200", "duration": "12", "method": "GET", "uri": "http://x"}, ""),
		// Lines without the key: neither is paired, though they would fit.
		line(r, 1, "a", map[string]string{"type": "request", "origin": "local", "method": "GET", "uri": "http://y"}, ""),
		line(r, 2, "a", map[string]string{"type": "response", "origin": "remote", "status": "200"}, ""),
		// Same key on another pod: another exchange.
		line(r, 3, "a", map[string]string{"type": "request", "origin": "local", "correlation": "c5", "uri": "http://z"}, ""),
		line(r, 4, "b", map[string]string{"type": "response", "origin": "remote", "correlation": "c5", "status": "200"}, ""),
	}
	tree := BuildRequestTree(lines)
	if len(tree.Outbound) != 5 || tree.Attributed() {
		t.Fatalf("outbound %d, attributed %v", len(tree.Outbound), tree.Attributed())
	}
	orphan := tree.Outbound[0]
	if orphan.Request != nil || orphan.Target != "http://x" || orphan.Took != 12*time.Millisecond || !orphan.Start().Equal(t0.Add(-12*time.Millisecond)) {
		t.Errorf("orphan reply %+v (start %v)", orphan, orphan.Start())
	}
	for _, x := range tree.Outbound[1:] {
		if x.Request != nil && x.Response != nil {
			t.Errorf("paired without a sure key: %+v", x)
		}
	}
	if !tree.Start.Equal(t0.Add(-12 * time.Millisecond)) {
		t.Errorf("tree start %v", tree.Start)
	}
}

func TestPairingByThreadTakesTheLatestCall(t *testing.T) {
	// A client making one call at a time on its thread logs "--> GET url"
	// and "<-- 200 (12ms)"; its first reply was not logged.
	rule := ExchangeRule{
		Name: "client", Direction: Outbound, PairBy: []string{"thread"},
		Request:  ExchangeMatcher{Pattern: regexp.MustCompile(`^--> (?P<method>\w+) (?P<target>\S+)`)},
		Response: ExchangeMatcher{Pattern: regexp.MustCompile(`^<-- (?P<status>\d+) \((?P<duration>[^)]+)\)`)},
	}
	r := []ExchangeRule{rule}
	mk := func(ms int, thread, msg string) *LogEntry {
		e := line(r, ms, "a", nil, "")
		e.Thread, e.Message, e.Exchange = thread, msg, nil
		get := func(k string) (string, bool) { return e.Thread, k == "thread" }
		e.Exchange = r[0].Match(get, msg)
		return e
	}
	tree := BuildRequestTree([]*LogEntry{
		mk(0, "t1", "--> GET http://a"),
		mk(10, "t1", "--> GET http://b"),
		mk(25, "t1", "<-- 200 (12ms)"),
	})
	a, b := tree.Outbound[0], tree.Outbound[1]
	if a.Response != nil || b.Response == nil || b.Status != "200" || b.Took != 12*time.Millisecond {
		t.Fatalf("a %+v, b %+v", a, b)
	}
}

func TestMeasuredDurationWhenNoneLogged(t *testing.T) {
	r := correlationRules()
	tree := BuildRequestTree([]*LogEntry{
		line(r, 0, "a", map[string]string{"type": "request", "origin": "local", "correlation": "c1"}, ""),
		line(r, 35, "a", map[string]string{"type": "response", "origin": "remote", "correlation": "c1", "status": "200"}, ""),
	})
	x := tree.Outbound[0]
	if x.Took != 35*time.Millisecond || x.TookLogged {
		t.Fatalf("took %v logged %v", x.Took, x.TookLogged)
	}
}

func TestParseLoggedDuration(t *testing.T) {
	for _, tc := range []struct {
		v, unit string
		want    time.Duration
		ok      bool
	}{
		{"148", "", 148 * time.Millisecond, true},
		{"1.5", "s", 1500 * time.Millisecond, true},
		{"250", "us", 250 * time.Microsecond, true},
		{"148ms", "s", 148 * time.Millisecond, true},
		{"1.2 s", "", 1200 * time.Millisecond, true},
		{"", "", 0, false},
		{"slow", "", 0, false},
		{"-3", "", 0, false},
	} {
		if got, ok := parseLoggedDuration(tc.v, tc.unit); got != tc.want || ok != tc.ok {
			t.Errorf("parseLoggedDuration(%q, %q) = %v, %v", tc.v, tc.unit, got, ok)
		}
	}
}

func TestExchangeRuleValidate(t *testing.T) {
	ok := correlationRules()[0]
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*ExchangeRule){
		"no name":      func(r *ExchangeRule) { r.Name = " " },
		"no direction": func(r *ExchangeRule) { r.Direction = 0 },
		"no request":   func(r *ExchangeRule) { r.Request = ExchangeMatcher{} },
		"no response":  func(r *ExchangeRule) { r.Response = ExchangeMatcher{} },
		"no key":       func(r *ExchangeRule) { r.PairBy = nil },
		"bad glob":     func(r *ExchangeRule) { r.Request.When = map[string]string{"type": "["} },
		"bad unit":     func(r *ExchangeRule) { r.DurationUnit = "min" },
	} {
		r := ok
		r.Request.When = map[string]string{"type": "request"}
		mutate(&r)
		if err := r.Validate(); !errors.Is(err, ErrExchangeRule) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// FuzzBuildRequestTree builds trees of lines made from the fuzzer's bytes
// (each line: a role, a rule, a pod, a key, a time, a duration) and checks
// what the tree must never do: lose or repeat a line, pair lines that do
// not share their rule, pod and key, or pair a reply with a later request.
func FuzzBuildRequestTree(f *testing.F) {
	f.Add([]byte{1, 0, 0, 1, 0, 0, 2, 0, 0, 1, 5, 12})
	f.Add([]byte{2, 1, 1, 0, 3, 0, 1, 1, 1, 0, 1, 0, 0, 0, 0, 0, 2, 7})
	f.Add([]byte{1, 0, 0, 2, 9, 0, 1, 0, 0, 2, 9, 0, 2, 0, 0, 2, 10, 3})
	f.Fuzz(func(t *testing.T, data []byte) {
		var lines []*LogEntry
		for i := 0; i+5 < len(data) && len(lines) < 200; i += 6 {
			role, rule, pod, key, ms, dur := data[i]%3, data[i+1]%2, data[i+2]%2, data[i+3]%3, data[i+4], data[i+5]
			e := &LogEntry{Seq: uint64(len(lines) + 1), Time: t0.Add(time.Duration(ms) * time.Millisecond), Pod: fmt.Sprint("p", pod)}
			if role > 0 {
				e.Exchange = &ExchangePart{
					Rule: fmt.Sprint("r", rule), Role: ExchangeRole(role), Direction: ExchangeDirection(rule + 1),
					Duration: fmt.Sprint(dur % 50),
				}
				if key > 0 {
					e.Exchange.Key = fmt.Sprint("k", key)
				}
				if dur > 200 {
					e.Exchange.Duration = "?" // not a duration: measured between lines
				}
			}
			lines = append(lines, e)
		}
		tree := BuildRequestTree(lines)
		seen := map[uint64]int{}
		for _, e := range tree.Lines {
			seen[e.Seq]++
			if e.Exchange != nil {
				t.Fatalf("line %d of an exchange listed as a line", e.Seq)
			}
		}
		for _, x := range append(slices.Clone(tree.Inbound), tree.Outbound...) {
			if x.Request == nil && x.Response == nil {
				t.Fatal("an exchange without a line")
			}
			for _, e := range []*LogEntry{x.Request, x.Response} {
				if e != nil {
					seen[e.Seq]++
					if e.Exchange.Rule != x.Rule || e.Exchange.Direction != x.Direction {
						t.Fatalf("line %d of rule %s in an exchange of %s", e.Seq, e.Exchange.Rule, x.Rule)
					}
					if e.Time.Before(tree.Start) || e.Time.After(tree.End) {
						t.Fatalf("line %d outside the tree's bounds", e.Seq)
					}
				}
			}
			if x.Request != nil && x.Response != nil {
				q, r := x.Request.Exchange, x.Response.Exchange
				if q.Key == "" || q.Key != r.Key || x.Request.Pod != x.Response.Pod || q.Role != ExchangeRequest || r.Role != ExchangeResponse {
					t.Fatalf("paired %+v with %+v", q, r)
				}
				if x.Response.Time.Before(x.Request.Time) {
					t.Fatal("a reply paired with a later request")
				}
			}
			if x.Took < 0 || x.Start().Before(tree.Start) {
				t.Fatalf("took %v, start %v before the tree's %v", x.Took, x.Start(), tree.Start)
			}
		}
		for _, e := range lines {
			if seen[e.Seq] != 1 {
				t.Fatalf("line %d is in the tree %d times", e.Seq, seen[e.Seq])
			}
		}
	})
}

func TestExchangeStatusClasses(t *testing.T) {
	for _, tc := range []struct {
		status           string
		level            Level
		failed, rejected bool
	}{
		{"200", LevelInfo, false, false},
		{"404", LevelInfo, false, true},
		{"504", LevelWarn, true, false},
		{"200", LevelError, true, false}, // logged as an error
		{"OK", LevelInfo, false, false},  // not a number: as logged
		{"", LevelInfo, false, false},
	} {
		x := &Exchange{Status: tc.status, Response: &LogEntry{Level: tc.level, Time: t0}}
		if x.Failed() != tc.failed || x.Rejected() != tc.rejected {
			t.Errorf("%s at %v: failed %v rejected %v", tc.status, tc.level, x.Failed(), x.Rejected())
		}
		if !x.End().Equal(t0) {
			t.Errorf("end %v", x.End())
		}
	}
	if (&Exchange{Request: &LogEntry{}}).End() != (time.Time{}) {
		t.Error("an exchange without reply has no end")
	}
	if Inbound.String() != "in" || Outbound.String() != "out" {
		t.Error("direction names")
	}
}

// BenchmarkBuildRequestTree builds the tree of a trace of 2 000 lines: a
// request, 500 calls and their replies, 1 000 other lines.
func BenchmarkBuildRequestTree(b *testing.B) {
	r := correlationRules()
	var lines []*LogEntry
	lines = append(lines, line(r, 0, "a", map[string]string{"type": "request", "origin": "remote", "correlation": "in", "method": "POST", "uri": "/v1/x"}, ""))
	for i := range 500 {
		c := fmt.Sprint("c", i)
		lines = append(lines,
			line(r, 1+4*i, "a", map[string]string{"type": "request", "origin": "local", "correlation": c, "method": "GET", "uri": "http://y"}, ""),
			line(r, 2+4*i, "a", nil, "working"),
			line(r, 3+4*i, "a", map[string]string{"type": "response", "origin": "remote", "correlation": c, "status": "200", "duration": "2"}, ""),
			line(r, 4+4*i, "a", nil, "done"))
	}
	lines = append(lines, line(r, 3000, "a", map[string]string{"type": "response", "origin": "local", "correlation": "in", "status": "201"}, ""))
	b.ReportAllocs()
	for b.Loop() {
		BuildRequestTree(lines)
	}
}

// D-095: a line may log the request's and the reply's bodies apart. request_body and response_body give each its
// own; body, alone, is both.
func TestExchangeBodiesApart(t *testing.T) {
	when := map[string]string{"type": "request_end"}
	apart := []ExchangeRule{{
		Name: "end", Direction: Inbound, Line: ExchangeMatcher{When: when},
		Fields: ExchangeFields{Method: "method", Target: "uri", Status: "status", RequestBody: "request_body", ResponseBody: "response_body"},
	}}
	fields := map[string]string{
		"type": "request_end", "method": "POST", "uri": "/v1/files", "status": "201",
		"request_body": `{"name":"a.pdf"}`, "response_body": `{"id":"f1"}`,
	}
	xs, _ := pairExchanges([]*LogEntry{line(apart, 0, "p1", fields, "request end")}, false)
	if len(xs) != 1 || xs[0].RequestBody != `{"name":"a.pdf"}` || xs[0].ResponseBody != `{"id":"f1"}` {
		t.Fatalf("bodies apart: %+v", xs)
	}

	one := []ExchangeRule{{Name: "end", Direction: Inbound, Line: ExchangeMatcher{When: when}, Fields: ExchangeFields{Body: "response_body"}}}
	xs, _ = pairExchanges([]*LogEntry{line(one, 0, "p1", fields, "request end")}, false)
	if len(xs) != 1 || xs[0].RequestBody != `{"id":"f1"}` || xs[0].ResponseBody != `{"id":"f1"}` {
		t.Fatalf("body is both: %+v", xs)
	}

	// On paired lines each line's own field is read: the request's on the request, the reply's on the reply.
	pairs := []ExchangeRule{{
		Name: "in", Direction: Inbound, PairBy: []string{"id"},
		Request:  ExchangeMatcher{When: map[string]string{"type": "request_start"}},
		Response: ExchangeMatcher{When: map[string]string{"type": "request_end"}},
		Fields:   ExchangeFields{RequestBody: "request_body", ResponseBody: "response_body"},
	}}
	req := line(pairs, 0, "p1", map[string]string{"type": "request_start", "id": "1", "request_body": `{"a":1}`, "response_body": "x"}, "start")
	rep := line(pairs, 9, "p1", map[string]string{"type": "request_end", "id": "1", "request_body": "y", "response_body": `{"b":2}`}, "end")
	xs, _ = pairExchanges([]*LogEntry{req, rep}, false)
	if len(xs) != 1 || xs[0].RequestBody != `{"a":1}` || xs[0].ResponseBody != `{"b":2}` {
		t.Fatalf("paired bodies: %+v", xs)
	}
}
