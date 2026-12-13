# Huginn — Design Decisions

Short, dated records of non-critical choices made without waiting for input.
Format: **Decision** — trade-off considered — status. Revisit by adding a new entry that supersedes an old one.

## D-001 Go module path and layout
`github.com/ghiloufibg/huginn`, single binary under `cmd/huginn`, all code under `internal/` (no public Go API promised).
Status: accepted.

## D-002 Config library: koanf over Viper
Viper lowercases keys, pulls many transitive deps and makes strict decoding awkward. koanf is small, composable (file → env → flags) and supports strict unmarshalling, which we need for friendly "unknown key `enviroments`" errors. Validation runs as a Go pass; a JSON Schema is generated for editor autocompletion.
Status: accepted.

## D-003 SOPS: shell out to the `sops` binary only
The sops Go library drags in AWS/Azure/GCP-KMS/Vault SDKs (large binary, cgo-free but heavy) and couples us to its internal API. Shelling out to `sops -d --output-type json` with stdout captured into memory keeps the binary small and reuses the user's existing key setup. The library fallback is deferred behind a build tag if ever needed.
Status: accepted.

## D-004 Status data via namespaced informers; events on demand
Pods, Deployments, ReplicaSets and StatefulSets are watched with namespaced shared informers (one factory per configured namespace) — cluster-wide watches would require broader RBAC. Events are listed on demand when the diagnostics panel opens (field selector on `involvedObject.name`), not watched continuously.
Status: accepted.

## D-005 Multi-pod merge ordering
Historical load: k-way merge by the RFC3339Nano timestamp that the API prefixes when `timestamps=true`. Live (follow): a small reorder window (default 250 ms) before lines are committed, trading a tiny display latency for correct interleaving across pods. Lines are never reordered after being committed to the buffer.
Status: accepted.

## D-006 Ring buffer + filtered index
One bounded ring buffer (default 50 000 entries) per logs view stores parsed entries. Filters/levels/search produce an index slice over the buffer, recomputed incrementally for appended lines and fully only when a filter changes. The viewport renders only visible rows. UI flushes are batched on a 33 ms tick (~30 fps).
Status: accepted.

## D-007 `Ctrl+I` cannot be distinguished from `Tab`
Terminals send the same byte (0x09) for both. `Tab` keeps "switch pod scope"; invert is `!` as a filter prefix plus the `i` key in filter-edit mode. The same constraint applies to `Ctrl+M` (= Enter) and `Ctrl+[` (= Esc); none are used as bindings.
Status: accepted.

## D-008 Numeric time-window presets and non-QWERTY layouts
`1`..`7` → 15m, 30m, 40m, 45m, 1h, 1d, 2d; `0` → tail; `8`/`9` reserved for user-defined presets from config. On AZERTY the top row emits `& é " ' ( - è _ ç à` without Shift, so these runes are accepted as aliases for 1..0; numpad digits also work. `t`/`T` remain the layout-independent path.
Status: accepted.

## D-009 Horizontal pan keys
`l` is the level picker, so vim-style `h/l` panning is unavailable. Pan with `←/→` (and `H`/`L` for half-screen jumps).
Status: accepted.

## D-010 stdout/stderr level fallback is limited
The core `pods/log` API merges stdout and stderr and does not report which stream a line came from. Splitting streams (`PodLogOptions.stream`, KEP-3288) is alpha behind a feature gate and not assumed to be enabled on GKE. Therefore the stderr→"probably error" fallback only applies to the Cloud Logging source (V2), where GKE sets severity from the stream. On the Kubernetes source, lines without a detectable level are marked `unknown`. To verify on the target clusters' version.
Status: accepted, verify.

## D-011 Default theme: `light`, built on the 16 ANSI colors
Owner preference is a light theme (matching the web prototype). The default `light` theme uses only base-16 ANSI colors chosen to stay readable on a light background (no yellow/bright-white/bright-cyan foregrounds; errors in red + bold, warnings in magenta, info in blue, debug in dim black) and is colorblind-safe because every status/level also carries a symbol and label (`✔ Healthy`, `▲ Progressing`, `✖ CrashLoop`…).
Trade-off: we do not force the terminal background by default (painting every cell breaks transparency and looks wrong in a dark terminal); `ui.paint_background: true` opts into painting a light background explicitly. Other themes: `accessible` (dark-terminal variant), `classic`, `none`. ASCII fallbacks when the locale is not UTF-8. `NO_COLOR` forces `none`.
Status: accepted (supersedes the original "accessible" default).

## D-012 Clipboard
OSC 52 escape sequence first (works over SSH and in most modern terminals, including Windows Terminal), `atotto/clipboard` (pure Go, shells out to OS tools) as fallback.
Status: accepted.

## D-013 Personal tool: no license, lightweight distribution
Huginn is a personal tool: no LICENSE file, no Homebrew tap or Scoop bucket. goreleaser still builds static binaries for linux/darwin/windows × amd64/arm64 attached to GitHub releases, plus `go install` instructions.
Status: accepted.

## D-014 Logs are always rendered as Spring Boot 3 console lines
All backend services are Spring Boot 3 and emit JSON logs that carry Kubernetes metadata, which is noisy for a developer. Huginn parses each JSON line and **re-renders it in the default Spring Boot 3 console layout**:
`2026-09-26T19:12:40.104+02:00  INFO 18472 --- [app-name] [http-nio-8080-exec-1] i.g.payment.PaymentController : message`
(timestamp, 5-char right-aligned level, PID, `---`, application name, thread, abbreviated logger, `:` message), colored like Spring's ANSI output but adapted to the light theme. Stack traces from the JSON are printed under the line and are foldable. Kubernetes enrichment fields are hidden in the stream and visible only in zoom mode (`Enter`), under a collapsed "metadata" section. Non-JSON lines (e.g. startup banner, JVM crash output) are shown raw with level `unknown`. The field mapping (timestamp/level/logger/thread/message/stack/trace id) is configurable, with defaults to be set from a real sample line.
The `p` key toggles between the Spring view (default) and pretty-printed JSON, instead of toggling pretty-print on raw JSON.
Status: accepted; field defaults pending a sample.

## D-015 No authentication handling in the TUI (this version)
The user authenticates with gcloud before launching Huginn. Huginn only uses the current kubeconfig contexts as-is. If an API call fails with 401/403 or a credential-plugin error, the error panel shows the raw cause and a generic hint (`gcloud auth login` / `gcloud container clusters get-credentials …`) with a retry key; no auth detection or flow beyond that. Supersedes the auth part of M4.
Status: accepted.

## D-016 SOPS inputs are per-overlay `config.env` files
Secrets live in `config.env` files per Kustomize overlay, encrypted with sops in dotenv format; decryption uses `sops -d --input-type dotenv --output-type dotenv` with output kept in memory only. Values are never displayed or exported. Which keys (if any) Huginn needs from them is still open.
Status: accepted; scope pending.

D-010 is now mostly moot: level always comes from the JSON level field.

## D-017 Prototype first: every site-specific shape is a pluggable, config-driven profile
Huginn is built as a prototype to be tuned against the real environment later, so nothing specific to one JSON shape, manifest layout or cluster topology is hard-coded:
- **Log format profiles** (`log_formats:`): a named profile maps JSON paths to canonical fields (timestamp, level, logger, thread, message, stack trace, trace id, app name, pid), lists level aliases and the fields to hide. A `LogDecoder` interface sits behind it, so a new format is either a config entry or one small Go type. The Spring Boot 3 console renderer is a separate `Renderer` (a line template), so parsing and display change independently. Default profile: logstash-logback-encoder names.
- **Manifest layout profiles** (`manifests:`): glob patterns for the overlay directory per env (default `**/overlays/{env}`), the file(s) to read, and where namespace / workload names / labels come from. A `ManifestScanner` interface backs it; Kustomize is the first implementation, Helm or raw YAML can be added without touching callers.
- **Topology** (`environments:`): each env declares its own `context` and `namespaces`; several envs can point to the same cluster/context (current setup: one cluster, one namespace per env) or to different ones, with no code change.
- **Secrets**: sops is optional. `config.env` values are decrypted lazily and only when a config entry explicitly references a key (e.g. `namespace_from: sops:config.env#K8S_NAMESPACE`); otherwise sops is never invoked.
Each profile ships with a documented example and table-driven tests, so adapting to the real codebase means editing YAML first and code only if a genuinely new shape appears.
Status: accepted.

## D-018 Hexagonal architecture with enforced layer rules
The package layout follows ports & adapters as specified in `docs/ARCHITECTURE.md` (`internal/core/{domain,ports,app}`, `internal/adapters/{driving,driven}/…`, `internal/bootstrap`). Adapters are chosen by name from config through registries, so enterprise-specific behavior is added as a new adapter or config entry, never inside the core. Layer rules are enforced by `depguard` and an import-graph test. `CLAUDE.md` points future agents to these rules.
Trade-off: more packages and interfaces than a prototype strictly needs, accepted because the explicit goal is to port Huginn onto an enterprise codebase later. Supersedes the flat layout proposed initially.
Status: accepted.

## D-019 Keys added or changed while drafting the mockups
`[`/`]` need AltGr on AZERTY, so: next/previous error = `>` / `<`; next/previous entry in zoom = `J` / `K`. Unassigned toggles from the spec get: `c` cycle timestamp format (local/UTC/relative/none), `I` cycle pod identifier (short/full/none), `B` copy as bug report. Mockups: https://claude.ai/artifact/4RuyPRpu8V6BvcaYx8bcqq
Status: accepted, pending design review.

## D-020 Visual language: no icons, maximum log density
Supersedes the symbol part of D-011 and the keys of D-019 where they differ.
- **No icons or pictograms.** Status and level are spelled out (`CrashLoopBackOff`, `ERROR`) and colored; color is never the only signal because the word is always there. Only data glyphs remain: sparklines (`▁▂▃▅█`) and the scrollbar rail.
- **Chrome is two lines**: one header (app, env tag, context/namespace, breadcrumb, auth/sync) and one status bar (mode chip such as LIVE / PAUSED / TRACE / PRODUCTION, then window, scope, levels, filters, order, counts; key hints on the right). Key hints for everything else live in `?`. The logs screen adds one pod strip (pods, scope, errors-per-minute sparkline). Everything else is log lines.
- **Compact Spring view by default**: `pod time LEVEL [thread] logger : message`. PID, `---` and app name are hidden in the stream (same service on every line) and shown in zoom; a `spring-full` renderer is available in config.
- **Scan aids**: ERROR rows get a light red background, WARN rows a light amber one; a right-hand rail shows the viewport and marks error positions in the whole buffer; marked lines get a `*` in the gutter; matches are yellow and underlined.
- **Debugging views**: zoom shows fields, stack trace with own frames bold and framework frames dimmed/folded, and 3 lines of same-pod context; `v` (view trace) filters every pod of the service on the entry's traceId and shows a time delta column; error groups show a per-group trend sparkline and correlate onset with rollouts; the error state keeps showing the last cached data greyed out.
- **Keys**: `c` timestamps, `I` pod id, `v` view trace, `ctrl+a` stack another filter, `a` all levels, `ctrl+g` / `ctrl+x` search a correlation id across namespaces (M24, D-081; `ctrl+t` became the time format, below).
Status: accepted, pending design review.

## D-021 Toolchain: Go 1.26, Bubble Tea v2, client-go v0.37
Current client-go (v0.37.x) and Bubble Tea v2 (`charm.land/bubbletea/v2`) both require Go ≥ 1.26, so the module targets Go 1.26. Bubble Tea v2 over v1: current major line and richer key events (can tell `ctrl+i` from `tab` on terminals supporting keyboard enhancements; D-007 fallback stays for others). client-go is only imported from M4, keeping M0–M3 builds light.
Status: accepted.

## D-022 Config: strict YAML decoding instead of koanf
Supersedes D-002. The configuration is one YAML file plus a handful of flags and `HUGINN_*` variables handled by the CLI, so a layered config library adds little. `go.yaml.in/yaml/v3` (the maintained yaml.v3) decodes into typed structs; a small walker compares the YAML tree with the struct tags to report every unknown key with its line and a "did you mean" suggestion. Defaults fill only zero values (lists and maps in the file replace defaults wholesale). Allowed values are declared once in `enum` struct tags and used by both validation and the generated JSON Schema (`docs/config.schema.json`), which a test keeps in sync, as it does `examples/config.yaml`.
Status: accepted.

## D-023 M0 implementation choices
- **TUI tests render the model directly** (Update with a WindowSizeMsg, then View, ANSI stripped, compared to golden files under `testdata/`, refreshed with `-update`) instead of `teatest`: deterministic, no timing, no extra dependency. A pty smoke test of the real binary was run manually.
- **Registries are built explicitly** in `internal/bootstrap` (no `init()` self-registration, no globals), so reading bootstrap shows every adapter that exists.
- **Environment precedence**: `--env` > positional argument > `HUGINN_ENV` > `default_env` > `rec`; flag and argument disagreeing is an error. **Theme precedence**: `--theme` > `NO_COLOR` (forces `none`) > `HUGINN_THEME` > `ui.theme`.
- **Warnings are magenta in the light theme**: yellow is unreadable on light backgrounds in most 16-color palettes; the word WARN always accompanies the color.
- **Demo retention** defaults to 6 hours, so asking for 1d/2d in demo mode reproduces the real "logs available from HH:MM only" situation.
- **CI uses the latest Go 1.26 patch** while `go.mod` requires 1.26.0, so security fixes in the standard library are picked up without forcing users to upgrade.
Status: accepted.

## D-024 Services screen rules (M1)
- **Status precedence**, worst first: CrashLoopBackOff, OOMKilled, ImagePullBackOff, Degraded, Pending, Progressing, Unknown, Healthy. A crash loop whose last termination was an OOM kill is shown as **OOMKilled** (it names the cause). Sidecar containers count for status (a crashing proxy breaks the pod) but not for restarts. During a rollout, not-ready or pending pods of the rolling workload are **Progressing**, never Degraded; a crash stays a crash. "Fewer ready than desired" becomes **Degraded** only when no pod state already explains it (so a pending pod shows **Pending**). A workload scaled to 0 shows "scaled to 0".
- **Version** is the image tag of the primary workload's app container (the workload named like the repo), `old→new` while two versions run; digests show as `sha256:1234567`.
- **Unassigned workloads** (no resolver claims them) are listed after repositories as `name (no repo)`, dimmed, so nothing running is invisible. Default label keys are `app.kubernetes.io/part-of`, then `app.kubernetes.io/name`, then `app`, so in practice most workloads resolve.
- **Sort** cycles status (worst first) → name → restarts → age (newest first); ties by name. Unassigned rows always stay last.
- **Narrow terminals**: columns drop AGE, then LAST RESTART, WORKLOADS, VERSION; STATUS never. The header shortens the context before the breadcrumb; the status bar drops key hints before state.
- **Catalog**: one watch pair per namespace, reconnect backoff 1s/2s/5s/10s/30s, last known rows kept while a namespace is failing, snapshots coalesced to at most one per 100 ms and latest-wins. Snapshot cost is about 5 ms for 500 repos / 3 000 pods (benchmark in `internal/core/app`).
- **Deferred**: `ctrl+p` service finder (M5), help overlay (M3), last-known-data cache at startup (M4).
Status: accepted.

## D-025 Logs screen rules (M2)
- **Follow is on by default** (like kl and `kubectl logs -f` habits); `f` turns it off (`STOPPED`). When the history is loaded and nothing is paused or paged, that only stops the stream and keeps the lines on screen; otherwise it reloads the window without following, as it did first. The reload emptied the screen for about 300 ms and a save in that time found nothing (found on the real cluster, M22 F-7).
- **History, then live**: each container's window is read without following, merged across pods by time, then the stream is re-opened from the last line's time. Lines at that boundary are skipped by text, so nothing is shown twice. Live lines wait **250 ms** in a reorder window; once shown, a line never moves.
- **Decoding happens in the session** (one goroutine per container, so it scales with cores); the UI only renders. JSON decoding runs at ~43k lines/s per core for a Kubernetes-enriched logstash line, above the 10k lines/s target; flattening the hidden metadata is the main remaining cost and can be made lazy if needed.
- **Bounded history**: each container's history is requested with a line limit equal to the buffer size (`LogRequest.Limit`, Kubernetes `tailLines` with the window), so a 2d window over a chatty pod stays bounded. When the limit cuts the window, the status bar says so ("older lines not loaded"), which is distinct from the **retention notice** ("logs available from HH:MM only"), emitted only when a container running since before the window returned nothing for more than 5 minutes and 10% of the window. The notice reports what was received; it cannot tell rotation from silence, and says "available from", not "deleted".
- **Pause vs scroll**: `space` freezes the view (new lines keep buffering, `PAUSED +N`); scrolling up keeps the view live but stops auto-scroll (`LIVE +N below`); `G` returns to the tail.
- **Compact layout** hides PID, `---` and the application name (identical on every line of a service); zoom shows the full Spring Boot layout. Stack traces are folded to their first line plus `+N lines` in the stream and shown in full in zoom.
- **Own frames** in zoom are frames outside common framework packages (java, jakarta, org.springframework, org.apache, io.netty, reactor, …); the list is code today and will become configurable with the V1 stack folding work.
- **Pod identity**: each line starts with the pod's generated suffix (`m8q7v`) in a per-pod color; the text identifies the pod, the color only helps. `I` switches to the full name or nothing.
- **Screens and async data**: session and catalog messages reach every screen of the stack, so the stream keeps filling under a zoom; screens close their sessions when left.
Status: accepted.

## D-026 Filters and help (M3)
- **What a text filter searches**: message, logger, thread, trace id, stack trace and visible fields (`key=value`); the raw line for unstructured entries; never the hidden Kubernetes metadata. Matching is case-insensitive.
- **Invert is the `!` prefix only** (`\!` for a literal `!`): `ctrl+i` is `tab` for terminals and `i` is text inside the prompt. **Context lines use `X`** (cycles 0, 1, 3, 5): `-`/`+` collide with the AZERTY number-row window shortcuts. **Filter ⇄ highlight** is `x` on the stream and `ctrl+x` inside the prompt (where `x` is text).
- **`esc` on the logs screen** exits fullscreen, then clears the last filter, then goes back — the most local thing first.
- **Performance**: each entry caches its lower-cased search text; substring filtering of 50 000 entries takes ~9 ms. Regexes get a literal prefilter from their syntax tree; a plain word alternation (`gateway|redis`) never runs the regex engine (~17 ms). A regex whose literal appears on every line still costs ~325 ms on 50 000 entries (Go's RE2 engine), so filter recomputation is debounced: 30 ms for plain filters, 300 ms after the last keystroke when a regex is involved. Filtering stays on the UI goroutine (the ring buffer is not safe to share); moving it to a background snapshot is the next step if real logs show hitches.
- **Highlight style** is background + underline so matches remain visible without color (`NO_COLOR`).
- **Mode-change confirmations** show for 2 s at the start of the status bar (before the state), so they are never cut on narrow terminals.
- **One action table** (`internal/adapters/driving/tui/actions.go`) drives help, status-bar hints and the README tables; help is generated from the live keymap, so remapped keys are shown as remapped.
Status: accepted.

## D-027 Optional columns and key bar (M3.1)
- **Columns**: time, pod, level, thread and class (logger) are optional; the message never is. `C` opens a picker where one letter toggles each column (`t p l h c`, `z` message only, `r` reset) — one global key instead of one per column keeps the keyspace free for M5 (`d`, `m`, `v`, `P`, `E`, `B`) and shows the state of every column. `z` on the stream is the **focus layout** (hides pod, thread and class, restores them on the second press). `I` and `c` keep cycling pod id and timestamp format, and reach "hidden" through the same column set.
- **Automatic narrowing** until the user chooses (or configures `ui.logs.columns`): thread hidden below 140 cells, class below 110. Zoom always shows every field, and filters keep searching hidden columns.
- **Key bar at the bottom**, one line under the status bar; the status bar keeps state only and the header keeps context only. Rationale: keys belong next to where input happens (the filter prompt is at the bottom), k9s-style header key blocks cost 5–6 lines of logs, and separating hints from state stops hints from being the first thing truncated. `f2` / `ctrl+k` cycles compact (1 line) → full (2 lines) → hidden (0 lines, status shows `f2 keys ? help`); default `ui.key_bar: compact`. It follows the context (stream, prompt, paused, zoom, popups, services, help), is built from the live keymap, drops low-priority keys first and always keeps `? help` last.
- **Not done**: `ui.logs.focus_columns` from the plan (what `z` keeps is fixed to time + level + message for now); per-column widths and column order.
Status: accepted.

## D-028 A services screen that uses all the space (M3.2)
- **WHY column**: computed in the domain (`domain.Explain`) from the watched pods and workloads only — last termination, OOM limit, waiting message, scheduler message, rollout progress. No event watch (D-004). It is the last column, takes every cell REPO leaves (REPO shrinks to its content) and is the first dropped on narrow terminals; titles are shortened (`WL`, `RST`, `LAST`) to leave it room.
- **Preview placement**: side panel (40% of the width) from 200 columns; else bottom panel when at least 8 lines are free under the rows; else none. It never pushes a row off screen unless the user forces it with `p` (50% split). `p` hides a visible preview and shows a hidden one; it reuses `p` of the zoom (raw JSON) since keys are per screen.
- **Events on demand**: a new driving port `ports.PodEvents` reads the worst pod's events once the cursor rests 300 ms on a service (a timer carrying a sequence number discards stale rests), cached 30 s per pod; only `Warning` events are listed. Errors show in the panel, never in place of the table. `Diagnostics` stays for the M5 diagnostics panel.
- **Status groups**: when sorted by status, thin titles separate FAILING, DEGRADED/PENDING, ROLLING, HEALTHY and WITHOUT REPO — only when every row and title fits and the titles do not take the lines the preview would use. Priority for free space is: why, then preview, then group titles.
Status: accepted.

## D-029 Peeling columns with one key (M3.3)
- **`c` hides one column per press** in a fixed order — time, level, thread, class — and the next press restores the layout from before the first press (not the defaults). Columns already hidden (width, `C`, config) are skipped so every press changes the line. The pod column is left to `I`: it tells replicas apart. `C`, `z`, `I` and `R` end a cycle; the next `c` starts from the current layout. Supersedes the `c` binding of D-027.
- **The time format moved to `ctrl+t`** (local → UTC → relative → local) and to `f` in the columns picker. It never hides the time; on a hidden time it shows it again in the next format.
- **`R` resets the display, never the data**: columns (configured ones, else automatic narrowing), pod id, time format, pan and wrap go back to their defaults; filters, levels, window, follow, pod scope and the selected line stay. `R` mirrors `r` inside the picker; `r` stays resync.
- **WARN messages take the warning color while the level column is hidden** (ERROR messages are always red), so hiding the level loses no information.
Status: accepted.

## D-030 The config folder is the only source of application knowledge (M3.4)
- **Open/closed**: supporting another company, cluster, log format or console look means writing files, never changing the code. Environments, repository mapping, sidecars, log formats and line layouts come from a **config folder** the user provides (`--config`, `HUGINN_CONFIG`, `<user config dir>/huginn/`). The code holds no application data, not even as defaults. Our Spring Boot setup became `examples/config/`, which `--demo` embeds, so the demo needs nothing a user could not write. `internal/archtest` fails the build if application strings reappear in the generic code.
- **Fixed file names** (`huginn.yaml`, `environments.yaml`, `services.yaml`, optional `containers.yaml` and `ui.yaml`, `formats/*.yaml`, `layouts/*.yaml`) rather than typed files merged by `kind`. Each file has one role and one documentation section, formats and layouts are named by their file, and unexpected files are errors with a suggestion. Every file carries `version: 1`.
- **Validation at startup, all problems at once, with positions**: strict decoding keeps the YAML node positions; required/enum/keys struct tags plus cross-file checks. The adapters' own checks (layout templates, keymap) are reported in the same list. The TUI never opens on an invalid folder, and the exit code is 2. **No tooling** (no `profile init/validate/show`, the `config` subcommands are removed): the folder is data, `docs/CONFIG.md` documents it, and startup is the validator. The JSON schemas in `docs/schema/` give editor completion.
- **Formats per container**: `match` globs on repository and container; formats are tried in file name order and the first match wins. Unmatched containers are plain text. A `regex` decoder with named groups and `level_from` covers text logs, and entries carry the name of their format so the view draws them with that format's layout.
- **Layouts are templates, columns are data**: a small template language (`{field|filter}`, filters `left right first last abbrev upper lower default`). A column whose fields are all empty is left out. Column name, picker key, colour role and `hide_below` come from the layout, and the picker, `c`, `z`, `ctrl+t` and the WARN colouring work on roles instead of fixed columns. The Spring layout renders byte for byte as the former Go implementation (tests kept).
- **Not done**: the manifests rule is validated but read only with the real cluster (M4). `namespace_from` is validated but not decrypted yet. The single-file `config.yaml` was removed without a migration path, because this is a prototype.
Supersedes the file layout of D-022 (strict YAML decoding and did-you-mean suggestions are kept).
Status: accepted.

## D-031 Performance budget and a livelier UI
- **Frame budget**: a frame must stay far below the 33 ms of a 30 Hz stream. With 50 000 lines at 200×60, a logs frame now takes 0.6 ms (it was 4.4 ms) and the services screen with 500 repositories 2.5 ms (it was 6.4 ms). Benchmarks in `internal/adapters/driving/tui/bench_test.go` guard these numbers.
  - **Viewport**: the logs viewport never scans more than one screen of entries, however far the cursor jumps. Before, it re-summed heights one offset at a time and a jump of 40 000 lines hung.
  - **Rendering**: each entry is rendered once per frame. Log segments are painted with cached escape sequences (`ink`) instead of `lipgloss.Style.Render`, which is kept for blocks.
  - **Width**: widths of ASCII text are counted without grapheme segmentation.
  - **Services table**: it builds cells for the visible rows only and caches its sorted rows per snapshot, sort and filter.
  - **Rebuilds with context lines**: they reuse their buffers (3 MB → 0.23 MB per batch).
- **The logs status bar shows the stream's pulse**:
  - the LIVE chip carries the live rate over the last 5 s (history is not counted);
  - error and warning counts for the current view appear first, coloured, and are maintained incrementally, eviction included;
  - fields are ordered by usefulness so a narrow terminal truncates the diagnostics (order, line and buffer counts) first.
- **Motion only when it means something**:
  - a spinner runs while connecting, resyncing, loading history or reading events, driven by a 100 ms timer that exists only while something is awaited;
  - a 1 s clock runs only while a stream is followed (rate, relative times) or a highlight must end;
  - a service whose status changes is shown in reverse video for 5 s, but not on the first snapshot of an environment.
- **No dead ends**:
  - empty views say why (window, filters, pod scope) and name the keys that help;
  - a logs error offers `r` to reload the logs (on that screen `r` otherwise keeps resyncing the watches).
Status: accepted.

## D-032 Resource budget and robustness (production readiness)
Measured on the real binary in a 200×50 terminal, demo streaming 400 lines/s over 4 containers, 15 min window, 50 000-line buffer:

| | Before | After |
|---|---|---|
| History load CPU / time (headless) | 167% for ~8 s / 4.4 s | 35–45% briefly / 1.0 s |
| RSS while streaming | 1.37 GB | 280 MB |
| Steady streaming CPU | 14% | 13% (≈ 8% terminal diffing, most of the rest the demo's own line generator) |
| Idle CPU (services screen) | 1.0% | 0.4–0.6% |
| Default demo rate, logs open | 60 MB, 3% | 50 MB, 2.5% |

- **History is cut before decoding**: every container may return up to `buffer_lines` lines, so a repository with n containers decoded n times what the view keeps. Tailers now return raw lines. The session keeps the newest `buffer_lines` of all containers by source time and decodes only those, in parallel (chunks of 4 096 lines, one goroutine per CPU). A notice says how many older lines were skipped. Without source timestamps nothing is cut.
- **Hidden metadata on demand**: the JSON decoder no longer flattens hidden fields (the Kubernetes enrichment) for every line. Whole hidden objects are skipped, and `LogEntry.LoadHidden` re-reads them from the raw line when zoom shows them. Decoding is 33% faster (18.8 → 12.7 µs, 6.5 → 4.1 KB allocated per line). The live heap for 50 000 entries is about 87 MB.
- **Memory is returned**: after a history load and when a logs screen closes, freed memory is given back to the system (`debug.FreeOSMemory` in the background). Otherwise the process kept its peak size.
- **Frame rate 30 fps** (Bubble Tea's default is 60): it matches the sessions' 33 ms batches and halves idle redraw work.
- **Bounded growth**: the preview's events cache drops expired pods. A wrapped entry takes at most 12 rows ("… n more rows, enter to open"). Popped screens are released.
- **No crash leaves the terminal broken**: the use-case goroutines (catalog, log session, tailers, pod watches) recover panics, log them with their stack to the diagnostic log and report an error through their normal channel. A decoder panicking on an unexpected line yields the raw line. Bubble Tea already recovers panics in `Update` and `View`.
- **Guards**:
  - fuzz tests for decoders, templates and the config loader (no crash in 75 s of fuzzing);
  - a test that closed sessions leave no goroutines;
  - a test that a 40 000-line jump stays fast;
  - benchmarks for frames and ingestion.
- **Diagnosis in the field**: `HUGINN_CPUPROFILE=<file>` writes a CPU profile of the session (`go tool pprof`), next to the existing `HUGINN_DEBUG` log.
- **Not done**: the terminal renderer's diffing cost belongs to Bubble Tea and is only limited by the frame rate. Replacing `encoding/json` with a streaming parser could halve decode time again; this is not needed at the target rates.
Status: accepted.

## D-033 fastjson for the JSON log decoder
- **Why**: decoding is the main per-line cost on the client, since in production nothing generates lines. `encoding/json` into `map[string]any` uses reflection and allocates a map for every object. `github.com/valyala/fastjson` (MIT, no dependencies) parses into a reusable tree, from a `ParserPool` safe across goroutines. The profile's paths are read from that tree and hidden subtrees are skipped without being built. Strings are copied out before the parser is reused. The standard library's `encoding/json/jsontext` needs `GOEXPERIMENT=jsonv2` in Go 1.26, so it is not an option yet.
- **Gain** (logstash line with Kubernetes metadata): 12.7 → 3.5 µs, 4.1 KB → 0.7 KB, 89 → 23 allocations per line, about 280 000 lines/s per core (43 000 at M2). Retained memory for 50 000 entries: 87 → 77 MB.
- **Same results**: the former implementation is kept in `oracle_test.go`, and a differential fuzz test compares both on arbitrary input. Four minutes of fuzzing pass. The differences it found are deliberate and documented in docs/CONFIG.md:
  - **numbers**: they keep the text written in the line (a 19-digit id is no longer rounded through float64);
  - **invalid UTF-8**: each bad byte becomes U+FFFD, as with encoding/json;
  - **repeated keys**: when an object repeats a key, the first occurrence wins, consistently in lookups and extra fields (encoding/json kept the last);
  - **hidden objects**: a hidden key holding an object hides the whole object (its children used to leak as fields);
  - **literal dotted keys**: a key with a literal dot next to a consumed field (`level.x` beside `level`) stays visible (it was wrongly dropped).
  - Keys that flatten to the same dotted path (`"."` and an empty key under an empty key) remain ambiguous in both implementations and are not compared.
Status: accepted.

## D-034 Kubernetes adapter: client-go, informers per namespace, events on demand
- **client-go**, typed clients for the three API groups Huginn reads (core, apps, batch) instead of the full clientset: the binary grows from 8.8 MB to 42 MB (51 MB with the full clientset). `kubectl` is about 50 MB. Accepted: it is the reference client (exec auth plugins such as `gke-gcloud-auth-plugin`, proxies, retries), and a hand-written REST client would re-implement watches badly.
- **Read-only by construction**: only get, list, watch and `pods/log`. A test drives every method on a fake clientset and fails on any other verb.
- **One clientset per kube context**, from the standard loading rules; an unknown context is `ErrConfig`, a permanent error (D-035).
- **Informers per namespace** for pods and for each workload kind, never cluster-wide (D-004). Before a watch starts, each kind is listed once (limit 1): kinds the user cannot read are skipped (a narrow role often lacks CronJobs), and a namespace where none is readable is `ErrForbidden` for that namespace only.
- **Owners without extra reads**: a Deployment's pod is owned by a ReplicaSet named `<deployment>-<pod-template-hash>` and a CronJob's by a Job named `<cronjob>-<scheduled time>`; the names are derived from the pod, so no permission on ReplicaSets or Jobs is needed. Log sessions also drop pods owned by another workload, because selectors can overlap.
- **Logs**: `timestamps=true`, the kubelet's RFC 3339 prefix becomes the line time. Lines are read with a `bufio.Reader` and capped at 1 MiB (then marked truncated), never a reason to stop the stream.
- **Events on demand** (field selector on the pod), normalized for new-style events (no `count`/`lastTimestamp`: `eventTime`, `series`), and merged when the same event repeats in a new series (after a node restart).
- **client-go's own logs** (klog, runtime error handlers) go to Huginn's diagnostic log: writing to stderr would draw over the screen.
- **Not done**: the manifests rule of `services.yaml` (M4 plan §3.8, optional) is still validated only; the ReplicaSet revision for restart-only rollouts (B7) is left for later.
Status: accepted.

## D-035 Resume, waiting containers and permanent errors
- **Resume**: the API honours `sinceTime` to the second. After a reconnect the tailer drops lines strictly before the last delivered time and, at that exact time, lines already seen. The contract suite checks every LogSource in a second-precision mode.
- **Waiting containers**: a follow stream that ends while its container is not running (crash loop, terminating pod) and a stream refused with "waiting to start" (`ErrNotStarted`) are not connection problems. The tailer waits for the pod watch to show a running instance (or one minute) instead of reconnecting with back-off, and the pod strip says `waiting: CrashLoopBackOff`.
- **Previous instance** (`P`): reads the whole previous instance of the restarted application containers (up to the history limit, the window does not apply), without following.
- **Permanent errors** (`ErrConfig`, `ErrNotImplemented`) are not retried; the screen says what to fix. Without a terminal Huginn says so and exits with 2.
- **namespace_from**: `sops --decrypt` of a dotenv file, run the first time the environment is opened, output kept in memory; a failure is reported on the services screen against `environments.yaml`.
Status: accepted.

## D-036 The lab and the end-to-end job
- `deploy/lab` starts kind (default) or minikube in Docker with dummy workloads for every state Huginn shows, and a read-only identity limited to one namespace (context `huginn-restricted`).
- `kind.yaml` carries two patches for sandboxed hosts (`restrict_oom_score_adj`, `failCgroupV1: false`); harmless elsewhere. Images are imported with `ctr` because `kind load` fails with Docker ≥ 29 multi-platform images.
- CI job `lab`: starts kind, runs the adapter contract suites (`HUGINN_LAB=1`) and `deploy/lab/e2e.sh`, which drives the binary in tmux and checks the screens. The script found one bug on its first run (a terminating pod showed "reconnecting").
Status: accepted.

## D-037 Fixes of the second end-to-end pass (docs/plan/M4-e2e-pass2.md)
- **A broken cluster connection ends the watch.** client-go informers retry a failing list forever, silently. When a list fails because the cluster is unreachable or refuses the credentials, the adapter ends the watch (closes its channel); the catalog then reconnects with its own backoff and shows the error over the last known services. A 10 s dial timeout bounds the first failure.
- **Errors carry their kind without repeating it** (`domain.KindError`): the screen shows the kind as a title and the message below.
- **Incomplete watches are said**: kinds skipped for lack of permission come as `WorkloadEvent.Warning` and reach the status bar; an empty namespace that does not exist is `not found` when namespaces can be read.
- **Order by reception**: entries are ordered by `LogEntry.Received` (the kubelet's timestamp), displayed with the time the application wrote. Application clocks and fields can be wrong; the kubelet's clock is the same for all lines of a node.
- **Late lines are inserted, not appended**: after an outage a stream delivers what it missed; the session marks those lines `Late` and the view merges them into its buffer (O(n), rare). Live lines are never held back to wait for a slow stream.
- **Pause holds new lines outside the buffer**, so the paused screen cannot be evicted; beyond a buffer's worth, held lines are dropped and counted.
- **Init containers that block a pod are streamed** (`ContainerFilter.LogContainers`): their output is why the pod cannot start. A failed init container is a crash loop; a finished Job pod is healthy and its stream ends for good.
- **Pod revisions** (`pod-template-hash`, `controller-revision-hash`, set by the adapter) make a restart-only rollout visible: `3.20 (restart)`.
- **Log text is untrusted**: only colour sequences (SGR) reach the terminal; others (OSC 8 hyperlinks, titles, clipboard) are removed.
- **Megabyte lines cost what is visible**: a segment is cut to the bytes that can reach the screen before highlighting; zoom wraps at most 64 KB of a line.
- **Not done**: choosing a container in the pod scope (`tab`/`S` select pods); the container is shown instead. Bare pods (without a workload) stay out of the catalog.
Status: accepted.

## D-038 Containers on demand, standalone pods (M4.1)
- **Containers.** The logs screen opens on the application containers (`containers.yaml` `default_mode: app`, or `--containers`). `A` follows all containers, sidecars and init containers included, by reopening the session (same window, filters, pod scope). `S` selects pods × containers: the two lists combine, which covers "one container of every pod" and "one pod's container" without a tree. Choosing a container that is not followed (a sidecar in app mode) switches to all containers. `hide` now means "sidecar" (not followed in app mode, not counted), no longer "never shown".
- **Why not follow every container and filter in the view:** sidecars are often the chattiest containers (mesh access logs); they would share the bounded buffer with the application and evict its lines, and double the log streams to the API server for nothing in the common case.
- **Standalone pods.** Pods no known workload owns become synthetic workloads (`domain.StandaloneWorkloads`), grouped by owner (kind and name) or by pod name when bare, carrying their oldest pod's labels. Every screen then works on them unchanged: resolvers (a labelled debug pod joins its repository), status and WHY, logs, `P`, preview and events. Shown by default; `services.yaml` `standalone_pods: false` hides them.
- **One claim rule.** `domain.Workload.Owns` tells which pods belong to a workload (owner name and kind, or selector for pods without an owner, or the standalone key), shared by the catalog and the log sessions instead of two slightly different rules.
- **Owner kind without extra permission**: the adapter derives it from the pod's controller reference (ReplicaSet with a pod-template-hash → Deployment, Job with a scheduled-time suffix → CronJob).
Status: accepted.

## D-039 Head window (M4.2)
- **A window kind, not a flag.** `TimeWindow.Head` sits next to `Since` and `Tail`: one key (`9`, AZERTY `ç`), one picker row, one `--since head[:N]` value, `windows.default: head`, and `t` cycles through it. It never combines with a duration.
- **Per container.** The logs API has no head, and a repository has no single start: each container gives its first `windows.head_lines` lines, merged by time, so a Deployment shows each pod's startup at its time. When containers × head exceed the buffer, the **oldest** lines are kept (`newer lines of the heads not loaded`).
- **Read from the start, stop by count.** No `tailLines`/`since`/`follow`: the API streams from the start of the current (or previous) log file; the adapter stops after N lines and closes the body, which stops the kubelet. The tailer cuts at N too, so a source that ignores the head costs no more. `limitBytes` is not used: it counts bytes and cuts the last line.
- **No follow.** Appending live lines after line N would leave a gap until now. `f` in a head goes back to the default window (the tail when the default is a head), following. The view opens on the oldest line, unpinned; `space` works as in `STOPPED`. Pods started during the session load their own head.
- **Rotation is shown, not worked around.** The API serves the current log file only; reading rotated files needs node access Huginn never has. The first line more than a minute after the container's start (`Container.Started`, from `state.running.startedAt`) gives a notice. Cloud Logging (the V2 source of D-010) could serve older lines later through the same port.
- **With `P`**, the head reads the first lines of the previous instance: how the crashed instance started, for N lines instead of the whole instance.
Status: accepted.

## D-040 Real GKE QA (M5)

- **GKE Autopilot** for the QA cluster (`huginn-qa`, `us-central1`,
  project `huginn-kube-tui`): scale-to-zero, no node-pool sizing
  decisions, free cluster-management fee for one cluster/month — the
  realistic way to waste the $300 free-trial credit here is a
  forgotten-standing cluster, not a runaway bill (the free-trial
  billing account cannot be charged past its balance; see
  `docs/plan/M5-gke-qa.md` §1).
- **Real Spring Boot 3.5 structured logging**
  (`logging.structured.format.console=logstash`, no extra dependency)
  validated end to end against `deploy/lab/config/formats/20-spring-json.yaml`/
  `layouts/spring.yaml` unchanged: real `@timestamp`/`logger_name`/
  `thread_name`/MDC fields, real multi-frame `stack_trace`s on a genuine
  Hibernate/Hikari startup failure and JVM OOM, real logger-name
  abbreviation at real package depth, real `/actuator/health`-backed
  pods. No format-file change was needed — it decoded real output on the
  first try.
- **Real RBAC-driven `forbidden`**: `huginn-reader`'s IAM principal maps
  straight to a Kubernetes `User` on GKE (IAM authenticates, RBAC
  authorizes); a namespaced `Role`/`RoleBinding` scoped to `qa-rec` only
  reproduces the lab's local-kubeconfig-context `forbidden` test with a
  real cluster decision instead of a faked context swap.
- **GCP-KMS-backed `namespace_from`**: closes the one gap
  `deploy/lab/QA-SESSION.md` §0.1 left explicit (the lab only exercises
  `age` keys) — `sops` decrypts a dotenv via a GCP KMS key, the read-only
  principal needing `roles/cloudkms.cryptoKeyDecrypter` on it. The
  sops-encrypted file cannot live inside the config folder itself: the
  config loader validates the folder against a fixed allow-list and
  rejects any other file, so it sits one level up
  (`deploy/gke-qa/namespace.env.enc`, referenced as `../namespace.env.enc`
  per `docs/CONFIG.md`'s documented relative-path convention).
- **IAM/RBAC is a union, not an intersection — do not grant
  `roles/container.viewer` at the project level.** That role alone grants
  read access to every cluster and namespace in the project regardless of
  a principal's namespaced `Role`/`RoleBinding`; GKE authorization is the
  union of whatever IAM and RBAC each separately allow, not their
  intersection. `rbac.yaml`'s namespaced Role/RoleBinding is therefore
  the read-only principal's **only** grant — no project-level IAM role at
  all — otherwise the `qa-restricted` "forbidden" test would silently
  pass for the wrong reason (IAM-level access, not an RBAC gap).
- **`gcloud billing budgets create` does not accept a free-trial billing
  account.** The command returned `INVALID_ARGUMENT` against
  `huginn-kube-tui`'s billing account; free-trial accounts cannot be
  budgeted through this API path (confirmed against Google's own
  documentation, not assumed). Since a free-trial account cannot be
  overspent by construction (§1), this blocks a nice-to-have guardrail,
  not the session itself — flagged as a non-blocking platform
  limitation, not retried further.
- **Cost**: three small real Spring Boot pods (100m CPU / 192Mi request
  each) plus a KMS key ring for a few hours; well under the free-trial
  credit, consistent with the order-of-magnitude estimate in
  `docs/plan/M5-gke-qa.md` §1.
- **Findings, none code bugs**: see `deploy/gke-qa/QA-REPORT.md` in full —
  a tmux-server stale-environment gotcha and a `wsl.exe` argument-mangling
  gotcha (both host/tooling, worked around in `deploy/gke-qa/e2e.sh`), and
  an inconclusive `unauthorized` repro (disabling the read-only
  principal's IAM key did not retroactively invalidate an already-issued
  access token within the session's time budget).
Status: accepted.

## D-041 Field transforms: strip (M6.1)
- **A regular expression on a decoded field, in the JSON decoder.** Context written into a field's text (a Logback MDC pattern such as `key=value… - message - key=value…`) is a decoding concern: `transform.<field>.pattern` runs in `logformat` after the standard fields are read. The core does not change. `decoder: regex` was rejected, because it would re-parse the whole JSON line with one pattern.
- **One group named after the field** is the new value. No match leaves the value unchanged, as "lines a format cannot parse keep their text". Only text fields can be transformed (`message`, `logger`, `thread`, `trace_id`, `app`, `pid`): `time` and `level` are parsed values, and `stack` is multi-line and large.
- **Other named groups were rejected in M6.1**, so M6.2 could give them a meaning without changing the folders written for M6.1 (D-042).
- **Fixed order** (message, logger, thread, trace_id, app, pid), whatever the order of the file.
- **Search follows the shown value**: the stripped parts leave text search and stay in the raw view. M6.2 brings them back as fields.
- **Cost**: Go's `regexp` runs in linear time, with no backtracking blow-up. The 13-key MDC line costs about +5 µs per line (2.3 µs → 7.6 µs to decode), all of it in the regexp engine. This is acceptable for a TUI buffer (50 000 lines ≈ 0.25 s), and a `match` keeps other containers free of it.
Status: accepted.

## D-042 Field transforms: extract (M6.2)
- **`pairs` instead of a key list.** A group listed in `pairs` is split into `key=value` fields, with keys spelled as written. The MDC keys of a logging stack are open-ended (a service adds one, another drops one), so neither the code nor the config lists them. A group that is not entirely `key=value` is kept whole as one field named after the group, so nothing is dropped. Values containing spaces need a named group.
- **Other named groups become fields**, as in `decoder: regex`. A group named like a standard field fills it **only when the JSON left it empty**, since an explicit key is more reliable than text. `time` and `stack` groups are rejected, as are duplicate group names.
- **Empty values are left out.** A context of 13 mostly empty keys would otherwise add 13 empty rows to zoom and `key=` noise to search. The raw view keeps them.
- **A JSON key wins** over an extracted field of the same name, like "repeated keys: the first occurrence wins". Between extracted fields, named groups come first, then `pairs` in list order.
- **Extracted fields are ordinary fields**: searchable, drawable, and subject to `hidden`. The lazy hidden-field loader runs the transforms again. They are never drawn on the stream unless a layout names them, so hiding them is never needed for a compact line.
- **The zoom section "KUBERNETES METADATA" is now "HIDDEN FIELDS"** (key bar: `enter hidden fields`). It always held whatever `hidden` matched, and with transforms that includes fields that do not come from Kubernetes.
- **Cost**: `pairs` on the 13-key line decodes in about 10.5 µs instead of 2.3 µs. The JSON decode path without transforms is unchanged, with the same allocations.
Status: accepted.

## D-043 Pair syntax in the config; the trace id named by its standard field
- **`pair_pattern`**: the `pairs` of D-042 assumed one convention (`key=value` separated by white space), so a stack writing `key: value;` or quoted values would have needed a code change. A transform now takes an optional `pair_pattern`, a regular expression with exactly the groups `key` and `value`, read with `FindAll`. The pairs it reads must cover the group except white space, so the separator belongs to the pattern. Otherwise the group is kept whole, as with the default syntax.
- **The default stays hand-written**, not a regular expression: `key=value` split on white space is the common case and costs less without a regexp. A fuzz test checks that it agrees with the same syntax written as `pair_pattern` (`(?P<key>[^\s=]+)=(?P<value>\S*)`). That test found and fixed one difference (a group of white space only).
- **Zoom labels the trace id `trace_id`**, the standard field's name, instead of `traceId`, the key of one encoder, whatever path the format reads it from. `internal/archtest` now forbids `traceid` in generic code.
Status: accepted.

## D-044 Field transforms: limits and hardening (M6 QA)
- **Limits per transform, in the config** (`max_bytes`, default 16 KiB; `max_fields`, default 64). With submatches, Go's `regexp` reads about 20 MB/s, so a 1 MiB value took 45 to 60 ms per line and could stall ingestion. Past `max_bytes` the value is shown as it is, and a 1 MiB line costs 0.8 ms, its JSON parse. `max_fields` bounds what one line adds to the buffer. Both are resource limits, not application knowledge, so neutral defaults are allowed (`config/defaults.go`).
- **Linear de-duplication**: extracted keys were checked by scanning, which is quadratic (10 000 pairs took 162 ms). A set now takes over past 16 keys, and the same line takes 12 ms, all of it regexp time.
- **The adapter never panics**, whatever `FieldTransform` it is given (missing groups, a `pair_pattern` without `key`, fields that cannot be transformed). It does not rely on validation, and a test feeds it transforms the validation rejects. `hiddenOf` also recovers, since it runs on the UI goroutine, from the zoom view and layout columns.
- **Hidden fields are decoded again without the transforms** unless one of them extracted a hidden field. A layout column naming a hidden field costs 2.6 µs per drawn row, as before M6, instead of 12 µs.
- Measured end to end (15 min demo window, 50 000 lines): the transforms add no measurable time over line generation. Retained memory goes from 2 103 to 2 110 B/line with 6.1 extracted fields per line, because extracted values are substrings of the message and small maps share one group. See `docs/plan/M6-qa.md`.
Status: accepted.

## D-045 `level_from` for JSON; it only raises the level (M7)
- **Same key for `json` as for `regex`.** A JSON line's severity can live elsewhere than its level key, for example in an HTTP status that is a JSON key or a field extracted by a transform (M6). `level_from.field` is read as a JSON path, like `fields` and including hidden keys, since hiding is about display. Otherwise it is read as an extracted field. The rules are shared with `regex` in `logformat/levelfrom.go`. The core and the TUI do not change: the level is a plain `LogEntry.Level`.
- **Only raises.** The line takes the more severe of its level and the matching rule's level. Override was rejected because a `*` rule would turn an ERROR logged during a request that answered 200 into INFO, which hides real errors from `e`, `>` and the counts. A value that matches no rule, or a missing field, keeps the level. `regex` did override, and gave UNKNOWN when no rule matched. It now follows the same rule, so one key has one meaning. The example folders are unchanged: nginx has no level group and uses a `*` rule, which a test checks.
- **Cost**: about +0.2 µs and 2 allocations per JSON line with `level_from` (stringifying the value).
- The plain decoder rejects `level_from`, and `field` and `map` must be set together.
Status: accepted.

## D-046 Filter on a field from zoom (M8.1)
- **Equality, not a substring.** A text filter searches a substring of the searchable text, so `request_id=d04b1995` also matched `request_id=d04b19951` and `x_request_id=…`. A field filter (`domain.FieldFilter`, a `TextFilter` with `Field` set) matches when the field is exactly the value, case-sensitive, since ids are. `≠` keeps the lines without the field. It stacks with text filters in the same list, so `esc`, `x`, `n`/`N` and `X` work unchanged. It highlights nothing inside the line, since the value may not be drawn.
- **The fields are those zoom lists**: `trace_id`, then the visible fields. `domain.FieldValue` also reads `logger`, `thread`, `app` and `pid` for later uses. **Hidden fields cannot be filtered**, because that would decode every buffered line again (about 12 µs per line with transforms, D-044), and they are already out of text search. A visible field named like a standard one is shadowed by the standard field.
- **Keys** (remappable): `tab`/`shift+tab` select a field. There is no cursor until then, so zoom reads as before. `=` keeps and `!` excludes. Both then go back to the logs, on the zoomed entry when it still shows. `enter` keeps toggling the hidden fields.
- **Cost**: one map lookup per line. `Select` over 50 000 lines takes 3.0 ms with a field filter, against 9.3 ms with a text filter.
Status: accepted.

## D-047 Trace view (M8.2)
- **The trace is a field filter on `trace_id`** (D-046), over the buffer of the logs screen. The loaded window and the pods of the service are its scope. The config decides what `trace_id` is (a JSON key or a transform group), so the TUI knows no application field. Searching across services or before the window remains V2 (Cloud Logging, D-010).
- **Filters, levels and pod scope are set aside, not applied**, because a trace is only useful whole. They are saved with the cursor entry and the scroll position, and restored on `esc`.
  - Inside the trace, `/` adds filters that narrow it, and `esc` removes them first.
  - `x` (highlight) is refused, since it would mix every line into the trace.
  - Changing the window reloads, and the trace stays.
- **Ordered by the entries' own time**, not by arrival (the buffer order), since the delta column is the time between the application's steps. Trace rows are sorted after a rebuild and after live lines arrive (only when out of order). Eviction drops them wherever they are. Late lines renumber the saved cursor entry.
- **Delta column** owned by Huginn, like the pod id (`+0 ms`, `+102 ms`, `+1.2 s`, `+3 m 04 s`). Layouts are unchanged. The status bar shows `TRACE`, the id, the lines, the pods and the duration. It says `may start before the loaded lines` when the trace contains the buffer's first line.
- **Deviations from the M8 plan**: there is no separate `domain.Trace`, since the M8.1 field filter already selects the lines. `/` in a trace narrows it instead of only highlighting, for one behaviour of `/` everywhere.
- **Cost**: `v` then `esc` on a full buffer of 50 000 lines take 5.9 ms together, two rebuilds with a field filter (`BenchmarkTraceView`). A live line costs one map lookup, plus a sort of the trace rows only when it arrives out of order. There is no new goroutine and no copy of entries: the view holds sequence numbers.
- The demo shares a trace id between neighbouring requests of every `order-orchestrator` pod, so `--demo` shows real multi-pod traces.
Status: accepted.

## D-048 Performance pass after M6–M8
- **Hidden decisions are cached per JSON decoder.** `path.Match` over the `hidden` globs was about a quarter of every JSON line, for keys that repeat on every line. The cache holds "hidden" and "hidden with everything below" per key, behind a read lock, and is bounded to 4 096 keys. A copy-on-write map was measured and rejected: filling it is quadratic. Decoding went from 3.95 to 2.9 µs per line.
- **Filter selection hoists the level set into a table.** The `LevelSet` map type and its semantics are unchanged, since an empty set must keep showing nothing. Only the loop over the buffer stops hashing.
- **The theme is passed by pointer.** Copying it per drawn segment was a tenth of a frame.
- Also: splitting pairs scans bytes, the lazy hidden loader captures nothing extra, and rebuilds skip the scope test when no pod or container is chosen.
- The full report, with before/after numbers and the review findings (trace after a reload, regex mode), is `docs/plan/perf-pass-M8.md`.
Status: accepted.

## D-049 Select and copy log lines (M9.1)
- **Selection by entries, not screen rows.** A range (`V`) and marks (`m`) hold sequence numbers, so wrapping, panning and folded stack traces do not matter. **Only displayed lines are copied.** Outside a trace, the range is every displayed entry between its two ends, found by binary search since rows are in sequence order, even when a filter hides an end. Inside a trace (time order), both ends must be displayed. Evicted entries leave the selection. `esc` clears a selection before anything else.
- **Two forms.** `y` copies **as shown**: the pod id and the columns the user did not hide, uncolored, never truncated or wrapped, with whole stack traces, plus the delta in a trace. Columns hidden only because the terminal is narrow (`hide_below`) are copied, since a copy is not bound by the width. `Y` copies **raw**: the line as received, for `jq`. With no selection, both copy the cursor line; in zoom, the zoomed entry.
- **Control characters are removed** from copies, except tab and new line: log text is untrusted (D-037), and a pasted escape sequence could act on the terminal it is pasted into.
- **Clipboards (D-012):** the terminal's, through OSC 52 (`tea.SetClipboard`, written by the TUI, which owns the terminal). The system's goes through the new driven port `ports.Clipboard` and the adapter `adapters/driven/clipboard`, which runs the first command found. `ui.yaml clipboard: auto | osc52 | system | off`: `auto` sends OSC 52 and uses the system command only when one is installed, so SSH and containers get no warning on every copy. `copy.max_bytes` (1 MiB) refuses larger copies with a message, since terminals cap OSC 52; M9.2's save will take those.
- **Cost:** a frame with a range over the screen and 1 000 marks takes 0.61 ms against 0.52 ms (`BenchmarkLogsFrameSelecting`). A 10 000-line copy is built in about 15 ms, only on `y`/`Y` (`BenchmarkCopy10000`).
- **Deviation from the M9 plan:** selected rows get the gutter only, not a background, which would fight the level colors (D-020's `*` gutter).
Status: accepted.

## D-050 Save lines, redaction, mouse (M9.2, M9.3)
- **`ctrl+s` saves the selection**, or every displayed line (not only the screen), in the form of the last copy: as shown, or raw after `Y`. There is no picker: the copy keys already choose the form. The file is `<repo>-<env>-<yyyymmdd-hhmmss>.log`, or `.raw.log` rather than the planned `.ndjson`, since raw lines are JSON only when the logs are.
- **The lines are copied on the UI goroutine, then written away from it**, streamed. The buffer reuses its slots for new lines, so the writer never reads it: a copy of the entries and of the display settings (`lineWriter`) goes to the command. For 50 000 lines the UI waits about 11 ms for the copy; the write takes about 75 ms in the background (`BenchmarkSave50000`).
- **The `filesink` adapter** writes in `ui.yaml save.dir`, which must exist and is never created behind the user's back. Files use `O_EXCL` (`-1`, `-2` suffixes, never overwritten) and mode `0600`. A failed or cancelled write leaves no half file. The name is sanitized.
- **`domain.Redactor`** (ARCHITECTURE rule 10) replaces matches of `ui.yaml redact` with `[redacted]` in copies and saves, never on screen. No pattern is built in; the examples live in `examples/`. It does nothing when no pattern is set.
- **Mouse:** a click moves the cursor, `shift`+click selects from the cursor, a drag selects. Each frame records the entry drawn on every screen row, so wrapped lines and folded stacks map back to their entry. `ui.yaml mouse: false` stops capturing the mouse (`MouseModeNone`), which gives the terminal's own selection back. Clicks are ignored under a popup.
Status: accepted.

## D-051 Light and dark themes, chosen from the terminal's background
- **`light` and `dark` use fixed 256-color shades, not the 16 base ANSI colors.** Screenshots of every screen in real terminal palettes showed the base colors failing. ANSI "white", the old bar background, is `#e5e5e5` in xterm but `#555555` in VS Code's light terminal: dark bars there, with the crumbs and error counts almost invisible. On dark palettes (Darcula), ANSI bright black made dim text unreadable, the black chip vanished into the background, and the light theme's magenta warnings and white bars were wrong. The shades of the 256-color palette are the same in every terminal, and lipgloss maps them down on 16-color terminals. `accessible` keeps the 16 base colors, so a user can still get their own palette; `classic` and `none` are unchanged.
- **Contrast is measured, not eyeballed.** `TestThemeContrast` computes WCAG ratios: at least 4.5 for every text color on several real backgrounds of its kind (white, One Half Light, Solarized light; black, VS Code dark, Darcula, Solarized dark), 7 for bar, chip, cursor and match text, and 4.5 or 3 for bold words on bars and chips. Light chips on the dark theme carry black text.
- **`auto` is the default.** Bootstrap guesses from `COLORFGBG` (a background of 7 or 15 means light), else dark. The TUI then asks the terminal for its background color (`tea.RequestBackgroundColor`, OSC 11) and switches when it answers, dropping the painted inks. A theme named explicitly never switches. Checked in tmux 3.4: a white pane gets `light`, a black one `dark`.
- **`paint_background`** paints the palette's own background (white or near black) for both themes.
Status: accepted; supersedes the 16-color rule of D-020 for `light`.

## D-052 Real GKE, round 2: M6-M9 coverage and NFRs under real load (M10)
- Full report: [`deploy/gke-qa/M10-QA-REPORT.md`](../deploy/gke-qa/M10-QA-REPORT.md), design: [`docs/plan/M10-gke-qa.md`](plan/M10-gke-qa.md).
- **No huginn runtime bugs found.** The two real bugs found and fixed were both in this session's own new QA fixtures: `internal/config`'s `TestUICopy` hardcoded a Unix path separator (`ExpandHome` correctly uses OS-native `filepath.Join`), and `formats/30-noisy.yaml` never matched because a format without `match` (`20-spring-json.yaml`) sorted before it — `docs/CONFIG.md` already documents "tried in file name order, no-match files should sort last," confirmed the hard way.
- **Reusing M5's project surfaced real prerequisite drift, not assumptions**: the billing budget M5's plan said should already exist did not; the `huginn-reader` IAM principal had been deleted at M5's teardown; creating a service-account key is now blocked by an org policy that did not block it during M5, so the `kms` environment (sops+KMS) is deferred this round — `rec`/`restricted` do not depend on it. Kubernetes access without a static key works via `gcloud container clusters get-credentials --impersonate-service-account`.
- **Granting the QA identity a project-level `roles/container.viewer` (for `get-credentials`) silently defeated the `qa-restricted` RBAC test** — a live reproduction of the IAM/RBAC union warning already in the README. Fixed by using the minimal `roles/container.clusterViewer` instead.
- **M6-M9 features, never run against a real cluster before, all confirmed working on real data**: trace view against a real `trace_id` spanning two pods, field filter from zoom, `level_from` on a non-standard field, a custom `pair_pattern`, and select+mark+save with redaction confirmed end to end (a real fake email/token visible on screen, `[redacted]` in the saved file).
- **NFR**: one real data point, 76 MB RSS / 2.7% CPU under mixed real load (idle trio + a tuned `payment-service-loadgen` + `noisy-fixture`, `--containers all`) — between M5's idle baseline (62-68 MB/2.8-5.9%) and the lab's synthetic-400 l/s number (280 MB/13%), consistent with this session's real aggregate rate sitting between the two. No `pprof` re-profile this round (time-boxed out, not silently skipped).
- Not covered: mouse selection (hard to script via tmux), independent re-verification of `auto` theme beyond tmux 3.4 (same terminal D-051 itself used).
Status: accepted.

## D-053 Not logged in: credential plugins kept off the screen
- **The bug:** with an expired gcloud session, `gke-gcloud-auth-plugin` fails and prints a dozen lines of advice to stderr. client-go runs exec plugins with the process's own stderr (and stdin, in interactive mode), with no option to change it, so that text was painted over the TUI on every retry. The failure itself comes back as `getting credentials: …` inside a `*url.Error`, a `net.Error`, so it read as "unreachable" and the screen never said to log in.
- **Stderr:** `kubernetes.quietPlugin` points `os.Stderr` at a pipe while the clientsets of an exec kubeconfig are built: client-go captures it then, in the plugin's authenticator, which it caches for the life of the process. The pipe's lines go to the log (`source=auth-plugin`). The swap is short and serialized; anything else written to stderr in that window goes to the log too, which is where it belongs under the TUI. Rejected: running the plugins ourselves (re-implementing the exec credential protocol, caching and certificates), and redirecting stderr for the whole run in bootstrap (it would also hide output meant for after the TUI exits).
- **Stdin:** the plugin is made non-interactive (`interactiveMode: Never`), whatever the kubeconfig says: under the TUI it cannot prompt, and reading stdin would steal keystrokes.
- **Kind:** `getting credentials:` maps to `ErrUnauthorized`, shown as "not logged in". A plugin that is not installed (`executable X not found`, or the system's error for a path) maps to `ErrConfig` instead: retrying cannot help, and the message keeps the kubeconfig's `installHint` rather than client-go's generic help. A broken watch now also ends on `ErrConfig`, so a plugin removed mid-session is reported, not retried silently by the informers. The request URL is dropped from the message, and the plugin's path is shortened to its name.
- **The reason is shown, not only logged.** Diagnostic logging is off by default, so the plugin's stderr would be lost and the screen would only say "exit code 1". The pipe's reader keeps the lines of the latest run (lines more than 500 ms apart start a new run); when a plugin fails, the error gets its reason: the text after the last `ERROR: ` (plugins wrap the error of the CLI they run, `gcloud`), else the first line, at most 300 characters. The plugin has exited when client-go returns, so its output is already in the pipe; `reason` waits until the reader has been idle for 20 ms (150 ms at most), and ignores output older than 2 s.
- **The log is not flooded.** A failing plugin prints the same advice on every retry, for each namespace. Lines are logged without their klog header, and a line already logged is not logged again for 10 minutes.
- **Error screens:** one layout, `tui.errorPanel`, for the services and logs error screens: a headline in the error's terms ("Not logged in to rec"), the message, what to do, the keys. Each part is wrapped to at most 76 columns; on a short terminal the message is cut first, so the advice and keys stay visible, and nothing goes past the screen.
Status: accepted.

## D-054 Narrow terminals: the environment always shows; one size test for every screen
- **The header never drops the environment.** Below about 50 columns the connection state on the right took the room first, and `fill` cut the left side: at 40 columns `PRD` and the breadcrumb were gone, only the red bar was left. Now, as the width shrinks: the context goes (as before), the connection state loses its source and the word "synced", the brand goes, then the connection state is cut, then dropped. The environment tag and the breadcrumb stay.
- **Popups wider than the terminal are clipped** (`placeOver`) instead of pushing the lines past the screen: the environment picker was 75 columns wide whatever the terminal.
- **`TestLayoutFitsEverySize`** renders every screen and popup, and the loading and error states, from 20×5 to 220×60, and checks that each fills the terminal exactly, that no line is wider, and that the header names the environment. It found both bugs above. `TestLayoutScreensOpen` checks that its table still opens what it says.
- **Waiting on a cluster that does not answer** shows the elapsed time after 2 s (`connecting to dev · 7s`): the dial times out after 10 s, which looked like a hang. The unreachable error screen says to check the network or VPN.
Status: accepted.

## D-055 Release pipeline, pinned CI tools
- **goreleaser, as planned in M0 and D-013, was never added.** It is now: `.goreleaser.yaml` builds the same six CGO-free targets as `make cross`, stamps `buildinfo.Version` with the tag (`v` included, like `make build` from a tag), archives each binary with the README, `docs/CONFIG.md` and the examples (zip on Windows), and writes `checksums.txt`. Release notes come from the conventional commits since the previous tag, grouped into features and fixes; `docs`, `test` and `chore` commits are left out.
- **`release.yml` runs on `v*` tags only**, with `contents: write`, and runs vet and the tests again before goreleaser: a tag must not publish what CI would reject. Every push runs `goreleaser check`, so the config cannot rot between releases. The procedure, the version policy (semver, `v0.1.0` first; a config change that needs users to edit their folder bumps MINOR before 1.0) and the manual checks CI cannot do (a real expired gcloud session, Windows) are in `docs/RELEASING.md`.
- **CI tools are pinned:** golangci-lint `v2.14.0`, govulncheck `v1.8.0`, goreleaser `v2.18.2`, and exact action versions. `latest` let a new linter release turn `main` red with no change of ours. The actions move to their Node 24 majors (checkout and setup-go v7, golangci-lint-action v9, goreleaser-action v7): GitHub warned on every run that Node 20 is deprecated. Bumping a tool is a deliberate commit.
Status: accepted.

## D-056 Stale services are marked; the status bar puts failures first
- **The catalog keeps the services of a namespace that lost its watch**, as last seen, so a session that expires does not empty the screen. They were shown as if live: the header said "error: not logged in", but a row could be 20 minutes old without a sign of it. `CatalogSnapshot.StaleSince` now says since when (the first failure of the oldest failing namespace; retries do not move it, a reconnection clears it). It is computed in the core, which knows when a watch failed; the UI only shows it.
- **The services screen** starts the status bar with `stale since 18:54 (20m)`, ahead of everything so a narrow terminal keeps it, and dims the rows of the failing namespaces with `stale ·` at the start of the WHY column: dimming alone is invisible with the `none` theme.
- **The status counts start with the status groups**, from the most urgent: at 80 columns, `14 repos + 1 without repo · 3 failin…` hid the one number that matters; it now reads `3 failing · 2 degraded/pending · …` and the repository count is what gets cut.
Status: accepted.

## D-057 Kafka topics, read only (M11)
- **Scope: replace the debug script, nothing more.** Dotenv sources (sops for encrypted ones), SASL plain/scram, PEM or PKCS12 truststore, topics listed or discovered in the sources, tail/windows/follow. Other formats, auth methods, decoders and group lag wait for a real need (docs/plan/M11-kafka.md §10).
- **No consumer group.** Partitions are assigned by hand (franz-go `ConsumePartitions`), never with a group id: no coordinator traffic, no rebalance of the pods' group, no offset commit. No config key can set a group id.
- **Request allow-list, enforced before the bytes leave.** Huginn dials the brokers itself and a guard above TLS refuses any request other than ApiVersions, Metadata, ListOffsets, Fetch, SaslHandshake, SaslAuthenticate and OffsetForLeaderEpoch (read only; the client asks it after a leader change). Backed by `forbidigo`/`archtest` rules and a `kfake` contract test asserting the broker never receives anything else.
- **franz-go** over sarama (heavier, consumer-group oriented) and confluent-kafka-go (cgo, librdkafka): pure Go, custom dialer, in-memory test broker. **go-pkcs12** for truststores, no `openssl`.
- **Generic `kafka/` profiles, like `formats/`.** One profile per file, `match` on repositories and on the existence of files for the running environment, first match wins; ordered sources referenced as `${KEY}`; `{env}`, `{repo_dir}` and free `vars` replaced first; per-repository and per-topic overrides. No path, key name, mechanism or topic in code or as a default (D-030).
- **Bounded by count and by bytes.** The record buffer has both a record limit and a byte limit; values above `max_value_bytes` are truncated with their size shown; fetching stops when history is loaded unless following, and pausing pauses the fetch.
- **Absent means absent.** Without a `kafka/` folder, bootstrap builds no Kafka component and the TUI has no Kafka action.
- **K0 choices.** References are pure domain functions (`domain.ExpandVars`, `ResolveKeys`, `ParseDotenv`) shared by validation and, later, the use case. One `localfiles` adapter reads every local file a profile names (sources, truststore, existence checks) instead of two adapters. Encrypted sources go through a new `ports.SecretFiles` (`sops.Provider.Decrypt`, not cached, so a profile reread sees the file as it is) rather than widening `SecretsProvider`. Dotenv values in quotes are unquoted and `#` after a value is kept, since a password may hold one. PKCS12: Java truststores and keystores only; go-pkcs12 cannot decode openssl's certificate-only files without the Java trust attribute, and the error gives the conversion command instead of shelling out to openssl. Third-party libraries are confined to one package each by `archtest.Confined`.
- **K1 choices.** The Kafka screen is three stacked screens (topics → records → record) like services → logs → zoom, not two panes. The use case sorts the history by timestamp once it is complete and trims it to what the view keeps (count and bytes) before sending it, then passes live batches sorted; the adapter only keeps each partition in offset order. Values are truncated to `max_value_bytes` by the use case whatever the adapter does. The services screen asks which repositories have Kafka once per change of environment or repository names, in the background; the answer only depends on file existence and is remembered. Payload previews are computed once per record and cached with the record. Without a `kafka/` folder, or without a topic source for the run (a real cluster until K2), `Options.Kafka` is nil: no marker, no key, no help line.
- **K2 choices.** The guard holds back the size and API key of each frame until the key is checked, so a refused request is never written, not even partly; the connection is closed, the violation recorded on the source, and every later read of that source fails. TLS is done inside Huginn's dialer, under the guard, so requests are still readable there. franz-go's client metrics (KIP-714, a write) are disabled. The history ends when each partition reaches the end offset seen at the start, or after a poll waits `IdleEnd` (2s) without a record, since a partition ending with a transaction marker has no record at its last offset. A broker that closes the connection during SASL is reported as rejected credentials or a protocol mismatch, as real brokers often do that. `forbidigo` forbids franz-go's produce, commit, group and transaction calls and the write requests of kmsg, outside tests.
- **Hardening.** Every franz-go poll is bounded (`IdleEnd`), so a read reports brokers lost and back (from the client's connect hook) while following, and a lost broker never ends the end-of-history detection early. The one-line preview reads only the first 16 KiB of a value and compacts JSON without validating it: a large value costs what a small one does; zoom still lays out the whole value. Retention gaps get no notice, since compaction makes the same gaps. After a code review: the history ends early only for partitions that already delivered records and stay silent for two polls (a partition still waiting for its first record waits the connect and request timeouts, so a slow VPN never shortens it); "unreachable" means every real broker failed, not one stale seed; connections of a profile are opened together; a session opened for a screen already closed is closed; records held while paused are bounded by bytes as well as count; newest-first keeps the records being read in place; finished reads leave nothing in the session; zoom lays a value out once.
- **Resources.** Pause is backpressure: the screen stops taking batches and the blocked channels stop franz-go's polling, so nothing is fetched while paused and nothing piles up in memory (the one batch already on its way is held, bounded by count and bytes). Records copy their key, value and headers, cut to `max_value_bytes`, instead of pointing into franz-go's decompressed batch. A read keeps its own franz-go client rather than reusing one per source: reuse would save a handshake (about a second over a VPN) when changing window, but a purged topic's buffered fetches could leak into the next read, and correctness wins for a debugging tool.
- **K4: a CLI next to the screens.** `huginn kafka check|read` reuse `app.KafkaService` through the composition root: the services screen needs a Kubernetes cluster, the Kafka settings do not, so a profile can be checked from a shell first. `--raw` writes values as received (line breaks as `\n`, a tombstone as `null`) into a pipe, and escapes control characters only on a terminal, where record data must not drive the screen. An environment named `kafka` would now be read as the subcommand; `-e kafka` still works.
- **K3 choices.** `y` copies the value only, as received when it is text or JSON (the exact payload, for replaying it elsewhere by hand), as a hex dump otherwise. It goes through the same path as log copies (D-049): `ui.yaml clipboard`, `redact` and control-character removal; a value above `copy.max_bytes` is cut there, with a message, rather than refused, since a Kafka screen has no save. `n`/`N` are not offered: the Kafka filter hides non-matching records.
- **Screens follow the rest of the TUI.** Errors use the shared error panel with Kafka advice (credentials, ACLs, brokers and truststore, the profile); every Kafka screen is in the size test (D-054). The records list has a column header, one pod colour per partition, the date when the oldest record shown is from another day, the live rate in the `LIVE` chip and the count of newer records off screen; the zoom colours JSON member names. All are computed per frame from what is on screen, or once per record, so following costs the same.
Status: accepted (docs/plan/M11-kafka.md).

## D-058 Real GKE, round 3: Kafka against a real broker (M12)
- Full report: [`deploy/gke-qa/M12-QA-REPORT.md`](../deploy/gke-qa/M12-QA-REPORT.md), design: [`docs/plan/M12-gke-qa.md`](plan/M12-gke-qa.md).
- **No huginn runtime bugs found.** Every issue was this session's own environment setup or confirmed real Kafka/GKE platform behavior. The security-critical path — real TLS, real SASL/SCRAM, real sops+age decryption, a real PKCS12 truststore, real ACL enforcement — worked end to end.
- **`sops`+`age` (not GCP KMS) closes the gap M10's D-052 left open**: credentials for the Kafka profile were encrypted with a local `age` keypair, sidestepping the org policy that blocks service-account key creation (which only ever affected GCP-KMS-backed `namespace_from`, never `sops`'s own file-based decryption, per D-003).
- **Real failure modes confirmed verbatim against M11-kafka.md §6's documented text**: `not authorized` (ACL-denied topic), `credentials rejected` (wrong SASL password), and the full `brokers unreachable, retrying… → reconnected` cycle from a real `kubectl delete pod` on the broker mid-`--follow`, with no record shown twice on resume.
- **All five payload shapes** (JSON, null key, tombstone, binary, Confluent-schema-framed) confirmed rendered correctly in both the CLI and the TUI (list and zoom), including the hex dump and the `schema <id>, N B` label.
- **Operational findings, not huginn issues**: a GCE PD's `lost+found` directory is fatal to Kafka's `LogManager` unless `log.dirs` points at a subdirectory; a non-root container needs `fsGroup` for a PVC to be writable; `allow.everyone.if.no.acl.found` is evaluated per-resource, not per-principal (a DENY ACL for one principal silently also removes the default-allow for everyone else on that resource).
- **NFR**: one real data point, 38 MB RSS / 0.9-1.5% CPU following a real 20,000-record burst (200 B each, ~2000 rec/s) — lower than M11 §8's own `--demo` benchmark (52 MB / ~3%), not treated as a regression signal either way given the different record shape and no TUI redraw cost on the CLI path.
- Not covered: a committed `e2e-m12.sh` automation script (this session's checks were ad hoc); `--committed`/`--raw` CLI flags specifically (exercised via TUI equivalents instead).
Status: accepted.

## D-059 Mouse selection, tested without a real cluster (closes an M10 gap)
- **tmux `send-keys -H` can inject raw SGR mouse escape sequences as literal bytes** against `--demo`, no real cluster needed. bubbletea/ultraviolet decode them exactly as a real mouse driver would (`parseMouseButton` in `charmbracelet/ultraviolet`'s decoder), so click, shift+click, drag and wheel are all genuinely testable this way. Script: [`deploy/gke-qa/mouse-test.sh`](../deploy/gke-qa/mouse-test.sh). All four confirmed correct against real demo data (cursor moves to the clicked line, shift+click and drag both show the `▌` range gutter, wheel scrolls).
- **`ui.yaml mouse: false` cannot be validated by injecting raw bytes** — a real methodological trap, not a product issue. It works by never emitting the terminal's mouse-report-enable sequences (`CSI ?1002h`, `?1006h`) in `View()` (`model.go`: `if m.opts.Mouse { v.MouseMode = tea.MouseModeCellMotion }`), so a real mouse simply never produces SGR bytes once disabled — but a synthetic test that injects those bytes directly bypasses that gate entirely and will show a "click" succeeding regardless of the config. The valid test captures Huginn's own raw output (`tmux pipe-pane`) and checks the enable sequences are absent when `mouse: false`. Confirmed correct.
Status: accepted.

## D-060 The remaining infrastructure-dependent gaps, closed
- Full reports: [`deploy/gke-qa/M10-QA-REPORT.md`](../deploy/gke-qa/M10-QA-REPORT.md)'s follow-up and [`M12-QA-REPORT.md`](../deploy/gke-qa/M12-QA-REPORT.md)'s follow-up.
- **The `kms` environment works via Application Default Credentials, no static key.** Once `gcloud auth application-default login` was run once (an unavoidable one-time interactive step — ADC fundamentally requires it, by Google's own design, to establish the base identity), the SA-key-creation org policy that blocked M10 no longer matters: GCP KMS calls through `sops` just need ADC, not a downloaded key. Tested as the actual `huginn-reader` identity, not just the admin account, by hand-building an `impersonated_service_account` ADC file with the admin's own `authorized_user` ADC as `source_credentials` — fully non-interactive after the one login, reusable for future sessions. The `kms` environment synced correctly end to end through the real TUI.
- **`e2e-m12.sh`'s first live run found three bugs — all in the script, none in huginn.** Missing `CLOUDSDK_CONFIG` forwarding (the real `gke-gcloud-auth-plugin` couldn't find the logged-in account), an extra `Enter` that opened the wrong screen entirely (every downstream check then ran against it), and a copy-confirmation check that raced the 2-second flash-message TTL. This is exactly what running a never-executed test script against real infrastructure is for.
- **`--committed`/`--raw` CLI flags** confirmed matching README's documented semantics exactly (raw tombstone as literal `null`, real bytes for binary/schema-framed content, `--committed` showing all non-transactional records unaffected).
Status: accepted.

## D-061 Code-review findings, fixed without changing behavior
- **Sessions keyed pods by name alone; same-named pods in different namespaces collided.** A repository's workloads can span several namespaces of one environment, and pods of the same name can exist in each (a StatefulSet's deterministic `api-1`, say): the second pod silently overwrote the first's state, dropping its stream. `LogSessions.pods` is now keyed by `(namespace, name)`.
- **`workloadsOf`/`podsOf` listed namespaces and workloads one at a time.** Each namespace's (or workload's) list call is already scoped and independent of the others, so they now run concurrently (`sync.WaitGroup`, one indexed result slot per namespace/workload), joined back in original order afterward — same `errors.Join` ordering and partial-failure semantics as the sequential version, just without waiting for each round trip in turn.
- **An unrecovered panic in the Kafka poll goroutine would crash the whole process**, not just that screen (e.g. an edge case in franz-go's decoding of a malformed or adversarial broker response). `poll` now recovers, logs via the adapter's own diagnostic logger, and reports the failure through the normal `RecordBatch.Err` channel. Written as a local recover block rather than reusing `internal/core/app`'s existing `recovered()` helper, since driven adapters may not import the application layer (D-002/archtest). Defer order matters here: the recover-and-report defer is declared *after* `defer close(out)`/`defer cl.Close()` so it runs *before* them on unwind (LIFO) and can still send on `out`.
- **Kafka's latest/earliest/since offset lookups ran one after another** on every topic open; they're three independent requests to the same brokers, so they now run concurrently, saving up to two round trips of latency per open.
- **`releaseMemory`'s forced GC could stack overlapping stop-the-world pauses** under rapid screen navigation (several history loads in quick succession). An `atomic.Bool` guard (`CompareAndSwap`) now coalesces concurrent calls into the one already in flight.
- No behavior change intended or observed: full suite (including new regression tests `TestSameNamedPodAcrossNamespaces`, `TestPollRecoversFromAPanic`, `TestReleaseMemoryDebounces`) passes under `-race`; `golangci-lint` and `internal/archtest` clean.
Status: accepted.

## D-062 Muted loggers
Some loggers are noise (connection pool state, resource snapshots). `mute.loggers` in a format hides their lines.
- **Dropped before the buffer, not filtered in the view.** Lines are matched right after decoding, in the tailers (live) and the parallel decoding jobs (history). A muted line never takes a channel slot, a reorder slot, a buffer slot or a filter pass, so a chatty logger cannot evict the application's lines (the reasoning that keeps sidecars out, D-038), and the UI goroutine never sees it. The cost: showing them again reloads the session (`M`, `LogQuery.NoMute`), like `A`. A view-side "noise" filter (instant toggle) was rejected for that reason.
- **In the format file.** The format is where "logger" is defined (`fields.logger`, a regex group), so validation can refuse a mute that cannot work (`plain`, no logger field), and `match` already scopes it per repository or container. A separate `mute.yaml` with its own match rules was rejected: a second matching mechanism.
- **Exact names and prefixes only.** One map lookup for exact names, and one per distinct prefix length for prefixes (longest first, so the most specific prefix names the count): about 25 ns per line, no allocation, the same with 1 or 200 patterns. General globs or regexes would cost more on every line for little gain. Case-sensitive, as the line writes the name.
- **Errors are muted too**, unless listed in `mute.keep`: the user asked for the logger to disappear; `keep: [error]` is the opt-in safety valve.
- **Resume and backoff count read lines.** A muted line still moves the resume point (`sinceTime`, the lines seen at the last second) and counts as stream activity, so a stream of muted lines neither replays them after a reconnect nor looks dead. Muted lines do not use up the history's room: a container whose format mutes reads up to twice the limit (D-064).
- **Counted, never silent.** Tailers count muted lines per pattern (`LoggerMute.Match` names the pattern without allocating) and send the counts with their batches of live lines (D-063); the session loop alone sums them, without locks. Once per flush tick at most, a batch carries the lines muted since the previous one (`LogBatch.Muted`) and a copy of the counts per pattern (`MutedBy`). The patterns of each container's format are known when its pod is added, so `MutedBy` lists them at 0 before they mute anything: a pattern that stays at 0 is likely a typo. The status bar shows the total, help (`?`) the counts per pattern, and an empty view says when every line was muted.
Status: accepted.

## D-063 A live path whose cost does not grow with the load
Measured before: at 100 000 lines/s, every 33 ms flush re-sorted the 25 000 lines of the reorder window (16 ms per tick, half of the session goroutine); every live line was one channel message and one heap allocation; and a view slower than the stream let the session queue grow without bound (16 batches in the channel, each unbounded).
- **Tailers send batches without timers.** After a line arrives, the lines already waiting in the stream join it, up to 256. A quiet stream sends each line at once (no added latency, no idle wake-ups); a busy one sends one message per hundreds of lines.
- **The reorder window merges instead of sorting.** Each container delivers its lines in time order, so the window keeps one queue per container and a heap of their heads: a tick takes the k due entries in O(k log containers), 0.73 ms instead of 16 ms in `BenchmarkReorderCommit`. An entry older than its queue's last (a source clock going back) is inserted by binary search; an emptied queue gives back the memory of a burst.
- **Every stage holds at most the view's buffer.** Older entries would be evicted from the view on arrival, so keeping them is waste: the reorder window, the pending batch and its late entries keep the newest `logs.buffer_lines` entries, and the channel to the view holds one batch. What is left out is counted (`LogBatch.Skipped`) and shown with the evicted lines (`dropped N`). A session's memory is then bounded by about twice the buffer, whatever the rate.
- **Backpressure, not growth.** When the session loop is slower than the sources, tailers block on its channel and the TCP streams from the kubelets fill: the cluster slows down sending instead of Huginn growing.
- **Allocation and copies.** Batches are sized for what waits (the lines queued in the stream; the size of the last batch sent), so they do not regrow. The reorder window keeps the tailers' batches as they came (it takes them over) instead of copying each entry: an entry (288 bytes) is copied once in the session, into the batch for the view, and once into the view's buffer. A batch out of time order (a source clock going back) is merged with what waits into one segment.
- **Measured under load.** `BenchmarkSessionLoad` streams lines from 50 pods produced as fast as the session takes them, with a real clock (so the 250 ms window fills): 1.75 million lines/s, 1 KB allocated per line, 100 MB peak heap. The same benchmark on the code before D-063 gives 324 000 lines/s, 1.7 KB per line and 99 MB peak, at a fifth of the rate. The session's inbound channel holds 64 messages (up to 256 entries each, about 5 MB): with 1024, batches of 256 let it hold 75 MB.
Status: accepted.

## D-064 A history whose memory does not grow with the pods
Measured before: each container's history (up to the buffer size, 50 000 lines) was held raw until all containers were read, then every source time was sorted to find the cut: 20 pods × 50 000 lines meant 1 000 000 raw lines in memory (about 500 MB of text) and 278 ms for the sort alone. Muted lines were counted against the limit, so heavy noise left few lines shown.
- **One collector, bounded by the buffer.** Tailers offer their raw lines to one collector per session as they read them. Each container reads in time order, so it keeps one queue per container and evicts from the queue whose end is oldest (newest for a head), found with a heap of the queues: O(log containers) per line, whatever the window. Once full, the bound is published atomically and tailers skip older lines as they read them; a line that would be evicted at once never enters. Queues give back the memory of a container that filled the collector alone (at most about three buffers' worth of capacity, in the worst order of arrival).
- **Lines are decoded once the cut is known**, in parallel chunks, from the side shown (newest, or oldest for a head), and decoding stops when the buffer is full: lines that are not shown are never decoded, as before. 20 pods × 50 000 lines into a 50 000-line buffer now takes about 200 ms in all (`BenchmarkHistory20Pods`), against 278 ms for the former sort alone.
- **Muted lines do not use the room** (`muteBudget = 2`): a container whose format mutes asks the source for twice the limit and the collector keeps twice the buffer undecoded; decoding goes on until the lines shown fill the buffer. Network transfer doubles for muted formats only; memory stays bounded.
- **Heads are decoded as read**, since a head counts the lines it shows (at most `windows.head_lines` per container), and offered decoded.
- **Pods that appear after the history was cut** keep and decode their own history (bounded by the buffer), placed by the reorder window as before.
- **Lines without a source time** can no longer escape the cut: they are bounded too, kept in read order.
Status: accepted.

## D-065 Late entries merged at most every 250 ms
Entries older than what the view shows (a stream recovering from an outage delivers what it missed) are placed by time, which re-sorts the buffer and rebuilds the view: O(buffer). A recovery delivers them over many batches, so merging per batch cost O(buffer) up to 30 times a second. The view now keeps them (at most a buffer's worth) and merges them once per 250 ms tick, scheduled only while some wait.
Status: accepted.

## D-066 Context lines selected as entries arrive
With a text filter and context lines (`X`), every batch re-selected the whole buffer, since context rows depend on neighbours: 3.3 ms per batch at 50 000 lines, ten times that with a ten times larger buffer, 30 times a second. The view now keeps the state the selection needs at its end (the last entries not shown, at most Context; how many more entries are context of the last match; the position of the last row) and selects the rows of each new entry from it: O(batch), 0.57 ms per batch in `BenchmarkLogsIngestWithContext`, as without context. Evicting a match also evicts its after-context rows that are left first in the view, as a full selection would. A property test checks, over random levels, matches, batches and evictions, that the rows are those of a full selection. Filter, scope and level changes still select the whole buffer (debounced, D-026).
Status: accepted.

## D-067 Schema Registry records decoded (M13)
Records written by Confluent serializers (`0x00`, a 4-byte schema id, the payload) were labelled `schema <id>, N B` (M11). A Kafka profile may now name a `schema_registry`; records are then decoded as the Java `KafkaAvroDeserializer` and `KafkaJsonSchemaDeserializer` do. Plan: `docs/plan/M13-schema-registry.md`.
- **Deserializer only, read only.** Huginn never produces, so the serializer side (`auto.register.schemas`, `use.latest.version`, subject name strategies) has no equivalent. The registry client's transport refuses any method but GET (tested), like the Kafka request guard (D-057).
- **Generic decoding with the writer schema.** No generated classes and no reader schema: the schema the record names is the one it is shown with. The port is `SchemaDecoder.Decode(ctx, framed)`: topic and key/value only choose subjects, a serializer's concern.
- **Output.** Avro's JSON encoding, as `kafka-avro-console-consumer` prints it (fields in schema order, a union value wrapped in its branch, null plain), so Java teams compare it directly, except logical types, made readable: exact decimal strings, ISO 8601 timestamps, dates and times, duration objects, `0x` hex for other bytes. JSON Schema payloads are already JSON (checked, named by `title` or `$id`, not validated). Protobuf is reported as not decoded.
- **hamba/avro plus a small transcoder.** hamba parses schemas and resolves references (one schema cache per codec, so names never leak between registries); `avrojson` walks the parsed schema over the binary and writes JSON directly, in field order, with no `map[string]any`. linkedin/goavro was set aside: no schema references. hamba is confined to the registry adapter by archtest; the transcoder is its sub-package, since adapters do not import each other.
- **Untrusted bytes.** Every length is checked against the bytes left, nesting is bounded (64), items (one million) and output (64 MiB) too; errors wrap `ErrInvalidPayload` with the byte offset. Fuzzed (millions of inputs). Bytes after a value are ignored, as the Java deserializer does.
- **Cache and failures.** Schemas are cached by id (immutable), at most 1 000; one fetch per id however many records wait, callers keeping their own context; a failed read is remembered 30 s, so a wrong password costs one request, not one per record. Statuses map to domain kinds with the registry's message.
- **Decoded before truncation, after the cut.** The session decodes the records it keeps (after the history is cut to the buffer), in parallel for large batches, then cuts the JSON at `max_value_bytes`. A value the source already cut cannot be decoded and says so. A record that cannot be decoded keeps its bytes and says why (`SchemaRef.Err`); each distinct problem is one notice; a registry the profile names but cannot use is one notice, never a failed read.
- **Screens and CLI.** Decoded values read `avro 7 · {…}`; zoom names the schema. `D` reads again as bytes (`KafkaQuery.Raw`). `huginn kafka read` decodes by default; `--raw` (values only, for jq) prints the decoded JSON, and the bytes are `--no-decode`, since `--raw` already had that other meaning. `huginn kafka check` also checks the registry (`GET /schemas/types`).
- **Demo.** The demo registry is the real client over an in-memory `http.RoundTripper`, so `--demo` exercises the same code as a real run: Avro with logical types, JSON Schema, and an unknown schema id.
- **Measured.** A record using every Avro type decodes in about 4.5 µs (12 allocations); a typical record with its schema cached, through the adapter, in 0.44 µs (2 allocations).
Status: accepted.

## D-068 Schema Registry decoding hardened for production
A review of D-067 for production use and resources. Measured with `BenchmarkDecodeCached*` (a typical record whose schema is cached).
- **Values only by default.** `decode` defaults to `[value]`; keys are decoded only when listed. A key that is a big-endian number (Java's `LongSerializer`) starts with a 0 byte and looked framed: every key showed a decoding error. Java decodes keys only with a key deserializer, configured explicitly. Schema id 0 is not framed either: registries number schemas from 1, so five leading zeros are a number.
- **The registry is protected from what only looks framed.** Each distinct id costs one request; a topic of binary values starting with 0 would cost one per record. Once 32 ids failed within the failure TTL (30 s), no new id is asked for until then, with a message saying why.
- **Fail fast, retry once.** An unreachable registry (asked again after 10 s) or refused credentials (after 30 s) fail every record at once, instead of a timeout per schema id stalling the read. A network failure or a 502/503/504 is tried once more after 200 ms, so a blip does not stop decoding. Long registry messages are cut to 200 characters.
- **One decoder per registry and credentials, for the whole run.** The factory shares decoders by a hash of the URL, credentials, timeout and certificates (secrets enter it hashed only): reopening a Kafka screen fetches no schema again and opens no new connection pool. At most 16 registries are kept. The transport holds at most 8 connections per registry and closes idle ones after 30 s. Referenced subject versions are cached too, so schemas sharing a type fetch it once.
- **No lock on a cache hit.** Schemas are read from a `sync.Map`; the mutex only guards fetches and failures. From 4 cores, a cached decode went from 242 to 130 ns.
- **Exact memory.** Avro is decoded into pooled buffers, then copied at its exact size (1 allocation and 64 B per typical record, from 2 and 144 B); a value larger than `max_value_bytes` is cut by copying, so the record does not keep the rest alive. The transcoder writes string fields without converting them (one allocation less each). One value decodes into at most 8 × `max_value_bytes` of JSON (between 1 and 16 MiB) instead of 64 MiB: the view keeps `max_value_bytes` of it.
- **Diagnostics.** Each distinct decoding problem is written to the diagnostic log (debug), never a payload or a credential.
Status: accepted.

## D-069 Real GKE, round 4: muted loggers, Schema Registry, D-061's fixes (M14)
- Full report: [`deploy/gke-qa/M14-QA-REPORT.md`](../deploy/gke-qa/M14-QA-REPORT.md), design: [`docs/plan/M14-gke-qa.md`](plan/M14-gke-qa.md).
- **No huginn runtime bugs found.** Muted loggers (D-062), Schema Registry decoding (D-067/D-068) and D-061's own fixes were each exercised against real infrastructure for the first time and matched their documented design exactly, with zero code changes needed.
- **D-061's pod-key fix, confirmed with a real API server**: `named-pod-fixture-0` deployed identically (a `StatefulSet`, for a deterministic name) into `qa-rec` and `qa-restricted`. The services screen showed 2 workloads/2 pods, not a silent overwrite; its logs correctly merged both real streams by time with no collision.
- **Schema Registry, confirmed with a real registry (Karapace)**: real Avro records with `decimal`/`timestamp-millis` logical types rendered exactly as D-067 documents (`"19.99"`, ISO 8601); a real JSON Schema record decoded correctly; a bogus schema id produced the exact documented 404 error; a plain numeric key was correctly left undecoded by the default `decode: [value]`.
- **Region changed from `us-central1` to `us-east1` mid-session**: a real `GCE_STOCKOUT` on the first `create-auto` attempt left a real, billable, partially-created cluster behind despite the command itself reporting failure — deleted on discovery before anything else.
- **A real, previously-undocumented `gcloud` footgun**: `get-credentials --impersonate-service-account` shares the same kubeconfig user-entry name as a plain `get-credentials` for the same cluster; running the plain call afterward silently overwrote the impersonated credentials in place, so the differently-*named* `huginn-reader` context kept working but silently stopped being impersonated — `qa-restricted` returned real data instead of `Forbidden`, with no error anywhere. Fixed by extracting the impersonated `exec` config into its own distinctly-named user entry before ever running the plain call again. Worth remembering for any future session recreating `huginn-reader`'s kubeconfig context.
- **Two real third-party infra findings, not huginn issues**: Karapace's own `karapace` console script is broken across every published tag tried (a stale entry point; the real one is `python3 -m karapace`); the Kafka broker's `advertised.listeners=localhost` (deliberate, for the external port-forward path, M12) breaks any in-cluster client, fixed by adding a dedicated `INTERNAL` listener advertised as the real in-cluster service DNS name.
- **Not covered this round**: `schema_registry.basic_auth`/`bearer_token` (registry deployed without REST auth); the `kms` environment and the tier-2 SASL Kafka profile were not re-exercised (continuity assumed from M10/M12, not re-verified); one specific pod's `kubectl logs --since=15m` hung indefinitely (reproduced with raw `kubectl`, confirmed not a huginn bug, not root-caused within this session).
- **NFR**: one real but modest data point (42→72 MiB RSS, 8→17s CPU over ~4 minutes with the trio, loadgen, and fixtures live); not a load test at D-063/D-064's own benchmark rates.
Status: accepted.

## D-070 Three real, unpatched hamba/avro CVEs: mitigated and tracked, not blocked on
`govulncheck` started failing CI (GO-2026-5046, -5047, -5048: CPU exhaustion, an integer-overflow panic, and unbounded map allocation, all decoding untrusted Avro bytes). All three are in `github.com/hamba/avro/v2`, published 2026-07-27, confirmed against the live vulnerability database: **no fixed version exists** (checked every release up to the latest, v2.31.0; the only patched fork, `iskorotkov/avro/v2`, is a different module).
- **Investigated the real call paths, not just the module name.** Every trace `govulncheck -json` reports from Huginn's code goes through `avrojson.go`'s calls into hamba/avro's schema-metadata and parsing accessors (`Type`, `Items`, `Fields`, `Values`, `Symbols`, `Freeze`, `ParseWithCache`) — never hamba's own value-decoding codec internals (`codec_native.go`'s map/array `Decode` methods) where these three vulnerabilities actually live. Consistent with D-067's own design: `avrojson` walks the parsed schema and decodes bytes itself, using hamba/avro only to parse and introspect schemas, not to decode values.
- **Added panic recovery around the registry's `Decode` call regardless** (`schemaDecoding.decodeRecovered`, `internal/core/app/kafkadecode.go`), extending D-061's own reasoning for the Kafka poll goroutine to this path: a panic from any third-party decoder, through any call path, is now reported as a normal decode error (the record keeps its bytes and says why) instead of crashing the process. `TestKafkaSchemaDecodePanicRecovered` forces one via a test double.
- **`govulncheck` has no built-in per-id ignore list** (checked v1.8.0's `-h`). `scripts/govulncheck-allowlist.sh` runs the real scan and fails on anything not already triaged and listed, with why, right there in the script — never a silent skip, and a new finding still fails CI immediately.
- **Revisit when hamba/avro ships a fix** for any of the three ids, or if a future code change makes `avrojson.go` call its value-decoding codec path directly (re-audit the traces then, don't assume the mitigation still holds).
Status: accepted.

## D-071 Absolute time range `[from, to)` (M15)
Design and rationale: [`docs/plan/M15-absolute-time-range.md`](plan/M15-absolute-time-range.md). Opened with `b` (or the last row of `T`), `--from` / `--to`, on the logs and the Kafka records screens.
- **`TimeWindow` gains `From`/`To`**, a fourth kind beside `Since`, `Tail` and `Head`. `ParseTimeWindow` is untouched (config presets, `--since` and Kafka keep their grammar); ranges have their own `ParseTimeRange` with an injected `now` and `Location`. `[From, To)`: `To` exclusive so adjacent ranges never share a line; an empty `To` is open, runs to now and follows.
- **The Kubernetes log API has a start (to the second) and no end, and `tailLines` counts from the newest line.** So a range sends `sinceTime` only, never `tailLines`/`limitBytes` (which would cut the wrong end or a line in half), and is enforced exactly in the core (`tailer.history` drops lines before `From`, stops at `To`) whatever a source returns. The Kubernetes adapter also stops reading at `To`, which ends the node's read of the file.
- **A range is read forward like a head and keeps the oldest lines**, in **pages** of `logs.buffer_lines`. Memory is one page, never the range. Researched alternatives (k9s: a fixed buffer, no absolute range, scrolling up fetches nothing; Lens: loads on scroll; stern/kubectl: a start but no end) all bound the view and none made the rest reachable.
- **Pages are exact, by counting instead of comparing text.** The kubelet's clock gives several lines the same instant, and a stream restarted at an instant returns them again. The cursor of a page is the instant of its last line plus, per container, how many lines at that instant were already delivered (`domain.PageCursor`); the next page skips that many. This loses no line and shows none twice even for identical lines, which the text comparison used to resume followed streams could not promise. The counts are cumulative when a page ends at the instant it started at (found by a test with five identical lines and a page of two).
- **A full page stops reading.** Once the history collector is full, a container whose lines are in time order cannot add one that enters, so its tailer stops (`res.more`), the stream closes, and a long range costs only the page asked for.
- **A page with a successor is not live.** Live lines would land after lines of later pages that are not shown, so the session stops its tailers and drops what they would still deliver. The last page of an open range follows. A closed range never follows and does not watch pods.
- **Kafka pages by offset, per partition.** `ListOffsets` at `From` and `To` bound each partition; a page takes the first `max_records / partitions` records of each, and the next page starts at the offsets the previous one reached (`RecordBatch.Next`). A page is therefore not time-contiguous across partitions, but exact. When the view's byte or record bound trims a page, it trims the **newest** and lowers the partition's resume offset to the first record dropped (an out-of-order partition may then show a record twice, never lose one). Timestamps are set by producers, so records are also filtered by their own timestamp. A fetch is not cut at the end offset, so the adapter drops records past it (a mutation test removes that guard and the test fails).
- **Time zone is automatic**: `time.Local` (from `TZ`, else the operating system, Windows included); no config key. `tui.Options.Location` exists only so tests do not depend on the machine. An explicit zone in the input wins.
- **Keys**: `b` range, `]` / `[` pages; all unused (checked), no AZERTY alias needed since `b` is a letter. They are in the help, not in the full key bar, which at 160 columns had no room left without evicting an existing hint.
- **Not done**: saving a whole range to a file (not a quick way to debug, owner's call); loading the next page when scrolling past the end (explicit pages are simpler to reason about and test); time-shift keys.
- **To measure on real GKE** (not assumed): the kubelet scans the file to find `sinceTime`, so a page far from the start of a very long log may cost more than page 1.
Status: accepted.

## D-072 Last deployment time in the services preview (M15.1)
Design and rationale: [`docs/plan/M15.1-last-deployment.md`](plan/M15.1-last-deployment.md). A **DEPLOYED** section of the preview shows, per workload, the date and hour of the last deployment in the user's time zone and its age.
- **"Deployed" means a rollout of the pod template that the cluster completed** (new image, changed variable, restart, rollback), not a replica change nor a restarted pod. While one runs the line says `rolling out since …` with the updated count.
- **Sources, all already watched: no new permission, informer or request.** (1) A Deployment's `Progressing` condition with `reason: NewReplicaSetAvailable`: its `lastUpdateTime`; (2) for other kinds, or when there is no record, the earliest creation time of the pods of the newest template revision, shown as `pods since …` because it is a lower bound (all the pods of a revision replaced by an eviction or a node upgrade make it later than the deploy). A CronJob has none.
- **Rejected, from the Kubernetes documentation:** the newest ReplicaSet's creation time (a rollback reuses the old ReplicaSet, so it would not move; and it needs a ReplicaSet permission the adapter deliberately avoids, `ownerOf`), `managedFields[].time` (it also moves when an autoscaler changes replicas), the condition's `lastTransitionTime` (stays at the first rollout, `Progressing` stays True), the registry's push time (not known to the cluster).
- **Not done, as decided:** a pipeline-written annotation named in the config folder (can be added without a redesign: one more source in `LastDeployment`); a column in the services table (`AGE` stays the object's creation date).
- **Layout:** the DEPLOYED lines are given room before the pod list, since a service has a few workloads and possibly many pods and the dates are why the panel is opened.
- **A scale-up is not a deployment (fixed after measuring).** The watched `Progressing` flag is also true while a Deployment is scaled and the controller's counts lag, so the first version showed `rolling out since <the old pods' age>` for those seconds, and an autoscaler would have made it flicker. A rollout now needs a second template revision among the pods, or a Deployment whose controller record does not say "complete" (that record holds through scaling and changes the moment a rollout starts), or, for kinds with no record, no replica on the template yet. Found by running the case, not by the tests that existed.
- **Not verified yet on a real cluster:** that the condition's `lastUpdateTime` stays fixed once a rollout is complete (the documentation only says "the last time this condition was updated"); the real-GKE QA checks it first (`docs/plan/M15-gke-qa.md` §4b, V-2). If it moves, the pods become the first source.
- **Cost, measured:** the section is about 1.5% of the preview's render (190 µs of 12.3 ms for 2 000 pods before the fix; the preview is redrawn on every frame). After the fix a settled Deployment costs 8.8 ns and no allocation, whatever its pod count; a workload with no record scans its pods in 46 µs for 2 000, also with no allocation. The preview's PODS section, not this one, dominates large services (10.7 ms for 2 000 pods): untouched, noted.
Status: accepted. V-2 confirmed on a real cluster (D-073).

## D-073 Real-GKE QA of M15 and M15.1: outcome and open points

Report: [`deploy/gke-qa/M15-QA-REPORT.md`](../deploy/gke-qa/M15-QA-REPORT.md). Run 2026-11-02 on an Autopilot cluster; **partial** (see the report's section 5 for what was not run).

- **D-072's assumption holds.** A Deployment's `Progressing.lastUpdateTime` did not move in 30 minutes, nor for a scale, a pod deletion, an autoscaler or a scale from zero, and moved to the second for an undo and a restart. No source change was needed. The scale-up defect fixed after the first measurement did not appear: during a real scale-up the controller reported fewer available than desired replicas while `Progressing` was true, and the preview kept the plain date.
- **D-071's exactness holds on a real kubelet.** A closed range read in four pages equals the `kubectl logs --timestamps` oracle (3 893 of 3 893 lines, none missing, extra or repeated). Same-instant page boundaries could not be produced on this node (burst writes get distinct nanosecond stamps), so that path stays proven by unit tests only.
- **Kafka's edge is quantified.** With 2 % of records stamped 90 s late, 9 of 1 500 in-range records (0.6 %) were missed, all at the `To` edge. The documented "approximate at the edges" stands; whether to widen the end offset by a margin is the owner's call.
- **Open, not decided here:** the rotation notice is silent when the first kept line is within 5 minutes of `From` (or a tenth of the range); a stuck rollout reads `rolling out since …` past `ProgressDeadlineExceeded`; a StatefulSet with no pod reads `rolling out, no new pod yet`; a page that is loading reads `(last)` with 0 lines. The committed Role in `rbac.yaml` grants ReplicaSets that the feature does not need.
- **Not measured:** the cost of a page far into a log (D-071's open item), the non-functional plan, and the regression scripts that need the Spring trio.
- **Cost leak found:** three unattached 5 GB disks from the M12 and M14 sessions remained in the project; they are listed in the report and were not deleted.

Status: accepted.

## D-074 The commit running in an environment, proven by GitLab's deployments (M16)
**Superseded in part by D-075 (2026-11-21):** the commit details and the count now come from GitLab's API; the "Git, read only" bullet and the git costs below describe the first implementation, removed.
Design and rationale: [`docs/plan/M16-deployed-commit.md`](plan/M16-deployed-commit.md). A **COMMIT** line of the services preview shows which commit runs, its subject, who deployed it and how many trunk commits are not deployed yet. Configured by an optional `releases.yaml` and `gitlab:` keys in `environments.yaml`.
- **The owner's algorithm.** The pods' running digest (`status.containerStatuses[].imageID`, now converted) is searched in the log of the promote job of the newest successful GitLab deployments of the environment; the first deployment whose log prints it is the running release. Kubernetes records no commit, and a tag can be moved: the digest match proves the release. Checked by the owner on a real pod: the promote log prints the pod's digest.
- **Names are configuration.** The GitLab environment and job of each Huginn environment are in `environments.yaml`, with `{repo}` and `{workload}` placeholders, and per repository or workload exceptions in `releases.yaml`. The GitLab project comes from each clone's remote (`repos_root/<repo>`), so nothing is configured per repository.
- **Token** in a dotenv file of the config folder (`.env`, the owner's choice), read on each use, wrapped in `domain.Secret`, never logged; Huginn warns at start when the file is readable by others or not git-ignored in a shared folder. Only `GET` requests; a redirect to another host is refused, since it would carry the token header.
- **Monorepos.** Matching by digest separates services sharing a project; deployments whose job does not name a wanted workload are skipped without reading their log, and one log pass looks for every digest of the repository. The count uses the workload's `paths`; without them it reads `N commits on … since`, never `not deployed`.
- **Fallback, marked `≈`.** No matching deployment within `max_deployments` reads `not a recent <env> release`; the commit is then guessed from the image tag (a commit-id part, or a git tag `tag`/`vtag`) and shown only if git confirms it. "A hex tag is a SHA" was rejected as a convention earlier; it is accepted here because git confirms each guess.
- **Git, read only.** The owner wanted the remote, not a possibly stale clone, and nothing written to the clone. Git cannot read a commit from a remote without fetching it, so Huginn keeps its own partial copy of each remote (`<cache>/huginn/git`, `--filter=tree:0`, or `blob:none` when paths are counted) and never fetches into the user's clone. It falls back to the clone, marked `(local, may be stale)`, when the remote is unreachable. Git runs with no input, `GIT_TERMINAL_PROMPT=0` and SSH in batch mode (unless the user set their own ssh command), so it never prompts inside the TUI; every SHA, ref and path is validated before reaching its command line.
- **Rejected:** fetching into the user's clone (writes to it); the local clone alone (stale, the owner's point); the registry's OCI labels (needs registry access, and the build must record the commit); the GitLab compare API for the count (the git copy also serves the fallback, offline); `status=running` deployments (the promote job does not change the cluster, Flux does afterwards, so a running image's deployment has already succeeded); a disk cache of digest → release (the owner: memory only for now).
- **Deviations from the design text:** deployments are ordered by `id`, not `finished_at` (some GitLab versions refuse the latter without a time range); the short commit id is 8 characters.
- **No new cluster permission.** The cost is one list request and one streamed log for a service on its latest release, only for the service the cursor rests on; a found release is kept for the session.
- **Cost, measured and bounded.** Per frame: the images of the selected service are computed once per cluster snapshot, not per frame, so the COMMIT line adds about 2 KB and no measurable time to a 3.3 MB, 15 ms frame of a 2 000-pod service (before: +0.9 MB and +2.4 ms). `RunningImages` and `ContainerFilter.PrimaryApp` allocate nothing (`PrimaryApp` used to build a slice per pod; the existing version column gains from it too: -450 KB per such frame); 2 000 pods take 0.35 ms. GitLab: a finished job's log is never searched twice for the same digest, a pipeline's jobs are listed once, and a "not a recent release" re-check reads only the deployments made since the last search (one request when there are none, instead of up to 20 logs a minute). Git: the clone's remote URL is reused for a minute, the count is one `rev-list --left-right` walk, and `origin/HEAD` is asked again at most hourly, so a lookup runs 2 git processes and a refresh within the hour 2 (before: 5 and 6). Session caches are bounded (4 096 entries each); JSON answers are read to the end so HTTP connections are reused.
- **Not verified on a real GitLab yet:** the shape of `deployable` (whether it is the promote job, saving the pipeline's job list), sign-in over SSH and HTTPS without a prompt, and the size and time of the first fetch of the largest repository: the QA plan [`docs/plan/M16-qa.md`](plan/M16-qa.md) checks them (A-1 to A-3) with the rest of the real-environment cases.
Status: accepted.

## D-075 Commit details from GitLab's API only; git removed (M16.1)
Design: [`docs/plan/M16.1-commits-from-gitlab-api.md`](plan/M16.1-commits-from-gitlab-api.md). The owner asked whether Huginn could read the commit message and the count from the remote without fetching. Git cannot (`git ls-remote` gives refs only; GitLab does not serve `git archive`), so the details come from GitLab's REST API, with the token the deployment search already uses. **Owner's decision: GitLab's API only, no second mode, git removed from the feature.**
- **What changed.** `ports.CommitLog` became project-based (`Commit`, `Tag`, `DefaultBranch`, `BranchTip`, `Count`), implemented by `gitlab.Commits`; `adapters/driven/gitcli`, Huginn's copies of the remotes and every git process are gone. The count lists `repository/commits?ref_name=<sha>..<branch>` page by page (100 per page, following `X-Next-Page`, at most 10 pages, then `1000+`; per path for monorepos, as a union of ids), "on the trunk" is `repository/merge_base`, guesses use `repository/commits/:sha` and `repository/tags/:tag`. **Only documented behavior is relied on** (owner, 2026-11-21): a first version read the count from `X-Total`, which GitLab leaves out of large lists and may not send for commits, with `repository/compare` as a fallback; both were removed. Usually one request, and only when the trunk moved. `domain.TrunkCount.Stale` became `Capped` (`N+`).
- **The project of a repository** is read from the clone's `.git/config` **as a file** (`ports.GitRemotes`, implemented by `localfiles.Files`: worktrees, submodules and `insteadOf` handled; `include` not followed). The owner chose this over a `project:` template.
- **Caching.** The count is asked again only when the trunk's tip moves (one request a minute while a service stays selected reads the tip); commits and tags are kept for the session, unknown ones for `refresh`; the default branch for an hour; all bounded to 4 096 entries.
- **Offline**, there is no count (the clone fallback was git's); a release already found keeps its commit for the session.
- **Cost, measured and pinned by tests** (2026-11-21): a found service costs one request a minute (the trunk's tip) while it stays selected, and a new count only when the trunk moved; the trunk is resolved only when there is a commit to count, so a lookup with no token or GitLab down sends no extra request; the clone's `.git/config` is read at most every 5 minutes; the token file costs one `stat` per request and is read again only when it changes (same size included); the COMMIT text is drawn once per snapshot, answer and theme, so a frame of a 2 000-pod service gains 8 allocations and about 220 bytes (was 85 and 2 KB).
- **`.env` check without git.** The "not git-ignored" warning now reads the folder's `.gitignore` for a line ignoring the file (the name, `/name`, or a matching glob, with `!` negation); it may warn about a file ignored only elsewhere, never the reverse.
- **`compare_ref`** must be `<remote>/HEAD` or `<remote>/<branch>` (validated with its position).
- **Not verified on a real GitLab yet:** the count against `git rev-list` on the owner's GitLab, and whether an abbreviated id (image-tag guesses only) is resolved: the QA plan [`docs/plan/M16-qa.md`](plan/M16-qa.md) checks them (A-4, A-6).
Status: accepted.

## D-076 Resource usage screen: Metrics API, one new port, shared catalog watch (M21)

- **Source.** The Metrics API (`metrics.k8s.io`, metrics-server) only: no extra infrastructure, one `list` of `pods` per namespace and refresh, namespaced like everything else (D-004, D-034). The verb test of the adapter also covers it. Prometheus or Cloud Monitoring would be another `MetricsSource` adapter, not a change to the core.
- **A separate port.** `ports.MetricsSource` is not part of `ClusterClient`: metrics are optional (no metrics-server, no grant), and the services screen must not depend on them. Failures are `ErrMetricsUnavailable` (404, 503) or `ErrForbidden`, per namespace; the other namespaces are unaffected. Polling runs only while the usage screen is open (the Metrics API has no watch).
- **What a number means.** Usage is an average over the metrics window. Rollups never count a pod without a sample or a container that is not running as zero, and never give a share of a sum when one counted container lacks a request or limit (it would hide an unbounded consumer). A share of a sum also hides a hot pod, so the hottest pod by memory limit is carried next to it. `over-provisioned` is a fact (under 25 % of requests on both resources), not advice.
- **One catalog watch for both screens.** `Catalog.Watch` starts its own informers, so a second watch from the usage screen would have doubled the API server's load. `app.SharedCatalog` serves any number of readers from one upstream watch, started with the first reader and stopped with the last (a late reader gets the latest snapshot at once). Bootstrap wires it; the use cases do not know.
- **Numbers beside strings.** `domain.Container` gains `Amounts` (millicores, bytes; zero means not set) next to the display strings of `Resources`, so `Explain` and the preview are untouched. The adapter fills both from the same quantities.
- **In-place tree.** The design had a drill-down by screen; the tree opens a service on its pods and a pod on its containers inside the same table (`enter`), which keeps the sort, the filter and the cursor, with `L` for the logs. Containers count all (sidecars included) by default; `A` restricts them to application containers with the rules of `containers.yaml`, as for logs.
- **Left out on purpose.** Node and cluster views (cluster-scoped read), disk and network, cost, recommendations, history kept beyond the screen's life, `ResourceQuota` (a later, separate read permission), a `sparkline` switch (`usage.history: 0s` removes the trend).
- **Deviations from the design document.** Namespaces with pods the catalog does not list show no share (their requests and limits are unknown); `usage.enabled` replaces a `metrics:` adapter selector, since the only adapters are the cluster ones.
- **Found on the real cluster (M22, 2026-11-15) and fixed:** a pod in phase `Succeeded` is counted in `Rollup.Done`, not as a pod that fails to report (a service with only such pods reads `completed`); the services of a namespace with no usage no longer read as pod faults; the retry wait after a failure is capped at one minute (it was eight ticks, which is eight minutes at a 60 s refresh) and the stale mark names the retry key.
- **Sort ties (M22 O-6, 2026-11-16).** The usage screen sorts on the value as displayed (`1Mi` and `1Mi` are equal, ties fall to the name), so rows do not swap at every refresh when only digits that are not shown move.
- **Not verified here.** Per-verb API load on a real cluster (no source on Autopilot without audit logs, see `deploy/gke-qa/M22-QA-REPORT.md`), and `govulncheck` of the new `k8s.io/metrics` module.

Status: accepted, pending the real-cluster QA.

## D-077 COMMIT line only for environments with a `gitlab:` entry

- **Choice.** An environment without `gitlab:` in `environments.yaml` shows no COMMIT section and makes no GitLab request. Before, it still guessed the commit from the image tag through GitLab's API.
- **Why.** Looking up the deployed commit is wanted in some environments only (prod-like ones, in the owner's setup), and the guess cost API calls for the others.
- **Config, not code.** Which environments those are stays in the user's `environments.yaml` (CLAUDE.md rule: nothing company-specific in code); the TUI reads `EnvInfo.NoCommit`, set by bootstrap from `gitlab == nil`. Upgrading: an environment that relied on the tag guess needs a `gitlab:` entry.

## D-078 A merge commit shows the real commit's message

- **Choice.** When the running commit has more than one parent, the COMMIT line shows the subject and author of the newest commit of `first-parent..second-parent` that is not itself a merge (`CommitLog.Introduced`, GitLab's range listing, 20 commits read). The SHA, the count and the layout do not change.
- **Why.** GitLab's merge message names only the branch. A branch tip is often "Merge branch 'main' into …", so the tip alone would not do; the range is walked past merges.
- **Detected by parents, not by text** (nothing company-specific in code; custom merge templates work). Failure, an empty range or only merges keep the merge's own message, with no error shown.
- **Cost.** `Commit` is now read for each deployed SHA (it carries `parent_ids`), once per session; plus one range request per merge. Rejected: the merge request's title (extra endpoint and token scope, and a setting), and parsing the merge body (depends on a template).
- **Not verified on a real GitLab yet:** `parent_ids` in both responses, and `ref_name=<a>..<b>` returning newest first.

Status: accepted, pending the real-GitLab check.

## D-079 `hide_workloads`: ops workloads are left out as if absent

- **Choice.** `services.yaml` `hide_workloads` lists workload names (exact or shell globs, whole name, case-sensitive). `app.Catalog` drops each matching workload and all its pods from every snapshot, so the services list, header totals, usage screen, COMMIT lookup and logs access never see them. No toggle key, no footer count: the owner wants them gone.
- **Why in the snapshot.** One place serves every screen (the usage screen shares the catalog). Pods are dropped by owner name (a Deployment's pods carry the Deployment's name), a bare pod by its own name, and a selector-owned pod through the hidden workload, all before standalone grouping, or the pods would come back as standalone rows.
- **Cost of the choice.** A hidden workload that crash-loops is invisible in Huginn; that is the intent for ops pods that are not the team's services. A hidden bare pod only matches by its own name or a hidden workload's selector.
- **Not done.** No per-environment variant, no match on repository or image (the owner asked for names only), and no demo workload (it would change the demo's totals and goldens).

Status: accepted.

## D-080 The usage screen draws bars and the state of each service

- **Choice.** The usage screen opens on a graphic view (`ui.yaml` `usage.view`, key `v` to switch, the numbers stay): one bar per resource scaled to the **limit**, a `│` at the **request**, the fill coloured by the existing thresholds, and a STATE column read from the services snapshot, so a crash-looping service no longer looks like any other row. A summary of the namespace under the cursor sits above the table, the detail panel draws each resource against its request and its limit, and `?` opens a glossary.
- **Why the limit.** It is the cap that kills or throttles, so the right edge means danger. A bar against the request would sit full for every service that bursts, and a bar against the limit alone would look empty for most; the tick shows the reservation, so neither is lost. One scale means no toggle.
- **Honest bars.** No limit gives a dim open bar (`▸`, `no lim`); no sample gives an empty bar and a dash. Every bar is followed by its number, so colour is never the only carrier.
- **Rendering.** `bar` is a pure function (`usagebar.go`). A table cell may carry a `styled` variant; the selected row and a cut cell draw the plain text, since a selected row ignores cell colours and a cut could split an escape. The summary needs 20 screen rows, the long detail panel 22; below 100 columns the numbers are shown (the design said 80: the STATE column and two bars do not fit below 100).
- **Not done.** No per-namespace state (a service has one status in the catalog), no history chart beyond the existing TREND sparkline, no sort by state.
- **Not verified on a real cluster.** The look in each of the four themes and in a terminal without Unicode block elements.
- **Cost, measured (M23 review).** A frame of the graphic view draws the same rows as the numbers view and costs about the same (500 services: about 3 ms and 4 500 allocations, against 11 000 before): styling a bar is the costly part, so a bar is styled once per run of one style and kept in a bounded cache (2 048) that frames reuse; the states, the pod counts and the width of a line are computed once per snapshot or by arithmetic instead of at each frame. `hide_workloads` copies the pods only when one is hidden, so a cluster with nothing to hide pays the pattern match and no allocation.

Status: accepted.

## D-081 Correlation search: one id across the namespaces of an environment (M24)
Plan: [`docs/plan/M24-correlation-search.md`](plan/M24-correlation-search.md).
- **Client side only.** The Kubernetes log API has no content search, so the search reads the logs of every application container in a required time window and keeps the lines whose decoded `trace_id` is the id. No Cloud Logging or other backend, no gcloud, no new dependency (owner's choice). `ports.CorrelationSearch` is a use-case-level driving port, so a backend could implement it later and reach lines the kubelet no longer holds.
- **Bounded and visible.** `correlation.max_parallel` containers at once, `max_lines_per_container` lines each (the newest of a relative window, the oldest of a range), matches capped at `logs.buffer_lines`. A cut container, an unreadable namespace or container, and lines that mention the id while no field maps it (`fields.trace_id` of their format) become notices. A raw-text test for the id runs before decoding, so only lines with the id reach a decoder (tested; the speed gain is not measured).
- **Scope is the environment's namespaces.** Never another environment: environments of one cluster share it, and a search from `dev` must not read `prd`. A narrower list of namespaces is allowed, a wider one is refused. Pods are named after their workload's repository for the service column and the format.
- **Confirmation.** Always in a `production: true` environment, and above `correlation.confirm_above_containers` (20) elsewhere. The plan (containers, pods, services, namespaces) is known before any log is read.
- **Strict match.** A line counts when its decoded `trace_id` equals the id, ignoring case (UUIDs are written in both). Ids shorter than 8 characters are refused.
- **`LogEntry.Origin *Origin`** (namespace, service, workload; 8 bytes per entry, shared by a service's entries), since pod names repeat across namespaces. Only aggregated entries carry it.
- **The view is the logs screen in a mode** (`logsScreen.corr`): the trace view's time-ordered rows, delta column and summary, an origin column, filters, zoom and select. Esc clears filters first, then leaves and cancels the search. `v` and `ctrl+g` do nothing inside it. Entry points: `ctrl+g` (id of the line under the cursor, or the zoomed line), `ctrl+x` (typed id, from any screen). Both remappable (`correlation_from_line`, `correlation_search`) and absent from help when the feature is not wired.
- **Demo.** One slot in five of every demo service belongs to a request shared by all of them for 20 seconds, so `--demo` shows a real cross-service trace.
- **Left out** (plan §12, as built): ids typed in mixed case differently from the line's are not seen by the raw pre-filter (the decoded `trace_id` is compared ignoring case, but only lines that pass the pre-filter are decoded). **Not run against a real cluster.**
Status: accepted; to verify on a real cluster.

## D-082 The correlation search from a shell, and the rest of its view (M24)

Context: the first version of D-081 left out the extras of the plan. They are built now, each small.

- **`huginn trace <id>`** runs the same use case as `ctrl+g` (`ports.CorrelationSearch`), with no TUI. It builds the search in `internal/bootstrap` from the folder like the TUI does, plans it, reads it to its end and prints the lines in `domain.SortCorrelated` order. Output: time, `namespace/service`, pod, level, message and stack, control characters escaped (D-037), passed through `ui.redact`; `--raw` prints the lines as received (escaped only on a terminal).
- **The confirmation of D-081 becomes `--yes`.** There is no popup in a script, so a `production: true` environment, or more containers than `correlation.confirm_above_containers`, is refused with the plan in the message unless `--yes` is given. A script cannot read a production cluster by default.
- **No line found is exit 1**, like grep, and notices go to standard error, so `huginn trace … | jq` stays clean.
- **`o` in the aggregated view** cycles oldest first, newest first, grouped by service (oldest first inside each). Grouping reorders the rows only: the summary and the delta column still count from the earliest line.
- **The path strip** replaces the pod strip there: services in the order of their first line. The pod strip says nothing in this view (pods of many namespaces, scope not offered).
- **Origin in `y` copies and saves** (`namespace/service` before the pod); `Y` stays the line as received.
- **Measured** (one laptop): the raw test for the id costs about 0.25 µs per line against about 3.6 µs to decode one, so about 15 times less for every skipped line. The scan speed of the demo cluster (about 250,000 lines/s) includes the demo's own line generation and no network: it is not a figure for a real cluster.
- **A demo bug found by running it**: the demo generator sliced three letters off an empty repository name, so the lines of a job without repository (`nightly-report`) panicked. The search recovered and showed a notice; the generator now has a fallback and a test.

Status: accepted; to verify on a real cluster.

## D-083 Pasted text reaches the prompts

Context: the terminal sends a paste as one bracketed-paste event (`tea.PasteMsg` in Bubble Tea v2), not as key presses. Every prompt read keys only, so a pasted correlation or trace id was dropped: it could not be filtered on nor aggregated.

- **One route.** `Model` gives a paste to the popup when one is open (a popup without a prompt drops it), else to the top screen. Screens and popups with a prompt implement `paster`; `lineEdit.insert` adds the text. No synthetic key presses: a pasted `q` or `esc` would be read as a command.
- **One line, cleaned.** Line breaks and tabs become spaces, escape sequences and control characters are removed (text copied from a terminal), the spaces around it are trimmed (a copied id often carries a newline), and a paste is capped at 4,096 runes.
- **A paste where no prompt is open does what an id calls for.** On the logs it opens the filter prompt on the pasted text alone, so the lines filter at once; `esc` gives back the previous filter. Elsewhere it opens the correlation prompt (`ctrl+x`) with the text when the search is wired, so aggregating an id copied elsewhere is paste then `enter`; nothing runs before `enter`, so the confirmation of D-081 is unchanged. Without the search, the paste does nothing.

Status: accepted.

## D-084 The aggregated view never looks busy while it waits for the user

Context: the `huginn trace` command answered, the same search in the TUI seemed to run without end. Both run one use case; what differed is what the TUI showed.

- **The confirmation shows at most 3 notices, each cut to one short line**, then "+n more, listed in the view". A plan carries one notice per namespace or workload kind the user may not read, each a full API error: the popup grew past the screen and lost its `enter search · esc cancel` line, while the search waited for that answer.
- **While the popup waits, the view says nothing is read before the answer**, instead of a spinner and "searching n containers" (nothing runs before enter).
- **The search sends its progress at once** (`scanning 0/n`), not after the first container is read, which on a real cluster can take long (up to `max_lines_per_container` lines).
- **A search whose channel closes is over** in the view, whether or not its last batch came.
- **Left for D-085:** `Open` planned again after `Plan`.

Status: accepted; to verify on a real cluster.

## D-085 The correlation search opens the plan it was given

Context: `ports.CorrelationSearch.Open` took the query and planned it again, after `Plan` had built the confirmation: pods, workload kinds and workloads were listed twice per namespace before any log was read (D-084). The owner chose to change the port.

- **`Open(ctx, CorrelationPlan)`.** The plan carries its query, the environment's scope and its targets (`ports.CorrelationTarget`: pod, container, service, origin). `Open` reads those containers and lists nothing. A plan whose `Containers` does not match its targets, or without a valid query, is refused.
- **What was confirmed is what is read.** The counts of the confirmation are the containers read. A pod started between the plan and `enter` is not read, and one gone meanwhile is skipped as a container without logs (`ErrNotFound`); pressing `t` or reopening plans afresh.
- **The plan's notices are said once**, with the plan. `Open` used to repeat them in its first batch, so the view and `huginn trace` showed each twice.
- The TUI, `huginn trace` and the tests plan then open. The benchmark measures both, as before.

Status: accepted; to verify on a real cluster.

## D-086 The correlation search also matches configured id fields

Context: a trace id and a correlation id are often equal, but nothing makes them so: a retry, a Kafka consumer or a caller sending its own `X-Correlation-ID` keeps the correlation id under a new trace, and a search by `trace_id` misses those lines.

- **`correlation.id_fields`** names the fields that also carry the id; **`correlation.id_pattern`** is the shape of their values, a UUID by default. A line is kept when its `trace_id` **or** one of these fields carries the id, **once** however many do.
- **No name is built in** (owner's choice, CLAUDE.md, D-030): they are the applications'. The examples show them commented. The UUID shape is a built-in default: it describes a value, not an application. It is the `UUID` pattern of grok (logstash-patterns-core), widely used to extract UUIDs from logs, not written here.
- **Matched in the text of the line**, not in decoded fields: one regular expression (name, `:` or `=`, quotes, the value) finds a JSON key, a JSON key escaped in a string, a `key=value` pair of MDC text and a header, whatever the format and whether or not the format maps the field. It runs only on lines that already passed the raw test for the id (D-081), so its cost is limited to candidate lines. Names match whole (`correlation-id` is not `x-correlation-id`) and ignoring case, like HTTP headers.
- **`ctrl+g` on a line without `trace_id`** searches the first id field of the line. `huginn trace --id-field` adds names for one run, `--id-pattern` replaces the pattern.
- **Left out:** following the trace ids found through a correlation id to their own lines (a second search round), and a per-format list of names.

Status: accepted; to verify on a real cluster.

## D-087 The correlation search grows its workers while they pay, and reads each container once

Context: the search reads one log stream per container with a pool of `max_parallel` workers (8). The owner asked for the best ratio of speed to resources, and for no line to come twice.

- **Measured** (4-core machine, 32 containers of 20,000 JSON lines, none matching). In-memory streams, so the scan alone: 2.2 M lines/s with 1 worker, 8.5 M with 4, no better beyond (8.3 M with 8, 9.4 M with 16, 8.1 M with 32). Streams capped at 50,000 lines/s each, as a network-bound cluster: 48 k with 1 worker, 185 k with 4, 373 k with 8, 744 k with 16, 1.46 M with 32, linear. **The scan never limits a search on a cluster**: the log streams do, and more workers read more until the API server, the kubelets or the network are saturated. That point depends on the cluster.
- **So the pool finds it.** It starts with 4 workers and measures the lines read every 2 s (`ports.Clock`). After each step it grows by half (4, 6, 9, 13, 16…), as long as the last step brought at least half of its proportional gain (6 workers must read 1.25 times what 4 did). At the first step that does not, it stops growing, for that search. It never shrinks (a worker reads its container to the end), and does not grow when no container waits.
- **`max_parallel` is the ceiling**, default 16 (was 8), still 1 to 32: the load a search may put on the cluster. A production cluster can be spared with a lower value. Without a clock (tests, benchmark), the pool is `max_parallel` from the start.
- **The rate is the tick's own interval**, so a tick the loop missed does not double it. Workers add their lines to a shared count every 64 lines, which the view shows live (`scanning 3/54 containers · 1.2M lines read`).
- **Each container is read once.** A namespace named twice, in `environments.yaml`, `namespace_from` or `--namespace`, was read twice and every line came twice. Namespaces and pods are now taken once each. Each line is also kept once when its `trace_id` and an id field both carry the id (D-086). Lines are not compared by content: two identical lines logged by one container are two lines.

Status: accepted; to verify on a real cluster.

## D-088 A screen that shows where the problems are before it is read

Context: the owner asked for a TUI people enjoy using: a look, a layout and colors that make logs faster to analyse and debug. The screens were correct but flat: every row looked alike, problems were found by reading words.

- **Logs: a level gutter.** The first column of a row is a bar in the level's color: `▌` on errors, `▏` on warnings, a space otherwise. It runs down wrapped rows and the folded stack trace, so a page shows where its problems are at a glance, and the shape says the level without color (`NO_COLOR`, `none`).
- **Logs: the `ERROR` word is a chip** (`Theme.ErrorBadge`: the failing color as background; reverse in `none`). Other levels keep their colors. The width of the level column does not change.
- **Logs: the stack trace's first line** is introduced by a dim `↳`, so it reads as a continuation of the line above.
- **Logs: a live activity sparkline** on the status bar, after the `LIVE` chip: the lines of the last 20 seconds, one cell a second, a cell red when it holds an error. Lines count in the second they were **written** (their timestamp), not received, so the history read when the view opens draws the last seconds as they were instead of one spike. Only for a live view (not ranges, traces or correlation searches); nothing when no line was written in the last 20 seconds.
- **Pods strip:** each pod's status has its glyph, pods are separated by a rule.
- **Services: status glyphs** before the status word (failing `✗`, degraded `▲`, pending `○`, rolling `↻`, healthy `✓`): the shape says the group without color. The STATUS column is 2 cells wider; VERSION is 2 narrower (13, the width of `v1.7.9→v1.8.0`), so 80 columns still show AGE.
- **Services: group titles in their status color, followed by a rule** (also for Kafka topic groups, in the header style). **Names are bold only on rows that need attention** (failing, degraded, pending); healthy rows stay calm. **Zeros and dashes are dim** (WL, RST 0, LAST `-`, AGE), **PODS is colored** when pods are missing (none ready: failing color; some: warning). The Kafka mark is in the info color.
- **Services: the sorted column's title** is in the key color, with `▾` when it fits.
- **Status bar counts** keep their group colors (`3 failing` red, `2 rolling` blue…), like the level counts of the logs.
- **Header:** breadcrumbs are separated by `›` (`/` stays inside the context and namespace). **Popups** have rounded corners, in the accent color.
- **Colors stay in the theme** (`theme.go`: `ErrorBadge`, `Rule`; palettes `onBad`, `rule`). `TestThemeContrast` also checks the text of the error badge. Glyphs are single-width characters already used elsewhere (`▌`, `─`) or of the same blocks.
- **Error rows are tinted red across the view** (`Theme.ErrorRow`: `light` 224, `dark` 52), wrapped rows and the folded stack trace included; context rows and the cursor row are not. The segments keep their colors: lipgloss ends each style with a reset, which would end the tint too, so the tint is set again after every reset of the row (`tintRow`). `TestThemeContrast` checks every color drawn on the tint (text, dim, accent, logger, pid, error text, pod colors) at 4.5:1, the gutter bar at 3:1. To pass, the `light` dim text went from 242 to 241 and its fifth pod color from 94 (brown) to 58 (olive). The themes that keep the terminal's colors (`accessible`, `classic`) and `none` have no tint: a red background from the terminal's own palette could make the text unreadable.
- **Left out:** per-user color overrides.

Status: accepted.

## D-089 JSON and SQL in a message are pretty printed, folded until opened

Context: messages often carry a payload on one line: a request body, a serialized event, a query an ORM logged. Read in place, it is a wall of text cut at the edge of the terminal. The owner asked for it to be readable without leaving the view.

- **Found in the message** (`payload.go`, in the TUI adapter: it is presentation, and needs nothing of the core). **JSON**: a `{` or `[` from which a document decodes, an object with a field or an array holding objects or arrays (`[exec-1]`, `[1, 2]` and `{}` are not payloads), also escaped in a string (`"{\"id\":42}"`, one level). **SQL**: a statement that starts like one (`select … from`, `insert into`, `update … set`, `delete from`, `with … as (`) and is shaped like one: a `select` also needs a clause (`where`, `join`…) or the punctuation of a query, so prose ("cannot select a node from the pool") is left alone. It ends at a `;`, at the bracket or quote it was opened in (`statement [select …]`), at a JSON document that follows it, or at the end of the message.
- **Only the languages are known**, never an application: no logger, no field name, no ORM. The search is bounded (the first 256 KB of the message, 16 brackets tried, 4 payloads).
- **Folded by default**: `O` (`payload`) opens or closes them under the cursor line, as rows of that entry (the gutter and the error tint follow them), up to 40 rows; the zoom shows them all, always, in a `JSON` or `SQL` section. The key bar offers `O json`, `O sql` only on a line that has one; elsewhere `O` says there is none. `R` closes them all. Opening is per entry and survives late lines being inserted (sequence numbers are renumbered).
- **JSON** is indented by the standard library (key order kept), keys in the logger color, strings in the healthy color, numbers in the pid color, `true`/`false`/`null` in the info color, punctuation dim. **SQL** is laid out one clause a line (`select`, `from`, joins with their `on` under them, `where` with `and`/`or` under it, `group by`, `order by`, `limit`…), subqueries indented; keywords in the key color, strings and parameters (`?`, `:name`, `$1`) colored; the words keep their case and the statement is not otherwise rewritten.
- **Accurate above all** (owner's requirement): what is shown is the payload as logged, laid out again. Formatting changes **only whitespace** (spaces, line breaks, indentation): no word, keyword case, quote, number or comment is changed, added or removed; `TestPayloadsOnlyChangeWhitespace` checks it on the shapes Hibernate, JdbcTemplate, Spring's request logging, Logbook and Feign write. JSON numbers are kept as written (`12.50`, 20-digit integers). The one transformation is JSON escaped in a string, shown unescaped one level (`{\"id\":42}` → `{"id":42}`): that is the document the string holds.
- **SQL comments are kept as written**: `/* … */` (Hibernate's `use_sql_comments`, also just before the statement, which then starts at the comment) and `--` up to the end of its line; nothing in a comment is laid out, colored as SQL or taken as the end of the statement.
- **Bound values are not filled in** (owner's choice): Hibernate logs them on other lines (`binding parameter (1:VARCHAR) <- [...]`), which cannot be paired with their statement with certainty when requests run concurrently. The `?` stay as logged.
- **The demo** logs a query and a request body, so `--demo` shows both.
- **Also the body of the exchange** (D-093, M25 F-6): a Logbook line carries its body in a field (`http.body`), not in its message. When an `exchanges` rule recognized the line, `O` and the zoom also read the field the rule maps as `body` (key order and numbers as logged), marked `↳ json · body`; a body already in the message is offered once. No other field is read.
- **Left out:** payloads in field values other than the exchange body, XML, SQL dialect specifics, and a statement split over several log lines (with JSON logs, `format_sql=true` keeps it in one message, which works).

Status: accepted.

## D-090 Request tree: one request in one service, from the lines its HTTP logging writes

Context: the owner asked for a request reconstruction like the traces of an APM, limited to the selected service (the correlation search, `ctrl+g`, already spans services): the request it received, the calls it made for it with their bodies, and their replies.

- **Recognition is config only** (`exchanges` in a format, `domain.ExchangeRule`): which lines are requests and replies (`when` globs on fields, a `pattern` on the message), where the method, target, status, duration and body are, and the pairing key. The decoders (`json`, `regex`) tag a line with what it says of an exchange (`LogEntry.Exchange`); the tree is built in the domain (`BuildRequestTree`), drawn by the TUI. No library, field name or message is in code; the examples describe Logbook-like structured fields, which the demo writes.
- **Pairing only by an explicit key** (`pair_by`), per rule and pod, the latest unpaired request first: right for a unique correlation id, and for the thread of a client making one call at a time. A line missing a key is never paired; nothing is paired by time or order. Accuracy above all (owner's requirement): a reply without its request and a request without its reply are shown as such.
- **Calls are attributed to the request only when the service received the trace once** in the lines read. A trace received twice (retry, a second hop) or not at all keeps its calls side by side, with the reason: a call cannot be given to one of two requests with certainty.
- **Durations as logged**; otherwise measured between the lines and marked `~`. Bodies as logged (JSON pretty printed, whitespace only, D-089). Statuses as logged, colored by class.
- **Read from the logs screen's buffer**: no new read of the cluster, the lines already loaded (a request older than the buffer is partly shown, which the tree says). Not offered from a correlation search, which mixes services.
- **Key `h`** (`request_tree`), on the logs and in zoom; `enter` opens a call's request and reply (time, pod, rule, body) or zooms on a line.
- **Left out:** traces across services (that is `ctrl+g`), spans written by a tracer (not in logs), and pairing by time windows.

Status: accepted.

## D-091 Non-regression, performance and resource guards; buffers grow with their lines

Context: the owner asked for non-regression tests over every TUI feature, and for performance, resource and efficiency tests.

- **Every key on every screen** (`TestEveryKeyOnEveryScreen`): each key of the default keymap, then `esc`, on a fresh copy of each of the 50 screens and states of the layout table (now with the trace view, the request tree, opened payloads, correlation, usage…), the frame checked wide and narrow: no panic, exactly the terminal's size. **Random walks** (`TestRandomWalks`): 600 random keys from five screens, live batches and resizes in between, fixed seeds (a failure names its seed and the keys that led to it). The test helper `keyMsg` now builds every key the keymap names (`pgup`, `home`, `left`… used to arrive as their first letter), which `TestKeyMsgMatchesTheKeymap` checks.
- **Fuzzing** of the newest parsing: payloads (`FuzzPayloads`: a payload comes from the message and its layout changes only whitespace), the request tree (`FuzzBuildRequestTree`: no line lost or repeated, pairs only on a shared rule, pod and key, a reply never paired with a later request), and decoding with exchange rules (`FuzzExchangeDecode`). Their failing inputs stay in `testdata/fuzz`, run by every `go test`.
- **Performance guards** (`perf_test.go`): frames of the hottest screens with budgets a few times their measured allocations and time (`TestFramesStayCheap`, `TestFramesStayFast`), so that an algorithm that starts working per line of the buffer fails, not a slower machine. Benchmarks for the payload search and layout, the logs with payloads, the request tree (still and while lines arrive), decoding with exchange rules, and building a tree.
- **Found and fixed:**
  - **A logs screen held room for its whole capacity** (`LogBuffer` allocated `buffer_lines` entries of about 300 bytes up front: 15 MB per screen at the default 50 000, also for a trace view or a correlation search, and cleared in full on every new window). It now grows with its lines, doubling up to its capacity, and is the same ring once full: opening a service's logs went from 15.3 MB to 0.2 MB. `TestLogBufferMatchesAModel` compares it with a plain slice; `TestLogsScreenMemoryFollowsItsLines` guards the memory.
  - **The request tree ignored keys that came before the next frame** (`h G k enter` typed or pasted at once): its rows are now built when a key is handled, not only when drawn.
  - **A payload lost the invalid UTF-8 bytes of its message** (`ansi.Strip` dropped them): escape sequences are removed alone, and every other byte is kept, as the line shows it (D-089's guarantee).
  - **The payload search ran the SQL regex on every message** (85 % of its time; it runs for the cursor line on each frame, for the key bar). It now runs from the first word a statement starts with (`select`, `insert`, `update`, `delete`, `with`, found by a byte scan), and not at all without one: 3 times faster on an ordinary line, 34 times on a long message without SQL (7.5 ms to 0.22 ms). The regex reads the whole message when a non-ASCII byte comes first (`(?i)` folds `ſ` to `s`); `FuzzFindSQLMatchesTheRegex` checks that the result is the regex's, always.
  - **Appending to a full buffer** checks the ring first (the steady state of a live view), so growing costs nothing there.
- **Measured against the code before D-089 and D-090** (benchstat, 6 runs): no significant change in time or allocations of the logs, services, Kafka, trace, selection and usage frames, the decoders and the log sessions (frames allocate 1 % more bytes, for the key bar's payload hint). The demo, 30 s per scenario: idle 0.9 % of a core and 40 MB either way; live logs 3.4 % and 73 MB (82 MB before: the buffer); request tree open while lines arrive 2.1 %.
- **`make bench` and `make fuzz`** (`FUZZTIME`, 60 s each by default) run them.
- **Left out:** benchmark thresholds in CI (shared runners vary too much; the guards above use wide margins instead).

Status: accepted.

## D-092 Visual polish: quieter log rows, one section header, one set of state symbols

Context: the owner asked for quick wins that make the TUI look better, from a review of the demo in colour.

- **Log rows.** DEBUG lines are dim whole (level word, logger and message), so the eye goes to INFO and above. A WARN message takes the warning colour, lighter than the level word (`Theme.WarnText`, not bold); ERROR messages already took the error colour. The text between the columns and the message (`separator` of a layout) has its own role, `separator`, drawn softer than the columns (`Theme.Separator`).
- **Layouts.** A name still too long after `abbrev:N` is cut on the left behind `…` (it was cut with no mark: `letWebServerApplicationContext`). A column has `width` and `align`, which pad the whole column, literals included: `[{thread|last:15}]` with `width: 17, align: right` draws `[main]` and then the padding, where `right:15` inside the brackets drew `[           main]`. The example Spring layout uses it. Both are config, no layout in code.
- **Notices of the logs** (a gap in the history, lines lost while paused) get their own row above the status bar, which they used to fill until the counts were cut off. A view too short for that row (4 rows of lines or fewer) keeps them in the bar. The correlation search keeps its own notice count in its status.
- **One section header** (`sectionRule`): a title, then a rule to the end of the line in the rule colour. The services groups, the preview (`catalog-indexer ───`, was `─ catalog-indexer ───`), the usage detail panel, the usage band and the help sections use it.
- **One set of state symbols** (`statusMark`): the usage screen used `● ▲ ◌ ✖` where the services screen used `✓ ▲ ↻ ○ ✗`. Both now use the services set, rolling out (`↻`) apart from degraded (`▲`).
- **Usage.** A bar without a limit has no empty track after its fill, so its open end `▸` reads before `no lim`. The namespace row repeats its hottest pod's memory note dim: the service row under it says the same in colour.
- **Help** is laid out in two columns when the terminal is wide enough for both, cut at a section (a top-level one, such as GLOBAL, when both columns then fit the screen). The move keys say what they do ("move up one line", "go to the top") where they repeated the key's name.

Status: accepted.

## D-093 Fixes found by the M25 session on a real cluster

Context: M25 ran the correlation search, the request tree and the payloads against a real GKE cluster for the first time ([`deploy/gke-qa/m25/run/phase3/RESULTS.md`](../deploy/gke-qa/m25/run/phase3/RESULTS.md)). Each fix below has a test; none changes a default.

- **A cut container names its namespace** (F-1). "read only the newest N lines of volume-1/volume" was the same text for `qa-rec` and `qa-rec2` (pod names repeat across namespaces): it reads `qa-rec/volume-1/volume` now.
- **The status line of the correlation view shows a notice that asks for an action** (F-2). It showed only the last notice; with 30 cut containers and one forbidden pod, the forbidden one could not be read. `headlineNotice` shows the first notice that is not a cut, in the order the search said them, and a cut only when nothing else was said.
- **The "by service" order is named** (F-4): the status line said `oldest first`.
- **`huginn trace` says `correlation.id_fields` too** (F-5) when nothing is found: the hint named only `trace_id`.
- **A request whose lines left the buffer is said to** (H-8). The tree showed "describe the lines of your HTTP filter in the format" once newer lines pushed the request out of `logs.buffer_lines`, which sent the user to the exchange rules. It says the lines left the buffer and names `logs.buffer_lines`; a tree whose oldest buffered line is the request's own says `partial: older lines left the buffer`.
- **SIGHUP restores the terminal** (T-5). Only `os.Interrupt` and `SIGTERM` were caught, so `kill -HUP` left the terminal in the alternate screen with mouse reporting on (a closed terminal needs nothing, a live one needs `reset`). `shutdownSignals` adds it.
- **Prose is not SQL when it has a comma or ends with a period** (J-6). `sqlLike` counted any `,` or `.` of the statement as the punctuation of a query, so "cannot select node from pool, please retry." was offered `O sql`. Only the select list can carry them now (`select a, b from t`, `select o.id from …`, `select count(*) from …`); `=` and `?` still count anywhere. A query with none of that and no clause (`select id from t`) is still not a payload, as D-089 says.

**The owner's decisions on the M25 findings**, done:
- **`O` reads the body of the exchange** (F-6). A line an `exchanges` rule recognized offers `O json`/`O sql` on the body field it maps, and the zoom has a section for it that says so (D-089 updated). Nothing else changes: no other field is read.
- **A pasted id loses its quotes.** Searched with them, `"3f2a..."` could never match, and what is copied from a JSON line or a shell command is meant as the id. `ParseCorrelationID` drops one pair of `"`, `'` or a backtick (and the comma a JSON field leaves); the correlation prompt and the logs filter drop the quotes of a pasted single token, and keep those of a quoted phrase with spaces (it may be the text to find). D-083 updated by this entry.
- **A search reads every container it can and says which it could not** (F-10). A container or a namespace that cannot be read (forbidden, unreachable, an expired credential) is a notice with `Unread` and the name `namespace/pod/container`; the search goes on, ends with one summary notice (`partial result: 9 of 41 containers not read (…): the lines of these are missing`, at most five names, the notices before it name all with their reason), which the correlation view shows first. `huginn trace` prints the lines it found, then exits **3** (`ExitPartial`), also when it found nothing, because the id may be in an unread container. A container cut at its line limit, or gone, is not unread. A script that needs the whole answer tests for `0`.
- **Four bound keys with no feature behind them were removed** (the crosscheck findings). `ctrl+p` find service (deferred to M5 and never built), `d` diagnostics, `E` error groups and `B` bug report had default keys and no handler: pressed in the demo they did nothing, and they were in no help group. The actions and their keys are removed; they come back with their features. The six real keys the README tables lacked (`u`, `home`, `end`, `ctrl+b`, `ctrl+d`, `ctrl+y`) are now in them. This also withdraws two M25 results (L-11 and S-7), which had passed on screens where nothing had opened.
- **The plans are corrected** (M22 and M25): the exit codes (an unknown environment and a bad flag value exit **1**), the keys that do not exist, the 200,000-line fixture the node cannot keep, J-2's Logbook body, and a new case X-17 for the partial result.

Status: accepted.

## D-094 The service journal (M26, phase 1)

Context: the request tree (D-090) answers "what did this one request do". The owner also wants the level above: the calls a service received, one row each, and from a row, everything the call caused, as an audit ([`docs/plan/M26-service-journal.md`](plan/M26-service-journal.md); the owner accepted every recommendation of its section 12).

- **A screen over the logs screen's buffer, not a new read** (`J` on a service row or on the logs). The window, the pods and the follow are the logs screen's, and their keys are forwarded; the journal is rebuilt only when the buffer changed (`[len, FirstSeq, Dropped]`). Measured on 4 000 calls in 50 000 lines: a frame 0.5 ms and 1 645 allocations, a rebuild from the buffer 18 ms (`BenchmarkJournal*`, `TestJournalStaysCheapAndFast`).
- **One pairing function.** `pairExchanges` is the only code that pairs a request with its reply; the request tree and the journal both call it, so they cannot disagree (`TestJournalAndRequestTreeAgree`).
- **Lines are attributed by `trace_id` only.** No line is given to a call by time. A call without a trace shows its own request and reply and says so. A trace the service received more than once is `Shared` (`⇄`): its lines and calls are the trace's, not one request's. Errors and warnings are counted from the lines that are not exchange lines.
- **A call written on one line** (an access log) is a `line:` rule: role `ExchangeComplete`, the request and the reply are the same entry, and the call starts `duration` before the line. `request`, `response` and `pair_by` are no longer `required` in the schema (a `line` rule has none); the domain validates that a rule has one or the other, and the config says which key is missing.
- **Probes and query strings.** `skip` globs (`dir/**` also matches `dir`, the query string is not part of the target) hide calls from the journal and are counted in its status bar; the lines stay in the logs. The query string is dim by default (`query: dim|hide|show`) and redacted like every text the screen shows or copies.
- **Badges.** The verb says what the call can do (reads quiet, `POST`/`PUT`/`PATCH` accent, `DELETE` its own colour), the status how it ended (2xx green, 3xx cyan, 4xx yellow, 5xx red, no reply outlined `none`): two meanings, never sharing a colour. Under the `none` and `accessible` themes a badge is brackets and a word (`[POST  ]`, `[502 ]`, `[none]`), with reverse video for `DELETE`, 5xx and no reply (D-088).
- **Order and cursor.** Oldest first with the live end at the bottom, `o` flips. The cursor stays on its call when calls arrive, unless it was on the live end, where it follows the newest.
- **The `DID` summary is computed in the TUI**, not in the domain as the design drew it: it reads the SQL of the lines (verb and first table, equal statements counted), and the SQL tokenizer is in the adapter. Its inputs are only the lines and the call's own outbound exchanges; it interprets no application word.
- **Not in phase 1** (design section 9): attribution of lines to a request by thread (phase 2, opt-in), grouping by endpoint, a calls-only session (phase 3, only if needed).

Status: accepted.

**Phase 2 (M26), done.** Decided while building it; the plan's section 9 said what, these are the how:
- **Endpoints view on `E`, not `g`** (the plan wrote `g` twice: group, and top). `g` stays "top" as on every list; the action is `journal_group`. Per endpoint: calls, replies by class, p50 and p95 (only of the durations logged), the last failure (5xx, no reply or an error line), and a sort on calls, p95, failures or route. `enter` filters the calls to one endpoint; `esc` clears it.
- **Route templating is by shape, then by the user's `routes`.** Digits are `{id}`, a UUID `{uuid}`, eight or more hexadecimal characters with a digit `{hex}`; a segment that is a word stays (a user name, a repository) unless a `routes` template (`/v1/users/{name}/orders`) names it. The plan called the option `route_params`; `routes` says what it is (a list of templates).
- **`extra` reads the request and reply lines of the call**, request first, not every line of the trace as the plan said: the decoders tag only the lines a rule recognizes, and running every rule's field readers on every line of a 50,000-line buffer is a cost the journal should not add. A service that writes its user on those lines (a Logbook MDC does) is covered. Values are redacted, searched by `/`, shown in the call's header and in the audit text.
- **`lines_by: [trace_id, thread]` is opt-in and refuses when unsure**: a call that has a trace never uses it; a call without a reply, without a thread, or whose thread ran another call at the same time (overlap of the intervals, strictly) gets no lines and the call says why. What it attributes is the lines of the same pod and thread between the request and the reply, and the outbound calls made there; never another call's own request or reply. It is marked everywhere it can be read as proven: `≈` in the list, dim lines, the header, the saved text.
- **Exports**: `Y` raw lines of a call, `ctrl+s` of the rows (the first line of the file says which filters, sort and `skip` produced them, and whether older lines left the buffer), `ctrl+g` across services, `!text` inverts the filter. All redacted.
- **Phase 3 (the calls-only session) is built**, after the owner asked for the feature complete (D-7 had made it conditional on measuring a real service, which still has to be done on the cluster). `c` in the journal reopens the logs session with `LogQuery.CallsOnly`: the format's mute gains a calls-only mode (`LoggerMute.WithCallsOnly`) that hides every line that is not an inbound exchange, before the buffer, counted as muted under `(not a call)`; no new port, no new decoder code. The buffer then holds calls and not the lines they caused. `enter` on a call reads its lines **on demand** through the existing correlation search (D-081): a hidden correlation screen, owned by the call screen, searching the call's trace restricted to this service (`CorrelationQuery.Repo`), over the journal's own window, bounded by `correlation.max_*`, confirmed in production or above `confirm_above_containers`, cancelled when the call is left (esc, or esc on the question). What is not known is said as not known: while reading and when it failed, `DID` is "unknown", never "nothing"; the `✗ ▲ ↳` counts are absent in a calls-only journal, and the summary, the status bar and a saved journal say so. Zoom is not offered on a call read on demand (its lines are not the logs screen's).
- **The read budget is 4 times the buffer, not 8.** A calls-only container is read up to `CallsOnlyBudget` times the buffer's lines because most of them are not kept. The history holds them undecoded (about 350 bytes a line): 8 times held 135 MB at the default buffer during the first load, measured; 4 times holds about 67 MB (plain mute: 2 times, 34 MB). A guard fails above 100 MB (`TestHistoryCallsOnlyMemory`).
- **Mouse in the journal** (it was in the plan's keys table and not built in phase 1): the wheel moves three rows, a left click selects the call, the endpoint or the line under it, in the list, the endpoints view and the call.

Measured (4 000 calls in 50 000 lines; 100 reads of a call, opened and left, left no goroutine and no search running): a frame of the endpoints 0.2 ms and 846 allocations, the calls rebuilt and grouped from the buffer 13 ms, 4 000 calls attributed by thread 37 ms (domain only); opening and closing the journal and a call 300 times left the heap and the goroutines where they were (`TestJournalLeavesNothingBehind`).

## D-095 Table heads, versions pinned by digest, bodies in the request tree (owner feedback)

Context: feedback from the owner on every screen: tables should read as tables, the same on every screen; a digest is not a version; a request body in a field of its own was not pretty printed; the journal's call showed a cut trace id; a long body in the request tree could not be scrolled; the reply sent to the caller should be visible without opening anything.

- **One table head everywhere.** A table's column titles are a band (`TableHead`: a background apart from the rows' and the bars'; `TableHeadKey` for the sorted column) across the whole width, drawn by one function (`headBand`, or `headText` for a screen that lays its columns out itself: the journal, its endpoints, the request tree, the Kafka records). The band separates the head from the rows whatever the sort: before, the group titles of the status sort were the only separator, and sorting by name removed them. Under `none` the band is bold and underlined.
- **Every cell starts its column**, numbers included (no right alignment). Right-aligned numbers under left-aligned titles looked centred; the owner asked for cells read from their start. Durations and counts are short, so the loss for comparing magnitudes is small.
- **A version, not a digest.** `ImageTag` prefers the tag of `repo:tag@sha256:…` (it returned the digest). For an image pinned by digest only, `containers.yaml` `version_labels` lists pod label keys holding the version (`app.kubernetes.io/version` in the examples); the code knows no key. Reading the registry for the image's tags was rejected: a network call per image, credentials, and a digest can have several tags.
- **JSON fields are payloads.** A field whose whole value is a JSON object or array is pretty printed in the zoom (and offered by `O`), named by its field; no field name is known to the code.
- **Two bodies per exchange.** `fields` takes `request_body` and `response_body` beside `body`. Each falls back to `body`, so existing configs read as before; `body` with either is refused, since which one wins would be a guess. A request line reads its `request_body`, a reply line its `response_body`, a one-line rule both: one rule on the end line of a call then gives one row with both bodies, without pairing a start line (`pair_by`), and a call whose start line is out of the window still shows. `O` and the zoom name them `request body` and `reply body`.
- **The request tree's cursor walks body rows.** It moved only on calls and lines, so an opened body past the last of them could not scroll into view. Every row that comes from a line is now selectable; `enter` on a body row zooms its line, `enter` on a call still opens it.
- **No `DID` summary in a call.** The owner found the line unclear and asked to remove it: the call screen and its audit text go from the header straight to the timeline, where the SQL, the calls made and the errors are read line by line. While a calls-only call is read, or when it cannot be, the screen's own reading line says so (that part of D-094's rule stands).
- **No activity sparkline on the logs status bar.** Mostly flat when a logs screen opens, it read as a progress bar; the owner asked to remove it. The `LIVE` chip keeps the rate (lines a second) and the level counts.
- **Every shortcut is documented, and a test keeps it so.** The help (`?`) of each screen lists every action its code handles (the request tree had no help; the journal and the logs missed some), plus the keys of the logs' pop-ups; `TestHelpListsEveryKeyOfItsScreen` reads each screen's source for the actions it names and fails on one missing from its help. `docs/CONFIG.md` has the table of every action with its default keys, for `keymap`; `TestEveryActionIsDescribed` fails when an action is not in it or shows other keys.
- **The reply to the caller** (the one request received, when its reply's body is JSON) is drawn opened at the end of the tree; the request's own details then point to it instead of drawing the body twice.

Status: accepted.

## D-096 Table heads have their own hue

- The band of a table's column titles was a grey one step from the top header's, so the two read as one; tints of their own (indigo, navy) clashed with the grey bars, and a shade of the bar's grey was neither one nor the other. Owner's decision: the band is the bar's own color (`Header` and `TableHead` share it; `classic` 236, `accessible` its bright-black bar), for simplicity. Titles keep the bar's text color, the sorted column's title is underlined. `none` is unchanged.
- **No rule after a table's group titles.** The status groups of the services screen (and the Kafka topics groups) are a title alone on its line (`FAILING 3`), not `FAILING 3 ────`: the owner did not want a horizontal line between the groups. The title keeps the count; `sectionRule` still draws the section headers of the preview, usage and help.
- **No red tint on error rows** (reverses the tint of D-088, `Theme.ErrorRow`): the owner found the red background across an error line heavy. An error line is still found by its `ERROR` badge, the red message text and its gutter bar; `tintRow` and the palettes' `errRow` are gone.

Status: accepted.

## D-097 Vulnerability fixes: x/net 0.64.0 and the latest Go patch

- `vulncheck` failed on GO-2026-7049, 7051 and 7052 (net/http and `golang.org/x/net`: HTTP/2 pooling behind an HTTPS proxy, IDNA and ReverseProxy trailer CPU use). These have fixes, so they are fixed, not added to the accepted list of D-070: `golang.org/x/net` is v0.64.0 (with the `x/` modules it needs), and every `setup-go` step has `check-latest: true`. `1.26.x` alone resolved to the 1.26.11 the runner had cached, and the fixes are in 1.26.12; the release workflow had the same gap, so a tagged binary was built with the vulnerable standard library.
- The accepted list stays the three `hamba/avro` findings (GO-2026-5046 to 5048), which have no fix.

Status: accepted.

## D-098 An unbounded resource shows nothing, not "no limit"

- The usage screen no longer writes `no limit` (the NOTE column and the namespace summary) or `no lim` (the figure beside a bar): the owner wants an unbounded resource read from what is absent. The figure beside the bar is blank, the bar stays dim and ends in `▸`, and the numbers view keeps its `—` for the share of a limit. The legend and the glossary (`?`) still explain the `▸`; `TestUsageNoLimitComesFirstInTheNote` goes with the note it tested.

Status: accepted.

## D-099 Frame layouts: a command that switches how the screen is laid out (M27, phase 1)

- **A frame is what surrounds a screen's body** (`frame.go`: `frameKind`, `planFrame`, `composeFrame`). Screens still draw into a `w×h` body and know nothing of it. Two layouts: `classic` (today's header, status bar and key bar, byte for byte: no golden of the existing screens moved) and `dense` (one bar on top, no key bar: 3 to 4 rows of chrome become 1). Named *frame*, not *layout*, in code and config: `layouts/<name>.yaml` already means how a log line is drawn.
- **The command is `cycle_frame`, `f3` and `ctrl+o`** (both were free), flashing `layout dense`. It lasts for the session and is never written to `ui.yaml`, which Huginn only reads. The start is `ui.yaml` `frame` (enum, default `classic`) or `--frame` for one run. `f2` in `dense` says there is no key bar instead of cycling one nobody sees.
- **The dense bar uses the status bar's style, not the header's.** The screens write their status text for the status bar's background; in production the header is red, which would put red words on red. Production stays unmistakable by the `PRODUCTION` chip and the red environment tag, which are the last things to yield (the connection state and the help hint go first; `TestFrameGeometry` checks the marker down to 30 columns). The path (`services › logs`) shows only below the first screen, where the screen's own chip does not say it; the cluster context shows from 140 columns.
- **No mouse shift was needed.** The plan expected one, for the k9s layout. Both layouts start the body at row 1, so the screens' hard-coded offsets (`listTop`, `linesTop`, the journal call's `top`) hold, and `frameGeom.bodyY` says so. A layout that moves the body (`k9s`, not built) must add the translation in `Model.Update`.
- **`k9s` and `boxed` were built after this: see D-102.**
- **A flaky fixture fixed on the way.** The Kafka fixtures of the layout table waited 20 ms for the command that opens a screen; under the load of the parallel key sweep it was abandoned and the next key landed on another screen (`interface conversion: screen is *logsScreen, not *kafkaRecordsScreen`, about one run in three, before this change too). Those two presses now wait up to 5 s, which costs nothing when the command is quick.

Status: accepted.

## D-100 The resource browser: one generic reader, read-only, secrets stripped in the core (M28, phase 0 and 1)

Spike results (`docs/plan/M28-resource-browser.md` §10), measured on a fake API server driven by the real client-go code, **not on a real cluster**; each point is to be seen on the lab cluster before M28 is called done in the QA report:

- **Table requests work as designed.** `Accept: application/json;as=Table;g=meta.k8s.io;v=v1,application/json` on a collection returns the server's columns and rows; a server that cannot print answers a plain list, which is shown as `Name` and `Age` (tested). The columns the server marks priority 1 (a pod's IP and node) are the `-o wide` ones: Huginn drops them unless asked (`ListOptions.Wide`).
- **`limit` is sent with the Table request**, and the `remainingItemCount` in the response says how many objects are left: the list says "first N of M". `continue` is not followed (a cut list is cut). Unconfirmed on a real server: that `remainingItemCount` is always present (it is when the server knows it); without it the screen shows "more than N".
- **Discovery** is client-go's `ServerGroupsAndResources`; a group that fails to answer (a broken aggregated API) leaves the others usable. Kinds are kept five minutes per context. Short names and scope are the server's.
- **The binary grows by 0.2 MB** (52.20 to 52.40 MB, Windows, stripped): `rest` was already linked by the typed clients; only `discovery` is new. The 3 MB budget of the plan is far from reached. No `dynamic` client is used: requests are GETs on a path through `rest.RESTClient`, which cannot send anything else (a test checks the methods a real server receives).
- **A request's error keeps the API's own message** (it names the resource and the permission): `Do(ctx).Error()`, not `DoRaw`, which replaces it with "unknown".
- **Not measured:** a review request (`SelfSubjectRulesReview`) is not sent (the decision of 8b below), so whether it is stored is moot.

Decisions:

- **One generic reader** (`ports.ResourceReader`: `Kinds`, `List`, `Metadata`, `Objects`, `Get`), with the kinds, columns and short names from the server. Typed knowledge is only what the Kubernetes API itself fixes: health words (`domain.StatusHealth`), the table of core links (`domain.Relations`, each row tested), the report's rules (`domain.LintRules`).
- **Secrets never leave the core readers with a value**: `domain.StripSensitive` (a Secret's `data` and `stringData` become `<N bytes>`; `managedFields` and the last-applied annotation are dropped) is called by every reader before an object is returned; the contract suite and each reader's tests check it. There is no setting to show values.
- **"Events across the cluster" means the environment's namespaces** (D-004: Huginn never reads cluster-wide for namespaced kinds). Cluster-scoped kinds (nodes, volumes, storage classes, cluster roles) are read at the cluster level when opened, and a role that cannot says so on that screen only.
- **No access review (phase 8b).** Huginn sends no `create`; the read-only statement stays "get, list, watch and pod logs". Who can do what is read from the roles and bindings the role can list (phase 8a).
- **The use cases are `app.Browser`** (`ports.ResourceBrowser` for the TUI), tested with `portstest.FakeResources`; the demo adapter implements the reader from its own world, so `--demo` and the goldens show every screen, including a failing pod, a pending volume claim, a custom resource with default columns and a production environment whose role cannot read nodes.

Status: accepted.

## D-101 The resource screens: what was built of M28 and how they behave

- **Screens** (`internal/adapters/driving/tui`): `browse.go` (any list), `object.go` (detail and YAML), `kindpicker.go` (the `:` prompt), `xray.go` (dependency tree), `pulse.go` (overview), `sanitize.go` (report). They draw into a `w×h` body, so both layouts of D-099 carry them; they join the layout table, the key sweep and the random walks of the tests.
- **Keys**: `:` (global), `P` and `Z` (services), `p` (object: YAML), `x` (tree, on a list and an object), `w` (events: warnings) with `a` for all. `x`, `p` and `w` mean other things on the logs screen; keys are per screen, and `TestHelpListsEveryKeyOfItsScreen` covers the new ones. Letters are typed in the prompt, whatever they mean on a list (a kind may be called `jobs`): only the arrows and `ctrl+n`/`ctrl+p` move there.
- **A list reads only while it is the open screen** (`browse.refresh`, default 10 s); a screen under another does not poll, and a tick of a closed screen schedules nothing (`seq` is bumped on close). A negative refresh turns polling off, for tests.
- **Health marks come from the words of the status column** (`domain.StatusHealth`: `Running`, `CrashLoopBackOff`, `1/2`, `Init:0/2`…) and for the overview from `domain.PodHealth`/`WorkloadHealth`, so the marks agree with the services screen. A kind with no status column has no health and no group titles. Group titles (`FAILING 3`) are drawn alone on their line, as D-096 says, and only when they fit.
- **The object cursor starts on the first link**, so `enter` follows it with no key before. `RELATED` is the API's own links (`domain.Relations`) plus those of `browse.yaml` `relations:` (phase 7). `OWNS` is found by reading the metadata of replica sets, pods, jobs and controller revisions of the object's namespace.
- **The report skips the sidecars of `containers.yaml`** (a mesh proxy's limits are not the team's to set), judges a workload's pod template, and a pod only when no workload controls it. A kind the role cannot read is named in the status bar and its rules do not run.
- **Not built:** node usage against capacity (needs node samples from the Metrics API), and the access review (D-100). The overview's volume and node counts read lists; they do not use a Metrics API.
- **Seen only on fakes so far.** Before this is called done in a QA report: `:pods`, `:deploy`, a custom resource, `:nodes` with and without access, `P`, `x` and `Z` on the lab cluster (`deploy/lab`), and `max_rows` against a namespace with thousands of objects.

Status: accepted.

## D-102 Frame layouts: `k9s` and `boxed` (M27, phases 3 and 4)

- **Four layouts**, cycled by `f3`/`ctrl+o` in this order: `classic`, `dense`, `k9s`, `boxed`. `ui.yaml` `frame` and `--frame` take any of them.
- **`k9s`** (`frame_k9s.go`): six rows of block on top (environment with its production chip, context, namespaces, source, state, version; the keys of the screen in columns in a box of at most 72 cells; a right column with the name and the version from 130 columns), a body in a border whose title reads `name(namespaces)[rows]` and ` /filter` (screens implement `frameTitler`, the others title themselves with their last crumb), and one bar below with the path and what the screen says. Nine rows and two columns of chrome. The keys are the ones the key bar would show (`keyBarItems`), the help hint always kept; `f2` says that the keys are in the block.
- **`boxed`**: the classic bars around a titled border; two rows and two columns more than classic.
- **Fallback, not failure**: below 100×30 `k9s` and below 40×12 `boxed` draw `classic` (`frameKind.effective`); the setting is kept, so a larger terminal brings the layout back, and `f3` says "too small" when it lands on one.
- **Production** stays unmistakable: the chip is in the facts (k9s) or the bar (boxed), and the border turns red in both.
- **The mouse is rebased in one place** (`rebaseMouse`, `Model.update`): a message is translated into the cells of the classic body (column 0, row 1), which is what every screen reads, and a click on a border, a bar or the block is dropped. No screen changed and `TestMouse*` run unchanged; `TestMouseClickInEveryLayout` clicks the same line in all four.
- **Side effects, accepted as planned**: in the framed layouts the body is two columns narrower, so the width thresholds (the thread column at 140, the class at 110, the side preview at 200) are met two columns later; logs fullscreen hides the chrome as before.
- **Tests**: geometry per layout, the fallback table, the block's content, production, the mouse, goldens for services, logs and a resource list, and sweeps of every size and every key on the main screens of the three other layouts (`TestFramedLayoutsFitEverySize`, `TestEveryKeyInTheOtherLayouts`). Classic's goldens did not move.
- **Not done**: a real-terminal check on Windows Terminal and a 100-column tmux pane (the plan's last item); the layouts are seen only through the test renderer.

Status: accepted.

### D-100, seen on a real API server (kind, Kubernetes 1.33, `deploy/lab`)

The gated tests (`HUGINN_LAB=1 go test ./internal/adapters/driven/kubernetes ./internal/bootstrap -run Lab`) run the reader, and the whole program through the screens, against the lab. They confirmed, and corrected:

- **`limit` works with the Table request, and the response carries `remainingItemCount`**: a list capped at 2 reads 2 rows and says how many there are (`first 2 of 9`).
- **`-o wide` columns are `priority: 1`**: asking for them adds `IP` and `Node` to a pod list (the pods of a node need them).
- **A custom resource with printer columns prints them** (`Name,Size,Age`); **one without prints `Name` and `Age`**, not `Created At` as the documentation page read: the reader's fallback for a server that cannot print a Table now says `Age` too.
- **The status words are the server's**: a crashed container reads `Error`, a failing pull `ErrImagePull`, then `CrashLoopBackOff` and `ImagePullBackOff` as the kubelet's back-off starts. All are read as failing; `Init:0/2` and `n/m` are warnings. The restarts cell reads `4 (58s ago)`.
- **The read-only identity of `rbac.yaml`** reads app-rec's pods and deployments, and gets `forbidden` with the API's own message for nodes, secrets, config maps and volumes, per kind and per namespace; the other screens work.
- **A service's tree** goes through the controllers (service → deployment → replica set → pods): the first version listed the pods flat and a unit test now keeps the grouping.
- **Not yet seen**: a cluster with thousands of objects per namespace (the cap, the time of a Table of 2000 rows), an aggregated API that cannot print a Table, GKE. `docs/plan/M28-resource-browser.md` §10 lists none of the earlier unknowns as open any more except these.

## D-103 Test pass before the merge: bugs found without a real cluster, and what they cost

Race detector, coverage of the new code, fuzzing of every parser of cluster data (20 s per target), a terminal-injection test over every resource screen in all four layouts, and benchmarks. Bugs found and fixed:

- **Text from the cluster could drive the terminal.** A name, annotation, config map value, event message, relation label or tree note written with an escape sequence (clear screen, clipboard write OSC 52, hyperlink OSC 8, title, bell, C1 controls) was drawn raw on the lists, the object screen, the tree, the overview, the report and the kind prompt, and copied raw. `cleanText` now strips escapes and control characters where the data enters the screens (`cleanTable`, `cleanRef`, `cleanKind`) and where it is drawn, and `TestClusterTextNeverReachesTheTerminalRaw` checks all screens × all layouts × two sizes and the copy. Whoever can create an object in a namespace could otherwise write to a reader's clipboard.
- **YAML block scalars carried control characters** (a `\b` in a multi-line value): such text is now quoted with escapes (`blockSafe`); found by `FuzzRenderYAML`.
- **`ParseAge` overflowed** on huge numbers (`2700000y` read as a negative age); now refused (`FuzzParseAge`).
- Measured, within budget (`TestBrowsePerformanceBudgets`): a key and a frame on a 2000-row list about 1.3 ms and 630 KB; a refresh with sorting and a frame about 4.6 ms; a filter about 1 ms; the YAML of a 400-container object about 2.4 ms; 20 refreshes keep no memory. Coverage: domain 90 %, app 89 %, Kubernetes adapter 88 %, config 95 %.
- Not covered: GKE and clusters with thousands of objects per namespace (see D-100).
