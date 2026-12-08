# M25 QA — Real GKE: the whole TUI again, with everything built since M22 (design)

Status: **design only, not executed.** Written on 2026-12-06. No cluster has been created and no cost incurred by writing it. The run is a separate session, started by the owner (§11).

**Goal.** One session on a real GKE Autopilot cluster that covers, with evidence:

1. **The whole TUI surface again**, on the code of today: every screen, popup, key, state, flag, theme and size. M22 ([design](M22-gke-full-qa.md), [report](../../deploy/gke-qa/M22-QA-REPORT.md)) was a partial run. It merged 70 % statement coverage of the TUI, never deployed Kafka or the Spring trio, did not build the race binary, and left 60 TUI functions at 0 %. Those gaps are closed here or given a written reason.
2. **Everything built since M22, on real data**:
   - **The correlation search** across namespaces: `ctrl+g`, `ctrl+x`, `huginn trace` and `correlation.id_fields`, with adaptive workers ([D-081](../DECISIONS.md), D-082, D-084…D-087). Each of these decisions reads "to verify on a real cluster".
   - **The request tree** `h` (D-090), built from the lines a real HTTP logging library writes.
   - **JSON and SQL payloads** `O` (D-089), as a real ORM logs them.
   - **The redesign** (D-088): gutter, badges, glyphs, tint and sparkline.
   - **Usage bars** (D-080), **`hide_workloads`** (D-079), **paste** (D-083), the **COMMIT line and merge commits** (D-077, D-078).
   - **Buffers that grow with their lines** (D-091).
3. **The non-functional requirements** of M22 again, with the parts M22 could not measure:
   - the per-verb API count during a correlation search;
   - the race binary on the cluster;
   - the A/B of buffer memory on real data;
   - the cost a correlation search puts on the API server and the kubelets.

"100 %" is defined in §1. It does not mean "every statement executes".

## 0. What this reuses, what is new

| Already built — reused, not rebuilt | New in this session |
|---|---|
| GKE Autopilot, `us-east1`, `huginn-reader`, impersonated kubeconfig, WSL + tmux, unconditional teardown (M15 §1, §9; M22 §9) | **The ledger tool** M22 designed but did not build: built and dry-run on `--demo` in phase 0, before any cost (§1) |
| Fixtures: crash loop, OOM, sidecars, `range-emitter`, `deploy-*`, `noisy-fixture`, Kafka + Karapace, usage fixtures, `qa-scale` (`deploy/gke-qa/*.yaml`, `m22-scale-fixture.sh`) | **The HTTP chain fixture** (§3): three Spring services calling each other over HTTP, with structured HTTP logging, SQL logged as JSON, a shared trace id, a correlation id, and failures on purpose. The M22 trio only logs on a schedule, with no HTTP, no bodies and no SQL |
| `tools/m22-apiproxy.go`: a recording API proxy (`requests.tsv`) with the `cut` and `metrics503` faults. It replaced audit logs and `mitmproxy` in M22 | Proxy additions: **concurrent `pods/log` streams over time**, and a **`throttle` fault** (429 with `Retry-After`) for the correlation search (§5) |
| `m22-drive-lib.sh` (`key`, `snap`, `start`), `m22-drive-walk.sh`, `m22-sample.sh`, `m22-summarize.sh`, `m22-scan-secrets.sh` | **A PTY driver that writes raw bytes** (SGR mouse events, bracketed paste, a 4 KB paste, invalid UTF-8). `tmux send-keys` cannot send mouse events, which left `mouse.go` at 0 % in M22 |
| `config-m22` (formats `10-noisy`, `20-spring-json`; layouts) | `config-m25`: `exchanges` rules, `correlation.*` with `id_fields`, `hide_workloads`, a `gitlab:` entry (if D-6), a `production: true` environment |
| In-repo nets of D-091: every key on every screen, random walks, fuzzing, `perf_test.go` budgets | **The same nets on real lines**: a corpus captured from the cluster replayed through them (§1.3, owner decision D-8) |
| M22 lessons, each a preflight check now (§2): `gcc`, `jq`, `kcat` missing; metrics-server not serving for about 5 minutes; `CPUS_ALL_REGIONS` 16; `-coverpkg` needing the module path | |


> **Corrections from the M25 session** (details in `deploy/gke-qa/M25-QA-REPORT.md`): the exit codes are 0 success, **1** a runtime error or a bad argument (an unknown environment, a bad flag value: C-1, C-2), **2** a config problem or no terminal (C-4, C-5), **3** a `huginn trace` that read only part of its containers. Find service (`ctrl+p`), error groups (`E`), diagnostics (`d`) and bug report (`B`) were bound to no feature and were removed (D-093), so S-7, L-11 and the `E` part of L-5 do not exist. A renewed credential (C-9) is only picked up from an exec plugin: a kubeconfig file swapped under a running session is not re-read.

## 1. Coverage model: what "100 % of the TUI" means and how it is proved

### 1.1 Inventory (the denominator), generated, never typed

The ledger tool (`deploy/gke-qa/tools/qa-inventory.go`, written in phase 0) reads the code and writes one row per item. The sizes below were counted on 2026-12-06. The tool counts them again at run time, and its count is the one that holds.

| Set | Source | Size today |
|---|---|---|
| Actions | `Act…` constants in `internal/adapters/driving/tui/keys.go`, with their default keys (`defaultKeys`) | about 90 |
| Screens and popups | types implementing `screen` and the popups: services, logs, zoom, usage, help, request tree, Kafka topics, Kafka records, Kafka zoom; pickers for environment, window, range, level, columns and pods; correlation prompt and confirmation | 17 types |
| Screen modes | the logs screen as live view, paused, range, trace view (`v`), correlation view (`corr`), selection, context; the request tree as empty, opened call, zoom; payload opened | listed by the tool from `layoutScreens` (`layout_test.go`, 50 today) |
| Help groups | `helpActions` in `help.go`: one per screen | 8 |
| States and chips | status chips, empty states, error panels (`errpanel.go`), correlation notices, request tree reasons ("received twice", "no reply", "older than the buffer") | from string tables |
| CLI | root flags (`--config --containers --demo -e --from --log-level --repo --since --theme --to -v`), `kafka check/read`, `trace` (`--yes --raw --id-field --id-pattern --namespace --from --since`), `completion`; exit codes 0/1/2 | `--help` of each |
| Themes × sizes | `auto light dark accessible classic none` × 80×24, 120×30, 220×50, plus 40×10 (the narrow size of the sweeps) | 24 |
| Config variations | `ui.yaml` keymap, `usage.*`, `redact`, `mute`, `containers.yaml`, layouts, **`exchanges`**, **`correlation.*`**, **`hide_workloads`**, **`gitlab:`** | `docs/CONFIG.md` sections |

### 1.2 Ledger and gate

`deploy/gke-qa/m25/coverage.tsv` has one row per item: `item, test id, evidence file, result`. The tool **fails if any row has neither a test id nor a written reason**. It also cross-checks that `keys.go`, the help groups and the README key tables agree: a key present in one and missing from another is a finding.

Phase 0 runs the whole ledger against `--demo`. The tool, the drivers and the evidence layout are proven before the cluster costs anything. Rows that need the cluster stay open, and every other row is filled. M22 designed this step and never built it.

### 1.3 Statement coverage as a cross-check, and the M22 zero list

- **Builds.** The functional pass runs a `-cover -coverpkg=github.com/ghiloufibg/huginn/...` build. The module path is required: the relative form wrote no data in M22. Its data is merged with the unit tests' data using `go test -cover ./... -args -test.gocoverdir`, then `go tool covdata merge` and `textfmt`.
- **Targets** (*proposed*, D-5): the TUI over 85 % merged (M22: 70 %). **Every function that is at 0 % in both the unit tests and the cluster session** comes with a verdict. It is reached by a case added here, dead code to delete, or unreachable without a failure the platform cannot produce, which is then said.
- **The M22 zero list and how each is reached now:**
  - **Trace view** (`trace.go`): the HTTP chain fixture carries trace ids.
  - **Mouse** (`mouse.go`): the raw-byte PTY driver.
  - **Error panels**: the proxy faults, run on the **cover** binary this time. In M22 they ran only on the plain one.
  - **Range popup**: L-2.
  - **`logfilter.go` context helpers**: L-4 with `X`.
  - **Columns** (`toggleColumn`, `togglePod`): L-7.
  - **Kafka screens**: K-*, now deployed.
  - **Usage error and narrow branches**: U-19, U-20 and the throttle fault.
  - **`mutedHelp`**: L-12.
- **Real data through the in-repo nets** (owner decision D-8, a small test-only change). Phase 3 captures a corpus of real lines with `kubectl logs`:
  - the chain fixture, the noisy fixture, edge lines and Kafka records;
  - redacted by `m22-scan-secrets.sh` before it is stored.
  `TestEveryKeyOnEveryScreen`, `TestRandomWalks` (more seeds) and the fuzz targets then run with it as their lines and seeds (`HUGINN_QA_CORPUS=<file>`, skipped when unset). This crosses every key with real shapes at no cluster cost, and runs again after any fix.

### 1.4 Honest limits

Not claimed:
- every statement;
- every combination of states;
- terminals or systems other than those of §3;
- a correlation search's speed on a cluster other than this one (D-087: the limit is the cluster's).

Coverage data is lost on `SIGKILL` or a panic, so chaos cases that kill the process use the plain binary.

## 2. Preconditions and cost governance

- **Credit deadline.**
  - The credit was 256 EUR, expiring **2026-12-26**, last read by the owner on 2026-11-02. M22 then ran with a 30 EUR cap. **The balance is unknown**, and the owner reads it in the Console before anything is created.
  - The run must end, teardown included, **before 2026-12-26**. After that date the same session costs real money (D-1).
  - No cost estimate is made here: none has been checked against current Autopilot prices for `us-east1`. M22 found only `us-west8` pod rates.
- **Tool preflight** (phase 0, a script that fails fast). M22 lost the race pass, the Kafka cases and the Spring trio to missing tools.
  - **In WSL:** `gcc` (race build), `jq`, `kcat`, `docker` or Cloud Build access (fixture images), `go` ≥ 1.26, `benchstat`, `tmux` ≥ 3.4, `python3` (PTY driver), `ss`, `bc`.
  - **Access:** `gcloud` with Artifact Registry rights.
  - The script prints each tool's version into the report.
- **Platform facts to confirm in phase 1, not assumed:**
  - **metrics-server:** wait until `v1beta1.metrics.k8s.io` reads `Available` before any usage case. M22 saw it absent for about 5 minutes.
  - **Quota:** `CPUS_ALL_REGIONS` was 16 in M22, which stopped the scale fixture at 35 of 60 pods. The chain fixture's JVMs need CPU, so either the owner raises the quota beforehand, or the scale fixture and the chain fixture run in different phases (§9). The design assumes the second.
  - **Image pulls** from a temporary Artifact Registry repository, as in M22.
- **Rules carried over:**
  - After any failed `create-auto`, list clusters.
  - Create the impersonated kubeconfig user under its own name before `get-credentials`.
  - Prove the RBAC boundary with raw `kubectl` first.
  - `CLOUDSDK_CONFIG` points at the Windows gcloud config.
  - `MSYS_NO_PATHCONV=1`.
  - Teardown is unconditional, with a second `list` in both regions.
- **Cost-bounded by design:**
  - No public address. Kafka, Karapace and the chain's entry point are reached through `kubectl port-forward`.
  - Nothing persistent. H2 runs in memory.
  - Requests are minimal.
  - The JVM services run at 1 replica, except where a case needs 2 (pod strip, retries landing on another pod).

## 3. Environment and fixtures

**Host.** WSL2 Ubuntu, tmux, the Windows gcloud config, Windows Terminal for the human look (T-8) and the clipboard (O-3 of M22). Only this combination is covered unless the owner adds one (D-7).

**Five binaries from one commit** (the commit is the branch head when phase 0 starts):

| Binary | Used for |
|---|---|
| `plain` (release flags) | every number |
| `cover` | the functional pass and the ledger |
| `race` (`CGO_ENABLED=1 -race`) | one functional pass, P0 subset at least (R-1). Never used for numbers |
| `baseline-m22` (`7b50d0b`, the binary M22 tested) | A/B of the screens that existed then (N-9) |
| `baseline-buf` (`83f4900`, before D-089, D-090 and D-091) | A/B of memory with and without lazy buffers on real data (N-19) |

**Cluster.** One Autopilot cluster in `us-east1`. Namespaces:
- **`qa-rec`** and **`qa-rec2`**: two namespaces of **one** environment, so the correlation search crosses namespaces.
- **`qa-prd`**: an environment with `production: true`, holding a copy of the chain, so a search from `rec` must not read it (scope, D-081) and a search in `prd` always asks first.
- **`qa-restricted`**: no `metrics.k8s.io`, no `pods/log` on one workload, so the search writes a notice.
- **`qa-usage`** and **`qa-scale`**: M22's.
- **`qa-kafka`**.

### 3.1 The HTTP chain fixture (new), the heart of this session

Three Spring Boot services. Source goes under `deploy/gke-qa/services/`: the existing `order-orchestrator` and `payment-service` are extended, and `ledger-stub` is new.

```
loadgen ──HTTP──▶ order-orchestrator (qa-rec) ──HTTP──▶ payment-service (qa-rec2) ──HTTP──▶ ledger-stub (qa-rec2)
                        │ H2 + JPA                              │ H2 + JPA
                        └─ Kafka producer (orders topic)        └─ retries the ledger once on 5xx
```

- **HTTP logging:** Logbook with JSON output. Each request and reply is one line whose structured fields match the `exchanges` rules of `examples/config/formats/spring-json.yaml`: `http.type`, `http.origin`, `http.method`, `http.uri`, `http.status`, `http.duration`, `http.body`, `http.correlation`.
  - **Phase 0 checks this shape** before any image is pushed: does Spring Boot's built-in structured logging (`logging.structured.format.console: logstash`) carry Logbook's marker fields? If not, `logstash-logback-encoder` is used.
  - If neither gives the shape, the config is changed, never the code. This is a test of D-090's claim that the rules alone adapt it.
- **Ids:**
  - Micrometer tracing propagates `traceId` across the three services.
  - The orchestrator also sends an `X-Correlation-ID` header that the other services log in their MDC as `correlationId`.
  - The loadgen sometimes **reuses** a correlation id under a new trace, as a client retry would. That is the case `correlation.id_fields` exists for (D-086).
- **SQL:** Hibernate with `show_sql` routed to the logger, `format_sql=true` (the statement stays in one JSON message, D-089), `use_sql_comments` on one service. Queries cover selects with joins, subqueries, inserts, updates and a `with`.
- **Failures on purpose**, each driven by a header from the loadgen so a case can ask for it:
  1. Payment returns 502.
  2. The ledger never answers: a request line with no reply line.
  3. Payment retries the ledger with the same correlation key, so the trace is received twice by `ledger-stub`.
  4. A call made with no correlation header: a line that must stay unpaired.
  5. A body with invalid UTF-8 and an ANSI sequence.
  6. A 300 KB body: payload bounds of D-089 (a search over the first 256 KB: a body over that is **not** offered as a payload, so this case checks that `O` says none and the tree still shows the call).
  7. An exception with a stack trace inside a request.
- **Loadgen:** a `busybox`-class pod with `wget`, at a rate the case sets (default 2 requests/s), plus a burst mode for N-14.
- **The fallback (D-3)** if the JVM images cost too much or take too long: a small Go emitter in a `distroless` image. It writes **the same lines**, recorded from the real services in phase 0 with fresh ids and timestamps, at a chosen rate. The request tree, payload and correlation cases still run against it. The rows that test "a real library's output" are then marked *emulated*, never passed as real.

### 3.2 Other fixtures

- **Existing:**
  - Crash loop, OOM, sidecars, `range-emitter`, `range-flood`, `deploy-*`, `named-pod-fixture`, `noisy-fixture`.
  - `edge-lines`: a 1.1 MB line, invalid UTF-8, escape sequences, `\r`, wide and combining characters, RTL, emoji.
  - The usage fixtures.
  - `qa-scale`, sized against the quota (D-2).
- **Correlation volume (new, a shell emitter):**
  - 30 pods across `qa-rec` and `qa-rec2`, each writing **40 000** JSON lines of about 120 bytes at start (about 4.8 MB), then a line every 5 minutes. **200 000 lines cannot be read back:** `kubectl logs` serves only the newest log file of a container (about 7 MB on this node, measured: a 24 MB log kept its last 7.5 MB, a 33 MB burst kept 7 lines), and a faster trickle rotates the planted lines away within hours. Keep each log under 7 MB and check the oracle first.
  - A known set of ids is planted at known lines, in some pods, so a search has an exact oracle: the planted lines, counted.
  - Used for the adaptive workers (N-20), `max_lines_per_container` cuts and the confirmation threshold (more than 20 containers).
- **`hide_workloads`:** an ops `CronJob` and a `Job` in `qa-rec` matching a `hide_workloads` rule, to be absent from every screen and from the correlation plan.
- **Kafka:** single broker with SASL/SCRAM and TLS, Karapace with Avro and JSON Schema, the orders topic fed by the orchestrator. M22's O-2 (a SCRAM credential rejected) is retried with the exact steps written down.
- **GitLab (D-6):** a GitLab project the owner chooses, with a `gitlab:` entry so the COMMIT line and a merge commit's message show (D-077, D-078). Without one these rows are *not exercised*.

## 4. Functional catalogue

Priority: P0 must pass for the session to count; P1 important; P2 cosmetic or rare. The oracle is the independent truth: `kubectl`, `jq` over `kubectl logs`, the planted ids, the broker CLI.

**Rule for every screen:** walk every row of its help group (`?`) and of the README table once. Every key of `allKeys()` is pressed on every screen at least once by the walk driver (§5). The ledger records which screen and key pairs were reached.

### 4.1 Groups re-run from M22 (C, S, U, L, K, P, T)

The cases of [M22 §4](M22-gke-full-qa.md) are re-run **unchanged in intent**, with these changes:

| Group | Change for M25 |
|---|---|
| C | Add `huginn trace` (X-9…X-12). C-6 (debug log scanned for secrets), C-7 (all `kafka read` flags) and C-9 (expired token, wrong context) did not run in M22: P0 here |
| S | S-11 `hide_workloads`: the matched workloads are absent from rows, counts, preview and usage (CONFIG.md), and from the correlation plan (not documented: observed, a finding if read); a service whose only workloads are hidden disappears. S-12 the D-088 look: glyphs `✗ ▲ ○ ↻ ✓`, group rules, bold only on rows needing attention, dim zeros, coloured PODS, sorted column `▾`, at 80 columns AGE still visible |
| U | U-21 usage bars and state words (D-080) against `kubectl top` at 79/80/94/95 % of a limit; under `none` the bar's state is a word |
| L | L-15 level gutter `▌ ▏`, `ERROR` chip, `↳` stack line, tint on error rows (D-088), also under `none` where the shape alone tells the level. L-16 the activity sparkline: live view only, a red cell for a second holding an error, built from the lines' **timestamps** (oracle: `kubectl logs --timestamps` binned per second), empty after 20 quiet seconds |
| K | M22 never deployed Kafka: the whole K group (M11, M12, M14, M15 cases) is P0 here, on records the orchestrator produces |
| P | P-5 the correlation prompt and confirmation are modal like the other popups; at 80×24 the confirmation shows at most 3 notices and `+n more` (D-084) |
| T | T-3 mouse through the raw-byte driver (wheel, click, drag-select, `shift`+click, `mouse: false`). T-6 becomes T-6/T-9 below. T-4 includes the Windows clipboard read by the owner (M22 O-3) |

### 4.2 X — Correlation search (`ctrl+g`, `ctrl+x`, `huginn trace`; D-081…D-087)

| ID | P | Case | Expected |
|---|---|---|---|
| X-1 | P0 | `ctrl+g` on a chain request line in `qa-rec` | the view lists the lines of that trace from the 3 services in both namespaces, in time order, with origin `namespace/service`; **count equal to the oracle** (`jq` over `kubectl logs` of every container, same window) |
| X-2 | P0 | `ctrl+x`, type or paste an id, `enter`, from every screen (services, logs, zoom, usage, Kafka) | same result as X-1; the prompt keeps pasted text cleaned (D-083) |
| X-3 | P0 | Scope: search from `rec` for an id that also appears in `qa-prd` | **no line and no request to `qa-prd`** (proxy log: zero `pods/log` in `qa-prd`) |
| X-4 | P0 | Confirmation: a search in `qa-prd` (production), and one over more than 20 containers in `rec` | asks first, with the plan's counts; **no `pods/log` request before `enter`** (proxy); `esc` cancels with none |
| X-5 | P0 | What was confirmed is what is read (D-085): delete a planned pod between the confirmation and `enter`; start a new one | the deleted pod is skipped as "no logs"; the new one is not read; `t` re-plans and includes it |
| X-6 | P0 | `correlation.id_fields: [correlationId, X-Correlation-ID]` and the loadgen's reused correlation id under two traces | lines of both traces found by the correlation id; **each line once** when `trace_id` and an id field both carry the id; `ctrl+g` on a line without `trace_id` uses the first id field |
| X-7 | P0 | Every container read once (D-087): a namespace listed twice in `environments.yaml` and in `--namespace` | no duplicated line (oracle counts); planned containers counted once |
| X-8 | P0 | Notices: `qa-restricted` (forbidden `pods/log`), a container cut at `max_lines_per_container`, lines that mention the id without a mapped field | each a notice, said once (D-085), the view still usable; the cut container named |
| X-9 | P0 | `huginn trace <id> -e rec` | same lines as X-1 in `SortCorrelated` order; notices on stderr; exit 0 |
| X-10 | P0 | `huginn trace` on `qa-prd` without `--yes`; on more than 20 containers without `--yes` | refused with the plan in the message, exit non-zero, **no `pods/log`** request |
| X-11 | P1 | `huginn trace` with `--raw \| jq .`, `--id-field`, `--id-pattern`, `--from/--to`, `--since`, `--namespace`; an id found nowhere | `jq` parses every line; flags honoured; nothing found: exit 1, stdout empty |
| X-12 | P1 | `huginn trace` output redaction: an id line with a `redact` pattern in it | redacted as in the TUI |
| X-13 | P0 | The view: `o` cycles oldest, newest, grouped by service; path strip in first-line order; filters, `/`, zoom, select, `y` with origin, `Y` raw, `ctrl+s` | as D-082; `esc` clears filters first, then leaves and **cancels the search** (proxy: open streams drop to 0 within 2 s) |
| X-14 | P0 | Progress (D-084): `scanning 0/n` at once, `lines read` live, the spinner stops when the channel closes | never looks busy while the confirmation waits; ends on its own |
| X-15 | P1 | Ids of fewer than 8 characters, mixed case (D-081's left-out case, recorded not failed), a UUID typed in another case than logged | refused below 8; the known pre-filter limit observed and reported as such |
| X-17 | P0 | Containers that cannot be read (a forbidden namespace, a credential that turns bad mid-search) | the others are read and printed, each failure is a notice naming `namespace/pod/container`, the view and the last notice say `partial result: N of M containers not read`, and `huginn trace` exits **3** (also when nothing was found) |
| X-16 | P1 | `v` and `ctrl+g` inside the aggregated view; `h` inside it | do nothing (D-081, D-090) |

### 4.3 H — Request tree (`h`; D-090)

| ID | P | Case | Expected |
|---|---|---|---|
| H-1 | P0 | `h` on an orchestrator line of a normal request | the request received, its calls to payment with bodies and statuses, their replies; **pairs equal the oracle** (Logbook `correlation` keys in `kubectl logs`, paired by a `jq` script) |
| H-2 | P0 | `enter` on a call: time, pod, rule, body pretty printed; `enter` on a line: zoom; `esc` back with the cursor kept | as D-090 |
| H-3 | P0 | The 502 failure: status coloured by class, the error line in the tree | status as logged; colour **and** word |
| H-4 | P0 | The ledger that never answers | the request shown as "no reply", never paired with a later reply |
| H-5 | P0 | Retry, so the trace is received twice by `ledger-stub`; then a trace not received at all in the lines read | the calls kept side by side **with the reason**, not attributed to one request |
| H-6 | P0 | A call without correlation key | stays alone, never paired by time or order |
| H-7 | P1 | Durations: logged ones as logged; a rule without `duration` | measured between the lines and marked `~` |
| H-8 | P1 | A request older than the buffer (`logs.buffer_lines` lowered to 2 000 under load) | the tree says it is partial |
| H-9 | P0 | Keys faster than frames: `h G k enter` sent in one write by the raw driver | acts on the tree as it is (the D-091 fix), on the real terminal |
| H-10 | P0 | Live: the tree open while the loadgen runs for 5 minutes | rows stable (the cursor's call stays selected), no flicker beyond N-6's limits, frame cost N-22 |
| H-11 | P1 | `h` from zoom; `h` on a line without exchange or trace; from a correlation view | opens; an empty-state sentence; nothing (not offered) |
| H-12 | P1 | Exchange rules edited to a wrong field name (config only) | the tree empty with a sentence; no crash; fixed by config alone |

### 4.4 J — Payloads (`O`; D-089)

| ID | P | Case | Expected |
|---|---|---|---|
| J-1 | P0 | Key bar shows `O json` / `O sql` only on lines that have one; `O` elsewhere says none | on real chain lines |
| J-2 | P0 | `O` on a Logbook body (**the body is a field of the line, `http.body`; D-089 read the message only, so this case failed until `O` also read the body the exchange rules map: D-093**), on Hibernate SQL with `format_sql`, with `use_sql_comments`, on JSON escaped in a string | laid out as D-089; **only whitespace changed**: the shown text with whitespace removed equals the logged message's payload with whitespace removed (script over `capture-pane` and `kubectl logs`), the one-level unescape excepted |
| J-3 | P0 | Zoom: `JSON` / `SQL` sections always shown | same check as J-2 |
| J-4 | P0 | Invalid UTF-8 and ANSI inside a body | bytes kept as the line shows them, no escape reaches the terminal (PTY capture scanned, L-13) |
| J-5 | P1 | 300 KB body; 4 payloads in one message; more than 40 rows | bounded as documented; `R` closes all; frame cost N-23 |
| J-6 | P1 | Prose that looks like SQL in real logs (the noisy fixture) | not taken as SQL |
| J-7 | P1 | An opened payload survives late lines inserted before it (ranges, `o` order flip) | stays open on its entry |

### 4.5 G — Commits (D-077, D-078), only if D-6

| ID | P | Case | Expected |
|---|---|---|---|
| G-1 | P1 | COMMIT line in the preview for an environment with `gitlab:`; absent for one without | as D-077 |
| G-2 | P1 | A deployment whose commit is a merge commit | the real commit's message (D-078) |

### 4.6 T — Terminal additions

| ID | P | Case | Expected |
|---|---|---|---|
| T-9 | P0 | Bracketed paste (D-083), by the raw driver: an id with a newline into the logs (opens the filter on it, `esc` restores), into services (opens the correlation prompt, nothing runs before `enter`), into a popup without prompt (dropped), 4 096+ runes (capped), a paste holding `q` and `esc` | as D-083; **no paste is read as keys** |
| T-10 | P0 | Each theme × size of §1.1 on the new screens: request tree, payload opened, correlation view and confirmation, usage bars | one capture per cell in the ledger; under `none` and `accessible` every state by words or shape |
| T-11 | P1 | Unicode in bodies and SQL strings (wide, combining, RTL) | payload columns aligned; no cut inside a character |

## 5. Non-functional method

As [M22 §5](M22-gke-full-qa.md), with these additions:

- **Sampler** (`m22-sample.sh`, kept): every second for the Huginn PID, `VmRSS`, `VmHWM`, threads, file descriptors, CPU, `/proc/<pid>/io`, and connections to the API server and brokers. **The PID is found by the process tmux started**, not by command line: M22's first leak run sampled the wrong process.
- **Proxy** (`tools/m22-apiproxy.go`, extended in phase 0, still under `deploy/gke-qa/tools/`):
  - Per-request rows, as today.
  - A new **concurrency series**: open `pods/log` streams per second, and in total.
  - A new **`throttle` fault**: 429 with `Retry-After` on a fraction of requests.
  - The proxy is a test tool, outside the module's packages.
- **Drivers:**
  - `m22-drive-lib.sh`, as today.
  - The **raw-byte PTY driver** (`deploy/gke-qa/m25-pty.py`, Python standard library `pty`). It writes key bytes, SGR mouse sequences, bracketed paste and burst writes, records every byte the app writes, and times the first frame that holds the expected text.
  - The walk driver presses every key of the keymap on every screen it reaches and appends `screen, key` to the ledger.
- **Runs:** each timed case runs **3 times**, reported as min, median and max. Numbers come only from `plain`.
- **Flicker:** M22's PTY measure, plus the sparkline. A live view now changes one cell a second while lines arrive, and nothing after 20 quiet seconds: N-6 checks both.
- **Real-data replay** (§1.3): run on the host after phase 3, free.

## 6. Non-functional catalogue

Thresholds marked *proposed* are tolerances against noise, not derived from a measurement.

**Reference numbers (context only, different machines):**
- M22, on the cluster: idle-minute RSS about 55–57 MiB over 11 cycles, descriptors constant at 15.
- D-091, on the demo: idle 0.9 % CPU and 40 MB; live logs 3.4 % and 73 MB; request tree open while lines arrive 2.1 %.
- Benchmarks:
  - request tree frame 1.5 ms, rebuilt from 50 000 lines 2.3 ms;
  - payload search 2.1 µs on an ordinary line;
  - correlation scan 8.5 M lines/s in memory, 4 workers (D-087).

### 6.1 Re-run from M22

N-1…N-18 of [M22 §6](M22-gke-full-qa.md) are re-run, with **N-5 (soak), N-7 per verb, N-11, N-12, N-14 and N-15 required this time** (M22 did not run them or ran them in part). N-4 (leak by cycling) adds the new screens and popups: request tree, payload open and close, correlation search started and cancelled, 200 times each.

### 6.2 New

| ID | What | How | Criterion |
|---|---|---|---|
| N-19 | **Buffer memory on real data** (D-091) | `plain` against `baseline-buf`: open 20 service logs, 10 trace views, 5 correlation searches, each closed; RSS after each and after settle | RSS follows lines, not capacity: *proposed* new ≤ baseline − 100 MB at 20 screens; back to the start within 15 % after closing |
| N-20 | **Correlation search: workers and throughput** (D-087) | Volume fixture; `max_parallel` 4, 16, 32; proxy concurrency series; huginn CPU and RSS | the pool grows (4, 6, 9, 13, 16…) only while the rate grows by half its proportional gain; **open streams never exceed `max_parallel`**; lines/s, time to first match, time to the end, reported per setting; the growth step where it stopped, recorded (it is this cluster's saturation point) |
| N-21 | **Correlation search: cost to the cluster** | Same runs: `pods/log` count, bytes received, API server latency (`kubectl get --raw /readyz?verbose` timing every 5 s), node CPU from `kubectl top node` | reported; requests = containers planned (**each once**, X-7); no request after the search ends or is cancelled |
| N-22 | **Request tree on real data** | Tree open for 5 minutes under loadgen at 2 and 20 req/s; CPU profile with `HUGINN_CPUPROFILE` | CPU and frame cost reported against the benchmark (1.5 ms frame, 2.3 ms rebuild); *proposed* under 10 % of a core at 20 req/s |
| N-23 | **Payloads on real data** | Logs following the chain with SQL and bodies on most lines, one payload open; then the 300 KB body under the cursor | CPU against the plain live view (N-2); key-to-frame latency of `O` and `j` over the long body under 150 ms (*proposed*) |
| N-24 | **Redesign cost** | Live view with sparkline and tint vs the same view at `--theme none`; idle after 20 quiet seconds | bytes/s from the PTY; idle writes **zero** after the sparkline empties; CPU difference reported |
| N-25 | **`huginn trace` against the TUI** | The same id and window by both | same lines; time and peak RSS reported; the CLI's RSS bounded by the lines found, not the lines read |
| N-26 | **Read-only during correlation** | Proxy log of every X case | only `get list watch` and `pods/log`; no `exec`, no `portforward`, no write verb, even refused |

## 7. Robustness, chaos, concurrency

The cases of [M22 §7](M22-gke-full-qa.md) are re-run, with **R-1 (race) and R-4 (metrics-server removal) required**. M22 skipped R-1 for want of `gcc`, and only simulated R-4 with a proxy fault. Autopilot may forbid removing metrics-server: then the 503 fault stays, labelled *simulated*. Added:

| ID | Action | Expected |
|---|---|---|
| R-10 | Network cut (proxy `cut`) during a correlation search, during a request tree while following | the search reports the containers it could not finish as notices and ends; the tree keeps its lines; recovery without restart; descriptors and threads back to the start (N-4 method) |
| R-11 | `throttle` fault at 10 % and 50 % during a search at `max_parallel` 32 | the search slows and completes; no error storm on screen; the pool does not grow while throttled (D-087's gain test) |
| R-12 | A pod of the plan deleted mid-read; a namespace deleted mid-search | that container ends as a notice; the others finish; no panic |
| R-13 | More matches than `logs.buffer_lines` (a planted id on 60 000 short lines: the most one container keeps) | capped as documented, said in the view; RSS bounded |
| R-14 | Key mashing at 100 keys/s for 2 000 keys on the request tree, payloads, correlation view and confirmation, plus random pastes | no panic; terminal restored on exit |
| R-15 | The race binary through X-1…X-14 and H-1…H-10 (search workers, the progress counter, the tree under live batches) | no `DATA RACE`; any report is a P0 |
| R-16 | Kubeconfig token expiry during a long correlation search (C-9) | the error panel or notice says why; `r` or a new search works once renewed |

## 8. Pass and fail

- **A P0 failure fails the session** and is fixed before M25 is called done. P0 failures are:
  - wrong data: a line missing or doubled against the oracle, a wrong pair in the tree, a payload changing more than whitespace;
  - a crash, or a corrupted terminal;
  - a write verb;
  - a request outside the environment's scope;
  - a secret leaked;
  - a data race;
  - a leak shown by N-4, N-5 or N-19.
- P1 failures come with a decision for the owner. P2 failures are listed.
- A case that could not run is *not exercised*, with its reason. A case run against the fallback emitter is *emulated*. A ledger row with neither a test id nor a reason fails the gate.
- Findings that would change a default go to the owner as decisions, not into edits during the session. Examples: `max_parallel`, `confirm_above_containers`, `max_lines_per_container`, the 40-row payload fold, the buffer size.
- **Decision status:**
  - D-081, D-082, D-084, D-085, D-086 and D-087 move to "accepted" only when X-1…X-14, N-20, N-21, N-25 and N-26 pass on the real services (not *emulated*), or the owner waives them.
  - D-090's claim that config alone adapts it is recorded by H-1 and H-12.
  - M22's O-5 (D-075's status) is put to the owner again with this session's per-verb evidence.

## 9. Execution plan and lifecycle

Phases in this order. Their time box is the owner's to set (D-1); none is estimated here.

| Phase | What | Cost while running |
|---|---|---|
| 0 | **Local, free.** Preflight of tools (§2). `go test ./...`, `go test -race ./...`, `golangci-lint run`, `make fuzz` (5 min each), `make bench` saved for benchstat. Build the 5 binaries. Write the ledger tool, the PTY driver, the proxy additions and `config-m25`, then **dry-run the whole ledger on `--demo`**. Build the chain images and run them locally in Docker, **checking that their log lines decode with the `exchanges` rules** (one `huginn` run over a local Kind cluster or a recorded file). Record the fallback emitter's lines from them | none |
| 1 | Owner reads the credit. Cluster up, list clusters, kubeconfig, RBAC boundary by raw `kubectl`, proxy path, metrics-server `Available` | cluster |
| 2 | Chain fixture, volume fixture, edge lines, crash and OOM, `hide_workloads`, Kafka; images to a temporary Artifact Registry repository. **`qa-scale` is not up yet** (quota) | cluster |
| 3 | **Functional pass**, `cover` binary: X, H, J first (newest code), then C, S, L, K, P, T, G; capture the real-line corpus (§1.3) | cluster |
| 4 | **Race pass** R-1/R-15, P0 subset at least | cluster |
| 5 | **Numbers**, `plain`: N-19…N-26, then M22's N-1…N-15 with the A/B binaries | cluster |
| 6 | Chain and volume scaled to 0; **`qa-scale` and usage** fixtures up: U group, N-3, N-8 at scale | cluster |
| 7 | **Chaos** R-2…R-16 | cluster |
| 8 | **Soak** N-5, 60 minutes alone, report written meanwhile | cluster |
| 9 | **Teardown, unconditional**: cluster, Artifact Registry repository, service accounts; `list` in both regions; owner reads the Console. Then, free: coverage merge, zero list with verdicts, real-data replay through the in-repo nets, ledger closed, report | stops |

**Order rationale:**
- The new code goes first, because it has never met a real cluster.
- Functional checks come before numbers, and numbers before chaos.
- The soak runs last and alone.
- Scale and the JVM chain never run together under the 16-CPU quota.
- Teardown happens even if a phase is abandoned. The free work comes after teardown, so the cluster is not paid for while the report is written.

**Deliverables:**
- `deploy/gke-qa/M25-QA-REPORT.md`, holding:
  - the verdict;
  - the ledger summary;
  - coverage figures and the zero list;
  - each N case with its numbers and run count;
  - every failure, *not exercised* and *emulated* case, with its reason.
- `deploy/gke-qa/m25/coverage.tsv`.
- Raw evidence under `deploy/gke-qa/m25/`.
- The decision statuses of §8, updated.

## 10. Risks and open questions

- **The credit deadline (2026-12-26).** The session, teardown included, must fit before it. If phase 0 slips, the owner chooses between paying and cutting phases (D-1, D-9).
- **The chain fixture costs the most and is the least certain.**
  - It means three JVM images and an image registry.
  - Logbook's structured fields may not reach the JSON line in the shape the example rules expect.
  - Phase 0 settles both locally, and the fallback emitter keeps H, J and X runnable, labelled *emulated*.
- **Real Logbook output may need rules other than the example's.** That is a finding about the example config, not about the code, and is fixed in `examples/` with D-090's "config only" claim recorded as held or not.
- **The correlation search loads the cluster on purpose.** At `max_parallel` 32 on the volume fixture it may slow the API server for the other cases, so N-20 and N-21 run alone in phase 5.
- **Autopilot may forbid deleting metrics-server**; R-4 then stays *simulated*.
- **The mouse driver writes SGR sequences itself.** It proves Huginn's handling, not tmux's or Windows Terminal's. The human look (T-8) covers the real emulator.
- **Coverage data is lost on `SIGKILL` and panic**, so chaos runs on `plain`.
- **No heap profile hook** (M22 D-8 unanswered). Leaks are seen as RSS, threads and descriptors, not attributed. D-10 asks again.
- **Carried open items from M22:** O-2 (SCRAM credential rejected: retried with steps recorded), O-3 (Windows clipboard: the owner reads it, T-4), O-5 (D-075 status: §8).

## 11. Decisions needed from the owner before execution

| # | Question | Default if unanswered |
|---|---|---|
| D-1 | Budget cap in EUR, the date of the run (before 2026-12-26), the time box per phase | none: execution does not start |
| D-2 | Pod cap of `qa-scale`, and whether to request a `CPUS_ALL_REGIONS` increase so scale and the chain can run together | M22's 20 × 3, in its own phase, no quota request |
| D-3 | The chain fixture: real Spring + Logbook + Hibernate (more cost, real library output) or the fallback emitter only | real services, with the emitter as fallback |
| D-4 | Is it acceptable to extend `m22-apiproxy.go` (concurrency series, `throttle`) and add a Python PTY driver under `deploy/gke-qa/`? | yes |
| D-5 | The *proposed* tolerances: 85 % TUI coverage, N-19's 100 MB, N-22's 10 %, 150 ms, M22's 10 %, 15 % and 1 % | as written, reported as proposals |
| D-6 | GitLab in scope (G cases): which project and token? | not exercised |
| D-7 | Terminals and systems beyond WSL2 + Windows Terminal | none beyond |
| D-8 | Add the test-only corpus hook `HUGINN_QA_CORPUS` to the in-repo sweeps (§1.3)? A code change in tests only | yes, in phase 0 |
| D-9 | Policy on a P0 mid-session: stop and fix, or log and finish the phase | log, finish the phase, fix before the next |
| D-10 | Add a heap profile hook (`HUGINN_MEMPROFILE`) before the session? A code change | no |
| D-11 | Kafka in scope again (broker and Karapace running cost)? | yes: M22 never deployed it |

## 12. Done when (this design)

- The owner has answered §11 or accepted its defaults.
- Every tool, fixture and binary of §3 and §5 is specified well enough to build in phase 0, and nothing in §4–§7 is left "to be decided".
- No cluster has been created and no cost incurred by writing it.
