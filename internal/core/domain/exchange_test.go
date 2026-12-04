package domain

import (
	"errors"
	"regexp"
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
