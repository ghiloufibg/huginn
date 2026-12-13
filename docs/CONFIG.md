# Writing a config folder

Huginn knows nothing about your applications. Everything specific to them comes from a **config folder** that you write:
- where your environments live;
- how a workload maps to a repository;
- which containers are sidecars;
- how a log line is read;
- how a log line is drawn;
- where the Kafka settings of a service are, optionally;
- where the deployments of your services are recorded (GitLab), optionally.

This page is the complete reference for that folder.

- [1. Starting Huginn with a folder](#1-starting-huginn-with-a-folder)
- [2. The folder](#2-the-folder)
- [3. `huginn.yaml`](#3-huginnyaml)
- [4. `environments.yaml`](#4-environmentsyaml)
- [5. `services.yaml`](#5-servicesyaml)
- [6. `containers.yaml`](#6-containersyaml)
- [7. `ui.yaml`](#7-uiyaml)
- [8. `formats/<name>.yaml`](#8-formatsnameyaml): reading lines
- [9. `layouts/<name>.yaml`](#9-layoutsnameyaml): drawing lines
- [10. `kafka/<name>.yaml`](#10-kafkanameyaml): Kafka topics, read only
- [11. `releases.yaml`](#11-releasesyaml): which commit runs, read only
- [12. Errors](#12-errors)
- [13. Your folder in 15 minutes](#13-your-folder-in-15-minutes)

Complete, tested examples:

| Folder | Case |
|---|---|
| [`examples/config/`](../examples/config) | Spring Boot 3, JSON logs from the logstash encoder, Kubernetes metadata added by the log agent. Also the folder used by `--demo`. |
| [`examples/config-node/`](../examples/config-node) | Node.js with pino: numeric levels, epoch milliseconds, a column taken from any JSON path |
| [`examples/config-nginx/`](../examples/config-nginx) | nginx access lines read with a regular expression, next to JSON application logs: two formats chosen per container |
| [`examples/config-kafka/`](../examples/config-kafka) | Kafka profiles: settings read from a repository's dotenv overlays (one encrypted with sops), and a local cluster written by hand |

**Editor completion**: each example file starts with a `# yaml-language-server: $schema=…` line pointing to the JSON schemas in [`docs/schema/`](schema). Editors that support it (VS Code with the YAML extension, JetBrains IDEs) then complete keys and show their documentation. Keep that line when you copy a file, adjusting the relative path.

## 1. Starting Huginn with a folder

```
huginn --config ~/work/acme-huginn rec     # explicit folder
HUGINN_CONFIG=~/work/acme-huginn huginn    # environment variable
huginn                                     # <user config dir>/huginn/
huginn --demo                              # synthetic cluster + the embedded examples/config
```

| Order | Source |
|---|---|
| 1 | `--config <folder>` |
| 2 | `HUGINN_CONFIG` |
| 3 | `<user config dir>/huginn/`. On Linux this is `~/.config/huginn/`; on macOS `~/Library/Application Support/huginn/`; on Windows `%AppData%\huginn\`. |

`~` is expanded. `--demo` uses the embedded example folder unless `--config` is also given.

Huginn reads and checks the whole folder **before** the terminal UI opens:
- if the folder is missing, Huginn prints the expected structure;
- if the folder is invalid, it prints **every** problem with its file, line and column (see [Errors](#12-errors)).

In both cases it exits with code 2. It never starts with a partly understood folder.

## 2. The folder

```
acme-huginn/
├── huginn.yaml           required   default environment, time windows, limits
├── environments.yaml     required   kube contexts and namespaces
├── services.yaml         required   how workloads map to repositories
├── containers.yaml       optional   sidecars to hide
├── ui.yaml               optional   theme, keymap, key bar, columns
├── releases.yaml         optional   which commit runs: GitLab deployments, read only
├── browse.yaml           optional   the `:` resource browser: hidden kinds, redaction, report rules
├── .env                  optional   the GitLab token of releases.yaml (keep it out of git)
├── formats/              required   at least one .yaml file, one format per file
│   └── <name>.yaml
├── layouts/              required   at least one .yaml file, one layout per file
│   └── <name>.yaml
└── kafka/                optional   Kafka profiles, one per file
    └── <name>.yaml
```

Rules common to every file:
- **The names are fixed.** Any other file or folder is an error with a suggestion ("did you mean environments.yaml?"), so a typo never goes unnoticed. Hidden files (`.git`, `.gitignore`) and Markdown files (`README.md`) are ignored, so the folder can live in its own git repository with its own notes.
- **Every file starts with `version: 1`.** This is the version of the structure described here. A future Huginn that changes the structure will recognise and report older files instead of misreading them.
- **Formats, layouts and Kafka profiles are named after their file**: `formats/spring-json.yaml` is the format `spring-json`. Names use lower-case letters, digits, `.`, `_` and `-`. Both `.yaml` and `.yml` work.
- **Decoding is strict**: unknown keys, wrong types and unknown values are errors.
- **Optional keys may be left out.** The defaults below are neutral technical values. Huginn has no default environment, format, layout, label or sidecar.

Types used below:

| Type | Written as |
|---|---|
| string | `rec`, `"15:04:05.000"` (quote values containing `:`, `{`, `#`, `*` or starting with `@`) |
| list | `[a, b]` or one `- item` per line |
| paths | a string or a list of strings: `message` or `[message, msg]` |
| duration | `15m`, `1h`, `2d` (minutes `m`, hours `h`, days `d`) |
| glob | `*` any text, `?` one character, `[abc]` one of: `payment-*`, `nginx*`, `5*` |

## 3. `huginn.yaml`

General settings.

```yaml
version: 1
default_env: rec
repos_root: ~/work/repos
windows:
  presets: [15m, 30m, 40m, 45m, 1h, 1d, 2d]
  tail_lines: 500
  head_lines: 500
  default: 15m
logs:
  buffer_lines: 50000
correlation:
  default_window: 1h
  max_parallel: 16
  max_lines_per_container: 200000
  confirm_above_containers: 20
  id_fields: [correlationId, X-Correlation-ID]
demo:
  seed: 42
  rate: 1
```

| Key | Type | Req. | Default | Meaning |
|---|---|---|---|---|
| `version` | int | yes | | Must be `1`. |
| `default_env` | string | yes | | Environment opened by `huginn` without argument. It must be a key of `environments.yaml`. `HUGINN_ENV`, `-e` and the positional argument override it. |
| `repos_root` | string | | | Folder containing your clones, one folder per repository named like it. Needed by the `manifests` rule of `services.yaml`, by `{repo_dir}` in `kafka/` and by `releases.yaml` (each clone's remote names its GitLab project). |
| `windows.presets` | list of durations | | `15m 30m 40m 45m 1h 1d 2d` | Windows of keys `1`…`7`, in order; at most 7. Tail (key `0`) and head (key `9`) are always there and are not presets. |
| `windows.tail_lines` | int | | `500` | Lines loaded by the tail window (key `0`). |
| `windows.head_lines` | int | | `500` | Lines loaded **per container** by the head window (key `9`): the first lines the node still keeps. At most `logs.buffer_lines`. |
| `windows.default` | duration, `tail` or `head` | | `15m` | Window used when a logs screen opens. `--since` overrides it. `tail:N` and `head:N` set the size. |
| `logs.buffer_lines` | int | | `50000` | Lines kept in memory per logs screen; older ones are dropped. At least 1000. |
| `correlation.default_window` | duration | | `1h` | History read of every container by the correlation search (`ctrl+g`, `ctrl+x`). |
| `correlation.max_parallel` | int | | `16` | Most containers read at once, 1 to 32. Each is one log request to the API server. The search starts with 4 and adds more while they make it faster; it stops adding at the first step that does not pay (the API server, kubelets or network are the limit). Lower it to spare a busy cluster. |
| `correlation.max_lines_per_container` | int | | `200000` | Most lines read of one container; the search says when one was cut. At least 1000. |
| `correlation.confirm_above_containers` | int | | `20` | A search reading more containers than this asks for confirmation; one in a `production: true` environment always does. |
| `correlation.id_fields` | list of strings | | | Fields that also carry the searched id, besides `fields.trace_id` of the formats. See [Correlation id fields](#correlation-id-fields). Empty: `trace_id` only. |
| `correlation.id_pattern` | regex | | a UUID | Shape of an id in `id_fields`: `[A-Fa-f0-9]{8}-(?:[A-Fa-f0-9]{4}-){3}[A-Fa-f0-9]{12}`, the UUID pattern of grok. |
| `demo.seed` | int | | `42` | `--demo` only: the same seed gives the same synthetic cluster. |
| `demo.rate` | number | | `1` | `--demo` only: live lines per second per pod. |
| `kafka.*` | | | | Limits of the Kafka screen, see [Kafka limits](#limits-huginnyaml-kafka). |

### Correlation id fields

The correlation search (`ctrl+g`, `ctrl+x`, `huginn trace`) keeps the lines whose `trace_id` is the id. A trace id and a correlation id are often equal, but not always: a retry, a Kafka consumer or a caller that sends its own `X-Correlation-ID` keeps the correlation id under a new trace. `id_fields` names the fields that carry it, so the search finds those lines too:

```yaml
correlation:
  id_fields: [correlationId, correlation-id, X-Correlation-ID, X-Request-ID]
```

- A name is found in the **text of the line**, whatever its format: a JSON key (`"correlationId":"…"`, also escaped inside a JSON string), a `key=value` pair (`correlation-id=…`, as MDC text writes it) or a header (`X-Correlation-ID: …`). Names match whole and ignoring case: `correlation-id` does not match `x-correlation-id`.
- The value must have the shape of `id_pattern`, a UUID by default. Set another regular expression for ids of another shape, such as `'[0-9a-f]{32}'`.
- **A line is kept once**, whether its `trace_id`, one of these fields, or both carry the id.
- On a line without `trace_id`, `ctrl+g` searches the id of the first of these fields.
- `huginn trace --id-field NAME` (repeatable) adds names for one run; `--id-pattern` replaces the pattern.
- No name is built in: they depend on your applications.

**The correlation search from a shell.** `huginn trace <id> [-e env]` prints the lines of one correlation id across the namespaces of an environment, in time order (the aggregated view of `ctrl+g`, without the TUI). It uses the `correlation:` section above and the `trace_id` field of each format (`fields.trace_id`). Flags: `--since` or `--from`/`--to` (default `correlation.default_window`), `--namespace` (repeatable), `--containers app|all`, `--raw` (lines as received, for `jq`), and `--yes`, needed for a `production: true` environment or more than `correlation.confirm_above_containers` containers. Notices go to standard error; no line found exits with `1`. A container that cannot be read does not stop the search: the others are read, each failure is named on standard error, and the exit code is `3` (partial result). See the README.

## 4. `environments.yaml`

Where each environment lives. The environment picker (`ctrl+e`) lists them **in file order**.

```yaml
version: 1
environments:
  rec:
    context: gke_acme_europe-west1_main
    namespaces: [app-rec]
  prd:
    context: gke_acme_europe-west1_main
    namespace_from: sops:~/work/infra/overlays/prd/config.env#K8S_NAMESPACE
    production: true
    gitlab: {environment: prd, job: promote-prd}   # only with releases.yaml
```

| Key | Type | Req. | Default | Meaning |
|---|---|---|---|---|
| `version` | int | yes | | Must be `1`. |
| `environments` | map | yes | | At least one environment. Names use lower-case letters, digits and `-`, 32 characters at most. |
| `environments.<env>.context` | string | | current context | kubeconfig context. It must already exist, for example after `gcloud container clusters get-credentials`. Huginn never logs in for you. |
| `environments.<env>.namespaces` | list | one of the two | | Namespaces holding the environment's workloads. |
| `environments.<env>.namespace_from` | string | one of the two | | Read the namespace from a sops-encrypted dotenv file: `sops:<file>#<key>`. A relative `<file>` is relative to the config folder (for example `sops:../infra/overlays/prd/config.env#K8S_NAMESPACE`); `~/` is your home folder. The `sops` command must be installed and able to decrypt the file with your usual keys (age, GCP KMS…). It runs once, when the environment is first opened; the decrypted content stays in memory. If it fails, the services screen shows sops' reason. **The encrypted file itself must sit outside the config folder** (use `../`, as in the example) — the folder's names are fixed (§2), so a `.env.enc` dropped inside it fails to load with `unexpected file`. |
| `environments.<env>.production` | bool | | `false` | Shows the red production banner. |
| `environments.<env>.gitlab.environment` | string | with `gitlab` | | Used by [`releases.yaml`](#11-releasesyaml): the GitLab environment your pipelines deploy this environment to. `{repo}` and `{workload}` are replaced by the repository and workload names (`prd/{workload}`). |
| `environments.<env>.gitlab.job` | string | with `gitlab` | | The job whose log prints the digest (`sha256:…`) of the image it deploys, such as `promote-prd` or `promote-{workload}-prd`. Without `gitlab`, the environment shows no COMMIT line and makes no GitLab request. |

Several environments may share one context (one cluster, one namespace each) or use different clusters.

## 5. `services.yaml`

The services screen shows **repositories**, not raw workloads. This file says how each Deployment, StatefulSet, DaemonSet or CronJob is attached to a repository.

```yaml
version: 1
resolve: [explicit, labels, manifests]
label_keys: [app.kubernetes.io/part-of, app.kubernetes.io/name, app]
manifests:
  overlay_glob: "**/overlays/{env}"
  files: [kustomization.yaml]
explicit:
  - repo: payment-service
    workloads:
      - { env: rec, name: payment-service }
      - { env: rec, name: payment-worker, kind: Deployment }
```

| Key | Type | Req. | Default | Meaning |
|---|---|---|---|---|
| `version` | int | yes | | Must be `1`. |
| `resolve` | list of `explicit`, `labels`, `manifests` | yes | | Rules tried in order for each workload; the first one that names a repository wins. Workloads no rule attributes are listed as "(no repo)" under their own name. |
| `label_keys` | list | with `labels` | | The value of the first of these workload labels (or annotations) is the repository name. |
| `manifests.overlay_glob` | glob | with `manifests` | | Where an environment's overlay lives inside a repository under `repos_root`; `{env}` is replaced by the environment name. |
| `manifests.files` | list | | | Entry files read in the overlay folder. |
| `explicit` | list | with `explicit` | | Repositories listed by hand. |
| `explicit[].repo` | string | yes | | Repository name as shown on the services screen. |
| `explicit[].workloads[].env` | string | yes | | A key of `environments.yaml`. |
| `explicit[].workloads[].name` | string | yes | | Workload name. |
| `explicit[].workloads[].namespace` | string | | first namespace of the environment | |
| `explicit[].workloads[].kind` | `Deployment`, `StatefulSet`, `DaemonSet`, `CronJob` | | `Deployment` | |
| `hide_workloads` | list | | | Workloads that are not your services (an ops proxy, a tunnel): their names, exact or shell patterns (`*`, `?`, `[a-z]`) matched against the whole name, case-sensitive, in any namespace and kind. They and **all their pods** are left out of the TUI as if they were not in the cluster: no row, no count in the header, no usage line, no COMMIT lookup, and no standalone row for their pods. `foo` matches only `foo`; write `foo*` for a prefix. Nothing on screen says something is hidden. |
| `standalone_pods` | bool | | `true` | List the pods that no known workload owns as rows of their own, grouped by owner: a bare pod (`debug-shell (Pod)`), a Job made by hand (`migrate (Job)`), pods of a ReplicaSet whose Deployment is gone or of a controller Huginn does not know (`canary (Rollout)`). When shown this way, they go through the rules above with their pods' labels, so a debug pod labelled like an application joins its repository. Set `false` to not show them at all (e.g. on clusters full of finished one-off Jobs); a labelled orphaned pod then does not join its repository either, since it is never turned into a row to begin with. |

The `manifests` rule is accepted and validated, but it is read only from milestone M4 (the real cluster connection). Until then, use `labels` or `explicit`.

## 6. `containers.yaml`

Optional. It says which containers are **sidecars**: they are not counted in restarts, readiness or the version, they are listed under SIDECARS in the services preview, and the logs screen does not follow them in `app` mode (the default). Key `A` on the logs screen follows all containers, sidecars included; `S` chooses pods and containers. Without this file, every container is an application container.

```yaml
version: 1
hide: [istio-proxy, istio-init, vault-agent, cloud-sql-proxy]
always_show: []
show_init: false
version_labels: [app.kubernetes.io/version]
default_mode: app      # app | all
```

| Key | Type | Default | Meaning |
|---|---|---|---|
| `version` | int | | Must be `1` (required). |
| `hide` | list | | Sidecars. A name matches that container and `<name>-*` (`vault-agent` also matches `vault-agent-init`); an image name matches every container running it (the last part of the image path without its tag: `proxyv2` for `docker.io/istio/proxyv2:1.24`). |
| `always_show` | list | | Container names always application containers, even if `hide` matches them. |
| `show_init` | bool | `false` | Treat init containers as application containers. |
| `version_labels` | list | | Pod label keys holding the application's version, tried in order when its image is pinned **by digest only** (`repo@sha256:…`): the VERSION column, the preview and the pod list show that label's value instead of the short digest. An image with a tag and a digest (`repo:v2.14.3@sha256:…`) shows its tag without it. Empty: the short digest (`sha256:1a2b3c4`). |
| `default_mode` | `app`, `all` | `app` | Containers a logs screen opens on. `app`: application containers (and an init container blocking the pod, whose output says why). `all`: every container, sidecars and init containers included. `A` switches during a session; `huginn --containers all` overrides it for one run. |

A container named after its workload is always an application container. Init containers are sidecars unless `show_init` is true, or they are listed in `always_show`.

**Why sidecars are not followed by default:** a mesh sidecar often logs more than the application (one access line per request). The logs screen keeps a bounded buffer shared by all containers, so following sidecars all the time would push the application's lines out sooner. In `all` mode, the status bar says when older lines no longer fit.

## 7. `ui.yaml`

Optional. These are personal display choices, usually not shared by a team.

```yaml
version: 1
theme: auto
key_bar: compact
frame: classic
keymap:
  follow: [f, ctrl+l]
log_columns: [time, level, logger]
```

| Key | Type | Default | Meaning |
|---|---|---|---|
| `version` | int | | Must be `1` (required). |
| `theme` | `auto`, `light`, `dark`, `accessible`, `classic`, `none` | `auto` | `auto` asks the terminal for its background color and picks `light` or `dark`. If the terminal does not answer, it uses `COLORFGBG` when set, else `dark`. `light` is for light terminal backgrounds and `dark` for dark ones. Both use fixed 256-color shades with readable contrast on common terminal palettes (VS Code, JetBrains, xterm, Solarized), whatever the terminal's own 16 colors. `accessible` keeps the terminal's 16 colors, `classic` is a k9s-like dark theme, and `none` uses no color. `--theme`, `NO_COLOR` and `HUGINN_THEME` override it. |
| `paint_background` | bool | `false` | Paint the theme's own background (`light`: white, `dark`: near black) instead of keeping the terminal's. |
| `key_bar` | `compact`, `full`, `hidden` | `compact` | Key bar at the bottom (`f2` cycles it). |
| `frame` | `classic`, `dense`, `k9s`, `boxed` | `classic` | How the screen is laid out around its body. `classic`: the header, the status bar and the key bar (3 to 4 rows). `dense`: one bar on top holding the environment, the screen's state and the connection, no key bar (1 row), for small terminals and tmux panes; `?` still opens the help. `k9s`: a block of facts (environment, context, namespaces, source, state, version) and the keys of the screen in columns on top, a bordered body titled `name(namespaces)[count]`, one bar below with the path and the state: 9 rows and 2 columns of chrome, so it needs 100 columns by 30 rows and shows `classic` below that (the setting is kept; a larger terminal brings it back). `boxed`: the classic bars around a bordered, titled body (2 rows and 2 columns more than classic; classic below 40 by 12). `f3` cycles them during a session (not saved); `--frame` overrides it for one run. In every layout production is named: its chip stays on the bar and the border of `k9s` and `boxed` turns red. |
| `keymap` | map action → keys | | Replaces all default keys of an action. Every action name is in [Keymap actions](#keymap-actions); for example `follow`, `filter`, `columns_cycle`, `field_next`, `field_prev`, `field_keep` and `field_exclude` for filtering on a field from zoom, or `select`, `mark`, `copy`, `copy_raw` and `save` for copying and saving lines. |
| `log_columns` | list | | Columns shown when a logs screen opens: `pod` and column names from `layouts/`. Without it, every visible column is shown and narrowed automatically. |
| `clipboard` | `auto`, `osc52`, `system`, `off` | | Where `y`/`Y` copy. `osc52`: the terminal's clipboard, through the OSC 52 sequence, which works over SSH, in tmux (`set -g set-clipboard on`), Windows Terminal, iTerm2, kitty, WezTerm and IDE terminals. `system`: the first command found among `pbcopy`, `wl-copy`, `xclip`, `xsel` and `clip.exe`. `auto`: the terminal, and the system command when one is installed. `off`: no copying. Default `auto`. |
| `copy.max_bytes` | int | | Largest copy, in bytes. Terminals cap what OSC 52 carries. Past it, nothing is copied and a message says so. Default `1048576` (1 MiB). |
| `save.dir` | path | | Where `ctrl+s` writes files. It must exist; `~` is the home directory. Files are named `<repo>-<env>-<yyyymmdd-hhmmss>.log` (`.raw.log` after a raw copy), never overwrite a file, and are readable by you only. Default: the current directory. |
| `redact` | list | | Go regular expressions whose matches become `[redacted]` in everything copied (`y`, `Y`) or saved (`ctrl+s`). The screen still shows the logs as they are. None by default, for example `'(?i)bearer [a-z0-9._-]+'`. |
| `mouse` | bool | | `true`: Huginn reads the mouse. The wheel scrolls, a click moves the cursor, `shift`+click selects from the cursor, and a drag selects lines. `false` leaves the mouse to the terminal, whose own selection then works directly. Default `true`. |
| `usage.enabled` | bool | `true` | `false` removes the usage screen and its key; nothing is read from the Metrics API. |
| `usage.refresh` | duration | `15s` | How often the metrics are read while the usage screen is open. At least `5s`. |
| `usage.history` | duration | `15m` | How far back the TREND column reaches. Kept in memory while the screen is open; `0s` keeps none. |
| `usage.view` | `graphic`, `numbers` | `graphic` | How the screen opens. `graphic`: a bar per resource, the state of each service and a summary of the namespace; `numbers`: the table of percentages. The key `v` switches during a session; a terminal narrower than 100 columns always shows the numbers. |
| `usage.thresholds.warn` / `.crit` | int | `80` / `95` | Percentage of a limit from which a value is shown as a warning / as critical. `1` to `100`, `warn` below `crit`. |

### Keymap actions

Every shortcut of Huginn is an action. `keymap` takes these names; an entry replaces all the default keys of its action (`follow: [f, ctrl+l]`). A key may serve two actions on different screens (`J` is the journal on a list and the next entry in a zoom; `M` Kafka on the services screen, muted loggers on the logs). The help screen (`?`) lists the keys of the screen it is opened from, with the keymap applied, and the keys of its pop-ups (level, columns and window pickers, range pop-up, filter prompt).

| Action | Default keys | What it does |
|---|---|---|
| `bottom` | `G` `end` | move: go to the bottom (on logs: back to the live tail) |
| `down` | `j` `down` | move: move down one line |
| `next_error` | `>` | move: next ERROR line |
| `page_down` | `pgdown` `ctrl+d` | move: page down |
| `page_up` | `pgup` `ctrl+b` | move: page up |
| `prev_error` | `<` | move: previous ERROR line |
| `top` | `g` `home` | move: go to the top |
| `up` | `k` `up` | move: move up one line |
| `follow` | `f` | time and stream: follow on/off (in a head or a closed range: back to the default window, following) |
| `kafka_isolation` | `i` | time and stream: Kafka isolation: every record, or committed records only |
| `kafka_raw` | `D` | time and stream: Kafka records decoded with the Schema Registry, or as their bytes (reads again) |
| `page_next` | `]` | time and stream: next page of a range that holds more lines than the buffer |
| `page_prev` | `[` | time and stream: previous page of a range |
| `pause` | `space` | time and stream: pause / resume (keeps buffering) |
| `previous_logs` | `P` | time and stream: previous instance of the restarted containers (why it crashed), again for the current logs |
| `window_1` | `1` `&` | time and stream: window 15m |
| `window_2` | `2` `é` | time and stream: window 30m |
| `window_3` | `3` `"` | time and stream: window 40m |
| `window_4` | `4` `'` | time and stream: window 45m |
| `window_5` | `5` `(` | time and stream: window 1h |
| `window_6` | `6` `-` | time and stream: window 1d |
| `window_7` | `7` `è` | time and stream: window 2d |
| `window_head` | `9` `ç` | time and stream: head (first lines of each container; does not follow) |
| `window_next` | `t` | time and stream: next time window |
| `window_pick` | `T` | time and stream: pick a time window |
| `window_range` | `b` | time and stream: from/to: a range between two dates and times (empty end: until now, following) |
| `window_tail` | `0` `à` | time and stream: tail (last lines) |
| `add_filter` | `ctrl+a` | filter: stack another filter (AND), in the prompt |
| `all_levels` | `a` | filter: all levels |
| `context` | `X` | filter: context lines around matches: 0, 1, 3, 5 |
| `errors_only` | `e` | filter: errors only |
| `field_exclude` | `!` | filter: hide the lines whose selected field has this value (zoom) |
| `field_keep` | `=` | filter: keep the lines whose selected field has this value (zoom) |
| `filter` | `/` `ctrl+f` | filter: filter as you type |
| `filter_mode` | `x` | filter: filter (hide) or highlight (keep all) |
| `levels` | `l` | filter: level picker |
| `next_match` | `n` | filter: next match |
| `prev_match` | `N` | filter: previous match |
| `regex` | `ctrl+r` | filter: regex on/off |
| `warn_and_error` | `w` | filter: warnings and errors |
| `all_containers` | `A` | inspect: all containers (sidecars and init) or application containers only |
| `copy` | `y` `ctrl+y` | inspect: copy the selected lines, or the cursor line, as shown (uncolored, whole, with stack traces) |
| `copy_raw` | `Y` | inspect: copy the selected lines, or the cursor line, as received (raw JSON) |
| `correlation_from_line` | `ctrl+g` | inspect: every line with this line's trace_id in every namespace of the environment, in time order (reads the logs of every container) |
| `correlation_search` | `ctrl+x` | inspect: ask for a correlation id and show its lines in every namespace of the environment |
| `field_next` | `tab` | inspect: next field of the entry (zoom) |
| `field_prev` | `shift+tab` | inspect: previous field of the entry (zoom) |
| `object_yaml` | `p` | inspect: object: the YAML as stored (secret values removed) or the detail |
| `xray` | `x` | inspect: dependency tree of the object under the cursor: owners and what points at it above, what it owns and selects below |
| `journal` | `J` | inspect: journal: the calls this service received, one row each; enter opens a call with its lines |
| `journal_calls_only` | `c` | inspect: journal: keep only the calls (reloads): a long window fits the buffer, and a call's lines are read from the cluster when you open it |
| `journal_group` | `E` | inspect: journal: group the calls by endpoint (verb and route): counts by class, p50, p95, last failure; enter shows the calls of one |
| `json_view` | `p` | inspect: raw JSON view |
| `mark` | `m` | inspect: mark or unmark the line (marked lines are copied with the range) |
| `next_entry` | `J` | inspect: next entry |
| `open` | `enter` | inspect: open / zoom / apply |
| `payload` | `O` | inspect: open/close the JSON or SQL of the line, pretty printed |
| `pod_scope` | `tab` | inspect: pod scope: all, then each pod |
| `pod_selector` | `S` | inspect: select pods and containers (fullscreen) |
| `prev_entry` | `K` | inspect: previous entry |
| `request_tree` | `h` | inspect: request tree: this line's request in this service, its calls, bodies and replies |
| `save` | `ctrl+s` | inspect: save the selected lines, or every displayed line, to a file, in the form of the last copy |
| `select` | `V` | inspect: select lines: start a range at the cursor, move to extend, again to end it |
| `show_muted` | `M` | inspect: show or hide the lines of the loggers muted in formats/ (reloads) |
| `view_trace` | `v` | inspect: trace view: every line with this line's trace_id, on all pods, with time deltas (esc back) |
| `columns` | `C` | display: columns: time, pod, level, thread, class |
| `columns_cycle` | `c` | display: hide the next column (time, level, thread, class), then show them again |
| `focus` | `z` | display: focus layout: hide pod, thread and class |
| `fullscreen` | `F` | display: fullscreen |
| `order` | `o` | display: newest or oldest first |
| `pan_left` | `left` | display: pan left (wrap off) |
| `pan_left_half` | `H` | display: pan half a screen left |
| `pan_right` | `right` | display: pan right (wrap off) |
| `pan_right_half` | `L` | display: pan half a screen right |
| `pod_id` | `I` | display: pod id: short, full, hidden |
| `reset_display` | `R` | display: reset the display (columns, time format, pan, wrap), keep the filters |
| `timestamps` | `ctrl+t` | display: time format: local, UTC, relative (never hides it) |
| `wrap` | `W` | display: wrap lines |
| `kafka` | `M` | services: Kafka topics of the service, read only (services marked K) |
| `preview` | `p` | services: preview of the selected service: on/off |
| `pulse` | `P` | services: overview of the environment: pods, workloads, events, volumes and nodes by health (reads the cluster while open) |
| `sanitize` | `Z` | services: configuration report: settings that are probably mistakes, by severity (advice; rules and exclusions in browse.yaml) |
| `refresh` | `r` | services: resync the watches (on a logs error: reload the logs) |
| `sort` | `s` | services: sort: status, name, restarts, age |
| `usage` | `u` | services: resource usage (CPU, memory) per namespace and service |
| `usage_logs` | `L` | services: usage screen: logs of the service under the cursor |
| `usage_view` | `v` | services: usage screen: graphic bars (use against the limit, tick at the request) or the table of numbers |
| `back` | `esc` | global: back, close, exit fullscreen, clear the last filter |
| `command` | `:` | global: open a kind: pods, deploy, svc, ing, cm, pvc, node, events, a custom resource (tab completes; pulse and report open those screens) |
| `cycle_frame` | `f3` `ctrl+o` | global: screen layout: classic, dense, k9s, boxed |
| `help` | `?` `f1` | global: help for this screen |
| `key_bar` | `f2` `ctrl+k` | global: key bar: compact, full, hidden |
| `quit` | `q` `ctrl+c` | global: quit |
| `switch_env` | `ctrl+e` | global: switch environment |

### The usage screen (`u`)

`u` on the services screen shows CPU and memory per namespace and per service (the rows of the services screen), from the Kubernetes Metrics API (`metrics.k8s.io`, served by metrics-server, which GKE installs by default). Open a service with `enter` to see its pods, and a pod to see its containers; `L` opens the logs of the service, `p` a detail panel, `A` switches between all containers (sidecars included, the default) and application containers only (the same `containers.yaml` rules as the logs), `s` sorts, `/` filters.

**Two views, `v` switches.** The **graphic view** (the default) shows, for each row, its **state** (`● Healthy`, `▲ Progressing`, `✖ CrashLoopBackOff`: the status the services screen shows) and one bar per resource. A bar is scaled to the **limit**, the cap that kills (memory) or slows down (CPU) a container: the fill is the use, a `│` marks the **request** (what Kubernetes reserves), and the number after it is the use as a share of the limit. Green below `usage.thresholds.warn`, yellow from it, red from `crit`; the number is always printed, so colour only adds to it. A service without a limit has a dim bar that ends in `▸` and its figure is left blank. Above the table, a summary draws the namespace under the cursor (its pods by state and its CPU and memory); `p` opens a panel with each resource against its request and its limit, and says in words what stands out. `?` opens a glossary of these words and symbols. The **numbers view** is the table of percentages described below, unchanged. The graphic view needs 100 columns; below that the numbers are shown.

How to read it:

- **Usage is an average over the metrics window** (about a minute), not an instant. A peak between two samples is not shown, and a container can be OOM-killed at a peak this screen never displays.
- `%REQ` and `%LIM` are the usage as a share of the requests and limits of the containers counted. They are `—` when a container has none: a share of a sum that leaves out an unbounded container would hide it. The dash says it: no word is added in the NOTE column.
- **A share of a sum hides the hot pod**: the `PEAK POD` column names the pod using the largest share of its memory limit, and NOTE says so when it is near the limit.
- `PODS` is `reporting/total`. A pod younger than the window, or not running, has no sample: it is counted in the total and left out of the sums, never counted as zero. A container that is not running reads `not measured`. A pod that finished (a completed Job) is neither: it never has a sample and nothing is wrong, so it is left out of both numbers, and a service with nothing else reads `1 pod completed`. When a namespace cannot be read, its services keep their names and the namespace row says why. A `stale since` mark says `r` retries now; without it the next try comes after at most a minute (the wait doubles after each failure, up to one minute).
- `(not in the catalog)` is what the namespace's other pods use (finished jobs, pods no service lists), so that the services add up to the namespace. Its requests and limits are not known, so while it exists the namespace row shows usage only: its `%REQ` and `%LIM` read `—`, and the services below keep theirs.
- `over-provisioned` means CPU and memory both stay under 25 % of their requests during the window. It states a fact; it recommends no value.

**Permission.** Huginn reads one list of `pods.metrics.k8s.io` per namespace and per `usage.refresh` while the screen is open, and nothing else. The role needs:

```yaml
- apiGroups: [metrics.k8s.io]
  resources: [pods]
  verbs: [get, list]
```

Without it the namespace shows `no access: pods.metrics.k8s.io`, the other namespaces and the services screen are not affected. A cluster without metrics-server shows `no metrics served` (check `kubectl get apiservice v1beta1.metrics.k8s.io`).

**Cost.** Twenty namespaces at the default `15s` is about one request per second to the API server, only while the screen is open. Raise `usage.refresh` on a shared control plane.

### The resource browser (`:`) and `browse.yaml`

`:` opens a prompt for the name of any kind the cluster serves: `pods`, `deploy`, `svc`, `ing`, `cm`, `pvc`, `node`, `events`, a custom resource. The kinds, their short names and their columns are the server's own (nothing is listed in Huginn), so a custom resource appears as soon as its definition is installed; one without printer columns shows a name and a creation time, and its detail is where it is read. Everything is read only: a `get` or a `list` per request, and the test of the verbs checks it.

| Screen | Key | What it shows |
|---|---|---|
| List | `:` then a kind | the objects of the environment's namespaces, columns as `kubectl get` prints them, health marks, `/` filter (`ns:app` filters the namespace), `s` sort, `enter` opens, `x` tree. `events` shows newest first, `w` keeps warnings. |
| Object | `enter` on a row | facts, the links to other objects (`RELATED`: owner, node, claims, config maps, secrets, service account, selected pods), what it owns, conditions, labels, the events about it. `enter` follows a link, `p` shows the YAML as stored, `y` copies. |
| Tree | `x` | the object, what it belongs to above it (owners, the services that select it, the ingresses that lead to them) and what it owns and selects below it (replica sets, pods, the node each runs on). |
| Overview | `P` on the services screen | pods and workloads by health (from the services already read), the warning events and their main reasons, volume claims and nodes. Each line opens its list. It reads while open. |
| Report | `Z` on the services screen | settings that are probably mistakes, by severity. A snapshot taken when it opens and on `r`. |

**Secrets never show a value.** A Secret's `data` and `stringData` keep their keys and read `<24 bytes>`; the values are removed before the object leaves the reader, and no setting shows them. `managedFields` and the last-applied annotation are dropped. Environment values written literally in a pod, and ConfigMaps, are shown as they are, through the patterns of `ui.yaml` `redact` and `browse.yaml` `redact` (on screen and in copies): a team that keeps credentials in a ConfigMap adds a pattern.

**Permissions.** Each kind is its own list, in the environment's namespaces: `list` and `get` on the kinds you open, plus `list` on `events` for the events of an object. Cluster-scoped kinds (nodes, persistent volumes, storage classes, cluster roles) are read at the cluster level when you open them: a role that cannot says `No access` on that screen only. The roles and bindings of a namespace (`:roles`, `:rolebindings`) are ordinary lists; a binding's detail writes the rules of the role it grants in words. Huginn sends no access review (that is a `create`): who can do what is read from the roles and bindings you can list.

`browse.yaml` is optional; without it the browser is on with the defaults below. `enabled: false` removes the `:` key and everything it reads.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `enabled` | bool | `true` | `false` removes the `:` key, the screens and every read. |
| `refresh` | duration | `10s` | How often an open list, overview or tree reads again; at least `5s`. |
| `max_rows` | int | `2000` | The longest list; a longer one is cut, the status bar says `first 2000 of 5310: filter to narrow`. `1` to `20000`. |
| `hide_kinds` | list | none | Kinds left out of the prompt and the tree: names, short names or group-qualified names. |
| `relations` | list | none | Links for custom resources, see below. |
| `redact` | list | none | Regular expressions hidden on screen in the object detail and YAML (and in copies, with `ui.yaml` `redact`). |
| `sanitize.disable` | list | none | Rule ids that do not run. |
| `sanitize.exclude` | list | none | Objects whose findings are left out: `{namespace, kind, name}`, each a glob, an omitted part matches anything. |
| `sanitize.thresholds.restarts` | int | `5` | HG-P-001 flags a container restarted more than this. |
| `sanitize.allowed_image_tags` | list | none | Tags HG-C-005 accepts (`latest`, if your team does). |

**Relations for custom resources.** Kubernetes defines the links of its own kinds (an owner, a pod's node and volumes, the pods a service selects); Huginn knows those. A custom resource that names another object in a field gets its link from you:

```yaml
relations:
  - kind: widgets.demo.example.dev   # the objects that carry the field, as typed after the colon
    field: spec.deploymentRef.name   # dotted path to the target's name; a * segment walks a list (spec.targets.*.name)
    to: deployments.apps             # the kind of the target, in the same namespace
    label: deployment                # optional: how the link reads on the object screen
```

The link appears in `RELATED` of the widget, `enter` opens the deployment.

**The report** is advice: a rule says what is probably wrong, not that it is. Its rules:

| Id | Severity | Flags |
|---|---|---|
| `HG-C-001` | warning | a container has no memory limit |
| `HG-C-002` | warning | a container has no resource requests |
| `HG-C-003` | warning | a container has no readiness probe (not for jobs) |
| `HG-C-004` | info | a container has no liveness probe (not for jobs) |
| `HG-C-005` | warning | an image has no tag, or the tag is `latest`, and is not pinned by a digest |
| `HG-C-006` | error | a container is privileged |
| `HG-C-007` | warning | a container runs as root (`runAsUser: 0`) |
| `HG-P-001` | warning | a container restarted more than the threshold |
| `HG-P-002` | error | a container cannot start (crash loop, image pull, bad configuration) |
| `HG-P-003` | error | a pod cannot be scheduled |
| `HG-W-001` | info | a deployment or stateful set is scaled to zero |
| `HG-W-002` | warning | a deployment or stateful set has fewer ready replicas than wanted |
| `HG-S-001` | error | a service has no ready endpoint |
| `HG-S-002` | warning | a service selects no pod (checked when endpoints cannot be read) |
| `HG-I-001` | error | an ingress points to a service that does not exist |
| `HG-V-001` | warning | a volume claim is pending or lost |
| `HG-K-001` | info | a config map is used by no pod, workload or ingress |
| `HG-K-002` | info | a secret (of the types a pod mounts) is used by no pod, workload or ingress |

The container rules judge a workload's pod template, and a pod only when no workload controls it. A kind the role cannot read is named in the status bar (`not read: secrets: forbidden`) and its rules do not run.

## 8. `formats/<name>.yaml`

A format says how to **read** the lines of some containers. You can have several.

**Which format reads a container?** Formats are tried **in file name order**. The first one whose `match` accepts the repository and container wins. A format without `match` accepts everything, so give it a name that sorts last, such as `zz-default.yaml`, or number your files (`10-nginx.yaml`, `20-app.yaml`). Containers that no format accepts are read as plain text.

**Lines a format cannot parse** keep their text as the message: a JSON format meeting a non-JSON line, or a regex format meeting a line its pattern does not match. Their level is guessed from a level word near the start of the line. Nothing is dropped, except the lines of the loggers you mute (see [Muted loggers](#muted-loggers)).

Common keys:

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `version` | int | yes | Must be `1`. |
| `decoder` | `json`, `regex`, `plain` | yes | How lines are read (see below). |
| `match.repos` | list of globs | | Repositories read with this format; empty means any. |
| `match.containers` | list of globs | | Containers read with this format; empty means any. Both lists must accept a container when both are given. |
| `mute.loggers` | list | | Loggers whose lines are hidden. See [Muted loggers](#muted-loggers). |
| `mute.keep` | list of levels | | Levels shown even from a muted logger: `error`, `warn`, `info`, `debug`. |
| `levels` | map level → spellings | | Extra spellings of each level in these logs, case ignored. The keys are `error`, `warn`, `info` and `debug`. Common spellings are already understood: `ERROR`, `ERR`, `FATAL`, `SEVERE`, `CRITICAL`, `WARN`, `WARNING`, `INFO`, `NOTICE`, `DEBUG`, `TRACE`, `FINE`, and klog letters. |
| `level_from.field` | string | | `json` and `regex` decoders: a field whose value can **raise** the level of a line, for example an HTTP status. For `regex`, a group of `pattern`. For `json`, a JSON path, read like `fields`, hidden or not; if absent, a field extracted by a `transform`. |
| `level_from.map` | map glob → level | with `field` | Value glob to `error`, `warn`, `info` or `debug`; the longest glob is tried first. |
| `layout` | string | yes | Layout drawing these lines: a file name of `layouts/` without extension. |

**`level_from`** helps when a line's level is not its real severity, for example a request logged at `INFO` that answered 500:

```yaml
level_from:
  field: http_status
  map: { "5*": error, "4*": warn }
```

- The line takes **the more severe** of its own level and the level of the matching rule. `INFO` with `503` becomes `ERROR`. The level is **never lowered**: `ERROR` with `200` stays `ERROR`, so a real error is always kept by `e` and found by `>`.
- A line whose value matches no rule, or that has no such field, keeps its level. A catch-all `"*"` rule is only useful to give a level to lines that have none.
- A line with no level at all takes the level of the matching rule.

### `decoder: json`: one JSON object per line

```yaml
version: 1
decoder: json
fields:
  time:     ["@timestamp", timestamp, time]
  level:    [level, severity, log.level]
  logger:   [logger_name, logger]
  thread:   thread_name
  message:  [message, msg]
  stack:    stack_trace
  trace_id: [traceId, trace_id]
  app:      [app, service.name]
  pid:      pid
levels:
  error: ["50"]
hidden: ["kubernetes.*", "@version", "host*"]
layout: spring
```

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `fields.<field>` | paths | `message` is | Where each **standard field** is. Candidates are tried in order and the first one present wins. A path is first looked up as a key (`log.level` as one key), then as a walk into nested objects (`log` → `level`). |
| `hidden` | list of globs | | Fields never shown on the stream, only in the zoom view's hidden fields section (`enter`), and not searched. Typical use: the Kubernetes metadata your log agent adds. |

The standard fields are:

| Field | Meaning |
|---|---|
| `time` | The entry time. It is read from RFC 3339 text, or from a number of epoch seconds or milliseconds. Without it, the time the kubelet received the line is used. |
| `level` | The severity, mapped with `levels`. |
| `logger` | Logger or class name. |
| `thread` | Thread name. |
| `message` | The message. |
| `stack` | Stack trace, folded on the stream and shown in full in zoom. |
| `trace_id` | Correlation id, shown in zoom and searchable. `v` on a line shows every line of the service with the same `trace_id`: the trace view. It can come from a JSON key, or from text through a `transform` group named `trace_id`. |
| `app` | Application name. |
| `pid` | Process id. |

Some details of how lines are read:
- **Numbers** are shown as written in the line, so long ids keep all their digits.
- **Repeated keys**: when an object repeats a key, the first occurrence wins.
- **Hidden objects**: a hidden key that holds an object hides the whole object.
- **Invalid UTF-8**: bytes that aren't valid UTF-8 are shown as `�`.

Every other field of the object stays available:
- zoom shows it;
- text filters search it (`key=value`);
- layouts can draw it with `{field:<path>}`, where `<path>` is its dotted path, for example `http.status`.

#### `transform`: context inside a field

Some logging stacks write context **into the text** of a field instead of in separate keys, for example a Logback MDC pattern giving `route=/v1/orders method=POST correlation-id=c1 - Order created - user_id= request_id=r1`. A `transform` reads such a field with a regular expression. It keeps only the part you want on the stream and turns the rest into fields of the line:

```yaml
transform:
  message:
    pattern: '^(?P<before>(?:[\w.-]+=\S*\s+)*)-\s+(?P<message>.*?)\s+-\s+(?P<after>(?:[\w.-]+=\S*\s*)*)$'
    pairs: [before, after]
```

With this transform, the stream shows `Order created`. The line gets the fields `route`, `method`, `correlation-id` and `request_id`. `user_id` is left out because its value is empty.

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `transform.<field>` | map | | The standard field to read: `message`, `logger`, `thread`, `trace_id`, `app` or `pid`. It must be mapped in `fields`. |
| `transform.<field>.pattern` | string | yes | A Go regular expression with **a group named after the field** (`(?P<message>…)`). |
| `transform.<field>.pairs` | list | | Groups of `pattern` holding pairs, by default `key=value` separated by spaces. |
| `transform.<field>.pair_pattern` | string | | A Go regular expression reading **one pair** of a `pairs` group, with the groups `(?P<key>…)` and `(?P<value>…)`. Default: `key=value` separated by white space. |
| `transform.<field>.max_bytes` | int | | Values longer than this are left as they are (still shown, just not transformed). Default `16384`. |
| `transform.<field>.max_fields` | int | | At most this many fields extracted per line; the others stay in the raw view. Default `64`. |

When the pattern matches:
- **The group named after the field becomes its value.** Write the parts you only want to drop as `(?:…)`.
- **A group listed in `pairs`** is split into pairs, and each one becomes the field `key`, spelled as written (`{field:correlation-id}`). Keys never need to be listed, so a new key in the logs becomes a new field by itself. By default a pair is `key=value` and pairs are separated by white space. If one piece of the text is not a pair, the whole group is kept as one field named after the group.
- **Another pair syntax** is set with `pair_pattern`. Put the separator in the pattern: the pairs it reads must cover the whole group, except white space, otherwise the group is kept whole. For example, `user: "bob smith"; route: "/a"` is read with:

  ```yaml
  pair_pattern: '(?P<key>[\w.-]+): "(?P<value>[^"]*)";?'
  ```
- **Another named group** becomes a field: `route=(?P<route>\S*)` gives the field `route`. Capture the value, not the `route=` before it.
- **A group named like a standard field** (`level`, `logger`, `thread`, `trace_id`, `app`, `pid`) fills that field when the JSON left it empty. For example, `correlation-id=(?P<trace_id>\S*)` makes the correlation id the trace id. `time` and `stack` groups are not allowed.

Rules:
- **Empty values are left out**, so `user_id=` adds no field.
- **A JSON key wins** over an extracted field of the same name. Between groups, named groups come first, then `pairs` in list order, and the first one wins.
- **When the pattern does not match, nothing changes.** Lines without the context are shown unchanged, never as an error.
- **Nothing is lost:** the raw view of zoom (`p`) shows the original line.
- Extracted fields are like the other fields of the object:
  - zoom lists them;
  - text filters search them (`correlation-id=c1`);
  - layouts can draw them;
  - `hidden` applies to them.

  They are never drawn on the stream unless a layout column names them, so they do not need to be hidden to keep lines short. Hiding them also takes them out of text search.
- **Without `pairs` or other named groups, the removed parts leave text search.** They stay in the raw view.
- Several transforms apply in the order `message`, `logger`, `thread`, `trace_id`, `app`, `pid`. Each one reads its own field only.
- Lines that are not JSON are not transformed.
- **Cost:** the regular expression reads about 20 MB/s. That is 5 to 10 µs per line for a context of 13 keys, and about 50 µs per KiB of value. `max_bytes` bounds a line to about 1 ms, and `max_fields` bounds the memory a line adds to the buffer. Give a transformed format a `match` so other containers do not pay the cost.

### `decoder: regex`: text lines

```yaml
version: 1
decoder: regex
match: { containers: ["nginx*"] }
pattern: '^(?P<remote>\S+) \S+ \S+ \[(?P<time>[^\]]+)\] "(?P<message>[^"]*)" (?P<status>\d{3})'
time_format: "02/Jan/2006:15:04:05 -0700"
level_from:
  field: status
  map: { "5*": error, "4*": warn, "*": info }
layout: access
```

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `pattern` | string | yes | A Go regular expression ([syntax](https://pkg.go.dev/regexp/syntax)) with **named groups** `(?P<name>…)`. Write it between single quotes in YAML. Groups named like standard fields fill them (`time`, `level`, `logger`, `thread`, `message`, `trace_id`, `app`, `pid`). Other groups become extra fields (`{field:status}`). A `message` group is required. |
| `time_format` | string | | Layout of the `time` group in Go's reference-date notation, as described under `time_format` in [Layouts](#9-layoutsnameyaml). Default: RFC 3339. |
| `level_from` | | | Raise the level from a group, for example the HTTP status, as described in the common keys above. |

`fields` and `hidden` are not used by this decoder.

### `decoder: plain`

This decoder reads nothing: the message is the line, and the level is guessed from a level word near the start. It is useful when you want a layout, and the columns picker, for containers whose lines have no structure.

### Muted loggers

Some loggers only add noise: connection pool state, resource snapshots, health probes. List them under `mute` and their lines never reach the logs screen:

```yaml
mute:
  loggers:
    - com.zaxxer.hikari.pool.HikariPool   # exact logger name
    - com.example.metrics.*               # prefix: every logger starting with com.example.metrics.
  keep: [error]                           # optional: these levels always show
```

- **Matching.** A pattern is a logger name, matched exactly, or a name ending in `*`, matched as a prefix. `*` is allowed only at the end. Names are compared as the lines write them (a logger shortened by the encoder, `c.z.h.pool.HikariPool`, is muted under that name), case-sensitively. Lines without a logger are never muted.
- **Which lines.** The format's own containers (its `match`): give a repository its own mutes with a format that matches it. The decoder must read a logger: `fields.logger` for `json`, a `(?P<logger>…)` group for `regex`; `plain` reads none.
- **Levels.** Every line of a muted logger is hidden, errors included, unless its level is in `keep`.
- **On the logs screen.** The status bar counts the muted lines (`muted 1204`), and help (`?`) lists them per pattern, most first: every pattern that applies to the containers shown, with 0 for one that muted nothing yet (a typo in a logger name shows there). `M` reloads the logs with the muted loggers shown (`muted loggers shown`), and again to hide them.
- **Why the lines are dropped, not filtered.** Muted lines are left out as they are read, before the view's buffer: a chatty logger cannot push your application's lines out of the buffer, and the screen never filters them. Showing them again therefore reloads the logs. Muted lines do not use up the room of the others: a container whose format mutes loggers reads up to twice `logs.buffer_lines` (or `windows.head_lines`) lines, so that the lines shown still fill the buffer.

### `exchanges`: the request tree

The request tree (`h` on a line of the logs) shows one request as the selected service logged it: the request it received, every call it made for it with its body and its reply, and its warnings and errors, as a waterfall. Huginn knows no logging library: `exchanges` says which lines are requests and replies, and where their values are. Each rule describes one kind of exchange:

```yaml
exchanges:
  - name: http in                      # shown when a call is opened
    direction: inbound                 # requests the service receives
    request:  { when: { http.type: request,  http.origin: remote } }
    response: { when: { http.type: response, http.origin: local } }
    fields: { method: http.method, target: http.uri, status: http.status, duration: http.duration, body: http.body }
    pair_by: [http.correlation]        # the same on a request and its reply
  - name: http out
    direction: outbound                # calls the service makes
    request:  { when: { http.type: request,  http.origin: local } }
    response: { when: { http.type: response, http.origin: remote } }
    fields: { method: http.method, target: http.uri, status: http.status, duration: http.duration, body: http.body }
    pair_by: [http.correlation]
  # A text client, one call at a time on its thread: "--> GET url", "<-- 200 (12ms)"
  - name: client
    direction: outbound
    request:  { pattern: '^--> (?P<method>\w+) (?P<target>\S+)' }
    response: { pattern: '^<-- (?P<status>\d+) .*\((?P<duration>[^)]+)\)' }
    pair_by: [thread]
```

| Key | Required | Meaning |
|---|---|---|
| `name` | yes | Name of the rule, unique in the format. |
| `direction` | yes | `inbound` (the service received the request) or `outbound` (it sent it). |
| `request`, `response` | yes, unless `line` | Which lines are the requests, which the replies: `when` maps fields to globs (every field present, with a matching value), `pattern` is a regular expression the message must match. Either or both. A line is tried against the rules in order, the request matcher first. |
| `fields` | | Where the `method`, `target`, `status`, `duration` and `body` (or `request_body` and `response_body`) are: a field of the line (a JSON path, also of a hidden field, a regex group, a field extracted by a `transform`). A named group of the pattern with the same name wins. An object is kept as JSON. |
| `line` | | A call written **on one line**, once it ended (an access log): `when` or `pattern`, as for `request`. The request and its reply are the same line, so there is no `response` and no `pair_by`; take `method`, `target`, `status`, `duration` (and `caller`) from named groups or `fields`. The call starts `duration` before the line. A rule has either `line`, or `request`, `response` and `pair_by`. |
| `request_body`, `response_body` (in `fields`) | | The request's and the reply's bodies, when the lines log them apart: a `line` rule whose line carries both, or request and reply lines that each carry both fields (each line's own is read). Each falls back to `body`; `body` together with either is refused. |
| `caller` (in `fields`) | | Where the caller is: a remote address, a client name. Shown in the journal, never interpreted. |
| `skip` | | Globs on a target (`/actuator/**`, `/health`; the query string is not part of it): the calls the journal hides, counted in its status bar. The lines stay in the logs and in the request tree. |
| `query` | | What the journal does with the query string of a target: `dim` (default), `hide` or `show`. The `redact` patterns apply whatever the value. |
| `extra` (in `fields`) | | Audit fields, at most 4, as `label: field` (`user: userId`, `tenant: tenantId`). Read from the **request and reply lines** of the call, the request first (not from every line of the trace); shown in the call's header and its audit text, and searched by `/` in the journal. A named group of the pattern called like the label wins. |
| `lines_by` | | `[trace_id]` (default) or `[trace_id, thread]`. With `thread`, a call that has **no trace** gets the lines of its pod and thread between its request and its reply (and the calls made on that thread). It is inferred: marked `≈` in the list, the lines drawn dim, said in the header and the audit text; refused (and said) when the call has no reply, no thread, or another call ran on its thread at the same time. A call with a trace never uses it. |
| `routes` | | Templates for the endpoints view (`E`): `/v1/users/{name}/orders`, where a segment `{x}` matches any one segment; the first that matches names the endpoint. A target no template matches has its numeric, UUID and hexadecimal (8+ with a digit) segments replaced by `{id}`, `{uuid}` and `{hex}`. |
| `pair_by` | with `request`/`response` | Fields whose values are the same on a request and its reply and tell it from the other exchanges in flight: a correlation id written on both, or `thread` for a client that makes one call at a time on its thread. A group of the pattern named like one gives its value. |
| `duration_unit` | | Unit of a duration logged as a bare number: `ns`, `us`, `ms` (default) or `s`. A duration with its unit (`148ms`, `1.2s`) is read as written. |

```yaml
  # A server that logs a call once, when it ended (an access log):
  #   completed GET /api/v1/repos for 172.18.0.1:51824, 200 OK in 1076.2ms
  - name: access
    direction: inbound
    line: { pattern: '^completed (?P<method>[A-Z]+) (?P<target>\S+) for (?P<caller>\S+), (?P<status>\d{3}) .* in (?P<duration>[\d.]+ms)' }
    skip: ["/health"]

  # A filter that logs one line per call, when it ended, with both bodies:
  #   {"type":"request_end","method":"POST","uri":"/v1/files","status":201,"duration":40,
  #    "request_body":{"name":"a.pdf"},"response_body":{"id":"f1"}}
  - name: http end
    direction: inbound
    line: { when: { type: request_end } }
    fields: { method: method, target: uri, status: status, duration: duration, request_body: request_body, response_body: response_body }
```

### The journal

`J` on a service (the services screen, or its logs) opens its **journal**: the calls it received, one row each, with the verb and the status as badges, its caller and its duration. It uses the `inbound` rules above and reads the lines the logs screen holds, so the window, the pods and the follow are the logs screen's. `enter` opens a call: every line of its `trace_id` in this service in order (nothing is attributed by time); `y` copies it as text and `ctrl+s` saves it, both redacted. Lines without a `trace_id` give a call only its own request and reply, and it says so. A trace received more than once is marked `⇄`: its lines are the trace's, not one request's.

Phase 2 views and exports. `E` groups the calls by endpoint (verb and route): the calls, the replies by class, p50 and p95 of the durations logged, and the last failure; `s` sorts them (calls, p95, failures, route) and `enter` shows the calls of one endpoint (`esc` shows them all again). In the journal `Y` copies the raw lines of the call under the cursor, `ctrl+s` saves the rows as shown (the filters, the sort and what is hidden by `skip` are written in its first line), `ctrl+g` follows the call's trace through every service, and a filter starting with `!` keeps what does not contain the text. In a call `Y` copies its raw lines and `ctrl+s` saves its audit text. Everything copied or saved is redacted.

`c` in the journal reopens the logs of the service **calls only**: the session keeps the lines an `inbound` rule recognizes and drops the others before the buffer (they are counted as muted), reading up to four times the buffer's lines of each container, so a longer window fits in the same memory. A call's lines are then read **when you open it**, by the correlation search (the plan, the confirmation in production, the bounds of `correlation`) restricted to the service of the journal and to the call's `trace_id`; leaving the call stops the read. In this mode the `✗ ▲ ↳` counts are not known and the journal says so; a call whose lines could not be read says so. It needs a `trace_id` on the call's lines and the correlation search. Without a trace, a call has only its request and its reply, as everywhere.

The tree shows only what the lines say, and nothing it cannot be sure of:

- **Which lines.** The lines of the logs screen's buffer with the line's `trace_id`, of the selected service (every pod). Other services are not read: `ctrl+g` follows a request across services. Not available from a correlation search.
- **Pairing.** A reply is paired with the latest unpaired request before it of the same rule, pod and `pair_by` values. A line missing one of them is never paired: it shows alone, a request as `no reply`, a reply with `(request before the loaded lines)`. Use a key that identifies one exchange (a correlation id); `thread` is right only for a client that waits for each reply on its thread.
- **Parent.** The calls are drawn under the request only when the service received the trace once in the lines read: then every call it made for the trace was for that request. Received twice (a retry, a second hop through the service), or not in the lines, the requests and calls are listed side by side under the trace, without a parent.
- **Durations** are the ones logged. Without one, the time between the request and the reply lines is shown with `~`. A call without a reply is drawn to the end of the tree.
- **Status.** `5xx`, or a reply logged as an error, is drawn as failed; `4xx` as rejected. Other values are shown as logged.
- **Bodies** are shown as logged: JSON pretty printed (whitespace only), anything else as is. A body cut by the library stays cut. A long body scrolls: the cursor walks its rows, and `enter` on one zooms the line it was read from.
- **The reply to the caller.** When the service received the trace once and its reply has a JSON body, that body is drawn at the end of the tree (`← reply to the caller`), so the flow reads from the request to what the caller got back; `enter` on it zooms the reply's line.

In the zoom of a line, a field whose whole value is a JSON object or array (a `request_body` logged beside the reply's body, whatever its name) is pretty printed like the body, under `JSON   pretty printed from the field <name>`.

## 9. `layouts/<name>.yaml`

A layout says how to **draw** the lines of the formats that name it.

```yaml
version: 1
stream:
  time_format: "15:04:05.000"
  columns:
    - { name: time,   key: t, show: "{time}",                      role: time }
    - { name: level,  key: l, show: "{level|right:5}",             role: level }
    - { name: thread, key: h, show: "[{thread|last:15}]", width: 17, align: right, role: thread, hide_below: 140 }
    - { name: class,  key: c, show: "{logger|abbrev:30|left:30}",  role: logger, hide_below: 110 }
    - { name: trace,  key: x, show: "{trace_id|last:8}",           role: dim,    visible: false }
  separator: { text: ": ", after: [thread, class] }
zoom:
  time_format: "2006-01-02T15:04:05.000Z07:00"
  columns:
    - { name: time, show: "{time}", role: time }
    - { name: level, show: "{level|right:5}", role: level }
    - { name: app, show: "[{app}]", role: dim }
  separator: { text: ": " }
stack:
  framework_prefixes: [java., jakarta., org.springframework.]
```

A drawn line is:
1. the pod id, which belongs to Huginn (`I` cycles it, `p` in the picker);
2. the **columns** in order, each followed by one space;
3. the **separator**;
4. the **message**.

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `version` | int | yes | Must be `1`. |
| `stream` | line | yes | The line on the logs screen. |
| `zoom` | line | | The first line of the zoom view (`enter`). Default: the stream line. |
| `stack.framework_prefixes` | list | | Stack frames starting with one of these prefixes are framework code and dimmed in zoom; the others are your code, in bold. A module prefix such as `java.base/` is ignored. |

A **line** has:

| Key | Type | Req. | Default | Meaning |
|---|---|---|---|---|
| `time_format` | string | | `15:04:05.000` | How `{time}` is written, as a Go reference layout (see below). |
| `columns` | list | yes | | At least one column. |
| `separator.text` | string | | | Text between the columns and the message, for example `": "`. |
| `separator.after` | list | | | Show the separator only when one of these columns is shown. Default: whenever any column is shown. |

A `time_format` is written as the reference date **Mon Jan 2 15:04:05 MST 2006** laid out the way you want. Its parts are:
- `2006` year, `01` month, `02` day;
- `15` hour, `04` minutes, `05` seconds, `.000` milliseconds;
- `Z07:00` time zone.

So `15:04:05.000` gives `19:12:40.104`.

A **column** has:

| Key | Type | Req. | Default | Meaning |
|---|---|---|---|---|
| `name` | string | yes | | Unique in its line. It is shown in the columns picker and the status bar, and used by `separator.after` and `ui.yaml` `log_columns`. The same name in several layouts is one column for the picker and `c`. |
| `show` | template | yes | | What the column shows (see below). |
| `role` | `time`, `level`, `thread`, `logger`, `pid`, `dim`, `plain` | | `plain` | Colour from the theme. Layouts never contain colours, so every theme and `NO_COLOR` work. `time` and `level` also have behaviour, described after this table. |
| `key` | one character | | | Stream only: the letter toggling the column in the columns picker (`C`). `p`, `z`, `r` and `f` are taken by the picker. |
| `hide_below` | int | | | Stream only: the column is hidden automatically when the terminal is narrower than this many cells, until you choose columns yourself. |
| `visible` | bool | | `true` | Stream only: `false` keeps the column hidden when a logs screen opens; the picker shows it. |
| `width` | int | | `0` | Pads the whole column, literals included, to this many cells. `[{thread\|last:15}]` with `width: 17` draws `[main]` and then the padding, where `[{thread\|last:15\|right:15}]` would draw `[           main]`. `0` adds no padding. |
| `align` | `left`, `right` | | `left` | Where the text goes when `width` pads it: `left` puts the padding after the text, `right` before it. |

What `role` changes besides the colour:
- **`time`:** `ctrl+t` switches the format of these columns (local, UTC, relative) and shows them again if they were hidden.
- **`level`:** when every `level` column is hidden, WARN messages take the warning colour so the level stays visible.
- **`time` and `level` together:** the focus layout (`z`) keeps these columns and hides the others.

`c` hides the stream columns one by one **in the order of the file**, then shows them again.

### Templates

A template is text with placeholders:

```
[{thread|last:15|right:15}]
```

- A **placeholder** is `{field|filter|filter…}`. `field` is a standard field (`time`, `level`, `logger`, `thread`, `message`, `trace_id`, `app`, `pid`) or `field:<path>` for any other field of the line (`{field:http.status}`, `{field:req.method}`).
- `{level}` is written `ERROR`, `WARN`, `INFO`, `DEBUG`, or `-` when unknown.
- `{time}` follows `time_format` and the current timestamp mode (`ctrl+t`).
- Write `{{` and `}}` for literal braces.

Filters, applied left to right:

| Filter | Effect | Example |
|---|---|---|
| `left:N` | pad with spaces to N, text on the left | `{logger\|left:30}` |
| `right:N` | pad with spaces to N, text on the right | `{level\|right:5}` gives ` WARN` |
| `first:N` | keep the first N characters | `{trace_id\|first:8}` |
| `last:N` | keep the last N characters | `{thread\|last:15}` gives `nio-8080-exec-7` |
| `abbrev:N` | shorten a dotted name to N like Logback's `%logger{N}`; a name still too long after that is cut on the left behind `…` | `io.gimle.payment.Gateway` gives `i.g.payment.Gateway` |
| `upper`, `lower` | change case | `{level\|lower}` |
| `default:x` | use `x` when the field is empty | `{logger\|default:-}` |

Two rules for columns:
- **A column whose fields are all empty is left out, with its space.** For example, `[{app}]` disappears when there is no app name. A `default` filter keeps the column.
- **Lines no format could parse keep only the columns that use nothing but `{time}`**, followed by the raw text.

## 10. `kafka/<name>.yaml`

Optional. A Kafka profile says **where the Kafka settings of some repositories are** and **which topics to show**, so Huginn can list the records of those topics, read only. Without a `kafka/` folder, nothing about Kafka exists in Huginn.

The Kafka screens are opened with key `M` on the services screen (see the README). To check a profile from a shell, without the TUI nor a Kubernetes cluster: `huginn kafka check <repo> -e <env>` lists the topics and why any cannot be read; `huginn kafka read <repo> <topic>` prints its records. With `--demo`, `examples/config/kafka/demo.yaml` lists topics of the demo services and records are generated. The brokers must be reachable from your workstation (VPN, private network): Huginn connects directly, as any Kafka client on your machine would.

**Read only, always.** Huginn never joins a consumer group, never commits an offset, never produces and never creates a topic. No key of this file can change that. Reading does not take records away from the services that consume them.

**Which profile applies?** Profiles are tried **in file name order**. The first whose `match` accepts the repository wins, as for `formats/`. The environment is the one Huginn runs on (`huginn rec`, `-e`, `ctrl+e`); it is written `{env}`.

```yaml
version: 1

match:
  repos: ["*"]
  files: ["{repo_dir}/deploy/overlays/{env}/secrets/kafka.env"]

sources:                                   # merged in order, the last one wins
  - file: "{repo_dir}/deploy/base/kafka.env"
  - file: "{repo_dir}/deploy/overlays/{env}/kafka.env"
    optional: true
  - file: "{repo_dir}/deploy/overlays/{env}/secrets/kafka.env"
    sops: true

vars:
  account: APP

connection:
  bootstrap: ${KAFKA_BOOTSTRAP_SERVERS}
  security: ${KAFKA_SECURITY_PROTOCOL:-plaintext}
  sasl:
    mechanism: scram-sha-512
    username: ${{account}_USERNAME}
    password: ${{account}_PASSWORD}
  tls:
    ca: "{repo_dir}/src/main/resources/truststore.p12"
    ca_password: ${{account}_TRUSTSTORE_PASSWORD}

topics:
  discover: ["KAFKA_TOPIC_*"]

repos:
  orders:
    vars: { account: ORDERS }
    topics:
      consume: ["${KAFKA_TOPIC_ORDERS_IN}"]
      produce:
        - { name: "${KAFKA_TOPIC_ORDERS_OUT}", vars: { account: ORDERS_OUT } }
```

Every path, key name and topic above is an example: write those of your repositories. Huginn has no default for any of them.

### Placeholders and references

Two kinds of references, always replaced in this order:

| Written | Replaced by |
|---|---|
| `{env}` | The environment Huginn runs on. |
| `{repo}` | The repository name. |
| `{repo_dir}` | The repository folder: `repos_root` of `huginn.yaml` followed by the repository name, or the repository's `path` under `repos:`. |
| `{name}` | A variable of `vars` (lower-case letters, digits, `_`). |
| `${KEY}` | The value of `KEY` in the merged `sources`. A key that is missing is reported on the topic that needs it. |
| `${KEY:-default}` | The same, with a value used when the key is missing or empty. |
| `env:VAR` | The whole value read from the environment variable `VAR` of your shell, for credentials of your own. |

So `${{account}_PASSWORD}` reads `ORDERS_PASSWORD` when `account` is `ORDERS`. `$$` writes a literal `$`.

**Quoting**: a value that **starts** with `{` (such as `"{repo_dir}/x.env"`) and every reference written **inside** `[ ]` or `{ }` must be quoted: `consume: ["${TOPIC}"]`.

### Keys

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `version` | int | yes | Must be `1`. |
| `match.repos` | list of globs | | Repositories this profile applies to. Empty means any. A repository listed under `repos:` is accepted too. |
| `match.files` | list of path globs | | The profile applies only when each glob matches at least one existing file. Huginn only checks that the files exist: nothing is read or decrypted until the Kafka screen opens. Use it so that only repositories with Kafka settings in the current environment get a Kafka screen. |
| `sources` | list | | Dotenv files read in order and merged; a key in a later file replaces the earlier value. |
| `sources[].file` | path | yes | A dotenv file: `KEY=VALUE` lines; blank lines and `#` comments are skipped, `export ` is ignored, quotes around a value are removed. A glob must match exactly one file. |
| `sources[].sops` | bool | | Decrypt the file with `sops` first. The decrypted content stays in memory. |
| `sources[].optional` | bool | | A missing file is skipped instead of being an error (an overlay that does not exist for every environment). |
| `vars` | map | | Variables written `{name}`. `env`, `repo` and `repo_dir` are reserved. Their values are used as written. |
| `connection.bootstrap` | string | yes | Brokers, `host:port`, comma separated. |
| `connection.security` | string | yes | `plaintext`, `ssl`, `sasl_plaintext` or `sasl_ssl`; case is ignored, so `SASL_SSL` read from a file works. |
| `connection.sasl.mechanism` | string | with `sasl_*` | `plain`, `scram-sha-256` or `scram-sha-512` (case ignored). |
| `connection.sasl.username`, `password` | string | with `sasl_*` | |
| `connection.tls.ca` | path | | Certificates trusted for the brokers: a PEM file (`.pem`, `.crt`, `.cer`) or a PKCS12 file (`.p12`, `.pfx`) such as a Java truststore. A glob must match exactly one file. Without it, the system's certificates are trusted. |
| `connection.tls.ca_password` | string | | Password of a PKCS12 file. |
| `topics.consume`, `topics.produce` | list | | Topics the services consume or produce, shown in two groups. |
| `topics.list` | list | | Topics without a direction. |
| `topics.discover` | list of globs | | Globs on the keys of the sources: the value of each matching key is a topic (a value with commas gives several). |
| `repos.<repo>.path` | path | | The repository folder when it is not `repos_root/<repo>`. |
| `repos.<repo>.enabled` | bool | | `false`: no Kafka screen for this repository. |
| `repos.<repo>.vars`, `connection` | | | Merged over the profile's, key by key: changing `tls.ca` keeps the profile's `sasl`. |
| `repos.<repo>.sources` | list | | Read after the profile's sources. |
| `repos.<repo>.topics` | | | Added to the profile's topics. |
| `schema_registry` | | | Schema Registry used to decode records written by its serializers. See [Schema Registry](#schema-registry). |
| `repos.<repo>.schema_registry` | | | Merged over the profile's, key by key. |

A topic is a name, or an object `{name, vars}` whose `vars` apply to that topic only, for example another SASL account. Topics can be given a direction or not: a script that does not know whether a service consumes or produces a topic can rely on `discover` alone.

The values that are known when the folder is loaded (`security`, `mechanism`, placeholders, reference syntax) are checked then. The others (files, keys, certificates) are checked when the Kafka screen opens, and a problem is shown on the topic it concerns.

**PKCS12 files**: Java truststores (`keytool`) and keystores are read. A certificate-only PKCS12 file made by `openssl` without Java's trust attribute is not: convert it once with `openssl pkcs12 -in truststore.p12 -nokeys -out ca.pem` and point `tls.ca` to the PEM file.

### Schema Registry

Records written by Confluent's serializers (Avro, JSON Schema) start with a `0` byte and a 4-byte schema id. Without `schema_registry`, the Kafka screens show them as `schema <id>, N B` with a hex dump. With it, Huginn reads each writer schema from the registry by id, as the Java `KafkaAvroDeserializer` does, and shows the record as JSON. It only reads the registry: no schema is ever registered.

```yaml
schema_registry:
  url: ${SCHEMA_REGISTRY_URL}
  basic_auth:                          # or bearer_token, not both
    username: ${SR_USERNAME}
    password: ${SR_PASSWORD}
  tls:
    ca: "{repo_dir}/src/main/resources/truststore.p12"
    ca_password: ${SR_TRUSTSTORE_PASSWORD}
  decode: [value]                      # the default; [key, value] for Avro keys too
  timeout: 10s
```

| Key | Type | Req. | Meaning |
|---|---|---|---|
| `url` | string | yes | Base URL of the registry, `http://` or `https://` (Java: `schema.registry.url`). |
| `basic_auth.username`, `password` | string | | Basic authentication (Java: `basic.auth.user.info`). Both or neither. |
| `bearer_token` | string | | Bearer token (Java: `bearer.auth.token`), instead of `basic_auth`. |
| `tls.ca`, `tls.ca_password` | path, string | | Certificates trusted for the registry, as `connection.tls`. Without them, the system's certificates. |
| `decode` | list | | `value` (the default), `key`, or both. List `key` only when keys are written by a Schema Registry serializer (Java: a key deserializer): a key that is a big-endian number also starts with a 0 byte. |
| `timeout` | duration | | Time allowed for one request to the registry. Default `10s`. |

On the Kafka screens:
- a decoded value reads `avro 7 · {"orderId":"ord-1",…}` (JSON Schema: `json 9 · …`); zoom names the schema (`avro, schema 7 (com.example.OrderCreated)`) above the indented JSON;
- Avro is shown in Avro's JSON encoding, as `kafka-avro-console-consumer` prints it (fields in schema order, a union value wrapped in its branch: `{"string": "gift"}`), with readable logical types: decimals as exact strings (`"12.50"`), timestamps, dates and times in ISO 8601, other bytes as `0x…` hex;
- a record that cannot be decoded keeps its bytes and says why (`schema 404, 6 B · registry answered 404 Schema not found`); each distinct registry problem is also said once in the status bar, never once per record;
- `D` shows the records as their bytes, reading the topic again, and back;
- a value larger than `kafka.max_value_bytes` is cut before it could be decoded, and says so.

From a shell, `huginn kafka read` prints decoded records too (`--raw | jq .` gets their JSON), `--no-decode` their bytes; `huginn kafka check` also checks the registry and its credentials, and fails when it cannot be used. With `--demo`, `examples/config/kafka/demo.yaml` names a registry answered in memory, so decoded Avro and JSON Schema records show.

Schemas are read once per id and kept for the whole run: Kafka screens opened again, on any repository reading the same registry with the same credentials, ask for no schema twice; referenced schemas are read once too. A schema that cannot be read is asked again after 30 seconds. A registry that is unreachable (asked again after 10 seconds) or refuses the credentials (after 30) fails every record at once, instead of a timeout per schema; a network failure or a 502, 503 or 504 is tried once more first. When more than 32 schema ids cannot be read within 30 seconds, typically bytes that only look like a Schema Registry record, the registry is not asked for new ids until then. A decoded value is kept up to `kafka.max_value_bytes`, like any value. Protobuf schemas are not decoded yet: their records are shown as bytes.

Values take placeholders, `${KEY}` references and `env:VAR`, as `connection` does. The Java settings that only matter when producing (`auto.register.schemas`, `use.latest.version`, subject name strategies) have no equivalent: Huginn never produces.

### Limits: `huginn.yaml` `kafka:`

Optional, the same for every profile.

| Key | Default | Meaning |
|---|---|---|
| `kafka.tail_records` | `100` | Records per partition loaded by the tail (key `0`). 1 to 10 000. |
| `kafka.max_records` | `20000` | Records kept per Kafka screen; the oldest are dropped first. |
| `kafka.max_buffer_bytes` | `64MiB` | Bytes of keys, values and headers kept per Kafka screen; the oldest records are dropped first. |
| `kafka.max_value_bytes` | `256KiB` | A larger key or value is kept truncated, with its real size shown. At most `max_buffer_bytes`. |
| `kafka.fetch_max_bytes` | `1MiB` | Bytes per fetch response. |
| `kafka.partition_fetch_max_bytes` | `256KiB` | Bytes per partition per fetch response. |
| `kafka.connect_timeout` | `10s` | Time to reach a broker and authenticate. |
| `kafka.request_timeout` | `30s` | Time allowed for one request. |
| `kafka.client_id` | `huginn` | Client id, so the brokers' operators recognise Huginn. |
| `kafka.isolation` | `read_uncommitted` | `read_uncommitted` shows every record; `read_committed` hides aborted transactions. Key `i` switches it. |

Sizes are a number of bytes or a number followed by `KiB`, `MiB` or `GiB`. Durations use Go's notation: `500ms`, `10s`, `1m`.

**Shared quotas**: when the credentials are the application's own, the brokers may count Huginn's reads against the same quota as the application's pods. The limits above keep reads small; Huginn reads only when asked (the tail, a window, or `f` to follow).

## 11. `releases.yaml`

Optional. It turns on the **COMMIT** line of the services preview: **which commit runs** in the current environment, its subject, who deployed it, and how many commits of the trunk are not deployed yet. With trunk-based development a version or a date does not say which code is live; the commit does.

```
COMMIT     9f03b11c  fix(payment): retry 3DS callback on timeout  · jdoe, pipeline #48211  · 12 not deployed on origin/HEAD
```

**How the running commit is found** (read only, GitLab REST API v4, `GET` requests only):

1. The pods give the **digest** of the image they run (`sha256:…`), from their status.
2. Huginn reads the newest **successful deployments** of the environment (`gitlab.environment` of [`environments.yaml`](#4-environmentsyaml)), a few at a time.
3. For each, the log of the **promote job** of its pipeline (`gitlab.job`) is searched for that digest. The first deployment whose log prints it **is** the running release: its commit is proven, not guessed.
4. When none of the last `max_deployments` does (a rollback older than that, or an image set by hand), the line says `not a recent <env> release`, and the commit is **guessed** from the image tag: a part of the tag that is a commit id (`2.14.3-9f03b11`), or a git tag named like it (`2.14.3` or `v2.14.3`). A guess is shown only when GitLab confirms that commit exists, and is marked `≈`.

The GitLab project of a repository is read from its clone, `repos_root/<repository>`: the URL of its `remote` (`origin` by default), read from its `.git/config` file. Nothing is configured per repository. **No git command runs**: everything else comes from GitLab's API, with the same token.

**"Not deployed"** counts the commits of `compare_ref` (default `origin/HEAD`, the project's default branch) that the running commit lacks, as GitLab says it now: never a stale local copy. `not on origin/HEAD` means the running commit is not on the trunk at all (a hotfix branch, a force-push). A number with `+` (`1000+`) is a lower bound: Huginn counts at most 1 000 commits (10 pages of 100). The count is asked again only when the trunk gets a new commit. When GitLab cannot be reached (VPN off), there is no count; a release already found keeps its commit for the session. Your clone is only read (its `.git/config`), never written.

**A merge commit shows the change, not the merge.** When the running commit has two parents (GitLab generated its message, `Merge branch … into …`), the line shows the subject and author of the newest commit the merge brought in that is not itself a merge, as `git log` lists it; the SHA stays the merge commit that runs, and the count is unchanged. One extra request per distinct merge, kept for the session; when GitLab has nothing else to show, the merge's own message stays. Nothing to configure: a merge is recognised by its parents, never by its message.

GitLab calls used for the commit details: the project (its default branch, once an hour), the trunk's tip, `repository/commits` over a revision range (also the newest real commit of a merge), listed and counted page by page (per path for a monorepo; usually one page), `repository/merge_base` (on the trunk or not), and for guesses `repository/commits/:sha` and `repository/tags/:tag`. Only documented behavior is relied on: the `X-Total` header is not (GitLab leaves it out of large lists).

```yaml
version: 1
provider: gitlab
token: {file: .env, key: GITLAB_TOKEN}
# url: https://gitlab.example.com     # default: https:// and the host of each clone's remote
# per_page: 5
# max_deployments: 20
# compare_ref: origin/HEAD
repos:                                 # exceptions
  platform:                            # a monorepo: several services in one GitLab project
    max_deployments: 60
    workloads:
      payment-service:
        paths: [services/payment/, libs/common/]
        job: {prd: promote-payment-prd}
```

| Key | Type | Req. | Default | Meaning |
|---|---|---|---|---|
| `version` | int | yes | | Must be `1`. |
| `provider` | `gitlab` | yes | | Where deployments are recorded. |
| `url` | string | | `https://<host of the remote>` | Base URL of GitLab, when it is not the host of your clones' remote (an SSH host, another port). |
| `token.file`, `token.key` | string | yes | | The dotenv file of the config folder holding the token, and its key: a line `GITLAB_TOKEN=glpat-…` in `.env`. A personal or project access token with scope **`read_api`** and the role **Reporter** or above (job logs need it). It is read when needed, so a token added or renewed while Huginn runs is used at once. |
| `remote` | string | | `origin` | Remote of each clone naming its GitLab project, read from the clone's `.git/config`. |
| `per_page` | int | | `5` | Deployments read per request, newest first (1 to 100). |
| `max_deployments` | int | | `20` | Deployments searched before `not a recent release`. |
| `max_log_bytes` | size | | `20MiB` | A job log is read up to this size. Logs are streamed and never kept. |
| `compare_ref` | string | | `origin/HEAD` | Branch the running commit is compared with: `<remote>/HEAD` (the project's default branch) or `<remote>/<branch>`. |
| `refresh` | duration | | `1m` | How old a `not a recent release` answer may get before the deployments are searched again. At least `10s`. |
| `repos.<repo>.compare_ref`, `.max_deployments` | | | | The same, for one repository. |
| `repos.<repo>.environment.<env>`, `.job.<env>` | string | | | GitLab environment or job for one Huginn environment, instead of `environments.yaml`'s. Same placeholders. |
| `repos.<repo>.workloads.<workload>.paths` | list | | | **Monorepos:** the folders of this workload's code. Only the commits touching them count as not deployed. A workload of a monorepo without `paths` shows `N commits on origin/HEAD since` instead of `not deployed`, since other services' commits are counted too. |
| `repos.<repo>.workloads.<workload>.environment.<env>`, `.job.<env>` | string | | | GitLab environment or job of one workload. |

**Monorepos.** When several services share a GitLab project, their deployments mix. Matching by digest tells them apart, so a deployment is never taken for another service's. Name the job after the workload (`job: promote-{workload}-prd`) so that the other services' deployments are skipped **without reading their log**, and raise `max_deployments` for that repository.

**Keeping the token safe.** The config folder is meant to be shared in git (§13): put `.env` in its `.gitignore`, and make it readable by you only (`chmod 600 .env`). At start, Huginn warns in the status bar when the file is readable by other users, or when the folder has a `.git` and its `.gitignore` has no line ignoring the file (`.env`, `/.env`, `*.env`, `.env*`; read without git, so a file ignored only by a parent folder or a global excludes file is also reported: add the line to silence it). The token is never logged, shown, or written anywhere else, and requests are never sent to another host than GitLab's (a redirect to another host is refused).

**Cost.** Only the service the cursor rests on is looked up, in the background, and a found release is kept for the session (a digest never changes release). Running the latest release costs one list of deployments and one log; the commit details 3 to 4 small requests the first time, then one a minute (the trunk's tip) while the service stays selected. No process is started and nothing is written to disk.

**Without a token, or with GitLab unreachable**, the line says why (`no GitLab token (.env GITLAB_TOKEN)`, `GitLab refused the token`, `GitLab unreachable`) The rest of Huginn is unaffected.

## 12. Errors

Every problem of the folder is listed at once, sorted by file and position. The location is `file:line:column` of the key concerned, or just the file when the problem is the file itself:

```
huginn: the config folder ~/work/acme-huginn has 5 errors (see docs/CONFIG.md):
  enviroments.yaml           unexpected file (did you mean environments.yaml?)
  environments.yaml          missing file (required)
  layouts/spring.yaml:9:31   stream.columns[1].show: unknown filter "rigth" (filters: left:N, right:N, …)
  services.yaml:9:1          unknown key "resolver" (did you mean "resolve"?)
  ui.yaml:4:3                keymap: unknown action "folow" (actions: see docs/CONFIG.md, ui.yaml)
```

| Message | Fix |
|---|---|
| `missing file (required)` | Create the file (see [the folder](#2-the-folder)). |
| `unexpected file` / `unexpected entry` | Rename it (a suggestion is given) or remove it. Only `.yaml` files go in `formats/` and `layouts/`. |
| `version: must be 1` | Start the file with `version: 1`. |
| `unknown key "x" (did you mean "y"?)` | Fix the spelling, or remove a key that does not exist. |
| `cannot unmarshal …` | Wrong type: a list where a string is expected, text where a number is expected. |
| `missing required key "x"` | Add the key (the tables above mark required keys). |
| `"x" is not one of: …` | Use one of the listed values. |
| `default_env: "x" is not in environments.yaml` | Use an environment defined in `environments.yaml`. |
| `set namespaces or namespace_from` | Give exactly one of the two. |
| `the labels rule needs label_keys` (and similar) | A rule listed in `resolve` needs its settings. |
| `pattern: invalid regular expression` | Fix the regex. Quote it with single quotes in YAML. |
| `missing group (?P<message>…)` | A regex format needs a `message` group. |
| `layout: "x" is not a file of layouts/` | Create `layouts/x.yaml` or fix the name. |
| `unknown field` / `unknown filter` in a template | See [Templates](#templates). |
| `key "p" is used by the columns picker` | Pick another letter; `p`, `z`, `r` and `f` are taken. |
| `is already the name of` / `is already the key of` | Column names and keys must be unique in a line. |
| `unknown placeholder {x}` | Use `{env}`, `{repo}`, `{repo_dir}` or a variable defined in `vars`. |
| `malformed reference` | Write `${KEY}` or `${KEY:-default}`; quote the value inside `[ ]` or `{ }`. |
| `{repo_dir} needs repos_root` | Set `repos_root` in `huginn.yaml`, or a `path` for the repository. |
| `sasl_ssl needs sasl.username` (and similar) | A SASL protocol needs the mechanism, user name and password. |
| `schema_registry: missing required key "url"` | A `schema_registry` section, in a profile or a repository, needs the registry's `url`. |
| `is not an http or https URL` | Write the registry's base URL, such as `https://schema-registry.example:8081`. |
| `set basic_auth or bearer_token, not both` / `set both username and password` | Choose one way to authenticate to the registry, complete. |
| `logger pattern "x" matches every logger` / `* is only allowed at the end` / `contains a space` | A `mute.loggers` pattern is a logger name or a prefix ending in `*`, such as `com.example.metrics.*`. |
| `"x" is already mute.loggers[n]` | Remove the duplicate pattern. |
| `muting loggers needs fields.logger` / `needs a group (?P<logger>…)` | Tell the format where the logger is, or remove `mute`. |
| `the plain decoder reads no logger to mute` | `mute` needs a `json` or `regex` format. |
| `keep needs mute.loggers` | `mute.keep` applies to muted loggers: list some, or remove `keep`. |
| `releases.yaml needs repos_root` | Set `repos_root` in `huginn.yaml`: the clones give each repository's GitLab project. |
| `unknown placeholder {x} (use {repo} or {workload})` | GitLab names may only use `{repo}` and `{workload}`. |
| `is not origin/HEAD or origin/<branch>` / `is not a remote name` | `compare_ref` is the remote, a slash, then `HEAD` or a branch (`origin/main`); `remote` is a plain name such as `origin`; no `..`, no leading `-`. |
| `token.file: must be a file of the config folder` | Put the dotenv file in the config folder, e.g. `.env`. |
| `usage.refresh: "x" is not a duration of at least 5s` | Write a Go duration such as `15s` or `1m`; below `5s` is refused to spare the API server. |
| `usage.thresholds.warn: must be below crit` | Both are percentages of a limit, from `1` to `100`. |

## 13. Your folder in 15 minutes

To have a coding agent (such as GitHub Copilot) draft the folder from your repositories, use the prompt in [`docs/prompts/copilot-config-folder.md`](prompts/copilot-config-folder.md), then check its result with the steps below.

1. **Copy the closest example**: `cp -r examples/config ~/work/acme-huginn`, or `config-node`, or `config-nginx`.
2. **Environments**: in `environments.yaml`, put your kube contexts (`kubectl config get-contexts`) and namespaces, then set `default_env` in `huginn.yaml`.
3. **Repositories**: look at a workload's labels (`kubectl get deploy <name> --show-labels`). If one of them names the repository, put its key in `label_keys` of `services.yaml`. Otherwise use an `explicit` list.
4. **Sidecars**: list your injected containers in `containers.yaml` (`kubectl get pod <pod> -o jsonpath='{.spec.containers[*].name}'`).
5. **Format**: copy one real line (`kubectl logs <pod> -c <container> --tail 1`).
   - If it is JSON, map each standard field to the key that holds it in `formats/<name>.yaml`. Put the metadata you never want on screen in `hidden`.
   - If it is text, write a `regex` format and test the pattern on your line.
   - If some loggers only add noise (connection pool state, resource snapshots), list them under `mute.loggers` ([Muted loggers](#muted-loggers)). Open the logs and check that help (`?`) counts lines for each pattern: one that stays at 0 is likely misspelled.
6. **Layout**: start from `layouts/spring.yaml` and adapt the columns, keeping only what helps you read. Name the layout in the format's `layout` key.
7. **Check**: run `huginn --config ~/work/acme-huginn`. Fix what it reports; every problem is listed at once, with its line. Then open a repository and compare a few lines with `kubectl logs`.
8. **Share**: commit the folder to a git repository for your team. Personal choices stay in `ui.yaml`, so each person can keep their own.
