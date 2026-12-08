package logformat

import (
	"regexp"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

func TestJSONDecoderRecognizesExchanges(t *testing.T) {
	rule := domain.ExchangeRule{
		Name: "out", Direction: domain.Outbound, PairBy: []string{"correlation"},
		Request:  domain.ExchangeMatcher{When: map[string]string{"type": "request"}},
		Response: domain.ExchangeMatcher{When: map[string]string{"type": "response"}},
		Fields:   domain.ExchangeFields{Method: "method", Target: "uri", Status: "status", Duration: "duration", Body: "body"},
	}
	d := NewJSON(Profile{Name: "app", Message: []string{"message"}, Hidden: []string{"body*"}, Exchanges: []domain.ExchangeRule{rule}})
	e := d.Decode(domain.RawLine{Text: `{"message":"outgoing","type":"request","correlation":"c1","method":"POST","uri":"http://x/y","body":{"amount":12.50,"items":[1,2]}}`})
	p := e.Exchange
	if p == nil || p.Role != domain.ExchangeRequest || p.Key != "c1" || p.Method != "POST" || p.Target != "http://x/y" || p.Body != `{"amount":12.50,"items":[1,2]}` {
		t.Fatalf("request part %+v", p)
	}
	e = d.Decode(domain.RawLine{Text: `{"message":"incoming","type":"response","correlation":"c1","status":504,"duration":23}`})
	if p := e.Exchange; p == nil || p.Role != domain.ExchangeResponse || p.Status != "504" || p.Duration != "23" {
		t.Fatalf("reply part %+v", p)
	}
	if e := d.Decode(domain.RawLine{Text: `{"message":"hello"}`}); e.Exchange != nil {
		t.Fatalf("an ordinary line is no exchange: %+v", e.Exchange)
	}
}

func TestRegexDecoderRecognizesExchangesByThread(t *testing.T) {
	rule := domain.ExchangeRule{
		Name: "client", Direction: domain.Outbound, PairBy: []string{"thread"},
		Request:  domain.ExchangeMatcher{Pattern: regexp.MustCompile(`^---> (?P<method>\w+) (?P<target>\S+)`)},
		Response: domain.ExchangeMatcher{Pattern: regexp.MustCompile(`^<--- \S+ (?P<status>\d+) \((?P<duration>\d+)ms\)`)},
	}
	d := NewRegex(RegexProfile{Name: "text", Pattern: regexp.MustCompile(`^\[(?P<thread>[^\]]+)\] (?P<message>.*)$`), Exchanges: []domain.ExchangeRule{rule}})
	e := d.Decode(domain.RawLine{Text: "[exec-1] ---> POST http://vault/tokens HTTP/1.1"})
	if p := e.Exchange; p == nil || p.Key != "exec-1" || p.Method != "POST" || p.Target != "http://vault/tokens" {
		t.Fatalf("request %+v", p)
	}
	e = d.Decode(domain.RawLine{Text: "[exec-1] <--- HTTP/1.1 200 (23ms)"})
	if p := e.Exchange; p == nil || p.Role != domain.ExchangeResponse || p.Status != "200" || p.Duration != "23" {
		t.Fatalf("reply %+v", p)
	}
}

// FuzzExchangeDecode decodes any line with exchange rules: no panic, and a
// line recognized as an exchange says which role and rule it is, and has a
// key only when every pair_by value was found.
func FuzzExchangeDecode(f *testing.F) {
	for _, s := range []string{
		`{"message":"m","http":{"type":"request","origin":"local","correlation":"c1","method":"GET","uri":"/x","body":{"a":[1]}}}`,
		`{"message":"m","http":{"type":"response","origin":"remote","correlation":"c1","status":504,"duration":"1.5s"}}`,
		`{"message":"m","http":{"type":"request","origin":"local"}}`,
		`{"message":"m","http":"flat"}`, `{"http":{"type":["request"]}}`, `{`, "", "\x00",
	} {
		f.Add(s)
	}
	fields := domain.ExchangeFields{Method: "http.method", Target: "http.uri", Status: "http.status", Duration: "http.duration", Body: "http.body"}
	rules := []domain.ExchangeRule{
		{
			Name: "in", Direction: domain.Inbound, Fields: fields, PairBy: []string{"http.correlation"},
			Request:  domain.ExchangeMatcher{When: map[string]string{"http.type": "request", "http.origin": "remote"}},
			Response: domain.ExchangeMatcher{When: map[string]string{"http.type": "response", "http.origin": "local"}},
		},
		{
			Name: "out", Direction: domain.Outbound, Fields: fields, PairBy: []string{"http.correlation", "thread"},
			Request:  domain.ExchangeMatcher{When: map[string]string{"http.type": "req*"}, Pattern: regexp.MustCompile(`(?P<method>[A-Z]+) (?P<target>\S+)`)},
			Response: domain.ExchangeMatcher{When: map[string]string{"http.type": "res*"}},
		},
	}
	d := NewJSON(Profile{Name: "app", Message: []string{"message"}, Thread: []string{"thread"}, Hidden: []string{"http.*"}, Exchanges: rules})
	f.Fuzz(func(t *testing.T, line string) {
		e := d.Decode(domain.RawLine{Text: line})
		p := e.Exchange
		if p == nil {
			return
		}
		if (p.Role != domain.ExchangeRequest && p.Role != domain.ExchangeResponse) || (p.Rule != "in" && p.Rule != "out") {
			t.Fatalf("part %+v of %q", p, line)
		}
		if want := map[string]int{"in": 1, "out": 2}[p.Rule]; p.Key != "" && len(strings.Split(p.Key, "\x00")) != want {
			t.Fatalf("key %q of rule %s from %q", p.Key, p.Rule, line)
		}
	})
}

// exchangeProfile is the logstash profile with the rules of
// examples/config's formats.
func exchangeProfile() Profile {
	p := logstash
	fields := domain.ExchangeFields{Method: "http.method", Target: "http.uri", Status: "http.status", Duration: "http.duration", Body: "http.body"}
	p.Hidden = append(append([]string{}, p.Hidden...), "http.*")
	p.Exchanges = []domain.ExchangeRule{
		{
			Name: "in", Direction: domain.Inbound, Fields: fields, PairBy: []string{"http.correlation"},
			Request:  domain.ExchangeMatcher{When: map[string]string{"http.type": "request", "http.origin": "remote"}},
			Response: domain.ExchangeMatcher{When: map[string]string{"http.type": "response", "http.origin": "local"}},
		},
		{
			Name: "out", Direction: domain.Outbound, Fields: fields, PairBy: []string{"http.correlation"},
			Request:  domain.ExchangeMatcher{When: map[string]string{"http.type": "request", "http.origin": "local"}},
			Response: domain.ExchangeMatcher{When: map[string]string{"http.type": "response", "http.origin": "remote"}},
		},
	}
	return p
}

// BenchmarkDecodeWithExchanges decodes an ordinary line and an exchange
// line, with and without the rules: what recognizing exchanges costs the
// lines that are not one (most of them).
func BenchmarkDecodeWithExchanges(b *testing.B) {
	ordinary := raw(`{"@timestamp":"2026-09-26T18:53:10.729Z","message":"request completed POST /v1/payments status=201 duration=96ms","logger_name":"io.gimle.payment.web.PaymentController","thread_name":"http-nio-8080-exec-1","level":"INFO","traceId":"bc9632ddbc9632ddbc9632ddbc9632dd","app":"payment-service","kubernetes":{"namespace_name":"app-rec","pod_name":"payment-service-7b9c8d4f6c-m8q7v"}}`)
	exchange := raw(`{"@timestamp":"2026-09-26T18:53:10.729Z","message":"Outgoing Request: POST http://ledger-writer/v1/entries","logger_name":"org.zalando.logbook.Logbook","thread_name":"http-nio-8080-exec-1","level":"INFO","traceId":"bc9632ddbc9632ddbc9632ddbc9632dd","app":"payment-service","kubernetes":{"namespace_name":"app-rec","pod_name":"payment-service-7b9c8d4f6c-m8q7v"},"http":{"type":"request","origin":"local","correlation":"7f3a9c21d4e5b6a8","method":"POST","uri":"http://ledger-writer/v1/entries","body":{"ref":"pay_2c53d","amount":306.68,"currency":"EUR"}}}`)
	for _, tc := range []struct {
		name string
		p    Profile
		line domain.RawLine
	}{
		{"ordinary line/no rules", logstash, ordinary},
		{"ordinary line/rules", exchangeProfile(), ordinary},
		{"exchange line/no rules", logstash, exchange},
		{"exchange line/rules", exchangeProfile(), exchange},
	} {
		b.Run(tc.name, func(b *testing.B) {
			d := NewJSON(tc.p)
			b.ReportAllocs()
			for b.Loop() {
				d.Decode(tc.line)
			}
		})
	}
}

// M26: an access log writes the whole call on one line, after it ended (the reference screen of the journal is
// Gitea's). A regex decoder tags it as a complete exchange, with its caller, and a skip glob marks a probe.
func TestRegexDecoderRecognizesOneLineExchanges(t *testing.T) {
	rule := domain.ExchangeRule{
		Name: "http access", Direction: domain.Inbound, Skip: []string{"/health"}, Query: "dim",
		Line:   domain.ExchangeMatcher{Pattern: regexp.MustCompile(`^completed (?P<method>[A-Z]+) (?P<target>\S+) for (?P<caller>\S+), (?P<status>\d{3}) .* in (?P<duration>[\d.]+ms)`)},
		Fields: domain.ExchangeFields{},
	}
	d := NewRegex(RegexProfile{Name: "gitea", Pattern: regexp.MustCompile(`^(?P<time>\S+ \S+) (?P<message>.*)$`), TimeFormat: "2006/01/02 15:04:05", Exchanges: []domain.ExchangeRule{rule}})
	e := d.Decode(domain.RawLine{Text: "2025/12/25 08:04:30 completed GET /api/v1/repos/search?access_token=19d5d3b for 172.18.0.1:51824, 200 OK in 1076.2ms @ repo/repo.go:43"})
	p := e.Exchange
	if p == nil || p.Role != domain.ExchangeComplete || p.Method != "GET" || p.Target != "/api/v1/repos/search?access_token=19d5d3b" ||
		p.Status != "200" || p.Duration != "1076.2ms" || p.Caller != "172.18.0.1:51824" || p.Key != "" || p.Skip || p.Query != "dim" {
		t.Fatalf("a whole exchange: %+v", p)
	}
	e = d.Decode(domain.RawLine{Text: "2025/12/25 08:04:31 completed GET /health for 10.0.0.1:1, 200 OK in 0.1ms"})
	if p := e.Exchange; p == nil || !p.Skip {
		t.Fatalf("a probe the rule skips: %+v", p)
	}
	if e := d.Decode(domain.RawLine{Text: "2025/12/25 08:04:32 something else"}); e.Exchange != nil {
		t.Errorf("another line is not an exchange: %+v", e.Exchange)
	}
}
