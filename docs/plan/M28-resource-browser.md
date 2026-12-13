# M28 — Resource browser: any resource type, its detail and relations, events, nodes and storage, an overview, a dependency tree, access and a configuration report  (status: built, phases 1 to 9 except node usage and 8b; D-100, D-101; not yet run on a real cluster)

**Question it answers:** "Beyond my services and their logs, what else is in this environment's namespaces, what does it look like, what is it connected to, and what looks wrong?" — read only, in the style of the screens Huginn already has.

**Builds on, changes nothing of:** D-004 and D-034 (namespaced reads, one clientset per context, read-only verbs checked by a test), D-035 (permanent errors and the domain error kinds `ErrForbidden`, `ErrNotFound`), D-076/D-080 (the usage screen: a screen that polls only while open and keeps the services' own snapshot), D-095/D-096 (table heads, bars), D-099 (frames: a new screen draws into `w×h` and works in every layout).

**Read only.** Every request this design adds is a `get`, `list` or `watch`, with one open question (§9, RBAC) that the owner decides. Nothing here changes an object.

**Not checked against a real cluster.** The reader is tested against a fake API server driven by the real client-go code, and every screen against the demo adapter and the real wiring (`internal/bootstrap/browse_e2e_test.go`). D-100 records what the spike found and what is still to be seen on the lab cluster.

**What was built, and what was not.** Built: the generic reader (phase 1), the object screen with links and events (2), the events list (3), storage and nodes with the no-access panel and typed sections (4), the overview (5), the dependency tree (6), configured relations for custom resources (7), roles and bindings with the rules in words (8a), the configuration report (9). Not built: node usage against capacity (the optional step of §6.5: it needs node samples from the Metrics API), and 8b, the access review, which stays excluded (D-100). Decision 5 of §14 was taken as recommended.

---

## 1. Requirements

| # | Requirement | Where it comes from |
|---|---|---|
| R1 | **Any resource type** by typing its name or short name (`:pods`, `:deploy`, `:svc`, `:ing`, `:cm`, `:pvc`, `:node`, `:events`) **and custom resources**, without a list of kinds in Huginn's code. | owner |
| R2 | A **detail** and a **YAML** view of any object; the detail shows more than today's preview panel. | owner |
| R3 | **Related-resource navigation**: a deployment to its pods, a pod to its node or its owner. | owner |
| R4 | An **events screen** for the whole environment, not only the pod under the cursor. | owner |
| R5 | **Node and storage views**: node capacity, the pods on a node, PVs, PVCs, StorageClasses. | owner |
| R6 | An **overview** (pulse) and a **dependency tree** (xray) of one object. | owner |
| R7 | **Who can do what** (RBAC). | owner |
| R8 | A **report of suspect configuration** (sanitizer). | owner |
| R9 | **Consistent with Huginn**: same table heads and colors, same keys for the same things (`/` filter, `s` sort, `p` preview, `enter` open, `esc` back, `?` help, `y` copy), same frames and themes, same error panels, a `--demo` that shows all of it. | owner |
| R10 | **Read-only and least privilege**: namespaced reads first (a narrow role is the norm, D-004); a kind the user cannot read says so on its own screen and breaks nothing else. | CLAUDE.md, D-034 |
| R11 | **No secret on screen.** | architecture rule 10 |
| R12 | Nothing application-specific in code; what a team may want to change (hidden kinds, redaction, rule thresholds) is in the config folder. | CLAUDE.md |

---

## 2. What Huginn has that this design reuses

| Existing | Reused for |
|---|---|
| `ports.ClusterClient` and its adapter (one clientset per context, `mapErr`, `namespaced()` errors) | the reader's access, error kinds, the verb test |
| `Scope{Context, Namespaces}` and the environments | which namespaces every list covers |
| `SharedCatalog`'s snapshot (pods and workloads of the environment, already watched) | the overview's counts for pods and workloads: **no extra read** |
| `table`, `headBand`, `sectionRule`, `statusMark`, the theme styles | every list |
| `zoomScreen` (`p` raw view, `enter`/`esc`, scroll, `/` search) and the payload pretty-printer | the YAML and detail views |
| `requestScreen` (a tree with a cursor) | the dependency tree |
| `usageScreen`'s polling, "no access" row and `usage.enabled` | refresh while open, per-namespace errors, the switch |
| `domain.Redactor` and `ui.redact` | redaction of what the new views show |
| `envPicker` popup | the kind picker (completion of the `:` prompt) |
| `demo` adapter | synthetic objects, so `--demo` and the goldens cover every screen |

---

## 3. The idea that keeps the code small: ask the server how to print

For any kind, the API server can return a **Table**: the column titles and one row of cells per object, the same columns `kubectl get` shows, with the rows' object metadata. The header is `Accept: application/json;as=Table;g=meta.k8s.io;v=v1`. Because the server owns the columns:

- Huginn needs **no per-kind column code** and gets the right columns for every built-in kind and for each custom resource that defines them (confirmed in the docs: a CRD without a mapping gets only `Name` and `Created At`).
- A list is **cheap**: cells are strings, not full objects. The full object is fetched only when one is opened.
- For relations and the dependency tree, a **metadata-only** list (`as=PartialObjectMetadataList`) carries labels and owner references without `spec` or `status`.

Kind discovery (names, short names, scope, verbs) comes from the API's **discovery** endpoints, cached per context for a few minutes. Aliases such as `deploy` or `svc` are the server's short names, not a table in Huginn.

**Consequence to accept:** a custom resource without printer columns shows a name and an age. Its detail view (conditions, owner chain, events) is where it is read.

---

## 4. Options considered

| | Option | For | Against |
|---|---|---|---|
| A | **Generic reader**: discovery + Table/metadata requests + one `get` for the detail; relations from owner references and a small table of core links | any kind and CRD with no per-kind code; small; matches "mechanisms in code, knowledge in config" | columns and wording are the server's; a CRD without columns is bare; needs `dynamic`/`discovery`/REST packages (size to measure, D-034 counts binary size) |
| B | **Typed screens** for the 10 kinds asked, hand-drawn | best looks per kind | does not meet R1 (CRDs, any kind); 10 screens to keep up with API versions |
| C | **A and B**: generic for all, typed *summary lines* for a few kinds in the detail (pod containers, node capacity) | the common kinds read well | more code; start with A, add only where a real use shows the gap |

**Recommendation: A**, with C's typed summaries added per kind only when asked (nodes and PVCs in phase 4 are the first).

---

## 5. How a user moves

```
services ──:──▶ kind prompt ─▶ list of that kind ──enter──▶ object ──enter on a relation──▶ another object
   │                 ▲                │                          │
   │                 └── picker ──────┘                          ├─ p  YAML ⇄ detail
   └── u usage, M kafka (as today)                               └─ x  dependency tree
```

- **`:`** opens a prompt at the bottom (the filter prompt's place and style). Typing completes from discovery: `po` offers `pods`; `Tab` accepts; `enter` opens the list. An unknown word says "no such kind" and lists the nearest. The same `:` works from the services screen and from every browser screen.
- **Breadcrumbs**: `services › pods › payment-7d9f…`. `esc` goes back one level, as everywhere.
- **Namespaces**: a list covers all the namespaces of the environment; a NAMESPACE column appears when there is more than one. `/` filters as today (`ns:app-rec` is a filter on that column).
- **Keys** (new actions, registered in the action table, in `docs/CONFIG.md` and in every help):

| Action | Default key | Where | Does |
|---|---|---|---|
| `command` | `:` | every screen | open the kind prompt |
| `object_yaml` | `p` | object | detail ⇄ YAML (like the raw JSON of the zoom) |
| `xray` | `x` | list, object | dependency tree of the object |
| `events_warnings` | `w` | events list | warnings only (same key as the logs' "warnings and errors") |
| `pulse` | `P` | services | the overview of the environment |
| `sanitize` | `Z` | services | the configuration report |

Keys are per screen, as `v`, `L` and `p` already are (`x` and `P` belong to the logs screen today, `w` to its levels); each new key is checked in phase 1 against the keys of the screen it lives on, and `TestHelpListsEveryKeyOfItsScreen` fails on a clash or a missing line.

`y` copies the YAML or the row (redacted, as copies are today). `s` sorts, `/` filters, `r` reloads. No key of an existing screen changes.

---

## 6. The screens

### 6.1 Resource list (R1, R5)
```
 huginn  REC   services › pods
 NAMESPACE  NAME                      READY  STATUS               RESTARTS  AGE   NODE
 app-rec    catalog-indexer-6c9f-x2k  0/1    ✗ CrashLoopBackOff   23        21m   gke-main-pool-1
 app-rec    payment-service-7d9f-m8q  1/1    ✓ Running            0         3h    gke-main-pool-2
 ...
 PODS  42 · 3 failing 2 pending · sort status · 2 namespaces
```
Columns are the server's. The cell whose title is the object's status is drawn with `statusMark` and the theme's status colors, from a rule on **generic** fields (phase, the `Ready`/`Available`/`Failed` conditions), kept in `domain` and tested. Sorted by health, then name, with group titles alone on their line, as the services screen does since D-096. At most `browse.max_rows` rows (default 2000); beyond that the status bar says "first 2000 of 5310, filter to narrow".

### 6.2 Object: detail and YAML (R2, R3)
```
 services › pods › payment-service-7d9f-m8q
 payment-service-7d9f-m8q ────────────────────────────────────────────
 Pod  app-rec   ✓ Running   age 3h   node gke-main-pool-2   ip 10.4.1.17
 OWNER      ReplicaSet payment-service-7d9f  ▸ Deployment payment-service
 CONDITIONS Ready ✓  ContainersReady ✓  PodScheduled ✓
 LABELS     app=payment-service  pod-template-hash=7d9f
 CONTAINERS app  image …:v2.7.4  ready  restarts 0   requests 200m/256Mi   limits 1/512Mi
 RELATED    Node gke-main-pool-2 · PVC payments-data · ServiceAccount payment · Service payment-service
 EVENTS     (newest first)  Normal Pulled 3h …   Warning BackOff 12m …
```
- **Sections are the generic ones** (header facts from `metadata` and `status`, owner chain, conditions, labels, annotations, related, events). A few kinds add a typed section (containers for pods; capacity for nodes; capacity and binding for PVCs), the option-C step.
- **RELATED lines are selectable**; `enter` opens that object, `esc` returns. A relation to something the user cannot read shows `no access`, not an error screen.
- **YAML** (`p`): the object as stored, without `managedFields`, secret values replaced (§8), scrollable and searchable with `/`, copyable with `y`.
- The services screen's preview panel stays as it is; `enter` on a pod from it can open this object. The two are not merged.

### 6.3 Relations: what links to what (R3)
Three sources, none per application:

1. **Owner references** in `metadata`: the owner chain up and, by scanning the metadata lists of the kinds that are commonly owned (ReplicaSets, Pods, Jobs, EndpointSlices, in the environment's namespaces), the owned objects down. No extra permission beyond listing them.
2. **A table of Kubernetes core links** in `domain` (`relations.go`, tested): pod → node (`spec.nodeName`), pod → PVC (`spec.volumes`), pod → ServiceAccount, pod → ConfigMap/Secret (volumes and `envFrom`), service → pods (`spec.selector`), ingress → services, PVC → PV (`spec.volumeName`), PV → StorageClass, node → pods on it. These are the shape of the Kubernetes API, not of an application, so they are code; each one is a row in a table with its own test.
3. **Configured links** for custom resources (phase 7, optional): `browse.yaml: relations:` names a kind, a field path and the kind it points to. Until then a custom resource has owner references only.

### 6.4 Events (R4)
`:events` opens the events of **all the environment's namespaces**, newest first: LAST SEEN, TYPE, REASON, OBJECT, MESSAGE, COUNT. `w` keeps warnings. `enter` opens the event's object. It polls while open (default every 10 s) with the services' stale marker when a namespace fails. This is the generic list with a typed sort and a typed filter, and the same events merge the preview already uses (`merge`).

*Naming:* "cluster-wide" in the request is read as "across the namespaces of the environment": Huginn does not read cluster-wide (D-004). Events of other namespaces are not shown.

### 6.5 Nodes and storage (R5)
- **PVCs** (namespaced) and **ConfigMaps, Services, Ingresses** work like any list.
- **Nodes, PVs, StorageClasses** are cluster-scoped: a list is a cluster-level `list`. It is tried when the user opens the kind; if the role cannot, the screen is the standard "no access: nodes" panel with the missing permission named (as the usage screen does), and nothing else is affected. No watch, no background read.
- **Node detail** adds capacity and allocatable (CPU, memory, pods), conditions, taints, and **the pods of this environment running on it** (from the services snapshot, no extra read; labelled "pods of REC on this node", since pods of other namespaces are not seen).
- **Node usage** (CPU and memory against capacity) is a second step that extends `MetricsSource` with node samples; it is optional and falls back to `metrics unavailable` as the usage screen does.
- **PVC detail**: phase, capacity, access modes, StorageClass, the PV it is bound to, the pods that mount it.

### 6.6 Overview, "pulse" (R6)
One screen, counts and short bars, for the environment:

```
 PODS         ✓ 38 running  ↻ 2 starting  ✗ 3 failing       ▁▂▂▃▃▂▂▁  (15m)
 WORKLOADS    ✓ 21 ready    ▲ 2 degraded
 EVENTS       12 warnings in 1h   top: BackOff ×7, FailedScheduling ×3
 PVCs         ✓ 9 bound     ○ 1 pending
 NODES        ✓ 6 ready     (no access: nodes) when the role cannot
 CONFIG       4 findings    (from the report, Z)
```
Pods and workloads come from the services snapshot already in memory; events and PVCs are one list per namespace each refresh; nodes only if readable. Each line is a key to its list (`enter`). It reuses the usage screen's sparkline for the short history it keeps in memory (never persisted).

### 6.7 Dependency tree, "xray" (R6)
`x` on an object draws a tree with the request tree's rows and cursor:

```
 Ingress payments
 └ Service payment-service
   └ Deployment payment-service
     └ ReplicaSet payment-service-7d9f
       ├ ✓ Pod payment-service-7d9f-m8q  ── Node gke-main-pool-2
       └ ✗ Pod payment-service-7d9f-x2k
 ConfigMap payment-config · Secret payment-db (mounted)
```
Built from §6.3 with metadata-only lists (cheap). From an object it goes **down** (what it owns, what it selects) and **up** (its owners, what points at it), to a depth of four. `enter` opens the object; a node of the tree whose kind cannot be read is drawn dim with `no access`.

### 6.8 Access, "who can do what" (R7) — see §9
Two views, both read only:
1. **Bindings** (phase 8a, no new permission beyond listing): the Roles, ClusterRoles and their bindings readable in the environment's namespaces, as ordinary lists; the detail of a RoleBinding shows its subjects and the rules of the role it points to, in words (`get, list on pods, pods/log, deployments`).
2. **What I can do here** (phase 8b, **needs the owner's decision**): the API's own review of the caller's rules in a namespace. It is how a screen can say *why* a kind is not readable ("you cannot list nodes") instead of only that it failed.

### 6.9 Configuration report, "sanitizer" (R8)
`Z` runs rules over the objects of the environment and lists findings, grouped by severity with group titles alone on their line:

```
 ✗ ERROR   Service payment-service has no ready endpoint            app-rec
 ▲ WARN    Deployment ledger-writer: container "app" has no memory limit
 ▲ WARN    Pod catalog-indexer-…: image tag is "latest"
 ○ INFO    ConfigMap payment-old is not used by any pod
 REPORT  4 findings in 2 namespaces · 11 rules · 2 excluded by browse.yaml
```
- **Rules live in `domain/lint`**, pure functions over generic objects: no readiness or liveness probe, no resource requests or limits (the usage screen already knows), image tag `latest` or none, restarts above a threshold, a service with no ready endpoint, a PVC pending or an ingress pointing at a missing service, an unused ConfigMap or Secret, a workload at zero replicas, a pod running as root where the security context says so. Each rule has an id (`HG-POD-001`), a severity, a message and a test.
- **What a team may change is data** (`browse.yaml: sanitize:`): rules turned off, a namespace or an object excluded by pattern, thresholds (restart count, tag patterns that are allowed). Nothing about a company's conventions is in code.
- It is a **snapshot** taken when the screen opens and on `r`, never a background job. Findings are advice, not verdicts: the screen says "report", not "errors".

---

## 7. Where it lives (hexagonal)

| Layer | Adds |
|---|---|
| `core/domain` | `ResourceKind` (group, version, name, short names, namespaced, verbs), `ObjectRef`, `ResourceTable` (columns, rows of cells, row refs), `Object` (metadata, owner refs, conditions, labels, the stored form as redacted text), `Health` (generic, from phase and conditions), `relations.go`, `lint/` (rules and findings), `Event` already exists |
| `core/ports` (driven) | `ResourceReader`: `Kinds(ctx, scope)`, `List(ctx, scope, kind, opts) (ResourceTable, error)`, `Metadata(ctx, scope, kind)`, `Get(ctx, scope, ref) (Object, error)`, `Events(ctx, scope)`. Read only; errors mapped to domain kinds. Contract suite `RunResourceReaderContract` in `portstest` |
| `core/ports` (driving) | `ResourceBrowser`: what the TUI calls (resolve a kind name, list with a refresh, open an object with its relations, the tree, the report) |
| `core/app` | `Browser` (use cases: kind resolution and completion, list with a cap, detail with relations, tree, pulse counts from `SharedCatalog`, report), `Sanitizer` |
| `adapters/driven/kubernetes` | the reader: discovery cache, Table and metadata requests, the single `get`, secret stripping (§8), the `list`/`get`/`watch` verb test extended to the new calls |
| `adapters/driven/demo` | synthetic kinds and objects, including a failing pod, a pending PVC, a CRD with two columns and a node the role "cannot" read |
| `adapters/driving/tui` | `browse.go` (list), `object.go` (detail and YAML), `kindprompt.go` (the `:` prompt and picker), `events_list.go`, `xray.go`, `pulse.go`, `sanitize.go`; the actions, help and `CONFIG.md` rows |
| `config`, `bootstrap` | `browse.yaml` (optional, §8) and the wiring of the reader; `archtest` rules for the new packages |

No client-go type crosses the adapter (rule 5): the reader turns `Table` and `unstructured` into the domain types.

---

## 8. Configuration and secrets

**`browse.yaml`** (optional; without it every default applies and the feature is on). A new file because its sanitizer rules are shared by a team, unlike `ui.yaml`'s personal choices:

```yaml
version: 1
enabled: true               # false removes the `:` key, the screens and every read
refresh: 10s                # lists and events, only while open; at least 5s
max_rows: 2000
hide_kinds: []              # kinds that never appear in the picker or the tree (group-qualified)
redact: []                  # Go regular expressions, applied to what the detail and the YAML show
relations: []               # phase 7: links for custom resources
sanitize:
  disable: []               # rule ids
  exclude: []               # {namespace: "...", kind: "...", name: "..."} patterns
  thresholds: { restarts: 5 }
  allowed_image_tags: []
```
Schema, `docs/CONFIG.md` section, `make schema` and an example under `examples/config/` follow the existing process.

**Secrets (R11, rule 10)**, in this order, none of it optional:

1. **A Secret's values are removed in the adapter**, before the object leaves it: `data` and `stringData` keep their keys and the size of each value (`password: <24 bytes>`). There is no setting to show them. A list of Secrets (name, type, age) carries no values anyway.
2. **Literal environment values in pod specs** are shown as written, because they are configuration, but pass through `ui.redact` and `browse.redact` on screen (today `ui.redact` only covers copy and save; this extends it to these two views and says so in the help).
3. **ConfigMaps** are shown in full, through the same patterns. A team that keeps credentials in ConfigMaps adds a pattern; Huginn cannot guess.
4. `managedFields`, `last-applied-configuration` and similar annotations are dropped from the YAML: noisy, and the second can carry a secret's text.

---

## 9. Permissions and the one question for the owner

| Phase | Needs (get/list unless said) |
|---|---|
| 1–2 | discovery (any authenticated user), `list` and `get` of the kinds the user opens, in the environment's namespaces |
| 3 | `list` on `events` in those namespaces |
| 4 | `list` on `persistentvolumeclaims` (namespaced); `nodes`, `persistentvolumes`, `storageclasses` (cluster-scoped: a cluster-level `list`, tried on open) |
| 5–6 | what the overview and the tree read: the lists above plus pods and workloads already watched |
| 8a | `roles`, `rolebindings` (namespaced); `clusterroles`, `clusterrolebindings` (cluster-scoped) |
| 9 | the lists the rules need (configmaps, services, endpoints, ingresses, PVCs) |

**The exception that needs a decision (8b).** Asking the API "what may I do in this namespace?" is done by *creating* a review object (`SelfSubjectRulesReview`, or `SelfSubjectAccessReview` for one action). It changes nothing in the cluster, and the docs describe it as a normal create whose response carries the answer; whether the server stores anything was not stated on the page read today. But D-034's test fails on any verb other than get, list, watch and `pods/log`, and "Huginn never sends a create" is a property worth keeping simple to state.

| | Option | Against |
|---|---|---|
| **a** | **Do not ship 8b.** Show bindings and roles (8a) only; a kind the user cannot read says "forbidden", with the API's own message, as today. | cannot answer "what can I do?" directly |
| b | Ship 8b as the **single, named exception**: the verb test allows exactly `create` on `selfsubjectrulesreviews` and nothing else; documented in `RELEASING.md`'s read-only statement. | the guarantee becomes "read only, plus one self-review" |

**Recommendation: a** until a real need for 8b appears. This design builds the rest without it.

---

## 10. What is confirmed and what is not

**Confirmed in the Kubernetes documentation today** (the page was long and part of it came as a summary):
- A Table is requested with `Accept: application/json;as=Table;g=meta.k8s.io;v=v1`, on a list as on a get; sending it alone to a server that cannot answer gives a 406, so the request also lists plain JSON as a fallback.
- A type or CRD **without a table mapping gets only a name and a time**: the page says `Name` and `Created At`; a real 1.33 server printed `Name` and `Age` (D-100).
- Metadata-only responses: `as=PartialObjectMetadata` and `as=PartialObjectMetadataList`, with the same 406 fallback.
- `limit` and `continue` exist on collections; a continue token expires after about five minutes (410).
- The access reviews belong to `authorization.k8s.io` and are created like ordinary objects.

**Not confirmed; the phase 1 spike settles each before anything else is built:**
1. Whether `limit`/`continue` work together with the Table and metadata responses (the row cap depends on it).
2. What the Table's per-row object carries by default, and how to ask for metadata only.
3. The discovery endpoints to use, the aggregated form, short names and scope as the server reports them, and how a client-go version in `go.mod` exposes them.
4. The added **binary size** of the discovery and dynamic/REST packages (D-034: the typed clients took the binary from 8.8 to 42 MB; a budget of about +3 MB is proposed, to be measured).
5. Whether a review request is stored (only matters if 8b is chosen).

---

## 11. Tests

1. **Contract suite** for `ResourceReader` run on the Kubernetes adapter (fake dynamic and REST clients) and on the demo adapter.
2. **The verb test** extended to every new call: only get, list, watch, `pods/log`; it fails on anything else (and, if 8b is chosen, allows exactly one named create).
3. **Secret tests**: a Secret's values never appear in the object, the YAML, a copy or a save; a literal environment value matching `browse.redact` is masked; `managedFields` is gone.
4. **Domain tests**: `Health` from phase and conditions for the common shapes; every row of `relations.go`; every lint rule with a failing and a passing object.
5. **Kind resolution**: short names, plurals, ambiguous names across groups (`events` in two groups), unknown word, completion order.
6. **Screen goldens** at `120×30` and `160×40`, in `classic` and `dense`, for each screen; the table head and colors come from the theme, so the contrast test already covers them.
7. **Sweeps**: the browse screens join the layout table, so `TestEveryKeyOnEveryScreen`, the random walks and the narrow-terminal checks (`checkFrame`) cover them; the help-completeness test requires each new action in the help and in `CONFIG.md`.
8. **Degradation**: a namespace that fails, a kind that is forbidden, a cluster without metrics, a list over `max_rows`, a CRD with default columns: each has a golden.
9. **Perf**: a 2000-row list stays within the budgets of `perf_test.go` (D-091); `make bench` before and after.
10. **Lab** (`deploy/lab`, kind): one real run per phase on a real API server, including a CRD, before a phase is called done (the QA lesson of every earlier milestone).

---

## 12. Phases (each ships alone, in this order)

| Phase | Content | Done when |
|---|---|---|
| 0 | **Spike** on the lab cluster: the five unconfirmed points of §10; the binary size; a decision recorded | the numbers are in D-100 |
| 1 | `ResourceReader` port and adapter, discovery, `:` prompt and picker, the generic list, health marks, `browse.yaml` with `enabled`, `refresh`, `max_rows`, `hide_kinds` | `:pods`, `:deploy`, `:svc`, a CRD list in the lab and in `--demo`; goldens; verb test |
| 2 | The object screen: detail, YAML, redaction (§8), RELATED lines with owner references and the core relation table | a pod to its node and its deployment and back |
| 3 | The events screen | `:events` across the environment with `w` |
| 4 | PVCs, nodes, PVs, StorageClasses with the "no access" panel; node and PVC typed sections; pods on a node | a role without node access still uses everything else |
| 5 | Overview (`P`) | counts agree with the services screen |
| 6 | Dependency tree (`x`) | an ingress to its pods, a pod up to its deployment |
| 7 | Configured relations for custom resources | a CRD linked to a deployment from `browse.yaml` |
| 8 | Access: bindings and roles (8a); 8b only if the owner decides so | a subject's rules read in words |
| 9 | Configuration report (`Z`) and `sanitize:` settings | each rule tested; exclusions work |

---

## 13. Risks

| Risk | Mitigation |
|---|---|
| **Secrets on screen** | §8 order; adapter-level stripping with no switch; tests in §11.3; the help says what is masked |
| **A role cannot read most kinds** | per-kind "no access" panels naming the permission; nothing else breaks; the picker still lists every kind the server knows |
| **Big lists and slow clusters** | row cap with an honest message, `limit`-based reads if the spike confirms them, polling only while open, a timeout per read like the usage screen |
| **A cluster with many CRDs makes the picker long** | completion by prefix and `hide_kinds`; the picker shows the group only to tell two kinds apart |
| **Binary size** | measured in phase 0 before the design is built on it |
| **Scope growth: this is a second product next to services and logs** | each phase ships alone and can stop; `enabled: false` removes it entirely; the services screen stays the home screen |
| **"Describe" expectations** | the detail is Huginn's own generic view, not a copy of another tool's output; the doc and help say so |

---

## 14. Decisions to take

| # | Question | Recommendation |
|---|---|---|
| 1 | Generic reader (A) with typed sections added per kind (C) | yes |
| 2 | Phase 0 spike before any code | yes |
| 3 | `:` as the key of the kind prompt | yes (free today); in every layout |
| 4 | A new optional `browse.yaml` rather than more of `ui.yaml` | yes |
| 5 | RBAC 8b (the one review request) | **no**; ship 8a |
| 6 | "Events" means the environment's namespaces, not cluster-wide | yes (D-004) |
| 7 | Secrets: values removed in the adapter, no switch | yes |
| 8 | Order of phases (list, object, events, storage, overview, tree, links, access, report) | yes; the report last because it is advice built on everything else |
| 9 | Core relation table in code, custom relations in config | yes |
