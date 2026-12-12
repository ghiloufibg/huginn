package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// exchangeEntry is a line of trace "4bf92f35" that a decoder recognized as
// the request or the reply of an exchange.
func exchangeEntry(ms int, lvl domain.Level, msg string, p domain.ExchangePart) domain.LogEntry {
	e := logEntry(-20, podB, lvl, "i.g.p.HttpLogger", msg)
	e.Time = e.Time.Add(time.Duration(ms) * time.Millisecond)
	e.TraceID = "4bf92f35"
	e.Exchange = &p
	return e
}

// requestBatch is one request to the payment service: a call to the vault
// that times out, a call to the rates that answers, a call to the ledger
// whose reply is not logged, and an error line.
func requestBatch() ports.LogBatch {
	in := func(role domain.ExchangeRole, key string) domain.ExchangePart {
		return domain.ExchangePart{Rule: "inbound", Role: role, Direction: domain.Inbound, Key: key}
	}
	out := func(role domain.ExchangeRole, key string) domain.ExchangePart {
		return domain.ExchangePart{Rule: "outbound", Role: role, Direction: domain.Outbound, Key: key}
	}
	req := in(domain.ExchangeRequest, "c1")
	req.Method, req.Target, req.Body = "POST", "/v1/payments", `{"orderId":"ord_8f91a2","amount":{"value":12.5,"currency":"EUR"}}`
	rep := in(domain.ExchangeResponse, "c1")
	rep.Status, rep.Duration, rep.Body = "502", "180", `{"error":"vault unavailable"}`
	vault := out(domain.ExchangeRequest, "c2")
	vault.Method, vault.Target, vault.Body = "POST", "http://vault/v1/tokens", `{"card":"4111********1111"}`
	vaultRep := out(domain.ExchangeResponse, "c2")
	vaultRep.Status, vaultRep.Duration = "504", "120"
	rates := out(domain.ExchangeRequest, "c3")
	rates.Method, rates.Target = "GET", "http://rates/v1/eur"
	ratesRep := out(domain.ExchangeResponse, "c3")
	ratesRep.Status, ratesRep.Body = "200", `{"rate":1.0841}`
	ledger := out(domain.ExchangeRequest, "c4")
	ledger.Method, ledger.Target = "POST", "http://ledger/v1/entries"
	errLine := logEntry(-20, podB, domain.LevelError, "i.g.p.PaymentService", "token creation failed: vault timed out")
	errLine.Time = errLine.Time.Add(135 * time.Millisecond)
	errLine.TraceID = "4bf92f35"
	other := logEntry(-19, podA, domain.LevelInfo, "i.g.p.PaymentController", "another request")
	other.TraceID = "0000aaaa"
	return ports.LogBatch{Entries: []domain.LogEntry{
		exchangeEntry(0, domain.LevelInfo, "incoming request", req),
		exchangeEntry(4, domain.LevelInfo, "outgoing request", rates),
		exchangeEntry(10, domain.LevelInfo, "outgoing request", vault),
		exchangeEntry(31, domain.LevelInfo, "incoming response", ratesRep),
		exchangeEntry(130, domain.LevelWarn, "incoming response", vaultRep),
		errLine,
		exchangeEntry(140, domain.LevelInfo, "outgoing request", ledger),
		exchangeEntry(180, domain.LevelError, "outgoing response", rep),
		other,
	}}
}

func TestRequestTreeShowsTheCallsOfTheRequest(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, requestBatch())
	render(m, 140, 24)
	press(m, "G") // the newest line: the reply of the request
	press(m, "k")
	press(m, "h")
	out := render(m, 140, 24)
	plain := ansi.Strip(out)
	for _, want := range []string{
		"REQUEST", "in POST /v1/payments", "502", "180 ms",
		"├─ out GET http://rates/v1/eur", "~27 ms", // measured between the lines: no duration logged
		"├─ out POST http://vault/v1/tokens", "504", "120 ms",
		"ERROR token creation failed",
		"├─ out POST http://ledger/v1/entries", "no reply",
		"└─ ← reply to the caller  502", `"error": "vault unavailable"`, // the JSON the caller got, at the end
		"1 failed", "1 without reply",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("request tree: missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "another request") {
		t.Fatal("a line of another trace is in the tree")
	}
	golden(t, "request_tree_140x24", out)

	// enter opens the request and its reply with their bodies.
	press(m, "j") // the rates call
	press(m, "j") // the vault call
	press(m, "enter")
	plain = ansi.Strip(render(m, 140, 24))
	for _, want := range []string{"→ request", `"card": "4111********1111"`, "← reply", "504  ·  120 ms logged", "no body logged"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("opened call: missing %q:\n%s", want, plain)
		}
	}
	golden(t, "request_tree_open_140x24", render(m, 140, 24))
	press(m, "enter")
	if strings.Contains(ansi.Strip(render(m, 140, 24)), "→ request") {
		t.Fatal("enter closes the call")
	}
	// enter on a line zooms on it.
	press(m, "j")
	press(m, "enter")
	if !strings.Contains(ansi.Strip(render(m, 140, 24)), "token creation failed: vault timed out") {
		t.Fatal("enter on a line opens it")
	}
	press(m, "esc")
	press(m, "esc")
	if _, ok := m.top().(*logsScreen); !ok {
		t.Fatalf("esc goes back to the logs, top %T", m.top())
	}
}

func TestRequestTreeDoesNotAttributeATraceReceivedTwice(t *testing.T) {
	m, l := openLogs(t)
	b := requestBatch()
	again := b.Entries[0]
	again.Time = again.Time.Add(150 * time.Millisecond)
	p := *again.Exchange
	p.Key = "c9"
	again.Exchange = &p
	n := len(b.Entries)
	b.Entries = append(b.Entries[:n-1:n-1], again, b.Entries[n-1]) // before the line of another trace
	feed(m, l, b)
	render(m, 140, 24)
	press(m, "G")
	press(m, "k")
	press(m, "h")
	plain := ansi.Strip(render(m, 140, 24))
	if !strings.Contains(plain, "received this trace 2 times") || !strings.Contains(plain, "├─ in POST /v1/payments") {
		t.Fatalf("two requests are listed side by side, the calls unattributed:\n%s", plain)
	}
}

func TestRequestTreeNeedsATraceAndOneService(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, paymentBatch())
	render(m, 140, 24)
	press(m, "G")
	press(m, "h")
	if m.flashText != "this line has no trace_id: map fields.trace_id in its format" {
		t.Fatalf("flash %q", m.flashText)
	}
	// A trace without exchange lines: the tree says how to describe them.
	e := logEntry(-1, podA, domain.LevelInfo, "x", "plain line")
	e.TraceID = "abc"
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{e}})
	render(m, 140, 24)
	press(m, "G")
	press(m, "h")
	if out := ansi.Strip(render(m, 140, 24)); !strings.Contains(out, "exchanges in the format") {
		t.Fatalf("empty tree:\n%s", out)
	}
}

// M25 H-8: a request whose lines are pushed out of the buffer by newer ones. The tree used to say "describe the
// lines of your HTTP filter in the format", which sent the user to the wrong place.
func TestRequestTreeSaysWhenItsLinesLeftTheBuffer(t *testing.T) {
	m, l := openLogs(t)
	l.buf = domain.NewLogBuffer(40) // small, so that 60 newer lines push the request out
	feed(m, l, requestBatch())
	render(m, 140, 24)
	press(m, "G")
	press(m, "k")
	press(m, "h")
	if plain := ansi.Strip(render(m, 140, 24)); !strings.Contains(plain, "in POST /v1/payments") {
		t.Fatalf("the tree should show the request first:\n%s", plain)
	}
	// Newer lines of another trace fill the whole buffer of the screen.
	var more []domain.LogEntry
	for i := range 60 {
		e := logEntry(-10, podA, domain.LevelInfo, "i.g.p.PaymentController", "newer "+strings.Repeat("x", i%3))
		e.TraceID = "0000aaaa"
		more = append(more, e)
	}
	feed(m, l, ports.LogBatch{Entries: more})
	plain := ansi.Strip(render(m, 140, 24))
	if !strings.Contains(plain, "left the buffer") || !strings.Contains(plain, "logs.buffer_lines") {
		t.Fatalf("the tree must say its lines left the buffer:\n%s", plain)
	}
	if strings.Contains(plain, "describe the lines of your HTTP filter") {
		t.Fatalf("it must not blame the format:\n%s", plain)
	}
}

// TestRequestTreeScrollsALongBody: the cursor walks the rows of an opened body, so a body taller than the screen
// is read to its end; enter on a body row zooms the line it was read from (D-095).
func TestRequestTreeScrollsALongBody(t *testing.T) {
	m, l := openLogs(t)
	b := requestBatch()
	var long strings.Builder
	long.WriteString(`{"items":[`)
	for i := range 60 {
		if i > 0 {
			long.WriteString(",")
		}
		fmt.Fprintf(&long, `{"n":%d}`, i)
	}
	long.WriteString(`],"last":"the end"}`)
	for i := range b.Entries {
		if e := &b.Entries[i]; e.Exchange != nil && strings.Contains(e.Exchange.Body, "4111") { // the vault call's request
			p := *e.Exchange
			p.Body = long.String()
			e.Exchange = &p
		}
	}
	feed(m, l, b)
	render(m, 140, 24)
	cursorOnTrace(t, l, "4bf92f35")
	press(m, "h")
	render(m, 140, 24)
	press(m, "j", "j", "enter") // open the vault call
	if out := ansi.Strip(render(m, 140, 24)); strings.Contains(out, `"last": "the end"`) {
		t.Fatalf("the end of the body fits the screen, the test proves nothing:\n%s", out)
	}
	for range 200 {
		press(m, "j")
		if strings.Contains(ansi.Strip(render(m, 140, 24)), `"last": "the end"`) {
			break
		}
	}
	out := ansi.Strip(render(m, 140, 24))
	if !strings.Contains(out, `"last": "the end"`) {
		t.Fatalf("the end of a long body is out of reach:\n%s", out)
	}
	press(m, "enter")
	z, ok := m.top().(*zoomScreen)
	if !ok {
		t.Fatalf("enter on a body row: top %T, want the zoom of its line", m.top())
	}
	if e, _ := z.entry(); e == nil || e.Exchange == nil || e.Exchange.Role != domain.ExchangeRequest {
		t.Fatalf("zoomed on %+v, want the request line", e)
	}
}

// TestRequestTreeReplyToTheCallerZooms: the JSON reply sent to the caller is drawn at the end of the tree, and
// enter on it zooms the reply's line.
func TestRequestTreeReplyToTheCallerZooms(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, requestBatch())
	render(m, 140, 24)
	cursorOnTrace(t, l, "4bf92f35")
	press(m, "h")
	render(m, 140, 24)
	press(m, "G", "enter")
	z, ok := m.top().(*zoomScreen)
	if !ok {
		t.Fatalf("top %T, want the zoom of the reply", m.top())
	}
	if e, _ := z.entry(); e == nil || e.Message != "outgoing response" {
		t.Fatalf("zoomed on %+v", e)
	}
	press(m, "esc", "g", "enter") // open the request: its reply's body is not drawn twice
	if out := ansi.Strip(render(m, 140, 24)); !strings.Contains(out, "body at the end of the tree") {
		t.Fatalf("the opened request repeats the reply's body:\n%s", out)
	}
}

// D-095: one line per call logging both bodies (request_body, response_body): the tree shows each body on its side,
// the reply's at the end, and O on the line opens both, named.
func TestOneLineCallWithBothBodies(t *testing.T) {
	p := domain.ExchangePart{
		Rule: "end", Role: domain.ExchangeComplete, Direction: domain.Inbound,
		Method: "POST", Target: "/v1/files", Status: "201", Duration: "40",
		RequestBody: `{"name":"a.pdf"}`, Body: `{"id":"f1"}`,
	}
	m, l := openLogs(t)
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{exchangeEntry(40, domain.LevelInfo, "request end", p)}})
	render(m, 140, 24)
	cursorOnTrace(t, l, "4bf92f35")
	press(m, "O")
	plain := ansi.Strip(render(m, 140, 30))
	for _, want := range []string{"↳ json · request body", `"name": "a.pdf"`, "↳ json · reply body", `"id": "f1"`} {
		if !strings.Contains(plain, want) {
			t.Fatalf("O: missing %q:\n%s", want, plain)
		}
	}
	press(m, "O", "h")
	render(m, 140, 24)
	press(m, "enter") // open the call
	plain = ansi.Strip(render(m, 140, 24))
	for _, want := range []string{"→ request", `"name": "a.pdf"`, "body at the end of the tree", "← reply to the caller  201", `"id": "f1"`} {
		if !strings.Contains(plain, want) {
			t.Fatalf("tree: missing %q:\n%s", want, plain)
		}
	}
}
