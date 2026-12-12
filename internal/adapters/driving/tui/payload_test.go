package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

func TestFindPayloads(t *testing.T) {
	for _, tc := range []struct {
		msg  string
		want []string // kind: text
	}{
		{`request failed body={"orderId":"ord_1","items":[{"qty":2}]} status=500`, []string{`json: {"orderId":"ord_1","items":[{"qty":2}]}`}},
		{`batch [{"id":1},{"id":2}] stored`, []string{`json: [{"id":1},{"id":2}]`}},
		{`sent "{\"event\":\"created\",\"id\":42}" to the topic`, []string{`json: {"event":"created","id":42}`}},
		// A select list with commas, a period or a function is a query without a where.
		{`select a.id, b.name from accounts a, banks b`, []string{`sql: select a.id, b.name from accounts a, banks b`}},
		{`select count(*) from audit_log`, []string{`sql: select count(*) from audit_log`}},
		{`select u.id from users u where u.email=?`, []string{`sql: select u.id from users u where u.email=?`}},
		{`statement [SELECT count(*) FROM t WHERE (a = 1)]; took 3ms`, []string{`sql: SELECT count(*) FROM t WHERE (a = 1)`}},
		{`query: delete from sessions where expires_at < now(); deleted 3`, []string{`sql: delete from sessions where expires_at < now()`}},
		{`slow select x.id from orders x where x.total > 10 payload={"a":1}`, []string{`sql: select x.id from orders x where x.total > 10`, `json: {"a":1}`}},
		// Not payloads.
		{`cannot select a node from the pool`, nil},
		// M25 J-6: prose that ends with a period or has a comma after "from" is not a query.
		{`cannot select node from pool, please retry.`, nil},
		{`select the best option from the menu, then update the settings.`, nil},
		{`select a node from the pool. Retry later, please.`, nil},
		{`[exec-1] started [1, 2] {}`, nil},
		{`map {a=1, b=2} and {"broken": }`, nil},
		{"colored \x1b[31m{\"a\":1}\x1b[0m", []string{`json: {"a":1}`}},
	} {
		var got []string
		for _, p := range findPayloads(tc.msg) {
			got = append(got, p.kind.String()+": "+p.text)
		}
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("findPayloads(%q)\n got  %q\n want %q", tc.msg, got, tc.want)
		}
	}
}

func TestFormatSQL(t *testing.T) {
	stmt := `select u.id,u.email,count(o.id) from users u left outer join orders o on o.user_id=u.id ` +
		`where u.status in ('A','it''s') and u.created between ? and ? and u.id not in (select user_id from bans where kind=:kind) ` +
		`group by u.id,u.email order by 3 desc limit 10`
	got := strings.Join(formatSQL(stmt, payloadInks{}), "\n")
	want := `select u.id, u.email, count(o.id)
from users u
left outer join orders o
  on o.user_id = u.id
where u.status in ('A', 'it''s')
  and u.created between ? and ?
  and u.id not in (
    select user_id
    from bans
    where kind = :kind)
group by u.id, u.email
order by 3 desc
limit 10`
	if got != want {
		t.Errorf("formatSQL:\n%s\nwant:\n%s", got, want)
	}
	insert := strings.Join(formatSQL(`insert into audit (id, kind) values (?, ?) on conflict (id) do update set kind = excluded.kind`, payloadInks{}), "\n")
	if want := "insert into audit (id, kind)\nvalues (?, ?)\non conflict (id) do update\nset kind = excluded.kind"; insert != want {
		t.Errorf("formatSQL insert:\n%s\nwant:\n%s", insert, want)
	}
}

func TestPrettyJSONIsIndentedAndColored(t *testing.T) {
	k := payloadInks{key: ink{"<k>", "</k>"}, str: ink{"<s>", "</s>"}, num: ink{"<n>", "</n>"}, lit: ink{"<l>", "</l>"}}
	got := payload{kind: payloadJSON, text: `{"a":"x","b":[1,true,null]}`}.prettyLines(k)
	want := []string{
		"{",
		`  <k>"a"</k>: <s>"x"</s>,`,
		`  <k>"b"</k>: [`,
		"    <n>1</n>,",
		"    <l>true</l>,",
		"    <l>null</l>",
		"  ]",
		"}",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("pretty JSON:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// payloadEntry is a line logging a request body, the newest of the view.
func payloadEntry() domain.LogEntry {
	e := logEntry(-10, podB, domain.LevelInfo, "i.g.p.RequestLogger", `request body {"orderId":"ord_8f91a2","amount":{"value":12.5,"currency":"EUR"},"express":false}`)
	return e
}

func TestPayloadOpensUnderTheLine(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{payloadEntry()}})
	out := render(m, 140, 24)
	if !strings.Contains(out, "O json") {
		t.Fatalf("the key bar offers to open the JSON:\n%s", out)
	}
	press(m, "O")
	out = render(m, 140, 24)
	for _, want := range []string{"↳ json · 8 lines", `"currency": "EUR"`, `"express": false`} {
		if !strings.Contains(ansi.Strip(out), want) {
			t.Fatalf("opened payload: missing %q:\n%s", want, out)
		}
	}
	golden(t, "logs_payload_140x24", out)
	// The cursor bar is on the line, not on its payload, which keeps its
	// colors.
	sel := newInk(m.opts.Theme.Selected).pre
	if sel == "" {
		t.Fatal("the test theme draws the cursor bar with colors")
	}
	for _, row := range strings.Split(m.View().Content, "\n") {
		plain := ansi.Strip(row)
		switch {
		case strings.Contains(plain, "request body {"):
			if !strings.Contains(row, sel) {
				t.Errorf("the cursor line is not highlighted: %q", row)
			}
		case strings.Contains(plain, `"currency": "EUR"`):
			if strings.Contains(row, sel) {
				t.Errorf("a payload row has the cursor bar: %q", row)
			}
		}
	}
	press(m, "O")
	if strings.Contains(render(m, 140, 24), `"currency": "EUR"`) {
		t.Fatal("O closes the payload")
	}
	press(m, "k") // a line without a payload
	press(m, "O")
	if m.flashText != "no JSON or SQL in this line" {
		t.Fatalf("flash %q", m.flashText)
	}
}

func TestZoomShowsThePayload(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{payloadEntry()}})
	render(m, 140, 30)
	press(m, "enter")
	out := render(m, 140, 30)
	if !strings.Contains(out, "JSON   pretty printed from the message") || !strings.Contains(out, `"value": 12.5,`) {
		t.Fatalf("zoom shows the JSON:\n%s", out)
	}
	golden(t, "zoom_payload_140x30", out)
}

func TestFindPayloadsIsBounded(t *testing.T) {
	// Many brackets, none JSON: the search gives up instead of decoding
	// from each of them.
	msg := strings.Repeat("[x] {y} ", 10000)
	if ps := findPayloads(msg); len(ps) != 0 {
		t.Fatalf("payloads %v", ps)
	}
}

// TestPayloadsOnlyChangeWhitespace is the guarantee the view gives: a
// payload is shown as logged, laid out again. Remove the whitespace from
// the pretty text and from the payload, and they are the same.
func TestPayloadsOnlyChangeWhitespace(t *testing.T) {
	squeeze := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
				return -1
			}
			return r
		}, s)
	}
	for _, msg := range []string{
		`select u1_0.id,u1_0.email from users u1_0 where u1_0.email=?`,
		`Hibernate: insert into orders (customer_id,total,id) values (?,?,?)`,
		"\n    select\n        o1_0.id,\n        o1_0.total \n    from\n        orders o1_0 \n    where\n        o1_0.customer_id=?",
		`select user0_.id as id1_0_, user0_.email as email2_0_ from users user0_ where user0_.id=?`,
		`update orders set status=?,version=? where id=? and version=?`,
		`/* <criteria> */ select o1_0.id from orders o1_0 where o1_0.id=?`,
		`/* insert for com.acme.Order */insert into orders (id,total) values (?,?)`,
		"select o.id -- from the read replica, and more\nfrom orders o where o.id=?",
		`select o.id from orders o where o.note = 'a  b -- not a comment' and o.x='it''s' and o.y = "Weird ""Name"""`,
		`select count(*) from (select distinct c.id from customers c left outer join orders o on o.cid=c.id and o.total>10.5 where c.region in ('EU','US') group by c.id having count(o.id)>2) x`,
		`with recent as (select * from events where at > now() - interval '1 day') select kind, count(*) from recent group by kind order by 2 desc limit 5`,
		`delete from sessions where expires_at < $1 returning id`,
		`After request [POST /v1/payments, payload={"orderId":"o1","amount":12.50,"big":12345678901234567890,"t":"a \"q\" \\ é"}]`,
		`sent "{\"event\":\"created\",\"ids\":[1,2.0,-3e5],\"ok\":true,\"none\":null}"`,
	} {
		ps := findPayloads(msg)
		if len(ps) == 0 {
			t.Errorf("no payload in %q", msg)
		}
		for _, p := range ps {
			pretty := ansi.Strip(strings.Join(p.prettyLines(payloadInks{key: ink{"\x1b[1m", "\x1b[m"}}), "\n"))
			if squeeze(pretty) != squeeze(p.text) {
				t.Errorf("%s changed more than whitespace:\n in  %s\n out %s", p.kind, squeeze(p.text), squeeze(pretty))
			}
		}
	}
	// And the statement found is the whole statement, its comment included.
	ps := findPayloads(`/* insert for com.acme.Order */insert into orders (id,total) values (?,?)`)
	if len(ps) != 1 || !strings.HasPrefix(ps[0].text, "/* insert for com.acme.Order */") {
		t.Errorf("the leading comment is part of the statement: %v", ps)
	}
	if got := strings.Join(formatSQL("select o.id -- from the replica, and more\nfrom orders o", payloadInks{}), "\n"); got != "select o.id -- from the replica, and more\nfrom orders o" {
		t.Errorf("a line comment is kept as written:\n%s", got)
	}
}

// FuzzPayloads finds and lays out the payloads of any message: no panic, a
// payload taken from the message (or the JSON a string of it holds), and a
// layout that changes only whitespace (the guarantee of D-089).
func FuzzPayloads(f *testing.F) {
	for _, s := range []string{
		`request body {"a":[1,{"b":"x"}],"c":null}`,
		`select a.id from t a where a.x in (?, 'it''s') -- c`,
		`/* c */ insert into t (a) values (?) on conflict (a) do nothing`,
		`sent "{\"k\":\"v\\\"q\"}"`, `with r as (select 1) select * from r`,
		`[x] {y} select`, `select from where`, "{\"a\":\"\x1b[31m\"}", `{"a":1e999}`, `{"a":"\ud800"}`,
	} {
		f.Add(s)
	}
	squeeze := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
				return -1
			}
			return r
		}, s)
	}
	inks := payloadInks{key: ink{"\x1b[1m", "\x1b[m"}, kw: ink{"\x1b[2m", "\x1b[m"}}
	f.Fuzz(func(t *testing.T, msg string) {
		for _, p := range findPayloads(msg) {
			if p.kind == payloadSQL && !strings.Contains(msg, p.text) {
				t.Fatalf("SQL %q is not in the message %q", p.text, msg)
			}
			lines := p.prettyLines(inks)
			if len(lines) == 0 {
				t.Fatalf("no line for %s %q", p.kind, p.text)
			}
			pretty := stripEscapes(strings.Join(lines, "\n"))
			if squeeze(pretty) != squeeze(p.text) {
				t.Fatalf("%s changed more than whitespace:\n in  %q\n out %q", p.kind, p.text, pretty)
			}
		}
	})
}

// FuzzFindSQLMatchesTheRegex: the start of a statement that skips most messages before
// the regex finds exactly what the regex alone finds.
func FuzzFindSQLMatchesTheRegex(f *testing.F) {
	for _, s := range []string{"select a from t", "reselect x from y", "ſelect a from t", "x ſ y select a from t", "WITH r AS (", "upDATE t SET a=1", "nothing here", "_select a from b", "1select a from b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, msg string) {
		want, got := sqlStart.FindStringIndex(msg), sqlStartIndex(msg)
		if !slices.Equal(want, got) {
			t.Fatalf("%q: regex %v, sqlStartIndex %v", msg, want, got)
		}
	})
}

// M25 F-6: a Logbook line carries its body in a field, not in its message. The exchange the rules recognized holds
// it, and O reads it from there.
func TestPayloadOfAnExchangeBodyIsOfferedAndOpened(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, requestBatch())
	render(m, 140, 24)
	press(m, "g")
	for range 40 { // to the request line: its message is "incoming request", its body is JSON
		if e, ok := l.entryAt(l.displayCursor()); ok && e.Message == "incoming request" {
			break
		}
		press(m, "j")
	}
	if got := l.cursorPayload(); got != "json" {
		t.Fatalf("the key bar offers O json on a line whose exchange has a JSON body, got %q", got)
	}
	press(m, "O")
	plain := ansi.Strip(render(m, 140, 40))
	for _, want := range []string{"↳ json · body", `"orderId": "ord_8f91a2"`, `"currency": "EUR"`} {
		if !strings.Contains(plain, want) {
			t.Fatalf("O opens the body of the exchange: missing %q:\n%s", want, plain)
		}
	}
	press(m, "R")
	press(m, "enter")
	zoom := ansi.Strip(render(m, 140, 40))
	if !strings.Contains(zoom, "JSON") || !strings.Contains(zoom, "pretty printed from the body of the exchange") {
		t.Fatalf("the zoom has a JSON section that says where it comes from:\n%s", zoom)
	}
}

func TestPayloadOfABodyAlreadyInTheMessageIsOfferedOnce(t *testing.T) {
	body := `{"a":1,"b":[{"c":2}]}`
	e := logEntry(-5, podA, domain.LevelInfo, "i.g.Http", "request body="+body)
	e.Exchange = &domain.ExchangePart{Body: body}
	if got := entryPayloads(&e); len(got) != 1 || got[0].fromBody {
		t.Fatalf("the same JSON in the message and in the body is one payload from the message, got %+v", got)
	}
	e.Message = "request done"
	if got := entryPayloads(&e); len(got) != 1 || !got[0].fromBody || got[0].text != body {
		t.Fatalf("a body only in the exchange is a payload from the body, got %+v", got)
	}
	e.Exchange.Body = "plain text, not JSON"
	if got := entryPayloads(&e); len(got) != 0 {
		t.Fatalf("a body that is not a payload offers nothing, got %+v", got)
	}
}

// D-095: a body logged in a field of its own (a request body beside the reply's) is pretty printed in the zoom,
// whatever the field's name, and a field that only starts like JSON is not.
func TestZoomPrettyPrintsAJSONField(t *testing.T) {
	e := payloadEntry()
	e.Message = "request handled"
	e.Fields = map[string]string{"request_body": `{"orderId":"ord_1","lines":[{"sku":"A1"}]}`, "note": "[exec-1] not json"}
	m, l := openLogs(t)
	feed(m, l, ports.LogBatch{Entries: []domain.LogEntry{e}})
	render(m, 140, 40)
	press(m, "enter")
	out := ansi.Strip(render(m, 140, 40))
	for _, want := range []string{"pretty printed from the field request_body", `"orderId": "ord_1",`, `"sku": "A1"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("zoom: missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "from the field note") {
		t.Fatalf("a field that is not JSON is offered:\n%s", out)
	}
}
