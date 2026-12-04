# M24 — Correlation search: one id, every namespace, every pod  (status: built, see §12 for what was left out; as built: D-081)

**Question it answers:** "I have a correlation id (a UUID). Show me every line that carries it, in every service of the environment, in time order."

**Version 1 is client side only.** Huginn reads the logs through the Kubernetes API, filters them itself and aggregates the matches. It calls no GCP logging API or command, and adds no dependency. A server-side backend (Cloud Logging, Loki, Elastic) is out of scope; the driving port below is the seam where one could be added later (§10).

Today's trace view (`v`, M8.2, D-047) is limited to **one service's loaded buffer**. D-047 left "searching across services or before the loaded window" for V2. This milestone does it with what Huginn already has.

---

## 1. Requirements

| # | Requirement |
|---|---|
| R1 | Input: a correlation id (UUID), typed or taken from a line. |
| R2 | Scope: every namespace of the environment, every pod, every application container. |
| R3 | Output: matching lines **aggregated** in one view, **sorted** by time, with their origin (namespace, service, pod) and a delta column. |
| R4 | Read only, with bounded load on the API server and the network. |
| R5 | Nothing application-specific in code: the field that holds the id is `fields.trace_id` of each format (ARCHITECTURE §2.4). |
| R6 | A namespace or pod the user cannot read must not hide the rest (as `LogSessions.workloadsOf` does). |

**Hard fact that drives the design:** the Kubernetes log API has **no server-side content search**. Finding one id means reading the logs of every candidate container in the window and filtering on the client. Cost is O(log volume of the window), not O(matches), so the design is about keeping that bounded and visible.

## 2. Options considered

| Option | Verdict |
|---|---|
| **A. Client-side fan-out scan** over `LogSource`, raw-text prefilter, then decode and match `trace_id` | **Chosen.** Works on any cluster, no new infrastructure, no credentials beyond kubeconfig. Sees only what the kubelet still holds. |
| B. Server-side query (Cloud Logging, Loki, Elastic) | Not in v1 (owner's decision). Later, as another implementation of the driving port. |
| C. Open one `LogSession` per repo and filter the 50 000-line buffers | Rejected: loads and follows everything, memory heavy. |
| D. Local persistent index | Rejected: stores logs (PII) on disk, YAGNI. |

## 3. Architecture (hexagonal, no new package, no new driven port)

```
 tui (driving)                    core                                   driven
┌──────────────┐  ports.CorrelationSearch  ┌───────────────────────┐   ┌───────────────────┐
│ correlation  │ ───────────────────────▶  │ app.CorrelationSearches│──▶│ ClusterClient     │ list pods per namespace
│ screen       │ ◀── CorrelationBatch ───  │  1 plan: containers   │   │ LogSource         │ stream history
└──────────────┘                           │  2 fan-out (bounded)  │   │ LogDecoders       │ decode (existing)
┌──────────────┐                           │  3 prefilter + match  │   │ RepoResolver      │ pod -> service
│ cli: trace   │ ───────────────────────▶  │  4 merge, progress    │   └───────────────────┘
└──────────────┘                           └───────────────────────┘
                                             domain: CorrelationID, Origin, ordering
```

| Layer | Change |
|---|---|
| `domain` | `CorrelationID` (parse, normalise, raw match), `Origin{Namespace, Service, Workload}`, `LogEntry.Origin *Origin` (shared pointer, 8 B per entry), ordering helper for correlated entries. Stdlib only. |
| `ports` | Driving port `CorrelationSearch`, plus `CorrelationQuery`, `CorrelationBatch` and `CorrelationProgress` in `usecases.go`. **No new driven port**: the use case needs only what `LogSessions` already uses. |
| `app` | `CorrelationSearches` in `internal/core/app/correlation.go`, built from `Cluster`, `Logs`, `Resolver`, `Scopes`, `Filter`, `Decoders`, `Clock`. It reuses the per-container history read (`tailer.history`). **Verify first** that it can be called without the follow loop; if not, extract it, behaviour unchanged. |
| `tui` | Result view (logs-screen rows, delta column, origin column), the `ctrl+g` and `ctrl+x` actions, a prompt and a confirmation. |
| `cli` | Optional `huginn trace <id> --env … --since …`, same use case. |
| `bootstrap` | Wires `CorrelationSearches` and the config section. |
| `config` | New `correlation:` section in `huginn.yaml` (§6), `make schema`, `docs/CONFIG.md`. |
| `archtest` | No new package, so no new rule; extend the application-name patterns to the new files if they are not already covered. |

### Ports (shape only)

```go
type CorrelationQuery struct {
    Env        domain.Env
    ID         domain.CorrelationID
    Window     domain.TimeWindow   // required: never "everything"
    Namespaces []string            // empty = every namespace of the environment
    Containers domain.ContainerMode
}

type CorrelationBatch struct {
    Entries  []domain.LogEntry     // matches found since the last batch, any order
    Progress CorrelationProgress   // containers scanned / total, lines scanned, matches
    Notices  []LogNotice           // unreadable namespace, truncated container, unmapped hits
    Done     bool
}

type CorrelationSearch interface {
    Plan(ctx context.Context, q CorrelationQuery) (CorrelationPlan, error)
    // Open reads the plan as Plan returned it (D-085): the cluster is not listed again.
    Open(ctx context.Context, p CorrelationPlan) (<-chan CorrelationBatch, error)
}
```

## 4. Algorithm

1. **Normalise the id.** `CorrelationID` lower-cases a UUID and strips braces. A non-UUID string is kept as is (opaque ids work; only case folding is lost). Matching on the decoded field compares normalised values on both sides, since UUIDs are case-insensitive while D-046's field filter is not.
2. **Plan.** For each namespace of the environment's `Scope` (concurrently, as `workloadsOf` does): list pods, apply `ContainerFilter` (application containers only; `A` includes sidecars), map each pod to a service with `RepoResolver`. A namespace that fails gives a notice, not an error. The plan exists before any log is read, so the UI can show `97 containers · 6 namespaces` and ask for confirmation.
3. **Fan-out.** A worker pool (`correlation.max_parallel`, default 16 since D-087, which starts at 4 workers and grows while it pays) reads each container's history for the window with `Limit = correlation.max_lines_per_container`. Terminated pods that still exist are read too; previous instances are not (non-goal).
4. **Prefilter on the raw line**, before decoding: `strings.Contains` for the lower-case and upper-case forms of the id. This skips decoding (about 12 µs per line with transforms, D-044) for almost every line. Mixed-case ids in a line are missed; documented, since encoders emit one case.
5. **Decode and match.** Lines that pass the prefilter are decoded with the container's own format. The line is kept when its normalised `trace_id` equals the id.
   - Passed the prefilter, decoded, but `trace_id` is empty: counted as an **unmapped hit** per format. The result carries a notice `3 lines of <service> mention the id but no field maps it (fields.trace_id in formats/…)`. A silent miss becomes a config hint.
6. **Merge and order.** Matches stream to the UI as they are found. The view sorts by the entry's own `Time` (as D-047, so the delta is the time between the application's steps), ties by `Received`, then by container read order (stable).
7. **Progress and end.** `Done` when every container has finished or the context is cancelled (`esc`).

**Truncation is reported, never silent:** a container that returns exactly `max_lines_per_container` lines gets the notice `scanned only the last N lines of <pod>`.

## 5. User experience

**Three entry points, by where the id comes from:**

| Entry | Id comes from | Scope | Key (remappable) |
|---|---|---|---|
| **Service trace** (exists, M8.2) | The `trace_id` of the line under the cursor | The open service only, its loaded buffer | `v` |
| **Aggregate from a line** (new) | The `trace_id` of the cursor line, the zoomed line, or the open trace. No typing | Every namespace of the environment | `ctrl+g` |
| **Aggregate a given id** (new) | The user types or pastes it in a prompt, from the services or logs screen | Every namespace of the environment | `ctrl+x` |

- `ctrl+g` on a line without `trace_id` flashes the same hint as `v`.
- The prompt of `ctrl+x` validates the id as typed (`CorrelationID`), shows the parse error inline, and runs on `enter`. It needs no line on screen, so it works from the services screen too.
- Both new keys open the same result view and share the confirmation. The defaults are proposals: the keymap test rejects duplicates, so a conflict shows up at build time.

| Where | Behaviour |
|---|---|
| Confirmation | Shown when the plan has more than `correlation.confirm_above_containers` containers, **and always for `production: true` environments**: `Scan 97 containers in 6 namespaces, last 1 h? enter / esc`. The scan is read-only but the load is real. |
| Scope | The namespaces of the selected environment, never other environments. Environments in the examples are one namespace each in a shared cluster, so for those the search covers that one namespace; reading across environments is not offered in v1. |
| Result view | Logs-screen rows in time order, delta column (reused from the trace view), plus a Huginn-owned origin segment `namespace/service pod-suffix`. Filters, `/`, zoom, select, copy and save work as in the trace view; save keeps redaction. |
| Header | `CORRELATION 3f2a91c4… · 27 lines · 5 services · 3 namespaces · 7 pods · 1.84 s` and, while running, `scanning 41/97 containers`. |
| Order key | `o` cycles `time` and `service, time` (lines grouped per service, services ordered by first appearance). |
| Path strip | One line: the services in order of first appearance (`gateway → order → payment → notification`), each with its worst level. A group-by on `Origin`. |
| Window | `t` / `T` / `b` as on the logs screen; changing it rescans. Default `correlation.default_window`. |
| Empty result | `no line with this id in 97 containers over the last 1 h. Widen the window (t), or check fields.trace_id for the services involved.` plus any unmapped-hit notices. |
| Not covered | A request still in flight is not followed in v1; `r` rescans. |

## 6. Configuration (data, not behaviour)

```yaml
# huginn.yaml
correlation:
  default_window: 1h
  max_parallel: 16                   # most containers read at once (D-087)
  max_lines_per_container: 200000    # scanned, not kept
  confirm_above_containers: 20
```

No field names, namespaces or service names here. The id's field is the existing `fields.trace_id` (or a transform group named `trace_id`) of each format, so services that call the id `correlation-id`, `x-request-id` or `traceId` all map to the same standard field. Keymap: new actions `correlation_from_line` and `correlation_search`, remappable in `ui.yaml`.

## 7. Cost and safety

| Concern | Control |
|---|---|
| API server and network load | Bounded concurrency, window required, per-container line cap, confirmation above a threshold and on production. |
| Memory | Only matches are kept (a few lines), capped by `logs.buffer_lines`. The scan holds one line at a time per worker. |
| Time | Results stream in as found; `esc` cancels every stream through the context. |
| Permissions | Per-namespace and per-pod failures become notices (`ErrForbidden` classified at the adapter boundary). |
| Read only | Uses only `LogSource.Stream` and `ClusterClient.List*`, already read only. |
| Credentials | Only the user's kubeconfig context, as everywhere else. No cloud credentials, no gcloud. |
| Secrets | The id is not secret. Rendered and exported lines go through the existing `Redactor`. |
| Clock skew | Ordering by application time can show a small negative delta across nodes. Documented; the received time stays visible in zoom. |

## 8. Tests

- **domain**: `CorrelationID` (UUID forms, case, braces, opaque ids), raw prefilter (match, no match, upper case), ordering with ties.
- **app**, against fakes in `portstest`: matches across three namespaces, a forbidden namespace (others still answer), truncation notice, unmapped-hit notice, cancellation stops every stream, concurrency never exceeds `max_parallel`, decode is not called for lines that fail the prefilter.
- **tui**: golden files for the result view, the progress header, the confirmation, the empty result, the order toggle; then `go test ./internal/adapters/driving/tui -update` and review the diff.
- **bootstrap**, `--demo` end to end: extend the generator so one request crosses several services and namespaces; `ctrl+g` on one of its lines shows them all.
- **Benchmark**: scan throughput over 1 M synthetic lines with a 0.01 % hit rate, prefilter on and off. The prefilter claim in §4 is an estimate until this exists.

## 9. Delivery

1. `domain.CorrelationID`, `Origin`, ordering, with tests.
2. Port, `app.CorrelationSearches` with its bounds, progress and notices, fakes. If needed, extract the history read from `tailer` first, behaviour unchanged.
3. Config section, schema, `docs/CONFIG.md`, bootstrap wiring.
4. TUI result view, `ctrl+g` from a line or an open trace, `ctrl+x` prompt with a typed id, goldens.
5. Demo data across namespaces, end-to-end test, benchmark.
6. `huginn trace` CLI (optional, can ship later).
7. Docs: README keys, help screen, **D-081** (proposed): client-side scan only, driving port at use-case level, `Origin` pointer on `LogEntry`, confirmation rule on production. Correct the `ctrl+t` reservation text in `DECISIONS.md`.

## 10. Decisions

Confirmed by the owner:
1. **Client-side scan only in v1**: no Cloud Logging or other backend, no gcloud, no new dependency.
2. **`LogEntry.Origin *Origin`** (8 B per entry). The namespace is needed because pod names like `db-0` repeat across namespaces.
3. **Keys `ctrl+g` (from a line) and `ctrl+x` (typed id).** `ctrl+t` is already bound to timestamps in `keys.go`.
4. **Confirmation always on production environments**, even for a small plan.
5. **Strict match on `trace_id`** with unmapped-hit notices.

Open, none blocking:
- **Scope beyond the environment's namespaces** (the whole cluster, other environments): not offered in v1. Revisit if one environment per namespace proves too narrow.
- **To verify while building:** `tailer.history` usable without the follow loop; `ctrl+x` free in the keymap; the prefilter speedup (benchmark); whether the clipboard port can offer a UUID default (otherwise paste into the prompt).

## 11. Non-goals

- Any server-side log backend (Cloud Logging, Loki, Elastic) in v1. A later one would implement `CorrelationSearch` behind the same view, and could reach lines the kubelet no longer holds.
- Following a request still running (live), previous container instances, other environments or clusters in one search.
- Lines older than what the kubelet still keeps (rotated files, deleted pods).
- Distributed-trace span trees (parent/child). This is a flat, time-ordered list.
- Saving search history or building any local index.

## 12. As built

Built and tested: every step of §9 (domain types, port and use case, config section and schema, the TUI result view with `ctrl+g` and `ctrl+x`, the demo request shared across services with its end-to-end test) and the extras that were first left out:

- `o` in the aggregated view cycles oldest first, newest first, and grouped by service (oldest first inside each). The summary and the delta column keep counting from the earliest line.
- The path strip replaces the pod strip: the services in the order their first line came (`path app-rec/gateway → app-rec/orders → app-pay/payments`).
- `y` copies and saves name the origin before the pod (`+310 ms app-pay/payments n5m1z …`); `Y` (raw) is the line as received.
- `huginn trace <id>` prints the lines in time order from a shell (`--since`, `--from/--to`, `--namespace`, `--containers`, `--raw`). A production environment, or more containers than `correlation.confirm_above_containers`, is refused unless `--yes` is given, as the TUI asks first. Notices go to stderr, and no line found is an error (exit 1), as for grep. Output goes through `ui.redact`.
- Benchmarks (`internal/bootstrap/correlation_bench_test.go`).

**Still not built:**

| Left out | Why / what happens instead |
|---|---|
| Ids written in mixed case differently from the typed one | Not matched by the raw pre-filter (§4.4). |

**Checked while building:** `tailer.history` cannot be reused without its session collector, so the scan reads `LogSource` directly (about 120 lines in `app/correlation.go`). `ctrl+g` and `ctrl+x` were free in the keymap. The clipboard port has no read method, so the prompt has no clipboard default: paste into it.

**Measured** (`go test ./internal/bootstrap -run xxx -bench 'Correlation|Decode'`, one laptop, i7-8850H, Windows): decoding one line of the example JSON format costs about 3.6 µs and 15 allocations; the raw test that lets the search skip it costs about 0.25 µs and none, about 15 times less per skipped line. A scan of the whole demo cluster ran at about 250,000 lines/s; that includes the demo's own line generation and no network, so it says nothing about a real cluster's read speed.

**Not run against a real cluster.** The tests use fakes and the demo cluster.
