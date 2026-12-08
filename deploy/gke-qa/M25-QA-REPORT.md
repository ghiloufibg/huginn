# M25 QA report: Huginn on a real GKE Autopilot cluster

Plan: [`docs/plan/M25-gke-full-qa.md`](../../docs/plan/M25-gke-full-qa.md). Run 2026-12-06 to 2026-12-08, branch `qa/m25-gke-full-qa`, project `huginn-kube-tui`, cluster `huginn-qa` (us-east1, Autopilot), created 2026-12-06 22:59 UTC and **deleted 2026-12-07 23:57 UTC** (about 25 hours). Binary built from the branch head `37671c7` plus the fixes below (`huginn m25-37671c7+fixes`). Evidence: `m25/run/phase3/RESULTS.md` (every case, with its numbers and its caveats), `m25/coverage.tsv` (the ledger), `m25/run/` (raw outputs, timeline).

## 1. Verdict

**No P0 failure is open.** Three defects were found that the plan would call P0 or P1; each was fixed in the tree with a test, and recorded in `docs/DECISIONS.md` D-093. Only the SIGHUP one was re-verified on the real binary; the other two were re-verified by the cluster case that found them (J) or by a unit test only (H-8).

| Defect found by the session | Case | Severity | Fix | Re-verified |
|---|---|---|---|---|
| `kill -HUP` left the terminal in the alternate screen with the mouse on (only SIGINT and SIGTERM were caught) | T-5 | P0 (corrupted terminal) | `shutdownSignals` includes SIGHUP | **on the real binary**: exit 0, screen left, cursor shown, mouse off |
| Prose such as "cannot select node from pool, please retry." was offered `O sql` | J-6, J-2 | P1 | the select-list rule of `sqlLike` | **on the cluster**: the payload walk went from 12 of 13 to 13 of 13 |
| The request tree blamed the log format ("describe the lines of your HTTP filter") when its lines had been pushed out of the buffer | H-8 | P1 | says the lines left the buffer and names `logs.buffer_lines`; `partial: older lines left the buffer` | unit test only; **not rerun on the cluster** |

Also fixed (P2/P3): a cut container's notice did not name its namespace (F-1), the correlation view's status line showed only the last of 31 notices and so hid the unreadable-namespace one (F-2), the "by service" order was labelled `oldest first` (F-4), and `huginn trace`'s "not found" hint omitted `correlation.id_fields` (F-5). `golangci-lint`: 0 issues. `go test ./...`: all packages ok. `GOOS=windows go build`: ok.

**What the verdict does not say.** 19 ledger rows are *not exercised* and 11 are *partial* (section 5). The race pass covers a P0 subset only. The Windows Terminal "human look" (T-8) was not done. Nothing here is a statement about GitLab (out of scope), Kafka with more than 3 partitions, or a cluster of 20 namespaces (`qa-scale` was never built).

## 1a. Update: the owner's decisions on the findings, done (same tree, after the report below was first written)

| Item | Decision and what was done | Verified |
|---|---|---|
| **F-6** `O` on a Logbook body | `O` and the zoom also read the body field an `exchanges` rule maps (marked `↳ json · body`; D-089 updated) | unit tests; not rerun on a cluster (it is deleted) |
| **Quoted paste** | decided: **the id without its quotes** (an id never holds one, so a search with them can only find nothing). `ParseCorrelationID`, the correlation prompt and the logs filter drop one pair of quotes around a single token; a quoted phrase with spaces keeps them | unit tests (parser, both prompts, the phrase case) |
| **F-10** partial results | the search reads every container it can; each failure names `namespace/pod/container` and its reason; a last notice counts them; the view shows it first; **`huginn trace` prints what it found and exits 3**, also when nothing was found | unit tests (core, trace command, exit codes); the exit code is mapped by `exitCode()` |
| **Crosscheck findings** (14) | the 6 real keys missing from the README tables are in them. **The 4 actions in no help group (`ctrl+p`, `d`, `E`, `B`) had no feature behind them** (verified in the demo: they open nothing; `ctrl+p` was deferred to M5 and never built), so the unwired actions were removed rather than advertised | crosscheck re-run: 0 findings |
| **Plan corrections** | M22 and M25 corrected: exit **1** for an unknown environment and a bad flag value, the four unbuilt keys, a kubeconfig is not re-read when swapped, the 200,000-line fixture, J-2, and a new case **X-17** (partial result) | |

**Two of my earlier results are withdrawn because of the fourth item.** L-11 ("`d` and `B` screens, 0 secrets") captured screens where nothing had opened, and S-7 ("`ctrl+p`") passed on the `payloads` row that was already on the list. Both are now *not exercised: the feature does not exist* in the ledger. That is a flaw of mine: I accepted a screen capture as proof without checking that the key did anything. The ledger is now **367 rows (335 pass, 11 partial, 21 not exercised with a reason)** and `qa-inventory check -final` still passes. The counts below in sections 1 to 6 are from before this round (385 rows).

## 2. The ledger

`m25/coverage.tsv`: **385 rows**, each a screen, key, flag, config section, help group, theme x size cell or catalogue case, or a crosscheck of the code against its docs. `qa-inventory check -final` **passes**: 0 rows without a test id or a reason, 0 without a cluster result or a reason.

| Kind | Rows | Pass | Partial | Not exercised (reason) | Finding |
|---|---|---|---|---|---|
| Actions (every key of `keys.go`) | 89 | 89 | | | |
| Help groups | 8 | 8 | | | |
| Theme x size | 24 | 24 | | | |
| Screens | 38 | 34 | | 4 | |
| CLI (commands and flags) | 59 | 54 | | 5 (`--demo`, covered by the phase 0 dry run) | |
| Config sections | 13 | 11 | | 2 (GitLab `releases.yaml`, a tutorial section) | |
| Catalogue cases | 140 | 121 | 11 | 8 | |
| Crosscheck of code against docs | 14 | | | | 14 |

**The walk:** 2,176 cases (2,142 key presses on 21 screens, 24 theme x size, 8 help groups, 2 quits), each in a fresh process on the real cluster, with the coverage binary: **2,176 pass, 0 FAIL, 0 screen not reached** (`run/walk-cluster/walk.tsv`). A pass means no panic, the screen reached, the terminal restored: it is not a claim that each key did the right thing, which the catalogue cases check.

**Coverage** (merged from the `cover` runs; `run/coverage-func.txt`): 63.8 % of statements overall, **TUI adapter 75.0 %** (the plan proposed 85 %), `core/app` 65.7 %, `bootstrap` 69.0 %, `kubernetes` 78.0 %, `kafka` 82.1 %. 349 of 1,548 functions never ran (`run/coverage-zero.txt`). **Caveat:** the profiles come from four builds of the binary with edits between them, so a function whose lines moved can show 0.0 % wrongly (for example `cycleCorrelationOrder`, which was exercised in X-13). The zero list is an upper bound. The adapters `gitlab`, `sops`, `avrojson` and `demo` are at 0 % because the plan excludes them or they are covered by unit tests.

## 3. Results by group

Every figure below is from the cluster, against an oracle that does not use Huginn (`kubectl logs` with `jq`, the planted ids, the proxy's request log, `kubectl top`, the broker's offsets).

**X, the correlation search (D-081 to D-087).** X-1 to X-11, X-14 to X-16 pass; X-12 and X-13 pass or are partial.
- **Counts equal the oracle:** a trace over 3 services in 2 namespaces: 25 of 25 lines; a correlation id reused under two traces: 50 of 50; the volume fixture (30 pods, 1.2 million lines): ids found = planted ids (12, 3, 2, 2).
- **Scope and confirmation:** a search from `rec` made **0** `pods/log` requests to `qa-prd` (the oracle holds 30 lines there). A production search and one over more than 20 containers made **0** requests before `enter`, in the TUI and in `huginn trace` (exit 1, plan in the message). A pod deleted between the confirmation and `enter` is skipped, the new one is not read, `t` re-plans.
- **Cancelling:** `esc` mid-search drops the open `pods/log` streams to 0 in 0.95 s (3 of 3; the limit is 2 s).
- **N-20, the workers (`huginn trace`, 3 runs per setting, 41 containers, 190 MB):** wall time 23 s at `max_parallel` 4, 20.6 s at 16, 22.9 s at 32; open streams never exceeded the setting (4; 9 to 13; 13 to 19); requests = containers planned, each once; peak RSS 45 to 49 MB for 1.2 million lines read and 12 kept. **The pool stops helping at about 13 streams: the transfer, about 9 MB/s from this host, is the limit**, so 32 buys nothing here (a finding about this link, not a default to change).
- **Not exercised:** `ctrl+g` on a line without a `trace_id` (no such line in the chain); `y`, `Y`, `ctrl+s` inside the correlation view.

**H and J, the request tree and payloads (D-089, D-090).**
- **D-090's claim holds for real Logbook output:** the example `exchanges` rules decoded 58 of 58, 124 of 124 and 118 of 118 lines of the three services unchanged, and a wrong field name in the config alone empties the tree with a sentence, then a right one brings it back (H-12).
- Request, reply, status, duration, "no reply", the same trace received twice, and a call without a correlation key all came out as the oracle says (H-1, H-4 to H-7, H-9).
- **F-6 (put to the owner, not changed): a real Logbook body is a *field* (`http.body`), not part of the message, and D-089 looks in the message only.** On the chain's lines `O` therefore finds nothing on the Logbook entries (3 bodies, `bar=none`); the tree (`enter` on a call) is where those bodies are read. The plan's J-2 "`O` on a Logbook body" cannot pass on this output. SQL (7 of 7 statements, whitespace removed = the logged text), JSON in a message, escaped JSON, comments, 4 payloads in one message, unicode and an escaped `ESC` all match on a purpose-built fixture (13 of 13).
- **J-4:** a PTY capture of the hostile-line pod (real `ESC[2J`, OSC title, `?1049h`, BEL) holds 0 of each that the app did not write itself.

**C, S, L, P, T, K.**
- **C (CLI):** exit codes, messages, `file:line:column` for 7 broken config files, no escape without a TTY, the debug log with 0 secrets, `kafka read` with every flag (1,197 records = the broker's end offsets, no consumer group created), an expired or wrong credential. **The README's exit codes are right (1 for a bad argument, 2 for a config problem); the plan's "exit 2" for an unknown environment is wrong** (F-7).
- **S:** 11 repos = oracle 11, the sorts, the filters, `qa-ops-*` hidden everywhere, AGE visible at 80 columns, 10 `ctrl+e` round trips leave 0 connections.
- **L:** windows 15m/30m/40m/45m/1h = `kubectl logs --since` exactly, text and regex filters equal the oracle, `e`/`w`/`a` level counts equal a `jq` count, previous-instance logs of the crash loop and the OOM pod, trace view, zoom on a 1.1 MB line, save at mode 600, **range paging: 4,696 of 4,696 lines over five pages, 0 missing, 0 extra, 0 duplicated** (L-2).
- **T:** 198 captures (6 themes x 3 sizes x 11 screens), 0 panics; under `none` and `accessible` every state is a word; a 200-resize storm; the mouse with SGR sequences; `mouse: false` stops the app asking for mouse reports; bracketed paste (an id with a newline, a paste holding `q` and `ESC`, 100 KB); the Windows clipboard holds the copied lines; **SIGHUP found and fixed**.
- **K:** topics, Avro with a decimal and a timestamp, JSON Schema, a bogus schema id named in words, an unframed record, `D`, an empty topic; the broker killed during a follow: `brokers unreachable, retrying…` then `reconnected`, no key pressed; Karapace stopped: each framed record says why it is not decoded, and decodes again after `r`.

**R, chaos.** Network cut for 120 s on services, usage and logs: values kept and marked `stale` with their age, reconnection without a key, threads, descriptors and connections equal to the start. A cut during a search: it ends, keeps what it read, names the 30 containers it did not read. Throttling at 10 % and 50 %: slower, 0 notices, the pool did not grow. Pods deleted mid-read, a credential that turns bad mid-search (10 of 12 lines, 9 "Unauthorized" notices, a new search works after the renewal), the metrics grant revoked for real (`No usage for usage: forbidden`), 2,000 random keys on 5 screens (no panic, the terminal restored), SIGKILL (a `reset` is needed, as documented), **0 data races** in the race binary over the search, the tree and the payloads. Autopilot forbids removing metrics-server, so R-4's outage is *simulated* with the proxy's 503.

**N, numbers (`plain`, 3 runs where timed).**

| | Result |
|---|---|
| N-1 idle | services 47 MB, 18 threads, 15 fds; 78 B/s of output; a quiet logs pod writes **0 B/s** |
| N-4 / N-5, leak and 60-minute soak | **no leak.** 200 open/close cycles: 52 to 53 MB from cycle 50 to 200. The soak (109 samples): RSS first 10 vs last 10 samples **+7.5 %** (tolerance 10 %), slope -1 MB/h, threads **18 constant**, descriptors and connections back to 15 and 3 at every idle, at most 1 `pods/log` stream open |
| N-11 / N-12 / N-13 | start to usable 1.7 to 2.0 s; sort, usage and help redraw in 30 to 38 ms; the logs screen is ready 36 to 38 ms after `enter` |
| N-19, D-091 against the pre-D-091 binary | after 20 logs screens opened and closed: **50 MB against 66 MB (-25 %)**. The plan's proposed -100 MB was **not met** on this data (about 1,000 lines a screen); reported, not changed |
| N-9 against the M22 binary | services idle CPU 0.96 % vs 0.78 %, RSS 53 vs 51 MB; logs following: CPU 3.6 % vs 2.8 %, **RSS 77 vs 108 MB (-29 %)** |
| N-22 / N-23 / N-14 | following the chain at 19 and 37 lines/s: 4.9 % and 8.5 % of a core; tree open 2.7 % and 3.7 %; a payload open 4.3 % and 7.7 % (all under the proposed 10 %) |
| N-24 | colour, tint and sparkline: no measurable cost (4.8 vs 5.0 KB/s loaded) |
| N-26 / N-16, read-only | **all 20,238 requests the proxy saw were GET** (list 16,381, log 3,821, watch 41, get 2); 0 exec, 0 port-forward, 0 write verb |
| RBAC boundary | 146 checks as the reader, before the session and after it: boundary holds (one transient error on one check in a rerun, then 146 of 146) |

## 4. Findings

| ID | P | Finding | Status |
|---|---|---|---|
| T-5 | P0 | SIGHUP left the terminal corrupted | fixed, re-verified |
| J-6 | P1 | prose offered as SQL | fixed, re-verified |
| H-8 | P1 | the tree sent the user to the exchange rules after its lines left the buffer | fixed, unit test only |
| F-1, F-2, F-4, F-5 | P2/P3 | notice without namespace; one notice shown of 31; unnamed order; hint without `id_fields` | fixed, unit tests |
| **F-6** | P1 | a Logbook body is a field, so `O` found nothing on real Logbook lines | **fixed**: `O` reads the exchange body (see 1a) |
| **F-10** | P2 | `huginn trace` exited 0 when 30 of 41 containers could not be read | **fixed**: exit 3, failures named, summary notice (see 1a) |
| F-11 | P3 | the logs status chip reads `LIVE` while the stream is down (the header says unreachable) | open |
| F-3, F-7, F-8 | | not defects: a gone container is skipped silently by design (D-081); the plan's exit code is wrong; a kubeconfig swapped under a running session is not re-read | the plan to correct |
| quoted paste | P3 | an id pasted inside `"` quotes was searched with the quotes | **fixed**: quotes dropped (see 1a) |
| 14 crosscheck rows | P3 | 4 actions in no help group and 10 keys missing from the README tables | **fixed** (see 1a): README tables completed, the four unbuilt actions removed |
| **Plan, not code** | | 200,000 lines per pod cannot be read back: `kubectl logs` serves only the newest log file (about 7 MB on this node); the fixture uses 40,000 lines of 120 bytes. The `max_lines_per_container` cut was exercised at 20,000 | recorded |

## 5. What was not exercised, and what was partial

Not exercised (19, each with its reason in the ledger): **G-1, G-2** (GitLab, out of scope by the owner); **N-3** (the usage screen at scale: `qa-scale` was never built, to keep the cluster small); **R-9** (a 5-minute clock skew needs root, and `sudo` asks for a password, which was never bypassed); **T-8** (the human look needs a person); **U-16** (a growing memory holder for the TREND shape); **U-17** (a namespace added or deleted under the usage screen: no spare namespace); **J-7**; four screens no case drove (`connecting`, `kafka records error`, `logs error`, `trace view`); the five `--demo` flags (covered by the phase 0 dry run); two config sections (GitLab, a tutorial section).

Partial (11): H-2 and H-3 (a call with a body was not opened; colour not checked), H-5 (the "not received at all" half), H-8 (not rerun on the cluster), J-5 (a 300 KB body is not a payload: D-089's 256 KB bound), L-4 and L-5 (invert, stack, `x`, `X`, `n N`, the level picker, `E`, `> <` not run), S-4 (the three-size preview matrix), U-13, X-13 (`y`, `Y`, `ctrl+s` in the correlation view), and R-1 (a P0 subset under the race binary).

Also not done: the real-data replay through the in-repo sweeps (`HUGINN_QA_CORPUS`, plan section 1.3) and the corpus capture; `kcat` (the broker's own console consumer was the Kafka oracle: D-14 stays open).

## 6. Decisions the plan makes depend on this session (plan section 8)

- **D-081, D-082, D-084, D-085, D-086, D-087 to "accepted":** the condition is X-1 to X-14, N-20, N-21, N-25 and N-26 passing on the real services. Everything but **X-13's `y`, `Y`, `ctrl+s`** is met. The owner can accept with that gap, or have the three keys run.
- **D-090's claim that config alone adapts it: held** (H-1, H-12, 100 % of 300 real exchange lines).
- **O-5 (D-075's status):** per-verb evidence is in section 3: only `get`, `list`, `watch` and `pods/log`; for `metrics.k8s.io` only `list`. Put to the owner.
- **Proposed tolerances that were not met or were not testable as written:** N-19's -100 MB (met -16 MB), the TUI's 85 % coverage (75.0 %), U-14's exact 79/80/94/95 % edges (77/81/93/96 % reached). Reported, none changed.
- **D-12 (the intermittent `tui` test)** did not recur in the final `go test ./...` and is still unfixed; **D-1** (the run window and cap) was never answered, so I held to my own proposal of 60 EUR without being able to read the balance.

## 7. Cost and teardown

The cluster ran 25 hours with 4 to 5 nodes of 8 vCPU (Autopilot bills pod requests; at the last snapshot 60 pods, `run/teardown-before.txt`). **I cannot read the credit balance from the CLI: the owner must read the Console.** Teardown was done in the plan's order and verified (`run/timeline.txt`): the Kafka PVC first (no compute disk is left), the cluster, the Artifact Registry repository, the `huginn-reader` service account and its `roles/container.clusterViewer` binding. **0 clusters in us-east1, us-central1, europe-west1, europe-west4 and us-east4; 0 registry repositories; 0 disks, addresses, forwarding rules, instances or routers; the only service account left is the project's default compute one.**

## 8. How the session went wrong, so the next one is faster

- **Clocks:** I let four windows expire under my own oracle (the 15 min logs window, the 1 h search window, a pod replaced by the cluster, the 6 h window against 12-hour-old planted lines) and read each time first as a product defect. Rule: take the oracle in the same minute as the result, and print the pod names.
- **Fixtures:** the volume pods' own trickle rotated the planted burst away within about two hours; the "message only" id carried a random `traceId`, which Huginn deliberately does not count.
- **Drivers:** typed `ctrl+t` for `C-t` in tmux; a `tmux kill-server` that killed the proxy session; `pkill -f` matching its own shell (twice); a status-line regex with one space where the screen has two; `jq` stopping at the first non-JSON line; `/tmp` wiped by a WSL restart (the binaries are rebuilt, and kept in `~/m25/bin`).
- **One real cost:** the RBAC re-apply of the `qa-usage` Role failed once (the admin credential in WSL broke) and left the metrics grant revoked for several minutes; I noticed because the screen said `forbidden`, restored it with `kubectl apply -f m25-rbac.yaml`, and the boundary was proven again afterwards.

## 9. Files

Source and decisions changed: `internal/adapters/driving/tui/{correlation,logs,payload,requesttree}.go` (+ tests), `internal/core/app/correlation.go` (+ test), `internal/bootstrap/{bootstrap,tracecli}.go` (+ test), `docs/DECISIONS.md` (D-093). QA tooling under `deploy/gke-qa/`: `m25/` scripts (`p3-*.sh`, `n*.sh`, `chaos*.sh`, `chain-deploy.sh`, `volume-*.sh`, `kafka-*`, `proxy-up.sh`), manifests (`small-fixtures.yaml`, `kafka-m25.yaml`, `u14.yaml`, `dense.yaml`, `payloads.yaml`), `m25-walk.py`, `tools/qa-inventory.go`, `config-m25/`, `schema-registration/` (now reads its topics from the environment). **Nothing is committed since `37671c7`; `git status` lists 62 paths.**
