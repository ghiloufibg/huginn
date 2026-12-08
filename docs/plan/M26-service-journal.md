# M26 — Service journal: the calls a service received, one row each, and what each one did  (status: phases 1, 2 and 3 built, D-094; real-cluster validation pending)

**Question it answers:** "What was asked of this service, and what happened for each request?" — at a glance (a journal of the calls it received, with the verb and the status as badges), then in detail (every log line that request caused, in order, as an audit trail).

Reference look: the center panel of [lazyjournal's `fuzzy.png`](https://github.com/Lifailon/lazyjournal/blob/main/img/fuzzy.png): a full-width list where the HTTP verb (`POST` amber, `GET` green, `OPTIONS` purple) and the status (`200` green, `404` red) are filled rectangles, followed by the path, the caller and the duration. Only that center panel is wanted: no side lists, no fuzzy-filter pane.

Builds on, and changes nothing of: D-090 (exchanges and the request tree), D-082 (trace view), D-081 (the aggregated view is "a mode of the logs screen"), D-089 (payloads), D-091 (buffers grow with their lines, frame budgets), D-088 (the look). **This is a design for review: nothing here is built or accepted.**

---

## 1. Requirements

| # | Requirement | Where it comes from |
|---|---|---|
| R1 | A **journal screen per service** listing **only the API calls made to this service** (the requests it received), one row per call. | the owner |
| R2 | Each row is **well designed**: the HTTP verb and the status in colored rectangles (badges), then the path, the duration and who called. | the reference image |
| R3 | A **high-level view** first: the calls, newest or oldest first, filterable, with a header that counts them by status class. | the owner |
| R4 | `enter` on a call opens **all the logs that call caused, in order**, as the zoom mode does for a line. | the owner |
| R5 | The detail is an **audit trail**: it makes it possible to tell *which action* the request performed (what it read and wrote, what it called, what failed), as much as the logs allow. | the owner |
| R6 | Nothing application-specific in code (CLAUDE.md): which lines are calls, where the method, path, status and caller are, comes from the config folder. | the architecture |
| R7 | Read only; no new request to the cluster in the first version. | the product |

**What "calls made to this service" means:** *inbound* exchanges only (D-090's `direction: inbound`). The calls the service makes to others are not rows of the journal: they appear **inside** the detail of the call that caused them, since that is what the request *did*.

---

## 2. Options considered

| | Option | For | Against |
|---|---|---|---|
| A | A **mode** of the logs screen (`J` swaps its rows for badge rows), like the aggregated view of D-081 | one screen, shares everything | the logs screen already has 65 actions in its help; a mode that reinterprets them (`enter`, `o`, `/`) is confusing; its footer and help get crowded |
| **B** | A **new screen** `journalScreen` pushed over the logs screen, reading the same buffer, as the request tree does (D-090: `requestScreen{logs *logsScreen}`) | its own keys, help group and footer; a precedent in the code; **no new read of the cluster**; windows, ranges, pod scope are the logs screen's | the window picker and the pod selector are the logs screen's: the journal forwards their keys |
| C | A journal that reads the cluster by itself | could keep only calls (cheaper memory for long windows) | a second stream per service, its own windows and pods, duplicated logic; deferred to phase 3 (§9) |

**Recommendation: B**, with C as phase 3 for deep windows. The journal is "the logs of this service, read as calls", so it should not own a second copy of what the logs screen already loaded.

---

## 3. What the screen shows

### 3.1 The journal (list)

One row per inbound exchange, oldest first with the live tail at the bottom (the logs screen's convention; `o` flips it). Default size 120×30:

```
 huginn  REC  gke_acme_europe-w… / app-rec   services › order-orchestrator › journal            kubernetes · watching · synced 14:52:07
 412 calls  ▌2xx 380  ▌3xx 4  ▌4xx 22  ▌5xx 6  ○ no reply 0     p50 38 ms · p95 480 ms · slowest 3.03 s          15m · all pods · sort time
 TIME          VERB      PATH                                              STATUS     TOOK    CALLER           
 14:49:13.402  ┌POST──┐  /orders                                          ┌─201─┐   142 ms   10.45.1.2        ↳2 
 14:49:13.918  ┌GET───┐  /orders/58                                       ┌─200─┐    12 ms   10.45.1.7        
 14:49:14.077  ┌GET───┐  /orders?customer=ACME-4412&status=OPEN&page=2   ┌─200─┐    31 ms   10.45.1.7        
 14:49:15.540  ┌PUT───┐  /orders/58/lines/3                               ┌─409─┐     9 ms   10.45.1.2        ✗1
 14:49:15.611  ┌DELETE┐  /orders/57                                       ┌─204─┐    18 ms   10.45.1.2        
 14:49:16.002  ┌POST──┐  /orders                                          ┌─502─┐    93 ms   10.45.1.2        ↳1 ✗1
 14:49:18.331  ┌POST──┐  /orders                                          ┌─504─┐  3.03 s    10.45.1.2        ↳1 ✗1 ○
 14:49:21.870  ┌GET───┐  /orders/59                                       ┌ 200 ┐   ~11 ms   10.45.1.7        
 ...
 JOURNAL  order-orchestrator  ·  412 calls  ·  12 hidden by skip (/actuator/**)  ·  lines by trace_id
 enter audit  / filter  e failures  w 4xx+  s sort  g by endpoint  t window  tab pods  o order  y copy  ? help  esc back
```

(Boxes are the filled rectangles: real output paints them with a background color, as in the reference; here `┌──┐` only marks the badge. The glyphs at the end of a row are the **flags**, §3.4.)

**Columns, left to right** (they drop in this order when the terminal narrows: CALLER, then TIME's milliseconds, then flags; VERB, STATUS, PATH and TOOK are never dropped):

| Column | Content | Notes |
|---|---|---|
| TIME | start of the call (the request line's time; the reply's time less its duration when the request is not in the window) | `ctrl+t` cycles local, UTC, relative (the logs' key) |
| VERB | the method as a badge, fixed width of the longest verb of the page (7: `OPTIONS`, `DELETE`) | colors in §3.3 |
| PATH | the target, the query string **dim and cut first**, the middle elided with `…` when too long | long ids stay readable at both ends; secrets in a query string are redacted (§7) |
| STATUS | the status as a badge: `201`; under `none` and `accessible` also the word where there is room (`201 Created` is not logged, so only digits and the class word in the header) | a call with **no reply** shows `none` in an outlined badge |
| TOOK | as logged (`142 ms`, `3.03 s`); `~11 ms` when measured between the lines (D-090) | bold when above the page's p95 |
| CALLER | the field the rule maps as `caller` (the remote address, a client id) | blank when not mapped |
| flags | §3.4 | |

**Header** (one line, two): counts by status class, the calls with no reply, p50 / p95 / slowest of the calls shown (as logged, `~` ones excluded), and the window. It answers "is this service healthy right now" without scrolling.

### 3.2 The call (detail): the audit trail

`enter` on a row opens the screen of that one call. It is the trace view (D-082) of its `trace_id`, drawn with the badges and one summary on top. 120×30:

```
 huginn  REC  gke_acme_europe-w… / app-rec   services › order-orchestrator › journal › POST /orders       synced 14:52:07
 ┌POST──┐ /orders                                                                                        ┌─502─┐   93 ms
 at 14:49:16.002   caller 10.45.1.2   pod 7np7c   trace 3af984df2381edb4…   corr e99354a5-28fe-47cf-a666-806227b11153
 user ana.lopez   tenant ACME            lines by trace_id · 14 lines
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
 DID    ◆ insert orders  ◆ insert order_lines ×2  ◆ select orders ×2  ◇ call POST payment-service /payments → 502 (65 ms)  ✗ 1 error
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
 +0 ms     → request  POST /orders                          { "customer": "ACME-4412", "items": [ … ] }            ▸ O
 +3 ms     DEBUG  hibernate  insert into orders (amount, customer, status, id) values (?, ?, ?, ?)                  ◆
 +4 ms     DEBUG  hibernate  insert into order_lines (order_id, qty, sku, id) values (?, ?, ?, ?)                   ◆
 +4 ms     DEBUG  hibernate  insert into order_lines (order_id, qty, sku, id) values (?, ?, ?, ?)                   ◆
 +9 ms     DEBUG  hibernate  select distinct oe1_0.id, oe1_0.amount, … from orders oe1_0 left join order_lines …    ◆
 +10 ms    INFO   OrderController  order 58 stored: 33 orders above the average, 125.10 in the last five
 +12 ms    ⇢ call  POST http://payment-service.qa-rec2…/payments                              ┌─502─┐   65 ms   ▸ O
 +77 ms   ▌ERROR  OrderController  order 58 failed: payment answered 502                                    ↳ at c.h.o.OrderController.charge(OrderController.java:61)
 +93 ms    ← reply  502                                                                       ┌─502─┐   93 ms
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
 CALL  14 lines · 4 SQL · 1 outbound · 1 error      j/k move  enter zoom  O open payload  e errors  ctrl+g all services  y copy  ctrl+s save  esc back
```

Four parts, top to bottom:

1. **Title:** the verb and status badges, the path (not cut), the duration.
2. **Context** (what an auditor asks first): time, caller, pod, `trace_id`, the correlation id (the first of `correlation.id_fields` found), and the **audit fields** the config maps (a user, a tenant, a client id, §6): the first value found on any line of the call. A line says how the lines were attributed (`lines by trace_id`, or `by thread, inferred`, §5).
3. **DID** (the answer to "which action"): one line summarising *what the request did*, derived from its lines, **never from the application's words**:
   - `◆ insert orders` / `select orders ×2`: SQL statements, as the verb and the first table (the payload code of D-089 already knows SQL's grammar; this is its language, not an application's);
   - `◇ call POST payment-service /payments → 502`: outbound exchanges (D-090) with their status;
   - `✗ n error`, `▲ n warn`: lines at those levels.
   A business line (`order 58 stored`, `payment 80 settled`) cannot be classified without knowing the application: it stays in the timeline, and `DID` does not guess.
4. **Timeline:** every line of the call in time order with `+offset` from the first line, the level gutter (`▌` on errors, D-088), the logger, the message. The request and reply lines and the outbound calls are drawn as badge rows; everything else is a normal log row. `O` opens a JSON or SQL payload under a row (D-089, including the exchange body, which the request row offers). `enter` zooms on a line (the existing zoom, with its fields and context).

### 3.3 Badges

A badge is the text padded with one space on each side, with a background color (a filled rectangle, as in the reference). **The colors say two different things and must not be confused**, so they are not shared:

| Badge | Meaning of its color | Colors |
|---|---|---|
| VERB | **what the verb can do to the data**, not whether it worked | read, no side effect (`GET` `HEAD` `OPTIONS`): quiet (dim background, normal text) · writes (`POST` `PUT` `PATCH`): accent (the `Key` color, cyan-blue) · `DELETE`: magenta · any other verb: the plain chip |
| STATUS | **how it ended** | `2xx` green · `3xx` cyan · `4xx` yellow · `5xx` red · no reply: red outline with the word `none` · unknown status: grey |

(The reference colors `GET` green and `POST` amber; here green and amber are the health colors of the status, so a `GET` that failed and a `POST` that worked can never look alike.)

Under `--theme none` and `accessible` (D-088: every state readable without colour) a badge keeps its **shape and a word**: brackets and attributes instead of a background: `[POST]` bold, `[GET]` plain, `[DELETE]` reverse video, `[502]` reverse, `[200]` plain, `[none]` reverse. The header's counts say the class in words (`2xx 380`), and the flags (§3.4) are glyphs with a legend in help.

### 3.4 Flags (the end of a row)

| Glyph | Meaning | From |
|---|---|---|
| `↳n` | the call made `n` outbound calls | D-090 outbound exchanges of the same trace, when the service received the trace once |
| `✗n` | `n` lines at ERROR inside the call | the call's lines |
| `▲n` | `n` lines at WARN | idem |
| `○` | no reply logged: the request has no response line | D-090, never guessed |
| `…` | partial: the request or the reply is outside the window, or older lines left the buffer | D-090 / D-091 |
| `~` | duration measured between the lines, not logged | D-090 |
| `⇄` | the trace was received more than once by this service (a retry, a second hop): its outbound calls cannot be attributed to one row (D-090's rule) | D-090 |

---

## 4. Navigation and keys

**Entry:** `J` on a services row opens the logs of the service and the journal over it; `J` on the logs screen opens the journal over it. `esc` leaves the journal for the logs, as the request tree does. Breadcrumb: `services › order-orchestrator › journal › POST /orders`.

`J` is free where it is needed (it is `next entry` only in the zoom screens; the logs and services screens do not use it). Remappable: action `journal`.

| Key | Journal | Call |
|---|---|---|
| `j k ↑ ↓ pgup pgdn g G`, wheel, click | move; `G` returns to the live tail | move |
| `enter` | open the call | zoom on the line |
| `/` `!` | filter by text (verb, path, status, caller, an audit field); `!` prefix inverts | filter inside the call |
| `e` / `w` / `a` | failures (5xx, no reply, an ERROR line inside) / 4xx and up / all (the level keys' meaning) | errors only / warn+error / all lines |
| `s` | sort: time, slowest, status, path | |
| `g` | group by endpoint (§9, phase 2) | |
| `o` | oldest first / newest first | |
| `t T 1…7 0 b ] [` `tab S A` | **forwarded to the logs screen**: window, range, pods, containers | |
| `f` `space` | follow / pause (the logs screen's) | |
| `O` | | open the JSON or SQL under the row |
| `ctrl+g` | the call across every service of the environment (the existing aggregated view, from this call's trace) | same |
| `y` / `Y` | copy the row as text / the call's lines raw | copy the call as an **audit text**: header, DID, timeline, redaction applied (`redact`) |
| `ctrl+s` | save the visible rows | save the call as an audit file |
| `ctrl+t` `?` `F2` `esc` | as everywhere | as everywhere |

The `J` key bar on the services row is added to the services screen's hints. The journal gets its own help group (`Journal`, `Call`).

---

## 5. Attributing lines to a call (the accuracy rule)

The detail is only as good as the link from a call to its lines. D-090's rule applies to everything here: **accuracy above all, nothing guessed silently**.

1. **By `trace_id` (the default and the only attribution in version 1).** The lines of the same service whose `trace_id` (mapped by the format, D-047/D-082) equals the call's, in the buffer. This is what the request tree (`h`) and the trace view (`v`) already use. A call whose request line carries no `trace_id` has only its own request and reply lines, and says so (`lines by trace_id · 2 lines · this call carries no trace_id`).
2. **A trace received twice** (retry, second hop, a client that reuses a trace): the call's lines are those of the trace, **shared with the other call** of that trace; the header says `⇄ trace shared with 1 other call`, and the DID line counts only what can be attributed (the SQL and errors are listed under the trace, not the call), exactly as D-090 treats outbound calls.
3. **By thread, inferred (opt-in, phase 2).** Servlet-style services write every line of a request on one thread. When no `trace_id` exists, `lines_by: [trace_id, thread]` attributes to a call the lines of the same pod and the same `thread` between its request line and its reply line. It is **marked** (`lines by thread, inferred`, the rows tinted dim), refused when two calls overlap on that thread (async or reactive code), and off by default: it is a heuristic, and D-090 refused heuristics for pairing.
4. **Never by time alone.**

`DID` and the counts are computed from the attributed lines only.

---

## 6. Configuration (data, not behaviour)

All of it extends the `exchanges` section of a format (`formats/<name>.yaml`, docs/CONFIG.md) — the same place D-090 put the recognition. Nothing about an application is in code.

**6.1 One-line exchanges.** Today a rule needs a request matcher, a response matcher and `pair_by` (it models a request logger and a reply logger). The reference screen is an **access log**: one line per call carrying everything (`completed GET /x for 172.18.0.1:60080, 200 OK in 1090.2ms`). A rule may instead describe **one line that is a whole exchange**:

```yaml
exchanges:
  - name: http access
    direction: inbound
    line: { pattern: '^completed (?P<method>[A-Z]+) (?P<target>\S+) for (?P<remote>\S+), (?P<status>\d{3}) .* in (?P<duration>[\d.]+)ms' }
    fields: { method: method, target: target, status: status, duration: duration, caller: remote }
    duration_unit: ms
    # no request, no response, no pair_by: the line is the exchange
```

Validation: a rule has `request` + `response` + `pair_by`, **or** `line`; never both. A matching line yields an exchange with a request and a reply that are the same line (`ExchangeComplete`), never "no reply", never "partial". `line` also accepts `when` on structured fields.

**6.2 Fields added to `fields:`** (all optional):

| Key | Meaning |
|---|---|
| `caller` | who sent the request: a remote address, a client id, a header |
| `extra` | a small map `label: field` (at most 4): the audit fields (`user: userId`, `tenant: tenantId`, `client: X-Client-Id`). Shown in the call header and searchable with `/`; the first value found on any line of the call |

**6.3 Per rule:**

| Key | Meaning |
|---|---|
| `skip` | globs on the target that are not calls worth a row: `/actuator/**`, `/health`, `/metrics`. Counted and said in the footer (`12 hidden by skip`), never silently dropped |
| `lines_by` | `[trace_id]` (default) or `[trace_id, thread]` (§5.3) |
| `query` | what to do with the query string in the PATH column: `dim` (default, cut first), `hide`, `show` |

**6.4 Where nothing is configured:** a service with no `exchanges` rule has an empty journal that says what to do, as the request tree does (D-090, H-12): *"no HTTP call is recognized in the lines of this service: describe your HTTP filter in exchanges (docs/CONFIG.md)"*, with the rules' names if there are some and none matched. The example folder (`examples/`) gets the one-line rule above as a second example next to the Logbook-like one.

---

## 7. Safety and cost

- **Secrets in paths.** The reference screen shows `access_token=19d5d3b` in a query string. A path is untrusted text: control characters are escaped (D-037), **`redact` patterns apply to every cell, to copies and to saved files**, `query: hide` removes it entirely, and `dim` (the default) cuts it first. A query string is never copied or saved without the redaction.
- **Read only.** Nothing is requested from the cluster in version 1; the screen reads the buffer the logs screen already holds. No write, no new verb, no new port.
- **Memory** is the buffer's (D-091); the journal keeps one small struct per call (pointers to the entries, no copies of lines) and an index by sequence number. Opening it costs one pass over the lines that carry an exchange.
- **Frame budget.** The journal is rebuilt **incrementally** as batches arrive (a new inbound part pairs with its open request in O(1)); a **late** entry (D-091's `Late`) or a dropped-lines change rebuilds it. A guard in `perf_test.go` (D-091): a frame of 5,000 calls under 2 ms, a rebuild from 50,000 lines under 5 ms, and a live view at 20 calls/s under the CPU of the plain live view of N-22 (4.9 % of a core).
- **Honest limits, said on screen:** the journal covers the buffer's window (the footer says `15m · 3,102 calls`); when older lines were dropped the header says `partial: older lines left the buffer` (as the tree does). A longer audit needs phase 3.

---

## 8. Architecture (hexagonal; no new package, no new port)

| Layer | Change |
|---|---|
| `internal/core/domain` | `ExchangeRule` gains `Line` (one-line rule), `Skip`, `LinesBy`, `Query`; `ExchangePart` gains `Caller`, `Extra`, and the role `ExchangeComplete`; a new `journal.go`: `type Call struct { Exchange; TraceID, Pod string; Flags; Lines []*LogEntry; Attribution }`, `type Journal`, `func (j *Journal) Add([]*LogEntry)`, `func BuildJournal([]*LogEntry, JournalOptions) Journal`, `func (c *Call) Did() []Action` (the SQL/outbound/error summary). **The pairing is extracted** from `BuildRequestTree` into one function both use, so the journal and the tree can never pair differently. No I/O, no field name. |
| `internal/adapters/driven/logformat` | the decoders tag a line with its `ExchangePart` as today; they read `line`, `caller` and `extra` from the rule. Config validation (`internal/config`) accepts the new keys; `make schema` and docs/CONFIG.md follow. |
| `internal/adapters/driving/tui` | `journal.go` (`journalScreen{logs *logsScreen}` and `callScreen`), `badge.go` (a badge from a text, a kind and the theme, with the accessible form), the `J` action in `keys.go`, help groups, golden tests. The theme gains the badge roles (verb kinds, status classes), derived from the existing `Ok/Warn/Bad/Info/Key` so the six themes need no new palette. |
| `internal/bootstrap` | nothing (no new wiring): the journal reads the logs screen's buffer. |
| `internal/archtest` | no new package, so no new rule; the existing rule "nothing app-specific in code" covers it. |

---

## 9. Phases

| Phase | Content | Why this order |
|---|---|---|
| **1** | one-line rule (§6.1), `caller`, `skip`, journal list with badges and header, the call detail by `trace_id` with `DID`, filters `e w a /`, sorts, forwarded windows, `y` and `ctrl+s` of a call, help and README, example config, unit + golden + perf tests | the whole of R1 to R5 on the buffer; no new risk to the cluster |
| **2** | `g` group by endpoint (path templating of numeric, UUID and hex segments, configurable `route_params`; per endpoint: calls, 2xx/4xx/5xx, p50/p95, last error), `extra` audit fields, `lines_by: thread` (opt-in), a fuller audit export | high-level view of an API (R3) and a richer audit (R5), after the base is proven |
| **3** | **calls-only session**: for long windows the logs session keeps only the lines the rules recognize (a raw pre-filter, as D-081 does) so the buffer holds calls, not their 12 lines each; `enter` then fetches that call's lines on demand with the correlation search (D-081) **restricted to this service's containers**, bounded and confirmed like any search | a day of a busy service in the journal without a bigger buffer; reuses the search, adds no port |

Phase 1 is shippable alone.

---

## 10. Tests

| Level | What |
|---|---|
| domain | pairing shared with the tree (one table of cases), a one-line exchange, a reply without its request, a request without a reply, a trace received twice (`⇄`), `skip`, `Did()` over SQL / outbound / error lines, **a property test: the journal and the request tree agree on every exchange of every generated buffer** |
| config | the new keys validate; `line` with `request` is refused with `file:line:column`; an unknown key is refused |
| TUI golden | the journal and the call at 80×24, 120×30, 220×50 × the six themes, **including `none` and `accessible`**, a live append keeps the cursor on its call, `enter` / `esc` keeps the row, the empty-state sentence |
| perf | the guards of §7 in `perf_test.go` (D-091) |
| QA on a cluster (a later milestone, reusing M25's harness) | oracle: `kubectl logs | jq` over the Logbook chain (`h-oracle.sh` already pairs by `http.correlation`) **and** a one-line access-log fixture (busybox, like the reference); case ids below |

| ID | P | Case | Expected |
|---|---|---|---|
| SJ-1 | P0 | the journal of a chain service under the loadgen | rows = the oracle's inbound exchanges (count, verb, path, status, duration), none missing, none doubled |
| SJ-2 | P0 | one-line access-log service | same, with no request/reply pair |
| SJ-3 | P0 | `enter` on a call | its lines = `jq` over `kubectl logs` for its `trace_id`, in order; `DID` equals a count of the same lines |
| SJ-4 | P0 | a 502, a no-reply, a retried trace | `✗`, `○` and `⇄` where the oracle says; the retried trace's outbound calls not attributed to one row |
| SJ-5 | P0 | a path with `?access_token=…` | redacted in the row, in `y`, in `ctrl+s`, never on the terminal in clear |
| SJ-6 | P1 | `none` and `accessible` themes | every verb and status readable as a word or a shape |
| SJ-7 | P1 | 5,000 calls live at 20 calls/s | within the perf budget; the cursor stays on its call |
| SJ-8 | P1 | window `1h`, `b` range, `tab` pod scope | the journal follows the logs screen's |

---

## 11. Non-goals

Not an APM or a tracer: no spans, no sampling, no latency histograms beyond p50/p95 of the window. Not cross-service (that is `ctrl+g`, which stays one key away from every call). No metrics export, no alerting, no persistence: the journal is a view of lines already loaded. No guessing of an application's meaning from its messages: `DID` summarises SQL, outbound calls and levels, which are languages of the lines, not of an application.

---

## 12. Decisions needed from the owner

| # | Question | My recommendation |
|---|---|---|
| D-1 | **The key:** `J` on the services row and the logs screen | yes; free today, and the mnemonic is the name |
| D-2 | **Verb colors:** by effect (reads quiet, writes accent, `DELETE` magenta), status by outcome (§3.3), instead of the reference's green `GET` / amber `POST` | yes: it keeps the two meanings apart; the reference's palette would make a failed `GET` look like a healthy one |
| D-3 | **Order:** oldest first with the live tail at the bottom (the logs' convention), `o` flips it | yes, one rule across the logs, the correlation view and the journal |
| D-4 | **Is a one-line access-log rule (§6.1) in scope?** | **yes, in phase 1**: the reference screen is one; without it the journal would only serve Logbook-style loggers |
| D-5 | **Query strings:** `dim` by default (cut first, redacted), not `hide` | yes: the query is often what tells two calls apart, and redaction covers the secrets |
| D-6 | **Thread attribution** (§5.3): phase 2, opt-in, marked inferred | yes; version 1 stays on `trace_id` |
| D-7 | **Phase 3 (calls-only session):** wanted now, or only if the buffer's window proves too short in use? | wait: ship phase 1, then measure a real service's lines per call |
| D-8 | **Which service to design the first golden around:** the Logbook chain, or a real application of yours | one real application's logs would show what `DID` cannot classify |

When D-1 to D-5 are answered this becomes D-094 and phase 1 can be built (`/sc:implement`).
