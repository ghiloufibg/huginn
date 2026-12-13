# Huginn

> Odin's raven of thought: it flies out to your pods and brings back what they are saying.

Huginn is a keyboard-driven, **read-only** terminal UI for reading the logs of application pods on Kubernetes (GKE), from inside your IDE's terminal. It feels like k9s and kl, but does one thing: help a developer debug from logs.

**Status: prototype, works against real clusters (GKE, kind, minikube), QA'd twice against real GKE with real Spring Boot workloads.** Everything Huginn knows about your applications comes from a [config folder](docs/CONFIG.md) you provide. Services screen (with a WHY column and a preview of the selected service) and logs screen (merged live logs of a repository's application containers, drawn with the layout of your config folder, time windows, follow/pause, pod scope, zoom, trace view, and a correlation search that follows one id across all the namespaces of an environment, also from a shell with `huginn trace`), CPU and memory usage per namespace and service (`u`), level and live text filters with highlight, field filters from zoom, select/copy/save with redaction,, read-only Kafka topic screens for the services that use Kafka (optional), and help on every screen (`?` / `F1`). Crash loops show as waiting and `P` reads the previous instance; `9` shows the first lines of each container (how it started), of the previous instance with `P`. A local lab ([`deploy/lab`](deploy/lab)) runs everything against a real cluster without GKE. See [`docs/plan/M0.md`](docs/plan/M0.md) and the design mockups linked from [`docs/DECISIONS.md`](docs/DECISIONS.md).

## Try it

Binaries for linux, macOS and Windows are attached to each [GitHub release](https://github.com/ghiloufibg/huginn/releases). To build from source, Go 1.26+ is required:

```sh
make build            # or: CGO_ENABLED=0 go build -o bin/huginn ./cmd/huginn
./bin/huginn --demo   # synthetic cluster and the embedded examples/config folder;
                      # no credentials needed; q quits. A live rollout of
                      # payment-service plays ~90 s after start
./bin/huginn prd --demo
./bin/huginn --help
```

## Connecting to GKE

Huginn reads your kubeconfig (`KUBECONFIG`, else `~/.kube/config`) and never logs in by itself:

1. Install `gcloud` and the `gke-gcloud-auth-plugin`, then `gcloud auth login`.
2. `gcloud container clusters get-credentials <cluster> --region <region> --project <project>` creates the kube context.
3. Put that context and your namespaces in `environments.yaml` of your config folder (or `namespace_from: sops:<file>#<key>` to read the namespace from a sops-encrypted dotenv file, with the `sops` command installed — the encrypted file itself must sit **outside** the config folder, e.g. `sops:../namespace.env.enc#KEY`, since the config loader rejects any file in the folder that isn't one it recognizes).
4. `huginn --config <folder> <env>`.

It only gets, lists and watches pods, workloads and events, and reads pod logs, in the configured namespaces (never cluster-wide): namespaced read access (`pods`, `pods/log`, `events`, and `deployments`/`statefulsets`/`daemonsets`/`cronjobs` in `apps`/`batch`) is enough, and a workload kind you cannot read is skipped. `HTTPS_PROXY`/`NO_PROXY` and `SSL_CERT_FILE` work as for `kubectl`.

**IAM and RBAC are a union, not an intersection.** Don't grant the
read-only identity a project-level role like `roles/container.viewer`
alongside a namespaced `Role`/`RoleBinding` meant to restrict it — the
broader IAM role alone grants read access to every cluster and namespace
in the project regardless of what RBAC says, silently defeating the
namespace scoping. Grant only the namespaced `Role`/`RoleBinding`; IAM is
still needed to authenticate the principal and fetch cluster credentials,
but nothing above that.

When something is wrong the services screen says what: `not logged in` (log in again: `gcloud auth login`; the auth plugin's own messages go to the log, never over the screen), `forbidden` for one namespace (the others keep working), `configuration error` for an unknown context (not retried: fix `environments.yaml`), `secrets unavailable` when sops cannot decrypt.

**First run on GKE, checklist:** the services screen lists your repositories with their states; open a repository's logs; press `P` on a service that restarted; switch environment with `ctrl+e`; an environment with `namespace_from` opens.

## Usage

```
huginn [env] [flags]

  huginn --config ~/work/acme-huginn     default environment of the folder
  huginn prd             or: huginn -e prd / huginn --env prd
  huginn --repo payment-service --since 1h
  huginn --repo payment-service --from "2026-11-01 14:30" --to "2026-11-01 14:35"
  huginn --demo          synthetic cluster + the embedded example folder

Flags
  -e, --env string        environment: a name of environments.yaml
      --repo string       open this repository's logs directly
      --since string      initial window: a duration (15m, 1h, 2d), tail or head (tail:N, head:N)
      --from string       start of an absolute range: "2026-11-01 14:30", 14:30, now-90m, or an RFC 3339 time (local time unless it has a zone)
      --to string         end of the range, exclusive; without it the range runs to now and follows
      --containers string containers the logs open on: app or all
      --config string     config folder (default: $HUGINN_CONFIG, else <user config dir>/huginn)
      --demo              synthetic cluster
      --theme string      auto (from the terminal background), light, dark, accessible, classic, none
      --log-level string  write a diagnostic log (debug, info, warn, error)
      --version
```

Exit codes: `0` success, `1` runtime error or a bad argument (an unknown environment, an invalid flag value), `2` config folder missing or invalid (every problem is printed with its `file:line:column`), or no interactive terminal, `3` a `huginn trace` that read only part of its containers (see the correlation search below).

Kafka from a shell (with a `kafka/` folder; no TUI, no Kubernetes needed, read only like the screens):

```
huginn kafka check <repo> [-e env]                 profile that applies, each topic's partitions or why it cannot be read
huginn kafka read <repo> <topic> [-e env]          last records of each partition (kafka.tail_records)
      --tail N | --since 1h                        how far back
      --from T [--to T]                            a range of absolute times, printed page after page in full
      -f, --follow                                 then new records until ctrl+c
      --committed                                  committed records only
      --raw                                        values only, one per line (for jq)
      --no-decode                                  records of Schema Registry serializers as bytes, not decoded
```

`check` exits with `1` when a topic cannot be read, so it can run in a script. `read` prints `time  partition  #offset  key=…  value` per record; notices (`brokers unreachable, retrying…`) go to standard error.

One correlation id across the namespaces of an environment, from a shell (the aggregated view of `ctrl+g`, without the TUI):

```
huginn trace <id> [-e env]                         the lines of the id in time order: time, namespace/service, pod, level, message
      --since 1h | --from T [--to T]               how far back (default: correlation.default_window)
      --namespace NS                               only this namespace of the environment (repeatable)
      --containers app|all                         application containers, or sidecars too
      --yes                                        confirm a production environment or more than correlation.confirm_above_containers containers
      --raw                                        the lines as received, one per line (for jq)
```

It reads the logs of the environment's containers and filters here (nothing is searched on the cluster). Without `--yes` a search in a `production: true` environment is refused, as the TUI asks first. Notices (a container cut, a namespace or a container that cannot be read, lines that mention the id without a mapped `trace_id`) go to standard error; no line found exits with `1`. **A container that cannot be read does not stop the search**: the others are read and their lines printed, each failure is named on standard error with its reason, the last notice counts them (`partial result: 9 of 41 containers not read (…)`), and the exit code is `3`, also when nothing was found (the id may be in a container that could not be read). A script that needs the whole answer tests for `0`.

Environment variables: `HUGINN_ENV`, `HUGINN_CONFIG`, `HUGINN_THEME`, `NO_COLOR` (forces the `none` theme), `HUGINN_DEBUG=1` (diagnostic log in the user cache directory, never on screen), `HUGINN_CPUPROFILE=<file>` (CPU profile of the session for `go tool pprof`).

## Services screen

A service whose status changes is highlighted for a few seconds. The `AGE` column is when the workload object was created; the preview's **DEPLOYED** section is when it was last deployed. The time is the controller's own record of the last completed rollout (a new image, a changed variable, a restart or a rollback; not scaling, nor a pod restarted after a crash), `rolling out since …` while one runs, and `pods since …` for StatefulSets, DaemonSets and bare pods, which keep no such record: that date is the age of the newest pods, so it reads later than the deployment if all of them were replaced since (an eviction, a node upgrade). It needs no permission beyond the ones Huginn already uses. One row per repository; the **WHY** column says why a service is unhealthy (last exit, OOM limit, image that cannot be pulled, scheduler message, rollout progress). The space the rows leave free shows a **preview** of the selected service — workloads, **when each was last deployed** (date and hour in your time zone, and how long ago), **which commit runs** (with a `releases.yaml`: the GitLab deployment whose promote job printed the running image's digest, its subject, who deployed it, and how many trunk commits are not deployed yet; see [CONFIG §11](docs/CONFIG.md#11-releasesyaml)), pods, recent warnings of its worst pod (events read only when the cursor rests on a service), hidden sidecars — on the right from 200 columns, below the rows when 8 lines are free. Sorted by status, rows are grouped (FAILING, DEGRADED/PENDING, ROLLING, HEALTHY) when the titles fit.

Pods that no known workload owns are listed too, grouped by owner: a bare pod shows as `debug-shell (Pod)`, a Job made by hand as `migrate (Job)`, pods of an unknown controller with its kind (`services.yaml`: `standalone_pods`). Workloads that are not your services (an ops proxy, a tunnel) are left out of every screen, with all their pods, by `services.yaml` `hide_workloads`.

## Resource browser (`:`)

`:` asks for a kind and opens its list: `pods`, `deploy`, `svc`, `ing`, `cm`, `pvc`, `node`, `events`, a custom resource (`tab` completes; the kinds are the cluster's own). From a list, `enter` opens an object: its facts, the links to other objects (owner, node, volumes, config maps, the pods a service selects; `enter` follows one), what it owns, its conditions and the events about it, and `p` shows its YAML (a Secret never shows a value). `x` draws the dependency tree (ingress, service, deployment, replica set, pods, node). `P` on the services screen is an overview of the environment, `Z` a report of settings that are probably mistakes (no memory limit, a `latest` tag, a service with no ready endpoint, a pending volume claim). Everything is read only, namespaced like the rest of Huginn, and a kind your role cannot read says so on its own screen. See [docs/CONFIG.md](docs/CONFIG.md#the-resource-browser--and-browseyaml) for `browse.yaml` and the rules of the report, and `huginn --demo` to try it without a cluster.

## Resource usage screen

`u` on the services screen shows CPU and memory per namespace and per service, read from the Metrics API (metrics-server). `enter` opens a service on its pods and a pod on its containers, `L` opens the logs, `p` a detail panel, `v` switches between bars with the state of each service and the table of numbers, `A` counts all containers or the application ones, `s` sorts and `/` filters. Usage is an average over about a minute; a share of a limit reads `—` when a container has no limit; a `PEAK POD` column keeps one hot pod from hiding in an average. It needs `get, list` on `pods.metrics.k8s.io` and reads it only while the screen is open: see [docs/CONFIG.md](docs/CONFIG.md#the-usage-screen-u).

## Keys (services screen)

`?` on any screen lists all its keys, those of its pop-ups included; every action and its default keys, for remapping in `ui.yaml`, are in [docs/CONFIG.md](docs/CONFIG.md#keymap-actions).

| Key | Action |
|---|---|
| `j` `k` `↑` `↓` `pgup` `pgdn` `g` `G`, mouse wheel | move (`ctrl+b` / `ctrl+d` also page up / down, `home` / `end` also top / bottom) |
| `enter` | open the repository |
| `u` | resource usage (CPU and memory) per namespace and service, from the Metrics API (see Resource usage screen) |
| `:` | open any kind: pods, deploy, svc, ing, cm, pvc, node, events, a custom resource (see Resource browser) |
| `P` / `Z` | overview of the environment / report of probable mistakes (see Resource browser) |
| `M` | Kafka topics of the repository, read only (repositories marked `K`; only with a `kafka/` folder) |
| `J` | journal of the service: the calls it received (see the logs keys below) |
| `/` or `ctrl+f` | filter by name (enter keeps, esc clears) |
| `s` | sort: status, name, restarts, age |
| `p` | preview of the selected service on/off |
| `r` | resync the watches |
| `ctrl+e` | switch environment |
| `esc` | back |
| `q` `ctrl+c` | quit |

## Logs screen

**Range** (`b`, `--from` / `--to`): the lines between two dates and times, like the time picker of an observability tool. `b` (or the last row of `T`) opens a popup with two fields, **From** and **To**, filled with the window you were on so you edit rather than type from scratch. Each field takes `2026-11-01 14:30` (also with seconds, or a date alone), `14:30` (the latest such time, today or yesterday), `now`, `now-90m` / `now-2h` / `now-1d`, or an RFC 3339 time such as `2026-11-01T14:30:00Z`. Times are read in your machine's time zone (Go takes it from `TZ`, else the operating system) unless they carry their own; the popup shows what the fields resolve to, with the zone, and says why a value is refused. `To` is exclusive; leave it empty for a range that runs to now and **follows**. A range with an end is read once and does not follow (`f` goes back to the default window, following). It opens on its first line.

A range with more lines than the buffer (`logs.buffer_lines`) can keep in memory is read in **pages**: the first page is the oldest lines, the status bar says `page 1 · more after 14:32:10`, `]` loads the next page and `[` the previous one. Pages follow each other exactly: no line is lost and none is shown twice, even when several lines share the same instant. Only one page is in memory, and the read from the node stops once the page is full. (How much a page far into a very long log costs on a real cluster has not been measured yet.) This is not a log store: pods that no longer exist and logs the node rotated away are not available, and the view says so when a range comes back empty.

**Head** (`9`, `--since head`): the first `windows.head_lines` lines (500) of each container, merged by time, read from the start of what the node keeps; the view opens on the first line and does not follow (`f` goes back to the default window, following). Nodes rotate container logs, so for a chatty container the start may be gone: the status bar then says `first line at 14:02, the container started at 09:10 (older lines rotated away on the node)`. With `P`, the head of the previous instance shows how the crashed instance started. A pod started during the session loads its own head.

The pod strip shows each pod's state: a container that is not running says `waiting: CrashLoopBackOff` (its logs come back when it restarts), an init container that keeps failing says `waiting: init migrate …` and its output is shown, and pods read `terminating` or `completed` when so. When a pod runs several application containers, the pod column names the container (`9d5px/worker`). Lines recovered after a network outage are placed by time; lines are ordered by when the cluster received them, and a line dated another day shows its date. The status bar shows the stream at a glance: `LIVE 42/s` (live lines per second; `PAUSED +n`, `NO PODS`, `REMOVED` when the repository is gone, `NOT LOADED` after an error, `HEAD` for a head), then the errors and warnings of the current view (`>` / `<` jump to them), the window, pod scope and filters, and `muted N` when loggers muted in the config folder hid lines (`M` shows them, `?` counts them per pattern). When a view is empty it says why and which key helps; after a read error, `r` reloads the logs.

## Keys (logs screen)

| Key | Action |
|---|---|
| `j` `k` `pgup` `pgdn` `g` `G`, mouse wheel | move (`G` returns to the live tail; `ctrl+b` / `ctrl+d` also page up / down, `home` / `end` also top / bottom) |
| `>` `<` | next / previous ERROR |
| `V` / `m` | select lines: `V` starts a range at the cursor (move to extend, `V` again to end it), `m` marks single lines. The gutter shows `▌` for the range and `*` for marks; `esc` clears the selection |
| `y` (also `ctrl+y`) / `Y` | copy the selected lines, or the cursor line, **as shown** (uncolored, never cut, with whole stack traces) or **raw** (the line as received, e.g. the JSON). Only displayed lines are copied. Also in zoom. See `clipboard` in `ui.yaml` |
| `ctrl+s` | save the selected lines, or every displayed line, to a file (`save.dir` in `ui.yaml`), in the form of the last copy; `redact` patterns hide secrets in copies and saves |
| mouse | click moves the cursor, `shift`+click selects from the cursor, drag selects lines, wheel scrolls; `mouse: false` in `ui.yaml` leaves the mouse to the terminal |
| `v` | trace view: every line of the service with the same `trace_id`, on all pods, ordered by their own time, with the time since the first one. Filters, levels and pod scope are set aside and come back with `esc`. Also from zoom |
| `ctrl+g` | every line with this line's `trace_id` (or with the id in a field of `correlation.id_fields`, each line once; see [docs/CONFIG.md](docs/CONFIG.md#correlation-id-fields)) in every namespace of the environment, in time order (reads the logs of every container; asks first in production, or above `correlation.confirm_above_containers`). In zoom too. There `o` cycles oldest first, newest first and grouped by service, the strip above names the services in the order the request went through them, and `y` copies each line with its `namespace/service`. |
| `ctrl+x` | the same for an id you type or paste, from any screen. Pasting an id on a screen without an open prompt (services, usage, zoom…) opens this prompt with it: paste, then `enter`. |
| `enter` | zoom on the entry (`J`/`K` next/previous, `p` raw JSON, `enter` hidden fields, `tab`/`shift+tab` select a field, then `=` keep or `!` hide the lines whose field has exactly this value) |
| `O` | open/close, under the line, the JSON or SQL found in its message (or in the body of its exchange, for a line an `exchanges` rule recognized: a Logbook body is a field), pretty printed and colored (a request body, an event, a query an ORM logged; also JSON escaped in a string). The key bar shows `O json` or `O sql` when the line has one. The zoom always shows them |
| `h` | request tree of the line's request, **in this service only** (the cross-service view is `ctrl+g`): the request it received, the calls it made for it, their status and duration as a waterfall, and its warnings and errors in time order. `enter` on a call shows its request and its reply, when and on which pod each was logged, and their bodies (JSON pretty printed); on a line, zooms on it. Needs `trace_id` and the format's `exchanges` ([docs/CONFIG.md](docs/CONFIG.md#exchanges-the-request-tree)). In zoom too |
| `J` | journal of the service (on the services list or its logs): the calls it received, one row each with the verb and the status as badges (`e` failures, `w` 4xx and up, `/` filter, `s` sort, `o` newest first); `E` groups them by endpoint (calls, 2xx to 5xx, p50, p95, last failure); `c` keeps only the calls (reloads: a long window fits the buffer, and a call's lines are read from the cluster when you open it); `enter` opens a call with every line of its `trace_id` in order and its audit fields, `y` copies it, `Y` its raw lines, `ctrl+s` saves it, `ctrl+g` follows its trace through every service. Needs an `exchanges` rule in the format ([docs/CONFIG.md](docs/CONFIG.md#the-journal)) |
| `f` | follow on/off |
| `space` | pause / resume (the screen keeps its lines; new ones wait, up to the buffer size, and the lines dropped beyond are counted) |
| `P` | previous instance of the restarted containers (why it crashed, OOM, exit); again for the current logs |
| `t` / `T` / `1`…`7` / `0` / `9` | next window / window picker / 15m 30m 40m 45m 1h 1d 2d / tail / head (AZERTY: `&é"'(-è` / `à` / `ç`) |
| `b` | from/to range: a popup to type two dates and times (`tab` switches field, `enter` loads) |
| `]` / `[` | next / previous page of a range larger than the buffer |
| `tab` / `S` | cycle pod scope / choose pods and containers (the two lists combine: one container of every pod, or one pod's container) |
| `A` | all containers (sidecars and init) or application containers only (default: `default_mode` of `containers.yaml`) |
| `M` | show or hide the lines of the loggers muted in `formats/` (`mute`; reloads the logs) |
| `c` | hide the next column (time, level, thread, class); after the last one, show them again |
| `ctrl+t` | time format: local, UTC, relative (never hides the time) |
| `R` | reset the display (columns, pod id, time format, pan, wrap); filters, window and pods are kept |
| `o` `I` `W` | order, pod id (short, full, hidden), wrap |
| `C` | columns picker: `t` time, `f` time format, `p` pod, `l` level, `h` thread, `c` class, `z` message only, `r` reset |
| `z` | focus layout: hide pod, thread and class (again to restore) |
| `←` `→` `H` `L` | pan when not wrapped |
| `F` | fullscreen |
| `/` or `ctrl+f` | filter as you type (in the prompt: `ctrl+r` regex, `ctrl+x` filter/highlight, `!` prefix inverts, `ctrl+a` stacks another filter, `enter` keeps, `esc` cancels). Pasting on the logs opens the prompt on the pasted text, so a pasted trace or correlation id filters at once; `esc` gives back the previous filter |
| `x` | filter (hide non-matching) or highlight (keep all) |
| `n` `N` | next / previous match |
| `X` | context lines around matches: 0, 1, 3, 5 |
| `l` / `e` `w` `a` | level picker / errors only, warn+error, all levels |
| `?` `F1` | help for this screen (searchable with `/`) |
| `F2` `ctrl+k` | key bar at the bottom: compact, full, hidden |
| `esc` | exit fullscreen, clear the last filter, then back |

Every key can be remapped with `ui.keymap` in the configuration.

## Service journal

`J` on a service (the services list or its logs) opens its **journal**: the calls the service received, one row each, with the verb and the status as badges (reads quiet, writes in the accent colour, `DELETE` apart; 2xx green to 5xx red, `none` for a request never answered), the caller and the duration; under the `none` and `accessible` themes the badges are brackets (`[POST  ]`, `[502 ]`). It reads the lines the logs screen already holds, so the window, the pods and the follow are the logs screen's.

`enter` opens a call: every line of its `trace_id` in this service in order, and what the request did (its SQL by verb and table, the calls it made, its errors, the audit fields of the format), as an audit trail; `y` copies it as text, `Y` its raw lines, `ctrl+s` saves it, `ctrl+g` follows its trace through every service. `E` groups the calls by endpoint (calls, 2xx to 5xx, p50, p95, last failure); `c` keeps only the calls, so a long window fits the buffer, and reads a call's lines from the cluster when you open it. Nothing is guessed: no line is given to a call by time, a trace received twice is marked `⇄`, and lines found by thread (opt-in) are marked `≈` and drawn dim. It needs an `exchanges` rule in the format: [docs/CONFIG.md](docs/CONFIG.md#the-journal).

## Kafka screens

Optional: only when the config folder has a `kafka/` folder ([`docs/CONFIG.md`](docs/CONFIG.md#10-kafkanameyaml)). Repositories a Kafka profile applies to are marked `K` on the services screen; `M` lists their topics, grouped as consumed, produced and others, with their partition count or why they cannot be read. `enter` shows the records of a topic, oldest first, merged across partitions by timestamp: time (with the date when the window reaches another day), partition (one colour each), offset, key and a one-line value (compact JSON, text, `binary N B`, `tombstone`; records written by Schema Registry serializers read `avro 7 · {…}` or `json 9 · {…}` when the profile names its `schema_registry`, [`docs/CONFIG.md`](docs/CONFIG.md#schema-registry), else `schema <id>`). `b` reads a range of timestamps here too (`--from` / `--to` with `huginn kafka read`): each partition is read from the first record at or after the start to the first at or after the end, a page of at most `kafka.max_records` records at a time (`]` / `[`; records of a page are in time order, a page takes the same number of records of every partition). Timestamps are set by producers and can be out of order, so the brokers' lookup is approximate at the edges and records outside the range by their own timestamp are left out. While following, the status bar shows the live rate (`LIVE 12/s`) and, when the cursor is not on the newest record, how many newer records are off screen. `enter` on a record shows it in full: headers, timestamp type, the value indented (JSON keys coloured) or as a hex dump.

To check a profile without the TUI or a Kubernetes cluster, use `huginn kafka check <repo>` (see Usage).

**Read only, always**: Huginn never joins a consumer group, never commits an offset, never produces: the services reading a topic are not affected (docs/DECISIONS.md D-057). It reads only when asked: the last records of each partition when a topic opens (`kafka.tail_records`), a window, or live records with `f`. Every request to the brokers goes through a guard that refuses anything but reads. With `--demo`, records are generated.

| Key | Action |
|---|---|
| `0` / `1`…`7` | last records of each partition / records since 15m … 2d |
| `f` | follow live records on/off |
| `space` | pause / resume: while paused, the brokers are not read at all |
| `i` | isolation: every record, or committed records only |
| `D` | records written by Schema Registry serializers: decoded (Avro, JSON Schema) or as their bytes, when the profile has `schema_registry` |
| `/` | filter: `key=…`, `partition=N`, `header.<name>=…`, or text in the key, value or headers |
| `enter` | the topic's records / the record in full (`J`/`K` next/previous record) |
| `o` | newest or oldest first |
| `y` | copy the record's value (like log copies: `ui.yaml clipboard`, `redact`, `copy.max_bytes`; text and JSON as received, a hex dump for binary data) |
| `r` | reconnect / read again |

## Configuration: your config folder

Huginn holds no knowledge of any application. You give it a **config folder** with fixed file names:

```
acme-huginn/
├── huginn.yaml           default environment, time windows
├── environments.yaml     kube contexts and namespaces
├── services.yaml         how workloads map to repositories
├── containers.yaml       sidecars to hide              (optional)
├── ui.yaml               theme, keymap, key bar         (optional)
├── formats/<name>.yaml   how to read log lines: JSON fields, a regex for text, chosen per container
├── layouts/<name>.yaml   how to draw log lines: columns as templates such as "[{thread|last:15|right:15}]"
└── kafka/<name>.yaml     where a service's Kafka settings are and which topics to show (optional)
```

It is read from `--config`, `$HUGINN_CONFIG` or `<user config dir>/huginn/` (`~/.config/huginn` on Linux, `~/Library/Application Support/huginn` on macOS, `%AppData%\huginn` on Windows), and checked before the UI opens. If anything is wrong, every problem is listed with its position and Huginn exits.

- **Reference**: [`docs/CONFIG.md`](docs/CONFIG.md) covers every file and key, the template language, the errors and a 15-minute walkthrough.
- **Examples**, tested in CI:
  - [`examples/config/`](examples/config): Spring Boot + logstash JSON; also the `--demo` folder.
  - [`examples/config-node/`](examples/config-node): Node.js pino.
  - [`examples/config-nginx/`](examples/config-nginx): nginx access lines read with a regex, next to JSON logs.
  - [`examples/config-kafka/`](examples/config-kafka): Kafka profiles reading a repository's dotenv overlays, sops and truststore.
- **Editor completion**: JSON schemas, one per file, in [`docs/schema/`](docs/schema).

## Development

```sh
make test    # go test ./...
make lint    # golangci-lint run (v2, built with Go 1.26)
make cross   # CGO-free builds for linux/darwin/windows x amd64/arm64
make schema  # regenerate docs/schema/*.json after changing internal/config structs
make bench   # benchmarks of the hot frames and the payload search (compare runs with benchstat)
make fuzz    # fuzz the filters, the payload finder and the decoders
```

Releases: [`docs/RELEASING.md`](docs/RELEASING.md).

Read [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) before changing code: Huginn uses a hexagonal architecture whose rules are enforced by a test.
