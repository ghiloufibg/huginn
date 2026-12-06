# M25 QA, phase 0 report (local and free)

Written 2026-12-06 against `docs/plan/M25-gke-full-qa.md` §9. Branch `qa/m25-gke-full-qa`, commits `9aa98ec`..`69ace8d`, then the commit that adds the ledger and its mapping (the first ledger commit did not contain it, see §7).

**Verdict.** Phase 0 is mostly done. The tools, the config, the chain fixture and a `--demo` dry run of the ledger work. **No cluster has been created and nothing has been created in GCP.** Three things are not done (§8) and four decisions are needed before phase 1 (§9). The plan's gate (`qa-inventory check`) passes now that all 385 ledger rows carry a test id or a reason; the stricter `check -final` fails by design on the 369 rows that still need a cluster result.

## 1. Environment

| Item | State |
|---|---|
| Host | WSL2 Ubuntu, user `ghiloufi`; Windows for the repo and gcloud |
| go | 1.27.1 (WSL), 1.27.0 (Windows) |
| jq 1.8.1, python3 3.12.3, tmux 3.4, ss, bc, docker 29.6.2, kubectl 1.36.1, gcloud 586.0.0, benchstat | present in WSL |
| C compiler for `-race` | **zig cc 0.17.1 (clang 22.1.8)** in `~/opt/zig`, installed without root; the tarball was checked against its published SHA-256. `gcc` could not be installed: `sudo` needs a password |
| `jq` | static binary in `~/bin` for the same reason |
| `kcat` | **missing**. The Kafka CLI cases (C-7 and parts of K) will be *not exercised* unless `kafkacat` is installed |
| gcloud in WSL | **not logged in**. The plan expects `CLOUDSDK_CONFIG` to point at the Windows config |
| GCP (Windows gcloud) | account `bg.ghiloufi@gmail.com`, project `huginn-kube-tui`, billing account open, GKE / Artifact Registry / Compute APIs enabled, 0 clusters |

## 2. Binaries (`/tmp/m25` in WSL)

| Binary | Source | sha256 (first 16) |
|---|---|---|
| `huginn-plain` | HEAD `98a0d20`, release flags | `cdfab609029796a9` |
| `huginn-cover` | HEAD `98a0d20`, `-cover -coverpkg=.../huginn/...` | `bdae48899f45696c` |
| `huginn-race` | HEAD `98a0d20`, `-race` through zig cc | `17cab02b843f3a80` |
| `huginn-baseline-m22` | `7b50d0b` | `54f47d1044d4b2c0` |
| `huginn-baseline-buf` | `83f4900` | `cdcc76ac391e5385` |

The three HEAD binaries were built before the QA commits. The commits add nothing outside `deploy/` except `internal/bootstrap/qa_chain_test.go`, so the code is the same. They are not in the repo and must be rebuilt if WSL's `/tmp` is cleared.

## 3. Repository gates

| Check | Result |
|---|---|
| `golangci-lint run` | 0 issues |
| `go test ./...` | 21 packages ok. **`internal/adapters/driving/tui` fails intermittently** (§3.1) |
| `go test -race ./...` | **0 data races.** 2 failures, both timing (§3.1) |
| `make fuzz` (5 targets, 60 s each) | 0 failing inputs; 156 k to 3.3 M executions per target |
| `make bench`, 3 runs | 300 results, exit 0; raw output `/tmp/m25/bench-head.txt` (not committed) |

### 3.1 The flake

`TestEveryKeyOnEveryScreen` fails in the Kafka setup with `interface conversion: tui.screen is *tui.kafkaTopicsScreen, not *tui.kafkaRecordsScreen`, on a different Kafka subtest each time.
- **Rate:** 2 of 3 solo runs on the Windows host, once in a full `go test ./...`, and 2 of 7 full `-race` runs in WSL. It passed 4 runs in a row afterwards.
- **Cause (not proven):** `runWithin` (`tui_test.go:82`) waits a fixed time for a command and then drops it. Under load, the Kafka topics command can miss it, so the setup's `enter` does nothing and the next type assertion panics.
- **No QA code touches `tui`.** Left unfixed (the repo's test harness is outside this QA). It would give the race pass R-1 a false P0, so it needs a decision (§9).
- `TestDemoRetentionNotice` (bootstrap) also timed out once in the race run, while the machine was busy. It passes alone (19.9 s).

### 3.2 Benchmarks (ns/op, HEAD, 3 runs, WSL; not comparable with the plan's reference numbers, which came from other machines)

| Benchmark | Runs |
|---|---|
| `BuildRequestTree` | 0.74, 0.84, 0.75 ms |
| `RequestTreeFrame` | 1.35, 1.35, 1.52 ms |
| `RequestTreeRebuild` | 4.06, 4.09, 4.17 ms |
| `FindPayloads/none` | 3.4, 3.1, 3.1 µs |
| `LogsFrameTail` | 0.85, 0.86, 0.89 ms |
| `CorrelationScan` | 1.26, 1.15, 1.17 s per op |

The plan quotes 2.3 ms for a rebuild and 2.1 µs for an ordinary-line payload search (D-091, another machine). This machine is slower on those two, within about 2x. They are the reference for the cluster-side numbers N-22 and N-23, taken on this same machine.

## 4. Tools built

| File | What it does |
|---|---|
| `tools/qa-inventory.go` | Generates the ledger from the code (`inventory`), merges results (`record`), fails on a row with neither test id nor reason (`check`). Cross-checks `keys.go`, help groups and README key tables |
| `m25-pty.py` | Raw-byte PTY driver: keys, SGR mouse, bracketed paste, burst writes, invalid UTF-8; times the first frame holding a text; checks the terminal is restored |
| `m25-walk.py` | One process per (screen, key) on `--demo`, plus help, theme × size and quit cases |
| `tools/m22-apiproxy.go` | Extended: namespace column, `streams.tsv` (open `pods/log` per second), `throttle` fault. Tested against a fake TLS upstream: 5 parallel streams read `max open_log=5`; 18 of 40 requests throttled at 50 % |
| `m25-preflight.sh` | Fail-fast tool check |
| `config-m25/` | Config folder: `rec` over two namespaces, production `prd`, `id_fields`, `hide_workloads`, the Kafka profile |

Bugs I found in my own tools along the way: the PTY driver sent `esc` and the next key within 30 ms, which the app read as Alt+key; the walk driver waited for text drawn before the screen was ready, so the first run (1,328 of 2,176 cases not reaching their screen) was **discarded, not merged**; the loadgen read the wrong status from busybox `wget`.

## 5. The `--demo` walk

2,176 cases, 6 at a time, after the corrections: **2,175 pass, 1 FAIL.** "Pass" means no panic, the screen was reached, the terminal restored. It is not a cluster result.
- **The FAIL:** `y` on the logs-selecting screen. That process ignored `ctrl+c` and SIGTERM and needed SIGKILL. **Not reproduced in 108 replays** (serial and 8 in parallel). Unexplained, not cleared. It is recorded on the `logs selecting` and `copy` rows.
- Some cases timed out on a `wait` when 6 ran at once and passed with 4. Those were load on the driver, not the app.

## 6. The chain fixture, checked locally in Docker

Three Spring Boot 3.5.16 services (Logbook 3.12.3, logstash-logback-encoder 8.1, Hibernate on in-memory H2). `TestQAChainLines` decodes their recorded lines with `config-m25`:

| Service | Exchange lines recognized | Pairs built | Pairs by an independent count |
|---|---|---|---|
| ledger-stub | 58 of 58 | 28 | 28 |
| order-orchestrator | 124 of 124 | 60 | 60 |
| payment-service | 118 of 118 | 58 | 58 |

Failure modes seen in the real output: 502 (`payment502`), 504 (`ledger-silent`, the exchange without a reply), a trace received twice by the ledger (`retry`), a line with no correlation key (`nocorr`), 500 with a stack trace (`exception`).
- **D-090's claim holds for Logbook on this evidence:** the example `exchanges` rules worked unchanged.
- `badbody` makes Logbook write a line with a raw ESC byte, which is not valid JSON. Huginn still decodes and pairs it. J-4 will check what the real terminal gets.
- **Not tested:** the Kafka producer (off, no broker yet), the Kubernetes manifests, the push to Artifact Registry, `qa-rec2` RBAC (`m22-rbac.yaml` covers only M22's namespaces). The fallback emitter was not built, since the JVM images built and ran.

## 7. The ledger (`m25/coverage.tsv`, 385 rows)

Each row is an item of the denominator (generated from the code) or a case of the catalogue. Its **test id** is the case that will exercise it on the cluster, from `mapping.src`; it is a plan, not a result. "Dry-run" is the `--demo` walk and does not count as a cluster result.

| Kind | Dry-run pass | FAIL | Waiting for the cluster | With a reason |
|---|---|---|---|---|
| actions | 88 | 1 | 0 | |
| help groups | 8 | 0 | 0 | |
| theme × size | 24 | 0 | 0 | |
| screens | 20 | 1 | 17 | |
| CLI | 0 | 0 | 59 | |
| config sections | 0 | 0 | 11 | 2 (GitLab `releases.yaml`, a tutorial section) |
| catalogue cases (X, H, J, L, S, U, K, P, T, C, G, N, R) | 0 | 0 | 140 | |
| crosscheck findings | 0 | 0 | 0 | 14 |

- **Two gates.** `check` is the plan's gate (§1.2): a row with neither a test id nor a reason fails. It passes now, with all 385 rows mapped. `check -final` closes the session: it also fails on a row with no cluster result and no reason, **and always on a FAIL**. It fails now, on 369 rows. Without `-final`, giving every row a test id would pass the gate before one cluster test had run.
- **Why case rows.** 77 case ids are referenced by a screen, key, flag or section row, but 25 functional cases (including P0 ones: L-13 terminal never corrupted, T-2 resize storm, T-3 mouse, T-4 clipboard, T-5 exit paths) point to no such row. A skipped one would have left no trace, so every case of both plans' tables is a row of its own. M22's `U-1…U-11` and `K-1…K-n` are ranges the plans do not number; they are not rows. `K-*` stands for the whole K group.
- The plan counted 50 `layoutScreens`; the code has 38, and the tool's count holds.
- The **14 crosscheck findings are product questions**, not QA failures: 4 actions are in no help group (`bug_report`, `diagnostics`, `error_groups`, `find_service`), and 10 default keys are missing from the README key tables (`B`, `E`, `d`, `u`, `ctrl+b`, `ctrl+d`, `ctrl+p`, `ctrl+y`, `home`, `end`). They are left as findings, not edited.
- **`.gitignore` hid the ledger.** Its `coverage.*` rule (for Go coverage profiles) silently ignored `coverage.tsv`, so the commit that said it held the ledger did not. An exception for that one path now sits in `.gitignore`.

## 8. Not done

1. **Fallback emitter** (D-3): not needed so far.
2. **GitLab** rows (G-1, G-2): out of scope by the owner's decision, so *not exercised*.
3. **`kcat`**: Kafka CLI cases stay *not exercised* unless it is installed.

## 9. Decisions needed before phase 1

| # | Question |
|---|---|
| D-1 | **Run window** (it must end, teardown included, before the credit deadline, 2026-12-26 by the plan; the owner reads the Console balance, 250 EUR trial) and a **total cap**. I proposed 60 EUR. Without an answer, execution does not start |
| D-12 | The `tui` test flake (§3.1): fix the harness first (a separate commit, with a line in `docs/DECISIONS.md`), or run R-1 knowing it may raise a false P0 |
| D-13 | The 14 crosscheck findings: fix in the product, or accept as documented omissions |
| D-14 | `kafkacat` in WSL (`sudo apt-get install -y kafkacat`), or the Kafka CLI cases stay *not exercised* |
