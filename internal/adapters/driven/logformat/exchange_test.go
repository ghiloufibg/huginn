package logformat

import (
	"regexp"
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
