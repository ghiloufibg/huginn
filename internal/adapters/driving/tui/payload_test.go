package tui

import (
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
		{`select u.id from users u where u.email=?`, []string{`sql: select u.id from users u where u.email=?`}},
		{`statement [SELECT count(*) FROM t WHERE (a = 1)]; took 3ms`, []string{`sql: SELECT count(*) FROM t WHERE (a = 1)`}},
		{`query: delete from sessions where expires_at < now(); deleted 3`, []string{`sql: delete from sessions where expires_at < now()`}},
		{`slow select x.id from orders x where x.total > 10 payload={"a":1}`, []string{`sql: select x.id from orders x where x.total > 10`, `json: {"a":1}`}},
		// Not payloads.
		{`cannot select a node from the pool`, nil},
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
