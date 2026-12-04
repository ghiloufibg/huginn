package demo

import (
	"fmt"
	"math/rand/v2"
	"time"
)

// exchangesEvery is how often a slot is also a request whose exchanges are
// logged (1 in exchangesEvery): the request received, the calls it makes
// and their replies, for the request tree (h).
const exchangesEvery = 9

// exchanges returns the lines an HTTP logging library writes for the
// request of slot k, the last of them (the reply to the caller) at t; none
// for most slots. Every line of the request shares its trace id and
// thread; each exchange has its own correlation id on both its lines.
func (g generator) exchanges(k int64, t time.Time) []entry {
	r := rand.New(rand.NewPCG(uint64(g.seed), hashOf(g.pod, "exchange", k)))
	if r.IntN(exchangesEvery) != 0 || g.spec.repo.name == "" {
		return nil
	}
	pkg := g.spec.repo.pkg
	thread := fmt.Sprintf("http-nio-8080-exec-%d", 1+r.IntN(10))
	trace := fmt.Sprintf("%016x%016x", r.Uint64(), r.Uint64())
	corr := func() string { return fmt.Sprintf("%016x", r.Uint64()) }
	logger := "org.zalando.logbook.Logbook"
	path := "/v1/" + noun(g.spec.repo.name) + "s"
	id := fmt.Sprintf("%s_%05x", keyPrefix(g.spec.repo.name), r.IntN(1<<20))
	amount := fmt.Sprintf("%d.%02d", 5+r.IntN(500), r.IntN(100))

	var out []entry
	at := time.Duration(0) // offset from the start of the request
	line := func(level, msg string, h httpFields) {
		out = append(out, entry{at: time.Time{}.Add(at), level: level, logger: logger, thread: thread, trace: trace, message: msg, http: &h})
	}
	call := func(method, url, body string, status, took int, replyBody string) {
		c := corr()
		at += time.Duration(1+r.IntN(3)) * time.Millisecond
		line("INFO", "Outgoing Request: "+method+" "+url, httpFields{Type: "request", Origin: "local", Correlation: c, Method: method, URI: url, Body: raw(body)})
		at += time.Duration(took) * time.Millisecond
		if status == 0 { // timed out: the client logs no reply
			out = append(out, entry{
				at: time.Time{}.Add(at), level: "WARN", logger: pkg + ".client.DownstreamClient", thread: thread, trace: trace,
				message: fmt.Sprintf("call to %s timed out after %dms, no response", url, took),
			})
			return
		}
		level := "INFO"
		if status >= 500 {
			level = "WARN"
		}
		line(level, fmt.Sprintf("Incoming Response: %d", status), httpFields{Type: "response", Origin: "remote", Correlation: c, Status: status, Duration: took, Body: raw(replyBody)})
	}

	in := corr()
	line("INFO", "Incoming Request: POST "+path, httpFields{
		Type: "request", Origin: "remote", Correlation: in, Method: "POST", URI: path,
		Body: raw(fmt.Sprintf(`{"id":"%s","amount":{"value":%s,"currency":"EUR"},"customer":"customer%d@example.com"}`, id, amount, r.IntN(900))),
	})
	at += time.Duration(1+r.IntN(3)) * time.Millisecond
	out = append(out, entry{
		at: time.Time{}.Add(at), level: "DEBUG", logger: "org.hibernate.SQL", thread: thread, trace: trace,
		message: "select t0_.id,t0_.status,t0_.version from " + noun(g.spec.repo.name) + "s t0_ where t0_.id=?",
	})
	call("GET", "http://token-vault/v1/tokens/"+id, "", 200, 4+r.IntN(30), fmt.Sprintf(`{"token":"tok_%08x","expires":300}`, r.Uint32()))
	status, reply := 201, fmt.Sprintf(`{"id":"%s","status":"ACCEPTED"}`, id)
	switch r.IntN(10) {
	case 0: // the ledger fails
		took := 900 + r.IntN(400)
		call("POST", "http://ledger-writer/v1/entries", fmt.Sprintf(`{"ref":"%s","amount":%s,"currency":"EUR"}`, id, amount), 504, took, `{"error":"upstream timeout"}`)
		at += time.Millisecond
		out = append(out, entry{
			at: time.Time{}.Add(at), level: "ERROR", logger: pkg + ".service." + domainClass(g.spec.workload) + "Service", thread: thread, trace: trace,
			message: fmt.Sprintf("ledger write failed for %s: 504 from ledger-writer", id),
		})
		status, reply = 502, `{"error":"ledger unavailable","retryable":true}`
	case 1: // the ledger does not answer
		call("POST", "http://ledger-writer/v1/entries", fmt.Sprintf(`{"ref":"%s","amount":%s,"currency":"EUR"}`, id, amount), 0, 1000, "")
		status, reply = 504, `{"error":"ledger timeout"}`
	default:
		call("POST", "http://ledger-writer/v1/entries", fmt.Sprintf(`{"ref":"%s","amount":%s,"currency":"EUR"}`, id, amount), 201, 15+r.IntN(80), fmt.Sprintf(`{"entry":"le_%06x"}`, r.IntN(1<<24)))
		if r.IntN(2) == 0 {
			call("POST", "http://adyen-gateway/v1/authorisations", fmt.Sprintf(`{"reference":"%s","amount":{"value":%s,"currency":"EUR"}}`, id, amount), 200, 60+r.IntN(250), `{"resultCode":"Authorised"}`)
		}
	}
	at += time.Duration(1+r.IntN(3)) * time.Millisecond
	level := "INFO"
	if status >= 500 {
		level = "ERROR"
	}
	line(level, fmt.Sprintf("Outgoing Response: %d", status), httpFields{Type: "response", Origin: "local", Correlation: in, Status: status, Duration: int(at / time.Millisecond), Body: raw(reply)})
	// The reply to the caller is at t: every line before it.
	start := t.Add(-at)
	for i := range out {
		out[i].at = start.Add(out[i].at.Sub(time.Time{}))
	}
	return out
}

func raw(s string) []byte {
	if s == "" {
		return nil
	}
	return []byte(s)
}
