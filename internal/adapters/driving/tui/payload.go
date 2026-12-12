package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// A payload is a JSON document or an SQL statement found in the message of
// a log line (D-089): a request body, a serialized event, a query logged by
// an ORM. The logs view opens it under its line, the zoom always shows it,
// both pretty printed and colored. Only the language is known here (JSON,
// SQL keywords), nothing of the applications.
type payload struct {
	kind payloadKind
	// text is the payload as found; for JSON escaped in a string
	// ({\"a\":1}), unescaped.
	text string
	// fromBody: found in the body field of the line's exchange (the field an exchanges rule maps as body), not in
	// its message. A Logbook line carries its body there (M25 F-6).
	fromBody bool
	// body says which body of the exchange it is when fromBody: "body", "request body" or "reply body".
	body string
	// field names the field of the line the payload is the whole value of (a request body logged in a field of
	// its own, apart from the reply's), empty when it was found in the message or the exchange's body (D-095).
	field string
}

type payloadKind int

const (
	payloadJSON payloadKind = iota
	payloadSQL
)

func (k payloadKind) String() string {
	if k == payloadSQL {
		return "sql"
	}
	return "json"
}

const (
	// payloadMaxScan bounds the message searched: a megabyte line is
	// searched in its first part only.
	payloadMaxScan = 256 << 10
	// payloadMaxTries bounds the brackets tried as the start of a JSON
	// document in one message.
	payloadMaxTries = 16
	// payloadMax is the most payloads kept from one message.
	payloadMax = 4
)

// findPayloads returns the JSON documents and the SQL statement of msg, in
// their order in the message.
// stripEscapes removes the terminal escape sequences of s (colors a logger
// wrote) and keeps every other byte, invalid UTF-8 included: a payload is
// shown as logged.
func stripEscapes(s string) string {
	if strings.IndexByte(s, 0x1b) < 0 {
		return s
	}
	s = safeText(s) // only color sequences are left
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && s[j] != 'm' {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func findPayloads(msg string) []payload {
	msg = stripEscapes(msg)
	if len(msg) > payloadMaxScan {
		msg = msg[:payloadMaxScan]
	}
	var out []payload
	tries := 0
	sqlAt, sqlEnd := findSQL(msg)
	for i := 0; i < len(msg) && len(out) < payloadMax && tries < payloadMaxTries; i++ {
		if sqlAt >= 0 && i == sqlAt {
			out = append(out, payload{kind: payloadSQL, text: msg[sqlAt:sqlEnd]})
			i = sqlEnd - 1
			continue
		}
		if msg[i] != '{' && msg[i] != '[' {
			continue
		}
		tries++
		if text, n, ok := jsonAt(msg[i:]); ok {
			out = append(out, payload{kind: payloadJSON, text: text})
			i += n - 1
		}
	}
	return out
}

// jsonAt decodes the JSON document at the start of s, plain or escaped in
// a string; it returns the document, the bytes of s it takes, and whether
// it is a payload worth opening: an object with a field, or an array of
// objects or arrays ("[exec-1]" and "[1, 2]" are not).
func jsonAt(s string) (string, int, bool) {
	if n, ok := decodeJSON(s); ok {
		return s[:n], n, true
	}
	if !strings.HasPrefix(s, `{\"`) && !strings.HasPrefix(s, `[{\"`) {
		return "", 0, false
	}
	plain, orig := unescapeJSON(s)
	if n, ok := decodeJSON(plain); ok {
		return plain[:n], orig[n-1] + 1, true
	}
	return "", 0, false
}

func decodeJSON(s string) (int, bool) {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return 0, false
	}
	switch v := v.(type) {
	case map[string]any:
		return int(dec.InputOffset()), len(v) > 0
	case []any:
		for _, e := range v {
			switch e.(type) {
			case map[string]any, []any:
				return int(dec.InputOffset()), true
			}
		}
	}
	return 0, false
}

// unescapeJSON undoes one level of string escaping (\" and \\), and gives
// for each byte of the result the index of its last byte in s.
func unescapeJSON(s string) (string, []int) {
	var b strings.Builder
	orig := make([]int, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
			i++
		}
		b.WriteByte(s[i])
		orig = append(orig, i)
	}
	return b.String(), orig
}

// sqlStart finds where a statement may start; sqlLike then checks the
// statement has the shape of SQL, so that prose ("cannot select a node
// from the pool") is left alone.
var (
	sqlStart  = regexp.MustCompile(`(?i)\b(?:select\s+(?:distinct\s+)?\S[\s\S]*?\bfrom\s+\S|insert\s+into\s+\S|update\s+\S+\s+set\s|delete\s+from\s+\S|with\s+(?:recursive\s+)?\w+\s+as\s*\()`)
	sqlClause = regexp.MustCompile(`(?i)\b(?:where|join|group\s+by|order\s+by|having|limit|values|set|returning|union|on\s+conflict)\b`)
)

// sqlWordAt is where the first word a statement starts with (select,
// insert, update, delete, with) is, in any case, at a word boundary; -1
// without one. No match of sqlStart starts before it: the regex runs from
// there, and not at all on most messages (it is most of the search's cost).
func sqlWordAt(msg string) int {
	for i := 0; i+4 <= len(msg); i++ {
		c := msg[i] | 0x20
		if c != 's' && c != 'i' && c != 'u' && c != 'd' && c != 'w' {
			continue
		}
		if i > 0 && isASCIIWord(msg[i-1]) {
			continue
		}
		for _, w := range [...]string{"select", "insert", "update", "delete", "with"} {
			if len(msg)-i >= len(w) && asciiFoldEqual(msg[i:i+len(w)], w) {
				return i
			}
		}
	}
	return -1
}

// isASCIIWord is a word character for the \b of Go's regexp: an ASCII letter, digit or _.
func isASCIIWord(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func firstNonASCII(s string) int {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return i
		}
	}
	return -1
}

// asciiFoldEqual compares s with the lower-case ASCII word w, ignoring case.
func asciiFoldEqual(s, w string) bool {
	for i := range len(w) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != w[i] {
			return false
		}
	}
	return true
}

// sqlStartIndex is sqlStart.FindStringIndex(msg), the regex run from the
// first word it can match at.
func sqlStartIndex(msg string) []int {
	from := sqlWordAt(msg)
	// (?i) folds some non-ASCII letters to ASCII ones (ſ to s, K to k): with
	// one before the word found, or without a word, the regex reads it all.
	if na := firstNonASCII(msg); na >= 0 && (from < 0 || na < from) {
		from = 0
	}
	if from < 0 {
		return nil
	}
	loc := sqlStart.FindStringIndex(msg[from:])
	if loc == nil {
		return nil
	}
	return []int{loc[0] + from, loc[1] + from}
}

// findSQL returns the bounds of the SQL statement of msg, or -1. The
// statement ends at a ';', at the bracket or quote closing the one it
// started in ("statement [select …]"), or at the end of the message.
func findSQL(msg string) (int, int) {
	loc := sqlStartIndex(msg)
	if loc == nil {
		return -1, -1
	}
	start, end := loc[0], len(msg)
	before := strings.TrimRightFunc(msg[:start], unicode.IsSpace)
	// A comment just before the statement is part of it: Hibernate writes
	// one with use_sql_comments (/* insert for … */insert into …).
	for strings.HasSuffix(before, "*/") {
		open := strings.LastIndex(before, "/*")
		if open < 0 {
			break
		}
		start = open
		before = strings.TrimRightFunc(msg[:start], unicode.IsSpace)
	}
	closer := byte(0)
	if before != "" {
		switch before[len(before)-1] {
		case '[':
			closer = ']'
		case '(':
			closer = ')'
		case '"', '\'', '`':
			closer = before[len(before)-1]
		}
	}
	depth, quote := 0, byte(0)
	for i := start; i < len(msg); i++ {
		c := msg[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case strings.HasPrefix(msg[i:], "/*"): // nothing in a comment ends the statement
			if j := strings.Index(msg[i+2:], "*/"); j >= 0 {
				i += j + 3
			} else {
				i = len(msg)
			}
		case strings.HasPrefix(msg[i:], "--"):
			if j := strings.IndexByte(msg[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(msg)
			}
		case c == '\'' && closer != '\'':
			quote = c
		case c == ';' && depth == 0:
			end = i
		case c == '{':
			// JSON after the statement (a parameter map): its own payload.
			// The word that introduces it (params=) goes with it.
			end = strings.LastIndexAny(msg[:i], " \t") + 1
			end = max(end, start)
		case c == closer && depth == 0:
			end = i
		case c == '(' || c == '[':
			depth++
		case (c == ')' || c == ']') && depth > 0:
			depth--
		}
		if end != len(msg) {
			break
		}
	}
	end = start + len(strings.TrimRightFunc(msg[start:end], unicode.IsSpace))
	stmt := msg[start:end]
	if !sqlLike(stmt) {
		return -1, -1
	}
	return start, end
}

func sqlLike(stmt string) bool {
	if len(stmt) < 16 {
		return false
	}
	head := strings.ToLower(strings.Fields(stmt)[0])
	clauses := len(sqlClause.FindAllStringIndex(stmt, 3))
	switch head {
	case "insert", "update", "delete", "with":
		return true // their start is already specific
	}
	// select … from: also a where, a join…, or the punctuation of a query. A comma or a period
	// anywhere in the statement is not that: prose ends with a period and has commas ("cannot
	// select node from pool, please retry."), and M25 found it taken for SQL. Only the select
	// list (between select and from) can carry them; the rest counts for = and ?.
	list := stmt
	if i := sqlFromWord.FindStringIndex(stmt); i != nil {
		list = stmt[:i[0]]
	}
	return clauses > 0 || strings.ContainsAny(list, "*,.(") || strings.ContainsAny(stmt, "=?")
}

var sqlFromWord = regexp.MustCompile(`(?i)\sfrom\s`)

// prettyLines returns the payload pretty printed, one string per line,
// colored by the inks of k.
func (p payload) prettyLines(k payloadInks) []string {
	if p.kind == payloadSQL {
		return formatSQL(p.text, k)
	}
	var b bytes.Buffer
	if err := json.Indent(&b, []byte(p.text), "", "  "); err != nil {
		return []string{p.text}
	}
	lines := strings.Split(b.String(), "\n")
	for i, l := range lines {
		lines[i] = colorJSONLine(safeText(l), k)
	}
	return lines
}

// payloadInks are the colors of a payload: JSON keys, SQL keywords, strings,
// numbers and placeholders, literals (true, null), punctuation.
type payloadInks struct{ key, kw, str, num, lit, punct ink }

// colorJSONLine colors one line of indented JSON.
func colorJSONLine(l string, k payloadInks) string {
	var b strings.Builder
	for i := 0; i < len(l); {
		c := l[i]
		switch {
		case c == '"':
			j := i + 1
			for j < len(l) && l[j] != '"' {
				if l[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(l))
			ink := k.str
			if rest := strings.TrimLeft(l[j:], " "); strings.HasPrefix(rest, ":") {
				ink = k.key
			}
			b.WriteString(ink.paint(l[i:j]))
			i = j
		case c == '-' || c >= '0' && c <= '9':
			j := i + 1
			for j < len(l) && strings.IndexByte("0123456789.eE+-", l[j]) >= 0 {
				j++
			}
			b.WriteString(k.num.paint(l[i:j]))
			i = j
		case c >= 'a' && c <= 'z':
			j := i + 1
			for j < len(l) && l[j] >= 'a' && l[j] <= 'z' {
				j++
			}
			b.WriteString(k.lit.paint(l[i:j]))
			i = j
		case strings.IndexByte("{}[],:", c) >= 0:
			b.WriteString(k.punct.paint(l[i : i+1]))
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// sqlToken is a word, a quoted string or identifier, a number, a
// placeholder or one punctuation character; spaces are dropped and laid
// out again.
type sqlToken struct {
	text string
	kind byte // 'w' word, 's' string, 'q' quoted identifier, 'n' number, 'p' punctuation, 'c' comment
	// glued is a token written right after the one before, without a
	// space: count(*) stays so, values (…) too.
	glued bool
}

func tokenizeSQL(s string) []sqlToken {
	var out []sqlToken
	for i := 0; i < len(s); {
		c := s[i]
		glued := i > 0 && s[i-1] != ' ' && s[i-1] != '\t' && s[i-1] != '\n' && s[i-1] != '\r'
		n := len(out)
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case strings.HasPrefix(s[i:], "/*"): // a comment is kept as written
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				j = len(s)
			} else {
				j += i + 4
			}
			out = append(out, sqlToken{text: s[i:j], kind: 'c'})
			i = j
		case strings.HasPrefix(s[i:], "--"): // up to the end of its line
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				j = len(s)
			} else {
				j += i
			}
			out = append(out, sqlToken{text: strings.TrimRight(s[i:j], " \t\r"), kind: 'c'})
			i = j
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(s) {
				if s[j] == c {
					if j+1 < len(s) && s[j+1] == c { // '' inside a string
						j += 2
						continue
					}
					break
				}
				j++
			}
			j = min(j+1, len(s))
			kind := byte('q')
			if c == '\'' {
				kind = 's'
			}
			out = append(out, sqlToken{text: s[i:j], kind: kind})
			i = j
		case c >= '0' && c <= '9':
			j := i + 1
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
				j++
			}
			out = append(out, sqlToken{text: s[i:j], kind: 'n'})
			i = j
		case c == '_' || c == '$' || c == '@' || c == ':' && i+1 < len(s) && isWordByte(s[i+1]) || isWordByte(c):
			j := i + 1
			for j < len(s) && (isWordByte(s[j]) || s[j] == '.' || s[j] == '$') {
				j++
			}
			out = append(out, sqlToken{text: s[i:j], kind: 'w'})
			i = j
		default:
			out = append(out, sqlToken{text: s[i : i+1], kind: 'p'})
			i++
		}
		if len(out) > n {
			out[n].glued = glued
		}
	}
	return out
}

func isWordByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

// sqlKeywords are colored; sqlBreaks start a new line, sqlConditions a new
// line indented under their clause.
var (
	sqlKeywords = wordSet(`select distinct from where and or not in is null like ilike between exists as on join inner left right
		full outer cross group by order having limit offset fetch first next rows only union all intersect except insert into
		values update set delete returning with recursive case when then else end asc desc conflict do nothing for share
		lock nowait skip locked count sum avg min max coalesce cast true false default lateral using natural window over
		partition`)
	sqlBreaks     = wordSet("select from where group order having limit offset fetch union intersect except values set returning join inner left right full cross on")
	sqlConditions = wordSet("and or")
)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// formatSQL lays a statement out one clause a line, subqueries indented,
// conditions under their clause; the words keep their case.
func formatSQL(stmt string, k payloadInks) []string {
	toks := tokenizeSQL(safeText(stmt))
	var lines []string
	var cur strings.Builder
	depth := 0
	indent := func(extra int) string { return strings.Repeat("  ", depth*2+extra) }
	newLine := func(extra int) {
		if strings.TrimSpace(ansi.Strip(cur.String())) != "" {
			lines = append(lines, cur.String())
		}
		cur.Reset()
		cur.WriteString(indent(extra))
	}
	lower := func(i int) string {
		if i < len(toks) && toks[i].kind == 'w' {
			return strings.ToLower(toks[i].text)
		}
		return ""
	}
	space := false // a space goes before the next token
	for i, t := range toks {
		w := lower(i)
		switch {
		case i > 0 && breaksLine(w, lower(i-1), lower(i+1)):
			newLine(0)
			if w == "on" && lower(i+1) != "conflict" {
				cur.WriteString("  ") // the condition of a join, under it
			}
			space = false
		case sqlConditions[w] && !betweenAnd(toks, i):
			newLine(1)
			space = false
		}
		if t.kind == 'c' {
			if space {
				cur.WriteByte(' ')
			}
			cur.WriteString(k.punct.paint(t.text))
			space = true
			if strings.HasPrefix(t.text, "--") { // it runs to the end of the line
				newLine(1)
				space = false
			}
			continue
		}
		switch {
		case t.kind == 'p' && t.text == "(":
			if space && !t.glued {
				cur.WriteByte(' ')
			}
			cur.WriteString(k.punct.paint("("))
			depth++
			space = false
			continue
		case t.kind == 'p' && t.text == ")":
			depth = max(depth-1, 0)
			cur.WriteString(k.punct.paint(")"))
			space = true
			continue
		case t.kind == 'p' && (t.text == "," || t.text == ";"):
			cur.WriteString(k.punct.paint(t.text))
			space = true
			continue
		case t.kind == 'p' && t.text == ".":
			cur.WriteString(t.text)
			space = false
			continue
		}
		if space {
			cur.WriteByte(' ')
		}
		switch {
		case t.kind == 's':
			cur.WriteString(k.str.paint(t.text))
		case t.kind == 'n' || t.kind == 'p' && t.text == "?" || t.kind == 'w' && (t.text[0] == ':' || t.text[0] == '$'):
			cur.WriteString(k.num.paint(t.text))
		case t.kind == 'w' && sqlKeywords[w]:
			cur.WriteString(k.kw.paint(t.text))
		case t.kind == 'p':
			cur.WriteString(k.punct.paint(t.text))
		default:
			cur.WriteString(t.text)
		}
		space = true
	}
	newLine(0)
	return lines
}

// breaksLine reports whether the word w, between prev and next, starts a
// line: a clause (from, where…), a join (left join, the on of a join);
// not the second word of one (group by, left outer join), nor left and
// right as functions.
func breaksLine(w, prev, next string) bool {
	if !sqlBreaks[w] {
		return false
	}
	switch w {
	case "join":
		return !isJoinWord(prev)
	case "left", "right", "full", "inner", "cross":
		return (next == "join" || next == "outer") && !isJoinWord(prev)
	case "on":
		return prev != "do" // on conflict do update set … is one clause
	}
	return true
}

// isJoinWord reports the words that open a join (left join, inner join…).
func isJoinWord(w string) bool {
	switch w {
	case "inner", "left", "right", "full", "outer", "cross", "natural":
		return true
	}
	return false
}

// betweenAnd reports the and of "between x and y", which is not a
// condition.
func betweenAnd(toks []sqlToken, i int) bool {
	for j := i - 1; j >= 0 && j >= i-4; j-- {
		if toks[j].kind == 'w' {
			switch strings.ToLower(toks[j].text) {
			case "between":
				return true
			case "and", "or", "where", "on":
				return false
			}
		}
	}
	return false
}

// payloadMaxRows caps the rows a payload opened in the logs takes: the
// zoom shows it all.
const payloadMaxRows = 40

// payloadInks returns the colors of payloads in the theme.
func (m *Model) payloadInks() payloadInks {
	t := &m.opts.Theme
	return payloadInks{
		key:   m.ink("payload:key", func() lipgloss.Style { return t.Logger }),
		kw:    m.ink("payload:kw", func() lipgloss.Style { return t.Key }),
		str:   m.ink("payload:str", func() lipgloss.Style { return t.Ok }),
		num:   m.ink("payload:num", func() lipgloss.Style { return t.PID }),
		lit:   m.ink("payload:lit", func() lipgloss.Style { return t.Info }),
		punct: m.dim(),
	}
}

// cursorPayload names the payloads of the cursor line ("json", "sql",
// "json/sql"), "" when it has none.
func (l *logsScreen) cursorPayload() string {
	e, ok := l.entryAt(l.displayCursor())
	if !ok {
		return ""
	}
	return payloadKinds(entryPayloads(e))
}

// entryPayloads are the payloads of a line: those of its message, then those of the body of its exchange when an
// exchanges rule recognized it (the body is a field of the line, which findPayloads, reading a message, never sees).
// A body already in the message is not offered twice. Then the JSON documents that are the whole value of a field.
func entryPayloads(e *domain.LogEntry) []payload {
	ps := findPayloads(e.Message)
	if x := e.Exchange; x != nil {
		add := func(body, label string) {
			for _, p := range findPayloads(body) {
				if slices.ContainsFunc(ps, func(q payload) bool { return q.text == p.text }) {
					continue
				}
				p.fromBody, p.body = true, label
				ps = append(ps, p)
			}
		}
		switch {
		case x.Role == domain.ExchangeComplete && x.RequestBody != x.Body:
			add(x.RequestBody, "request body") // a line logging the two bodies apart (D-095)
			add(x.Body, "reply body")
		case x.Body != "":
			add(x.Body, "body")
		}
	}
	return fieldPayloads(ps, e.Fields)
}

// fieldPayloads adds to ps the JSON documents that are the whole value of one of fields (in key order), the ones
// not in ps already: a body an application logs in a field of its own is pretty printed like the exchange's body,
// whatever the field's name (D-095).
func fieldPayloads(ps []payload, fields map[string]string) []payload {
	for _, k := range sortedKeys(fields) {
		if len(ps) >= 2*payloadMax {
			break
		}
		v := strings.TrimSpace(stripEscapes(fields[k]))
		if v == "" || len(v) > payloadMaxScan || (v[0] != '{' && v[0] != '[') {
			continue
		}
		text, n, ok := jsonAt(v)
		if !ok || n != len(v) || slices.ContainsFunc(ps, func(q payload) bool { return q.text == text }) {
			continue
		}
		ps = append(ps, payload{kind: payloadJSON, text: text, field: k})
	}
	return ps
}

func payloadKinds(ps []payload) string {
	var kinds []string
	for _, p := range ps {
		if k := p.kind.String(); !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	return strings.Join(kinds, "/")
}

// togglePayload opens or closes the payloads of the cursor line.
func (l *logsScreen) togglePayload(m *Model) {
	e, ok := l.entryAt(l.displayCursor())
	if !ok {
		return
	}
	if l.opened[e.Seq] {
		delete(l.opened, e.Seq)
		return
	}
	if len(entryPayloads(e)) == 0 {
		m.flash("no JSON or SQL in this line")
		return
	}
	if l.opened == nil {
		l.opened = map[uint64]bool{}
	}
	l.opened[e.Seq] = true
}

// payloadRows draws the payloads of e under its line: a title per payload,
// then its lines, indented, cut to the width and to payloadMaxRows.
func (l *logsScreen) payloadRows(m *Model, e *domain.LogEntry, gutter string, w int) []string {
	k := m.payloadInks()
	var rows []string
	for _, p := range entryPayloads(e) {
		lines := p.prettyLines(k)
		origin := ""
		switch {
		case p.fromBody:
			origin = " · " + p.body
		case p.field != "":
			origin = " · " + p.field
		}
		rows = append(rows, ansi.Truncate(gutter+"  "+m.dim().paint(fmt.Sprintf("↳ %s%s · %s", p.kind, origin, plural(len(lines), "line"))), w, "…"))
		for i, line := range lines {
			if i == payloadMaxRows {
				more := len(lines) - payloadMaxRows
				rows = append(rows, gutter+"    "+m.dim().paint(fmt.Sprintf("… %s more, %s to open", plural(more, "line"), m.label(ActOpen))))
				break
			}
			rows = append(rows, ansi.Truncate(gutter+"    "+line, w, "…"))
		}
	}
	return rows
}
