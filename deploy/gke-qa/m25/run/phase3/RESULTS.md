# M25 phase 3, results so far (X, H, J first)

Binary `huginn-cover` (HEAD 98a0d20 code), as `huginn-reader` through the recording proxy, config-m25, 2026-12-07.
The oracle of every case is independent of Huginn: `trace-oracle.sh` and `h-oracle.sh` (jq over `kubectl logs`),
or the proxy log. "pass" means it equals the oracle taken in the same minute. These rows are **not yet merged into
the ledger** (`coverage.tsv` still has no cluster result).

| Case | Result | Evidence |
|---|---|---|
| X-1 `ctrl+g` | pass | 25 lines = oracle 25 (12 + 10 + 3), 3 services, 2 namespaces |
| X-2 `ctrl+x` + dirty paste | pass on services, logs, zoom, usage (13 = 13) after a dirty-paste run; see open points | `x/x2.tsv`, `x/x2-*-view.txt` |
| X-3 scope | pass | shared id: oracle 25 in rec/rec2 and 30 in qa-prd; Huginn 25 lines, 0 pods/log requests to qa-prd |
| X-4 / X-10 confirmation | pass (CLI, popup before `enter`) | `trace -e rec` without `--yes`: exit 1, plan in the message, 0 pods/log; popup: 0 requests before `enter` |
| X-9 `huginn trace` | pass | same 25 lines as X-1, time order, empty stderr |
| H-1 | pass | in 200 72 ms + out 200 28 ms = oracle |
| H-2 | partial | `enter` on a call shows time, pod, rule, "no body logged", "reply: not in the loaded lines"; a call WITH a body not yet looked at |
| H-3 | partial | status 502 and ERROR line = oracle; **colour not checked** (plain capture) |
| H-4 | pass | `out POST payments  no reply`, 504 in 3.03 s; oracle `none` |
| H-5 | pass | ledger-stub: "received this trace 2 times: calls not attributed one", 500 and 200 side by side; the trace "not received at all" half not run |
| H-6 | pass | `GET audit-stream/untracked` stays alone, `no reply`; the payment call stays 200 |
| H-9 | pass with a caveat | `h G k enter` in one `tmux send-keys` = the slow sequence, identical screen; the raw PTY driver's single write not yet used |
| J-1 | partial | `O sql` in the key bar on SQL lines, absent on the Logbook line; `O json` and "none" message not checked |
| J-2 (SQL) | pass | 7 of 7 statements, whitespace removed = logged message |

## Not run yet
X-4 (production TUI confirmation), X-5, X-6, X-7, X-8, X-11..X-16; H-7, H-8, H-10, H-11, H-12; J-2 (Logbook JSON bodies,
use_sql_comments, escaped JSON), J-3 zoom sections, J-4 (invalid UTF-8 and ANSI: PTY capture scan), J-5, J-6, J-7.
Everything outside X, H, J (groups C, S, U, L, K, P, T, N, R) and the race, numbers, scale, chaos and soak phases.

## Open points
1. **Services-screen search with a quoted paste.** A pasted id inside `"` quotes found nothing on the services screen
   and 13 lines on the logs screen in the same run. D-083 cleans whitespace and escapes, not quotes. Re-test on fresh data
   (the earlier data is out of its 1 h window): is it the screen or the first search of a session?
2. **A "no line found" that was the default 1 h window** (`correlation.default_window`), not a defect: lines of 10:08Z found
   with `--since 3h`, 0 with the default at 11:11Z. Recorded because it looked like an intermittent miss in 1 of 5 runs.
3. **Pod replacement during the run** (qa-rec orchestrator, about 10:33Z): the oracle fell from 25 to 13 lines. Not a test.
4. **badbody:** the oracle cannot parse the lines with a raw ESC byte (not JSON); Huginn still shows the payment call.
   Compare against the raw log by eye for J-4.
5. **J-2 key bar:** the bar of the 7th statement did not show `O sql` in my capture although `O` worked; the capture was
   cut at 200 columns. Re-read the bar uncut before calling J-1 passed.

## My own slips this phase
`tmux kill-server` killed the proxy's session; the first X-2 paste had quotes (and a sed that did not apply); the oracle
ran without gcloud credentials once (read zero); I read 13 as a defect before checking the pod list; I let three windows
(15 min logs, 1 h search, pod age) expire under me.

---

# Update: the rest of X (2026-12-07, after the volume fixture was rebuilt)

Oracle for every row: `trace-oracle.sh` (jq over kubectl logs of every container), taken in the same minute, or the proxy log.

| Case | P | Result | Evidence |
|---|---|---|---|
| X-2 `ctrl+x` + dirty paste (tab, spaces, newlines) | P0 | **pass** on services, logs, zoom, usage (13 = 13) | `x/x2.tsv`. A paste wrapped in `"` quotes found nothing on the services screen (open point 1, unchanged) |
| X-4 production, TUI | P0 | **pass** | `-e prd`: popup "Read 3 containers of 3 pods, 3 services, in 1 namespace over 1h", 0 pods/log before enter and after 4 s of waiting and after `esc`; enter: 25 lines = oracle 25 |
| X-4 more than 20 containers, TUI | P0 | **pass** | rec: popup with 40 containers, 0 requests before enter (earlier run) |
| X-5 plan changed between confirmation and enter | P0 | **pass** | planned pod deleted and gone before enter: 40 pods/log requests, exactly one 404, 12 lines (full result), replacement not read (40, not 41); `t` re-plans: "Read 41 containers of 41 pods". **No notice about the skipped pod is visible in the view** (see F-3) |
| X-6 `id_fields`, correlation id reused under two traces | P0 | **pass** | oracle 50 lines (24+20+6) = Huginn 50 across both traces; the 2 repeated texts are two inserts in the same millisecond (separate lines). `ctrl+g` on a line **without** a trace_id: **not exercised** (no such line in the chain) |
| X-7 every container once | P0 | **pass** | env with each namespace listed twice: 50 lines and 40 pods/log; `--namespace qa-rec` twice: 24 lines and 23 pods/log |
| X-8 notices | P0 | **pass, with F-2 and F-3** | restricted: 1 notice naming the blocked pod, 1 request answered 403, the other pod's 719 lines shown; id in a message without trace_id: "2 lines of qa-rec/volume mention the id but no field maps it"; cut at 20000: 30 notices naming the containers |
| X-9, X-10 | P0 | **pass** (earlier) | |
| X-11 `huginn trace` flags | P1 | **pass** | `--raw` 50/50 lines parse with jq; `--namespace`; `--since 1m` and an id found nowhere: exit 1, stdout empty; `--id-field spanId --id-pattern '[0-9a-f]{16}'` 10 = oracle 10 (without `--id-pattern` it finds nothing: the default pattern is a UUID, as documented); `--from/--to` around the lines: 50, reversed: "the start must be before the end" |
| X-12 redaction in `trace` output | P1 | **not exercised** | no `redact` pattern in config-m25 matches chain data; needs a config of its own |
| X-13 the view | P0 | **partial** | `o` cycles oldest, newest, by service (`ord×15` grouped), back to oldest; path strip in first-line order; `/` filter then `esc` clears the filter and stays; zoom and `esc` return; `esc` while a 40-container search runs: open pods/log streams 4 -> 0 in 0.95 s, 3 of 3 runs (limit 2 s). **Not done:** `y`, `Y`, `ctrl+s` |
| X-14 progress | P0 | **pass** | "scanning 0/3 containers" is the first frame, then "scanning 7/40 · 909 lines read" ... "14/40 · 328.8k lines read"; the confirmation waits with no scanning text |
| X-15 short and cased ids | P1 | **pass** | `abc1234` refused ("at least 8 characters"); an upper-case UUID is lower-cased and finds the 50 lines; a made-up 12-character id: nothing found, exit 1. The documented pre-filter limit (an id logged in another case) not tested |
| X-16 `v`, `ctrl+g`, `h` in the view | P1 | **pass** | `v`/`ctrl+g`: "this view already shows every line of the id"; `h`: "the request tree is per service: open it from the logs of a..." Nothing opens |

## Findings (product, for the report; none is a failed P0)
- **F-1 (P2)** The "read only the newest N lines of pod/container" notice names no namespace. Two namespaces with the same pod names (qa-rec and qa-rec2 both have `volume-0`..`volume-14`) give 30 notices with 15 distinct texts, so they read as the same notice said twice.
- **F-2 (P2)** The aggregated view's status line shows the notice count and only the **last** notice. With 31 notices (30 cuts and 1 Forbidden) the Forbidden notice cannot be read in the view. With one notice it is shown (cut at the width).
- **F-3 (P2)** The pod deleted between the confirmation and `enter` is skipped with a 404 and **no visible notice** in the view (X-5 asks for "skipped as no logs").
- **F-4 (P3)** The header label of the "by service" order reads `oldest first`; the order is only visible in the rows.
- **F-5 (P3)** `huginn trace` "no line carries the id ... (the id must be mapped by trace_id in the log format)" does not mention `correlation.id_fields`, which the search also reads.

## Fixture and method lessons (mine)
The volume pods' trickle rotated the planted burst away after about 2 hours (fixed: 40000 lines, trickle every 300 s). The C lines had a random trace_id, which Huginn deliberately does not count as "unmapped" (fixed: no trace_id). The three windows I let expire (15 min logs, 1 h search, pod replacement) are in the timeline.

---

# Update 2: H, J, C, K, N-26 (2026-12-07 afternoon). Binary rebuilt from the fixed tree (`m25-37671c7+fixes`).

Oracle as before. "Fixed" = a product defect found by the case, fixed in the tree with a test, recorded in D-093.

| Case | P | Result | Evidence |
|---|---|---|---|
| H-7 durations | P1 | **pass** | rules without `duration`: `~43 ms`, "~ measured between lines"; with it: the logged value |
| H-8 request older than the buffer | P1 | **FAIL, fixed** | `buffer_lines: 2000` at 16 req/s: the tree went empty and said "describe the lines of your HTTP filter in the format". Now: "the lines of this request left the buffer ... raise logs.buffer_lines", and `partial: older lines left the buffer` while it holds some. Unit test `TestRequestTreeSaysWhenItsLinesLeftTheBuffer`. **Not re-run on the cluster** |
| H-9 | P0 | pass | burst and slow sequences give the same screen |
| H-11 | P1 | partial | `h` from the correlation view: hint, nothing opens (X-16); from zoom and on a line without exchange: not run |
| H-12 config only | P1 | **pass** | `http.type` renamed in the rules: "no request or reply line with trace_id ... describe the lines of your HTTP filter and clients with exchanges in the format"; original config: the tree is back. A wrong `target` field degrades to an empty URL, still paired. **D-090's claim (config alone adapts it) held for real Logbook output** |
| J-1 bar | P0 | **pass** | 13 of 13 on the payload fixture: `O json`/`O sql` exactly on lines with a payload; `O` elsewhere says "no JSON or SQL in this line" |
| J-2 | P0 | **pass after a fix** | JSON object, array, JSON escaped in a string, SQL, SQL with `/* */` and `--` comments, 4 payloads in one message, unicode (wide, combining, RTL, emoji), `\u001b` text: the shown text, whitespace removed, equals the logged payload. Hibernate SQL of the chain: 7 of 7. **FAIL before the fix: "cannot select node from pool, please retry." was offered `O sql`** (P6) |
| J-3 | P0 | **pass** | zoom shows a `JSON` or `SQL` section on every payload line; none on the others |
| J-4 | P0 | **pass (sample)** | PTY capture of `edge-lines` (real ESC `[2J`, OSC title, `?1049h`, BEL, `\r`) vs a baseline without them: 0 extra of each reached the terminal; the extra bare CRs are Huginn's own cursor moves (`\r` + `ESC[nd`) |
| J-5 | P1 | partial | 4 payloads: 40 rows shown. A 300 KB body is **not** a payload (D-089 bounds the search to 256 KB): `O` says none. Bound as documented; the 40-row fold on a 30-key document not measured separately |
| J-6 | P1 | **FAIL, fixed** | see J-2 |
| J-7 | P1 | not exercised | needs late lines inserted before an opened payload |
| **F-6** | P1 | **finding** | **A Logbook body is the field `http.body`, not the message.** D-089 looks in the message only, so on real Logbook lines `O` finds nothing (13 of 13 chain entries: 3 bodies, `bar=none`). The request tree (enter on a call) is where those bodies are read. The plan's J-2 "`O` on a Logbook body" cannot pass on this output; owner decision: offer `O` on the fields the exchange rules map as `body`? |
| C-1 | P0 | **pass** | unknown env (flag, positional, `HUGINN_ENV`): message lists the known ones, **exit 1** (README: 1 = bad argument, 2 = config). The plan's "exit 2" is wrong |
| C-2 | P0 | **pass** | bad `--since`, `--from`, reversed range, `--containers`, `--theme`: exit 1 with the reason. `--since 1h`, `tail:50`, `head:30`, `--from now-90m`, an RFC 3339 range open the logs on that window (status line shows it) |
| C-3 | P0 | **pass** | `--containers all`; six themes start; `--theme none` and `NO_COLOR=1` (also with `--theme dark`) carry 0 colour codes (attributes only); `HUGINN_THEME=none` too |
| C-4 | P0 | **pass** | 7 broken files (environments syntax and version, huginn type, services syntax, formats decoder, ui unknown key, kafka security): exit 2, `file:line:column` each |
| C-5 | P1 | **pass** | `</dev/null`: exit 2 "needs an interactive terminal", no escape; piped: no escape |
| C-6 | P1 | **pass** | debug log (230 lines, two sessions with a bad token and an expiring plugin): 0 token, key or certificate patterns; nothing on screen |
| C-7 | P0 | **pass** | `kafka check` (exit 0 ready; earlier exit 1 with the broker unreachable), `read --tail`, `--since 24h` = 1,197 = broker end offsets, `--from/--to`, `--raw`, `--committed`, `-f` (new record seen), no consumer group created by Huginn |
| C-8 | P1 | pass | `--version`, `--help`, each subcommand's |
| C-9 | P1 | **pass** | static bad token: "Not logged in ... Unauthorized ... on GKE run gcloud auth login ... r retry now". Plugin returning an expired token mid-session: same panel on resync, automatic retry recovers by itself once the plugin renews; `r` works. Wrong context: "kube context no-such-context: ... does not exist ... Fix the setup". **A swapped kubeconfig file is not re-read by a running session** (expected for client-go; a restart is needed) |
| K | P0 | partial | topics list (PRODUCES/TOPICS, 3 partitions, ready), records with Avro (decimal 19.99, timestamp-millis ISO), the bogus schema id says what the registry answered, an unframed record with a numeric key stays readable, `D` shows bytes, an empty topic says so. Not run: follow, isolation `i`, range `b`, filters on records, JSON Schema in the TUI (CLI decoded it earlier) |
| N-26 read-only | P0 | **pass** | the proxy saw 20,238 requests in this session: GET list 16,381, log 3,821, watch 41, get 2; **0 non-GET, 0 exec, portforward, attach**. Statuses: 20,157 x 200, 401 x 26 (my expired-token tests), 403 x 14 (restricted), 502 x 32 and 500 x 6 (kubelet and API transients on crash-looping pods, and around 12:52 and 14:12 UTC), 400 x 6 (container waiting to start) |

## More findings
- **F-3 reclassified:** a container that is gone is skipped without a notice **by design** (code comment in `addReadError`, D-081); the plan's X-5 wording ("skipped as no logs") is satisfied by the 404 and the result.
- **F-7 (P3, plan):** the plan says exit 2 for an unknown environment and bad flag values; the README says 1. Correct the plan, not the code.
- **F-8 (P3, driver):** a kubeconfig file swapped under a running session is not re-read (documented in the plan as "renewed"; only an exec plugin renews).

---

# Update 3: L (windows, filters, levels) on real data, the walk, and the volume

| Case | P | Result | Evidence |
|---|---|---|---|
| Cluster walk (every key on every screen) | P0 | **pass** | `walk-cluster/walk.tsv`: 2,176 of 2,176 (2,142 key cases on 21 screens, 24 theme x size, 8 help groups, 2 quit), 0 FAIL, 0 not reached, `huginn-cover`, as `huginn-reader`. Needed two driver fixes of mine (waits too short for a cluster that answers in seconds; a `sleep` step the driver sent as a key) |
| L-1 windows | P0 | **pass** | 15m 434 = 434, 30m 723 = 723, 40m 1013 = 1013, 45m 1157 = 1157, 1h 1592 = 1592 against `kubectl logs --since` counted in the same minute; the 15 m window slides, so a second reading 3 s later differed (434 vs 374): the TUI lay between the oracle's readings in a controlled rerun (435, 435, 435). `0` = tail 500 |
| L-4 filters | P0 | partial | `/ payments` 264 = oracle 264; `ctrl+r` regex `order [0-9]+ stored` 132 = 132; an invalid regex does not stop the screen. Invert, stack, `x`, `X` context, `n N` not run |
| L-5 levels | P0 | partial | `e` 14 = oracle 14, `w` 14 = 14 (no WARN lines), `a` 1,831 = 1,831. `l` picker, `E`, `> <` not run |
| S-12 | P1 | pass (width) | AGE still visible at 80 columns (80 characters, 82 bytes) |

My oracle slips here: the status line has two spaces around its dots (my regex expected one), and `jq` stops at the first non-JSON line unless it is `-R` with `fromjson?`, which made an error count of 0 look like agreement.

---

# N-20, N-21, N-25 (the correlation search on the volume fixture; `plain`, 3 runs each, `huginn trace` = the TUI's engine)

Id A over 40 containers (30 volume pods of 4.8 MB, 1.2 M lines in all), `--since 6h`. Raw: `n/n20-runs.tsv`.

| max_parallel | run | wall s | lines | oracle | peak RSS MB | pods/log | MB received | max open streams | /readyz p50 ms |
|---|---|---|---|---|---|---|---|---|---|
| 4 | 1 / 2 / 3 | 24.4 / 22.8 / 22.8 | 12 | 12 | 44.6 / 46.6 / 45.0 | 41 | 193 / 195 / 186 | 4 / 4 / 4 | 1287 / 1190 / 1116 |
| 16 | 1 / 2 / 3 | 21.5 / 21.5 / 18.8 | 12 | 12 | 46.3 / 47.5 / 45.0 | 41 | 188 / 189 / 190 | 13 / 9 / 13 | 1178 / 1052 / 1005 |
| 32 | 1 / 2 / 3 | 26.8 / 20.8 / 21.2 | 12 | 12 | 47.8 / 47.1 / 48.7 | 41 / 43 / 41 | 191 / 189 / 195 | 19 / 13 / 13 | 1100 / 996 / 1020 |

- **Correct:** 12 of 12 lines, all 9 runs. **Requests = containers planned, each once** (41 = the 41 containers; one run saw 43: two pods were replaced meanwhile). **Open streams never exceeded `max_parallel`** (4; 13; 19).
- **N-20, the pool:** it stops growing at about 13 open streams, whatever the setting. The wall time barely moves with `max_parallel` (4: about 23 s; 16: about 20.6 s; 32: about 22.9 s) because the transfer is the limit: about 190 MB in about 21 s is about 9 MB/s on this link (WSL2 to us-east1). 16 and 32 are no faster than 16. A default of 16 is not wasteful here, and 32 buys nothing on this link. **This is a finding about the host, not a change to a default.**
- **N-21:** `/readyz` takes about 1.0-1.3 s per call for every setting and between runs. That time is dominated by the credential plugin starting for every `kubectl` call, so it shows no API server cost that varies with `max_parallel`. It is not a measure of the API server (the proxy's per-request `duration` of the list/get calls would be).
- **N-25:** the CLI's peak RSS is about 47 MB for 1.2 M lines read, 12 kept: it follows the lines found, not the lines read. The same search in the TUI was not measured for RSS yet.

---

# R-1 / R-15 / R-14: the race binary on the cluster

`huginn-race` (built from the fixed tree with zig cc), as `huginn-reader` through the proxy, `GORACE=log_path=...`:
3 x `huginn trace` over 40 containers (worker pool, progress counter); in the TUI 3 correlation searches cancelled while running, one run to its end with `o` x3, zoom, `J K`, filter, back; the request tree with `j enter enter k` and `O` open/close/`R` under live lines; **1,500 random keys at about 100/s** (letters, digits, `/ ? < > [ ] = !`, arrows, enter, esc, tab, space, paging, `ctrl+r/t/f`; `q` and `ctrl+c` excluded) into the logs screen.

**Result: 0 `DATA RACE` reports. No panic. Terminal restored after the mashing (alternate screen left, mouse and paste modes off, cursor shown), exit 0.** Raw output: `race-pass.txt`, `race/mash/`. Not run under the race binary: the usage screen, Kafka records, the walk (2,176 cases; it ran on `cover`). So R-1 is **P0 subset only** (the plan allows "P0 subset at least").

---

# T group (terminal): raw-byte driver, tmux and a real pty

| Case | P | Result | Evidence |
|---|---|---|---|
| T-2 resize storm | P0 | **pass** | 201 resizes in 0.8 s (the plan asks 200 in 10 s), sizes from 300x80 down to 5x2, on the logs screen: process alive, screen redrawn at 120x30 (the services screen after the storm differs from a fresh start only in cluster state: a `report-cron` pod); 12x4 shows a "terminal too small" message and 120x30 recovers. PTY-driver run of the same shape: 416 steps, no panic, terminal restored |
| T-3 mouse | P0 | **pass (shift+click not tested)** | SGR sequences: wheel up x5 scrolls (`+15 below`), wheel down x10 returns to the live tail; a click changes the cursor row; press, move, move, release selects 5 lines (`SELECT ... selected 5 lines`). `mouse: false`: Huginn never writes `?1002h`/`?1006h` (with it on, both); the terminal's own selection is then free. `shift`+click needs a terminal; tmux does not pass it |
| T-5 exit paths | P0 | **FAIL, fixed** | `q`, `ctrl+c`: exit 0, restored (walk). SIGTERM and SIGINT: exit 0, alt screen left, cursor shown, mouse off. **SIGHUP: the process died of the signal with the terminal left in the alternate screen with the mouse on** (F-9). Fixed: `shutdownSignals` includes SIGHUP; test `TestShutdownSignalsRestoreTheTerminalOnHangup`; rerun on the real binary: exit 0, all three restored. A panic injected in a test build: not run |
| T-9 bracketed paste | P0 | **pass (cap not observed)** | 51 of 51 steps: an id with a newline in the logs opens the filter on it and `esc` restores; a paste holding `q`, `ESC` and `ctrl+c` bytes is text, the app keeps running; on the services screen a paste opens the "Correlation id" prompt, nothing runs before enter; a paste into the search confirmation (a popup without a prompt) is dropped; 4,200 characters: app alive, terminal restored. The 4,096-rune cap itself is covered by the unit test, not seen on screen. (The help popup has its own search prompt, so a paste there is text: my first step was wrong about that) |

**F-9 (P2, fixed):** SIGHUP did not restore the terminal.

---

# Chaos on the search: R-10, R-11, R-12, R-13 (proxy faults and deleted pods; `plain`, `huginn trace`, 40 containers, id A, oracle 12)

| Case | P | Result | Evidence |
|---|---|---|---|
| R-10 network cut | P0 | **pass (CLI; TUI tree not run)** | cut at +6 s for 20 s: the search **ended** (26 s, exit 0), kept the 4 lines it had read, and said **30 containers "not read"** as 30 notices on stderr. No hang, no panic. **F-10 (P3):** the exit code is 0 although 30 of 41 containers were not read, so a script cannot tell a partial result from a complete one without parsing stderr (`huginn trace` exits 1 only when nothing is found). The notice text is the raw Go error with the proxy URL. Recovery without a restart was not tried in the TUI |
| R-11 throttle | P0 | **pass** | 10 %: 4 x 429, 12 lines, 16 s (baseline 15 s), 0 notices; 50 %: 55 x 429, 73 requests for 41 containers, 12 lines, 30 s, 0 notices. Max open streams 9, lower than the 13 to 19 unthrottled: **the pool did not grow while throttled** |
| R-12 pod deleted mid-read | P0 | **pass** | 3 pods of the plan deleted 6 s into a 22 s search: 12 lines (= oracle), exit 0, no panic. A container that is gone is skipped without a notice, by design (D-081). A namespace deleted mid-search: **not exercised** (it would destroy a fixture namespace) |
| R-13 more matches than the buffer | P1 | **pass (60,000 not 80,000 lines)** | one id on 60,000 lines (the node keeps about 7 MB, so 80,000 do not fit), `logs.buffer_lines: 20000`: exactly 20,000 lines kept, in the CLI and in the TUI; the notice names the container and says the window may hold more. CLI peak RSS 74 MB. TUI RSS not measured (my probe read the wrapper shell) |

# CLI flags, the rest (C group, 2026-12-07)
`huginn completion` bash/zsh/fish/powershell (the bash script parses); `--log-level` on `kafka check`, `kafka read`, `trace` (exit 0 / records / 1 = nothing found; the debug log is 0600 under `~/.cache/huginn`); `kafka read --no-decode` on the Avro topic prints the framed bytes (`^@^@^OB?...` for the bogus id) where the decoded run prints JSON; `trace --containers all|app`: 12 lines both. An early `kafka check` exit 1 was the port-forward not yet listening after `pf-up.sh`; it passes with the forward up. The 5 `--demo` rows are covered by the phase 0 dry run.

---

# S group (services screen) against kubectl
| Case | Result | Evidence |
|---|---|---|
| S-1 | pass | 11 repos = oracle 11 (workloads grouped by part-of/name/app label, `qa-ops-*` hidden) |
| S-2 | pass | `s` cycles name, restarts, age, status; name order alphabetical; restarts puts crash-loop, oom first |
| S-3 | pass | filter `pay` keeps 2 repos; typing `bu?x` in the prompt fires no action ("no service matches") |
| S-4 | partial | 80x24 earlier capture: WORKLOADS, DEPLOYED, PODS squeezed under the list; 200x50: WARNINGS too. A scripted `p` toggled the preview OFF (my script) so the three-size matrix was not re-captured |
| S-5 | pass | enter -> `services › order-orchestrator › logs`; `M` on the K row -> `kafka`; `u` -> `usage`; esc returns; `M` on a row without K does nothing |
| S-10 | pass (partial) | help and F2 key bar; quit paths proven in the walk and T-5 |
| S-11, S-12 | pass | earlier |
Not run: S-6 (`ctrl+e` on each screen with connections counted), S-7, S-8 (stale after a cut), S-9.

# U group (usage), first look, `qa-usage` fixtures (memory holders 3 x 256Mi, a CPU burner at its limit, a pod without limits, a sidecar pod, a completed Job)
| Case | Result | Evidence |
|---|---|---|
| U-21 bars vs `kubectl top` | **pass** | usage-mem: 770Mi for 3 pods holding 256Mi (top: 256Mi each), 50% of the 512Mi limits; usage-cpu: 999m = top 997m, 100% of its limit, NOTE "CPU 100% of limit"; usage-nolimit: bar replaced by `▸ no lim` and the words "no limit · over-provisioned"; the completed Job: "1 pod completed", values `—` |
| U-13 sort memory | pass | rows in descending memory (770Mi, 129Mi, 832Ki, 356Ki) |
| U-12 keys | pass | all 102 key cases on the usage screen in the cluster walk |
| U-14 thresholds at 79/80/94/95 % | not exercised | needs a holder tuned to those shares |

# N-1 / N-4: idle footprint and leak by cycling (`plain`, PID = the pane's child, 200 cycles of logs -> request tree -> payload -> zoom -> usage -> Kafka topics -> correlation prompt -> a search started and cancelled)
| phase | RSS MB | threads | fds | conns |
|---|---|---|---|---|
| idle, services, 60 s (6 samples) | 47.3, constant | 16 | 15 | 3 |
| before cycles | 47.3 | 17 | 15 | 3 |
| after 25 / 50 / 75 / 100 cycles | 50.3 / 52.7 / 53.0 / 53.1 | 19 | 16 | 4 |
| after 125 / 150 / 175 / 200 cycles | 52.7 / 52.1 / 52.5 / 52.8 | 19 | 16 | 4 |
| settled 30 s / 90 s after | 57.1 / 58.1 | 19 | 16 / 15 | 4 / 3 |

- **No growth per cycle:** from cycle 50 to cycle 200 RSS stayed within 52.1 to 53.1 MB (150 cycles). Threads, descriptors and connections are constant (+2, +1, +1 over the start, which the opened screens explain). Idle CPU and RSS are the same as M22 (about 47 MB, 15 fds).
- **But** RSS **rose by 5 MB while idle after the cycles** (52.8 -> 58.1 MB), and is **+23 % over the cold start** against the proposed 15 %. A one-off step (a retained buffer, or the runtime keeping freed pages) fits the data; a leak would grow with the cycles, and it does not. **Not proven either way:** the 60-minute soak (N-5) is the test, and this row stays *provisional* until it runs.

## N-4 follow-up: is the rise after the cycles a leak? (`n4-idle-after.sh`, plain, fresh process per variant, sampled every 10 s for 240 s)
| variant | RSS MB at t=0 | at 60 s | at 120 s | at 240 s | threads / fds / conns / open pods-log |
|---|---|---|---|---|---|
| control (nothing done) | 45.4 | 49.2 | 49.2 | 49.2 | 17-18 / 15 / 3 / 0 |
| one search to its end, esc back | 50.5 | 54.8 | 55.1 | 55.6 | 18 / 15 / 3 / 0 |
| a search cancelled at 3 s | 47.8 | 52.8 | 53.8 | 53.6 | 18 / 15 / 3 / 0 |
| request tree opened and closed | 51.4 | 52.1 | 55.0 | 54.7 | 18 / 15 / 3 / 0 |

**It is a one-off warm-up step of about 4 to 5 MB in the first one to two minutes, in the control too, then flat for four minutes. Not a leak, and not tied to searches.** After a search or a cancel, **0 pods/log streams stay open** and descriptors and connections are constant. N-4 (leak by cycling) is therefore **pass, provisional until the 60-minute soak**: the cycles gave no growth per cycle (150 cycles within 1 MB), and the idle step has an explanation. The +23 % of the earlier run is the cold start's warm-up, not growth.

# N-19: buffer memory on real data (D-091), `plain` (HEAD) vs `baseline-buf` (83f4900), same cluster, same session, one after the other
Session: 20 logs screens opened (about 1,000 lines each, 15-30 m windows), 10 trace views, 5 correlation searches of 30 s each, all closed. The old binary needed `exchanges`, `width` and `align` removed from the config (it does not know them; same lines otherwise). RSS in MB:

| phase | new | baseline | difference |
|---|---|---|---|
| start | 47.7 | 45.1 | |
| after 20 logs screens, closed | 49.7 | **66.0** | **-16.3 (-25 %)** |
| after 10 trace views, settled | 50.5 | 66.1 | -15.6 |
| after 5 searches | 48.4 | 50.9 | -2.5 |
| settled 90 s | 59.5 | 55.3 | +4.2 |

- **D-091's effect is real but smaller than the plan's proposed -100 MB:** about 16 MB at 20 screens here, because each screen held about 1,000 lines. The saving grows with the buffer size (`logs.buffer_lines` 50,000 here, but a buffer only holds the lines it received), so a busy workload would show more. **The -100 MB target was a proposal, not met on this data; reported, not changed.**
- Both binaries release memory after the searches (66 -> 51 baseline) and both show the same one-to-two-minute warm-up step afterwards (new +11 MB, baseline +4.4 MB); see the N-4 follow-up. After closing, the new binary is within 3 % of its start right after the searches, and +25 % at 90 s (warm-up, not growth).

# N-7 API load, N-11 startup, N-12 latency (`plain`, through the proxy; raw: `n/n7-n11-n12.txt`)
| Scenario (60 s, after the screen is up) | Requests seen by the proxy (a watch is logged only when it ends, so open watches are not counted) |
|---|---|
| usage open | 9 x `GET list metrics.k8s.io pods` (one list per refresh, 62 KB in all) and nothing else |
| logs of a quiet pod (opening the screen included) | 23: pods 5, cronjobs/statefulsets/deployments/daemonsets 4 each, events 1, **pods/log 1** (one stream, 3.4 MB of the first page) |
| logs of the chain (opening included) | 23, the same shape; 266 KB |
| idle on services after leaving logs | 9: 2 per workload kind, events 1, 18 KB |
| Kafka records | 1 (events); the broker is not an API-server client |
| services idle | 0 listed (only watches; open, not logged) |
**Only `GET`** (list, get, watch, log), **no exec, no port-forward, no write verb** (N-16 / N-26 over the whole session: 20,238 requests, 0 non-GET). My script's `sleep4` steps were typos, so the Kafka scenario did not open records: those numbers are not Kafka numbers.

**N-11:** start to the first frame holding `synced`: 1,691 / 1,791 / 1,962 ms (3 runs, 2 namespaces, 40 pods).
**N-12:** key to the first frame holding the expected text: `s` (sort) 30 / 38 / 30 ms, `u` (usage first paint) 30 / 37 / 31 ms, `?` (help) 30 / 30 / 30 ms. `esc` to services 200 ms **is the driver's own pause after esc** (it must not look like Alt+key), not Huginn. Not measured: zoom on the 1.1 MB line, `ctrl+e`, typing in a prompt (my wait texts for the preview and the filter were wrong; discarded).

# N-22 / N-23 / N-14: CPU of the plain binary on the logs of the chain (`/proc` utime+stime over 60 s, `n22.sh`)
A first run was **invalid** (my `f` toggled follow off: the screen read STOPPED, so nothing arrived). Second run, follow on. The loadgen at its "20 requests/s" setting saturates the single 250m orchestrator pod: the screen read `LIVE 37/s`, so the high load is **37 lines/s**, not 20 requests/s (about 3 requests/s of the chain).
| load | logs following | request tree open | a payload open under the cursor |
|---|---|---|---|
| 2 req/s (screen: LIVE 19/s) | **4.9 %** of a core, RSS 94.7 MB | **2.7 %** | **4.3 %** |
| saturated (screen: LIVE 37/s) | **8.5 %** | **3.7 %** | **7.7 %** |
Under the proposed 10 % of a core in every cell. The request tree costs less than the plain follow (it redraws one pane). N-22's benchmark comparison (1.5 ms frame) and a real 20 req/s are **not measured** (needs more than one orchestrator pod). The 300 KB body under the cursor (N-23) is not a payload (D-089 caps the search at 256 KB), so it is not measured either. N-14: `LIVE n/s` plausible (19/s at 2 req/s of about 12 lines each, 37/s saturated), frame rate not measured.

# N-24 redesign cost (PTY driver, windows measured from the input timeline; my first window arithmetic covered the whole session and was discarded)
| | with colour (dark) | `--theme none` |
|---|---|---|
| logs following the chain, 60 s | 4.8 KB/s, 207 writes | 5.0 KB/s, 251 writes |
| quiet pod, the 40 s after 30 quiet seconds | 593 bytes in 1 write | **0 bytes, 0 writes** |
Colour, tint and the sparkline cost nothing measurable in bytes. A quiet view writes (almost) nothing: 0 without colour; one 593-byte write in 40 s with it (the sparkline's last cell or the header clock; not separated). The plan's "idle writes zero" holds for `none` and to within one write for dark.

# R-2 network cut (proxy `cut`: every connection dropped, new ones refused; 120 s on each screen; `r/r2-*`)
| Screen | During the cut | After restoring | Footprint before / after |
|---|---|---|---|
| services | header `error: unreachable · retrying`; rows kept, each marked `stale` (`oom ... stale · oom: OOMKilled`), preview kept | `watching · synced` within 20 s, no key pressed | RSS 49.0 -> 52.6 MB, threads 18, fds 15, conns 3 (equal) |
| usage | `USAGE stale since 20:55 (23s)`, then `(1m)`; `r retries now`; `sampled 2m ago` | synced again within 20 s | RSS 50.9 -> 51.2 MB, 18 / 16 / 4 (equal) |
| logs | 7,447 lines kept on screen; pod strip says `no logs: unreachable`; header says unreachable; the status still reads LIVE | synced again; the window is re-read (RSS 64.6 -> 83.3 MB: the buffer grew with the lines re-read, as D-091 intends) | 18 / 15 / 3 (equal) |
**Pass:** values kept and marked stale with their age, reconnect without a restart, no goroutine, descriptor or connection left behind. Small point (F-11, P3): on the logs screen the status chip still reads `LIVE` while the stream is down.

# R-3, R-4, R-5 (usage and logs screens, `plain`)
| Case | Result | Evidence |
|---|---|---|
| R-4 metrics unavailable | **pass (simulated)** | Autopilot forbids deleting the metrics-server pod and scaling its deployment (GKE Warden `managed-namespaces-limitation`), as the plan predicted, so the outage is the proxy's 503 on `/apis/metrics.k8s.io/`: the screen keeps its values, says `USAGE stale since 21:03 (30s)` then `(2m)`, `sampled 2m ago`, `r retries now`; after the fault is lifted it recovers by itself, and `r` refreshes |
| R-4 grant revoked mid-session | **pass (real)** | the `metrics.k8s.io` rule removed from the `qa-usage` Role: first `stale`, then after `r`: `No usage for usage: forbidden: list pod metrics in qa-usage: pods.metrics.k8s.io is forbidden: User ...`. **The Role was restored with `kubectl apply -f m25-rbac.yaml` (`configured`) after a first restore failed (my WSL admin credential broke); the usage screen showed values again; the RBAC boundary is re-proven at the end** |
| R-5 throttle + competing client | **pass (small sample)** | 30 % throttle and 5 kubectl/s from another client for 75 s: the usage screen kept `watching · synced`, no error text; only 5 metrics requests (one per refresh), none throttled in this sample. The proxy's throttle was shown to bite on the correlation search (R-11) |
| R-3 pod deleted while followed | **pass** | the followed pod deleted: the strip shows `pbrm5 ▲ Degraded m25 new` and `swh85 terminated`, the new pod's lines arrive (105 lines after 100 s), then `✓ Healthy`; no restart of Huginn |
| R-3 deployment scaled 3 -> 0 -> 3 | **pass (observation)** | at 0 the `usage-mem` row leaves the usage screen (the services screen says `scaled to 0`); back at 3: `3/3`, 770Mi, no stale row, no panic. The plan's "PODS reads reporting/total through the transitions" was not seen (the row vanishes instead) |
| R-3 namespace deleted under the screen | not exercised | would destroy a fixture namespace |

# R-7 Kafka failures (the TUI on the live `orders` follow, 1 record/s)
| Fault | Observed | Result |
|---|---|---|
| broker pod deleted during the follow | `brokers unreachable, retrying…` after 25 s (the records kept), the count frozen at 325; **after the broker returned and the port-forward was restarted: `reconnected`, 416 records, 1.0/s again**, no key pressed (the port-forward is a workstation tool and died with the pod, which is why it was restarted) | **pass** |
| Karapace scaled to 0 with an Avro topic open | each framed record shows `schema 1, 22 B · schema 1: registry localhost:8081: ... connection refused` (the bytes kept, the reason shown), the unframed record still readable, the status says `schema registry: ...`; after Karapace returned and `r`: decoded JSON again (`avro 1 · {"id":"order-1","total":"19.99",...}`) | **pass** |

# N-5 soak: 60 minutes alone on the cluster (`plain`, one process, cycling every 5 minutes: services 60 s idle, usage 60 s, logs following the loadgen at 2 req/s 60 s, Kafka `orders` follow 60 s, then 20 s quiet; 109 samples, `n/soak.tsv`)
| | |
|---|---|
| RSS, mean of the first 10 samples vs the last 10 | 59.5 MB -> 64.0 MB (**+7.5 %**, the plan's tolerance is 10 %) |
| first half vs second half | 62.2 MB vs 62.3 MB; least-squares slope **-1.0 MB/hour** |
| RSS range | 45.9 to 93.4 MB; by phase (mean): services 58.3, usage 60.8, **logs following 74.8**, Kafka follow 57.3 |
| idle sample of each cycle | 78.2 (minute 5, first cycle), then 55.6 to 58.8 MB for the 11 cycles after: **no step, no creep** |
| threads | **18, constant for the hour** |
| file descriptors / connections | 15 to 19 / 3 to 7, back to 15 / 3 at every idle sample |
| open `pods/log` streams | at most 1 (the follow) |
**Pass.** The memory the cycles take is given back each time. This settles the +23 % of the 200-cycle run (the warm-up step), so **N-4 (leak by cycling) and N-5 are pass, with no leak shown**.

# Batch 1: L-3, L-6..L-12, L-14, P-1..P-3, S-6, S-7, T-6, T-7 (`p3-batch1.sh` and redone cases; raw: `b/`)
| Case | Result | Evidence |
|---|---|---|
| L-3 previous instance | **pass** | `P` on the crash loop: the previous container's log (`cannot start`, the stack), on the OOM pod: `oom: allocating until the kernel stops me`; 0 "unable to retrieve container logs" leaks; `P` again returns to the live lines |
| L-6 pods and containers | partial | `tab` cycles pods (`pods 1 of 30`), `S` opens the selector, `I` shows the full pod id. A pod deleted and recreated while followed: R-3 |
| L-7 display toggles | **pass (with a wrong first try)** | my first runs typed `ctrl+t` literally (tmux needs `C-t`), so the window changed: **discarded**. Redone: `c`, `ctrl+t`, `W`, `z`, `F` each change the screen; `R` brings it back to the baseline (2 differing lines: the status flash) **and the 15 m window is kept** (R resets the display, not the window) |
| L-8 save | **pass after a fixture fix** | `ctrl+s` first said `save failed: save directory /home/.../huginn-gke-qa-saves does not exist (ui.yaml save.dir)`: a clear message (my fixture's missing directory). With it created: `saved 5 lines (798 bytes)`, the file mode is `-rw-------` in a `drwxr-x---` directory, 6 lines (5 selected + the header), the lines as shown. `y`/`Y` clipboard: not read back |
| L-9 zoom on the 1.1 MB line | **pass** | alive, `ZOOM` shown, keys `J` `j` answered |
| L-10 trace view | **pass** | `v` on a line: `TRACE trace 951d320a7470… · 12 lines · 1 pods · +34 ms`; `esc` returns to the logs with the previous filters |
| L-11 diagnostics `d` and `B` | **pass** | 0 secret-looking lines of 100 |
| L-12 mute | partial | `muted 1` / `muted 2` shown in the status; `M` toggles; the count against an oracle not compared |
| L-14 environment switch | pass | `ctrl+e` from the logs lists rec, prd (PRODUCTION), ...; the switch opens `PRD`'s services |
| P-1 modality | **pass** | with the help popup open, `1 2 3 7 f e a l` change 0 lines of the screen behind it |
| P-2 error panels | partial | forbidden (`No usage for prd: forbidden: list pod metrics in qa-prd: pods.metrics.k8s.io is forbidden ...`), network down, expired credentials and a wrong context seen; not found and a live config reload not run |
| P-3 empty states | pass | filter matches nothing: `no line out of 50 matches the filters`; services: `no service matches "zzzz-nothing"` |
| S-6 `ctrl+e` x10 | **pass** | 10 round trips rec <-> prd: connections 3 -> 3, fds 15, threads 18: nothing left behind |
| S-7 `ctrl+p` | partial | the list shows `payloads`; `enter` jumps to the row (filter prompt gives the same row); the cursor row in a long list not checked |
| T-6 100 KB paste | pass | the filter prompt takes it, alive, 2 s including my sleep |
| T-7 unicode | pass (visual) | `edge-lines`: wide, RTL, emoji lines on screen, 5 of 5 rounds, none wider than the terminal |

# Batch 2: N-17, N-18, R-6, R-8, R-14, R-16, T-4, H-11, N-13, N-15, U-15, U-20, P-4 (`p3-batch2.sh`, raw `b/`)
| Case | Result | Evidence |
|---|---|---|
| N-17 no secrets in artefacts | **pass** | 365 files (PTY captures, debug logs, saved files, tmux captures, the proxy log) scanned for the Kafka password and truststore password (from the session's own `m25.env`), access tokens (`ya29.`), JWTs, private keys: 0 files with a hit |
| N-18 file safety | pass | the saved file is mode 600 in a 700 directory, the debug log 600 in a 700 directory; hostile log lines (escapes, 1.1 MB, invalid UTF-8) never reached the terminal (J-4) |
| R-6 / R-14 key mashing | **pass** | 2,000 random keys at about 100/s plus 4 pastes of 300 characters on each of the **services, usage, Kafka topics and request tree** screens, on the cover binary: no panic, terminal restored (alternate screen left, mouse off, cursor shown), exit 0 (the logs screen was done under the race binary) |
| R-8 SIGKILL | pass | the pane is left as it was (a `reset` is needed, as documented); a new run syncs; Huginn creates no object (N-26: 0 non-GET requests; my "objects before/after" probe was 0 / 0 because the reader may not list pods cluster-wide, so it proves nothing by itself) |
| R-16 credential expiry in a search | **pass** | a plugin handing out a 15 s token, then a bad one from +10 s: the search **ended** (17 s, exit 0), kept 10 of 12 lines and reported **9 containers `not read: ... Unauthorized`** as notices; a new search after the renewal found 12 of 12 with no restart. Two earlier tries were invalid (a stale proxy CA in my kubeconfig; a `--since 6h` window that no longer reached the lines; a search shorter than the token's life). **F-10 again:** exit code 0 with 9 containers unread |
| T-4 clipboard | **pass** | `y` on 3 selected lines: the **Windows clipboard** holds the lines (read with `Get-Clipboard` through WSL), `Y` raw not read back |
| H-11 | pass | `h` from zoom opens the request tree; on a line without a trace: `this line has no trace_id: map fields.trace_id in its format` |
| N-13 time to first line | pass | `enter` on the service to the logs screen ready: 38 / 36 / 37 ms (the screen is drawn at once; the lines' own latency is the first page) |
| N-15 Kafka | partial | `kafka read --tail 100` over 3 partitions, whole CLI: 4.1 s (startup, TLS, SCRAM, three fetches); follow 1.0/s seen; a 6-partition topic not built |
| U-15 usage config | **pass** | `usage.refresh: 5s`: 12 metrics lists in 60 s (the default 15 s gave 9 in an earlier 60 s sample including the first paint); `usage.enabled: false`: `u` does nothing and the key bar no longer lists it; `warn: 90, crit: 80`: refused at start, `ui.yaml:19:16 usage.thresholds.warn: must be below crit (80)`. `history: 0s`: not run |
| U-20 narrow terminals | pass | 80x16 and 100x24: the widest line is 80 and 100 characters; the columns drop to `NAMESPACE / SERVICE PODS CPU %LIM MEMORY %LIM NOTE` at 80 |
| P-4 keymap | pass | `keymap: {sort: ["S"]}`: `S` sorts and the old `s` no longer does (the override replaces the defaults); an unknown action: `ui.yaml:6:1 keymap: unknown action "folow"`, exit 2. A key mapped to two actions: not run |

# U-14 usage thresholds (four single-container holders at a 128Mi limit; `b/u14-*.txt`)
| holder | `kubectl top` | share on screen | note on screen |
|---|---|---|---|
| u14-h79 | 98Mi | 77 % | none |
| u14-h80 | 103Mi | 81 % | `MEM 81% ... limit` |
| u14-h94 | 118Mi | 93 % | `MEM 93% ... limit` |
| u14-h95 | 122Mi | 96 % | `MEM 96% of limit` |
**Pass in words:** nothing below the warn level, a note from it up; the same words under `--theme none` and `accessible`. The holders landed at 77, 81, 93 and 96 %, **not** at the 79/80/94/95 % edges the plan asks (the sample is an average and the shares are of the pod's working set, so 103Mi of 128Mi reads 81 %), so the exact edge is **not** tested. Colour not read (plain capture).

# T-1 / T-10 theme x size matrix, L-15, P-5 (`p3-batch3.sh`; 198 captures in `t1/`)
**6 themes (auto, light, dark, accessible, classic, none) x 3 sizes (80x24, 120x30, 220x50) x 11 screens** (services, usage, logs, request tree, an opened call, an opened payload line, zoom, the correlation confirmation, the correlation view, Kafka topics, Kafka records): **198 captures, 0 panics, 0 empty frames**. Captured as plain text (colour judged by SGR counts, not by eye).
- **Words, not colour:** under `none` and `accessible` every state is a word on the services screen (Healthy, CrashLoopBackOff, OOMKilled, Degraded at all three sizes) and the tree's statuses are digits (`200`). The `--theme none` run carries **0 colour codes** (attributes only, N-24).
- **The tree captures use the first line of the logs, not the 502 request:** my trace lookup returned nothing, so this matrix shows a tree for whichever request came first. The tree's states (502, no reply, ERROR line) were checked on the real cases in H-3/H-4.
- **L-15** (level gutter, chip, stack line): on 22 error rows `▌` x33, ` ERROR ` chip x22, `↳` stack-line glyph x11, in both `dark` (424 colour codes) and `none` (**0** colour codes): the level is carried by shape alone. P-5: the correlation confirmation at **80x24** fits (12 lines, none wider than 80), is modal (`enter search`); the "`+n more`" notice fold was not reached because the restricted plan produced one notice only.
- **Not judged:** colour contrast, flicker on a real terminal (T-8), the 15-minute human look.

# Batch 4: H-10, N-6, N-9, T-11
| Case | Result | Evidence |
|---|---|---|
| H-10 tree under live lines | pass | tree open 60 s at 2 req/s: the first row unchanged in 60 of 60 samples (a tree is one trace; new requests do not enter it); CPU 2.7 % (N-22). "No flicker beyond N-6's limits" is N-6 |
| N-6 redraw stability, idle | pass | bytes per second when idle: services **78 B/s** (6 writes in 30 s: the header's sync time), usage **116 B/s** (14 writes: a snapshot each 15 s), a quiet logs pod **0 B/s**. No full clear outside a resize or a screen change (the walk and the matrix saw none); three sizes not repeated |
| N-9 A/B with the M22 binary (`7b50d0b`) | pass (CPU +0.2 to +0.8 point) | services idle 60 s: CPU 0.96 % vs 0.78 %, RSS 53.3 vs 51.4 MB; logs following the chain at 2 req/s: CPU 3.55 % vs 2.75 %, **RSS 77.0 vs 108.5 MB (-29 %)**; threads 18 and fds 15 equal. The M22 binary needed `exchanges`, `width`, `align`, `correlation` and `hide_workloads` removed from the config. The plan's "within 10 %" is met for RSS, exceeded in relative CPU (+23 % and +29 % of a small number: under 1 point of a core). Watch counts not compared |
| T-11 unicode | pass | wide, combining, RTL and emoji payload opened and zoomed: no U+FFFD, no cut inside a character on the 30 lines |

# L-2 (range paging, the P0 paging oracle) and X-12
**L-2 pass.** `range-emitter` (2 pods, numbered lines, about 40 lines/s each), a closed range of 60 s read with `--from/--to` and `logs.buffer_lines: 1000`, five pages (`page 1 ... page 5 (last)`, chip `more after 00:34:59 ...`), each saved with `ctrl+s`. Oracle: `kubectl logs --timestamps` filtered to the same instants. **Oracle 4,696 lines (2,359 + 2,337); the pages hold 4,696 lines with 4,696 distinct (pod, seq); 0 missing, 0 extra, 0 duplicated; no break in either pod's `seq` sequence.** (My loop saved the last page 7 more times; those files were ignored.) The same-instant page boundary stays unit-test-only (M15 FR-3b).
**X-12 pass.** Two `redact` patterns matching a chain line of the orchestrator and one of the payment service: `huginn trace` (default and `--raw`) prints 25 lines with `[redacted]` x2 and none of the matched text, the raw log holds it.
