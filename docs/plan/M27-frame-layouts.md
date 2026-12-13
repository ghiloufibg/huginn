# M27 — Frame layouts: one command that switches how the screen is laid out (status: all four layouts built: `classic`, `dense` (D-099), `k9s` and `boxed` (D-102))

**Question it answers:** "I want the screen arranged another way (a k9s-like header, more rows, a boxed body) without changing what the screens show."

**Builds on, changes nothing of:** D-027 (the key bar and its `f2` cycle: the model for this command), D-028 (priority for free space), D-091 (frame budgets), D-095/D-096 (table heads and bars share the bar's color).

**Revisits, by option only:** D-027 rejected k9s-style header key blocks because they cost 5–6 rows of logs. That stays true for the default. This design makes the block an **opt-in layout**: the owner pays the rows knowingly, and a terminal too small for it falls back by itself.

**Naming.** The config folder already has `layouts/<name>.yaml` (how a *log line* is drawn). To avoid two meanings, this feature is called a **frame** in code and config (`ui.frame`, action `cycle_frame`); the help may say "layout". Rename is mechanical if the owner prefers `ui.layout`.

---

## 1. Requirements

| # | Requirement | From |
|---|---|---|
| R1 | A **command** (one key) that switches the frame layout during a session, flashing the new name, like `f2` does for the key bar. | owner |
| R2 | **At least one k9s-like layout**: an information block on top with the key hints in columns, a bordered body with a title and a count, a breadcrumb line at the bottom. | owner |
| R3 | **Other layouts suggested** for other situations (small terminals, many rows wanted). | owner |
| R4 | The **screens do not change**: services, logs, usage, journal, Kafka draw into a `w×h` body as today. A frame decides only what surrounds it. | architecture |
| R5 | **`classic` stays the default and is byte-identical** to today (the goldens do not move). | compatibility |
| R6 | The environment and **production** stay unmistakable in every layout and at every width (the rule of the narrow header). | safety |
| R7 | Nothing application-specific in code: the info block shows only what Huginn already knows (environment, context, namespaces, source, watch state, counts). | CLAUDE.md |
| R8 | A layout that does not fit the terminal **falls back to `classic` for that frame**, without changing the setting. | D-028 |

---

## 2. The layouts

`classic` is today. The three others are the suggestions; `k9s` is the one asked for.

### classic (default, unchanged)
```
 huginn  PRD  gke-prod / payments                services › logs        watching · synced 14:32:07   header, 1 row
 ...body, full width...
 LIVE 12/s  ERR 3 WARN 14                                                                            status, 1 row
 / filter  f follow  l levels  ? help                                                                key bar, 1–2 rows
```
Cost: 3–4 rows. Gives the body every column.

### k9s (the requested one)
```
 Env:        PRD  gke-prod              ┌ / filter ──────────────────┐   ,-.  huginn
 Namespaces: payments, ledger           │ <enter> logs   <p> preview │   \_/  
 Source:     gke · watching 14:32:07    │ <u> usage      <M> kafka   │   /|\  
 Services:   42 · 3 failing 2 degraded  │ <s> sort       <?> help    │
 Version:    v0.9.0                     └────────────────────────────┘
┌──────────────────────── services(payments,ledger)[42] ─────────────────────────────────────────────┐
│ ...body, width − 2...                                                                              │
└────────────────────────────────────────────────────────────────────────────────────────────────────┘
 services                                                           PRODUCTION  sort status    ↻ 14:32:07
```
- **Top block (6 rows).** Left: labelled facts. Middle: the same hints the key bar would show (`keyBarItems`), laid out in columns. Right: a small mark, dropped below 130 columns.
- **Bordered body.** Title `name(scope)[count]`, `name` from the screen, `[count]` of its rows, a filter shown as `/text`. In production the border is the production color.
- **Bottom (1 row).** Crumbs on the left, then the status bar's content (state, production chip, flash).
- **Cost:** 9 rows and 2 columns. **Needs** at least 100×30; below that, `classic`.

### dense (more rows)
```
 huginn PRD gke-prod/payments › logs  LIVE 12/s ERR 3 WARN 14           watching 14:32:07  ? help
 ...body, full width...
```
Header and status merged into **one** row; no key bar (`?` and `f2`-style hints on demand); the prompt line appears only when a prompt is open. Cost: 1 row. For tmux panes and laptops, at any size.

### boxed (optional, falls out of k9s)
`classic`'s bars with the **bordered, titled body** of `k9s` and no info block: +2 rows, 2 columns. It is the k9s body without its header, so building k9s gives it for free; shipping it is a choice (open question 3).

### Not proposed
A **side rail** (environments and namespaces on the left at ≥ 160 columns) is attractive but is a second navigation model next to `ctrl+e`; it belongs in its own milestone, not in a frame switch.

---

## 3. Options considered

| | Option | For | Against |
|---|---|---|---|
| A | **A frame kind, chosen by a switch**, three small compose functions (`classic`, `k9s`, `dense`) | mirrors `keyBarSize` (D-027), 40 lines of plumbing, easy to test | a fourth layout means editing the switch |
| B | A `Frame` interface with registered implementations | open to new layouts | speculative: no second implementer exists; YAGNI (PRINCIPLES.md) |
| C | Layout described in YAML (rows, panels) | user-defined layouts | a layout DSL for three layouts; the screens' offsets would have to follow |
| D | A config option only, no command | smallest | the owner asked for a command, and "try it" needs a restart |

**Recommendation: A.** B/C are reconsidered only if a fourth layout is asked for.

---

## 4. Design

### 4.1 Where it lives
All in `internal/adapters/driving/tui` (a driving adapter). No port, no domain change. New file `frame.go` (kinds, parse, cycle, geometry), `frame_k9s.go` (info block, hint columns, border, crumbs). `model.go`'s `render` shrinks to *plan, compose*.

```go
type frameKind int            // frameClassic, frameK9s, frameDense   (like keyBarSize)
func ParseFrame(s string) (frameKind, error)   // "", "classic", "k9s", "dense"
func (f frameKind) String() string

// frameGeom is where everything goes for one frame.
type frameGeom struct {
    kind                 frameKind // the layout actually drawn (may differ from the chosen one: R8)
    bodyX, bodyY         int       // top-left cell of the body
    bodyW, bodyH         int       // what the screen is given
    top, bottom          int       // rows above and below the body
}
func (m *Model) planFrame(prompt bool) frameGeom   // pure: size + chosen kind → geometry
func (m *Model) composeFrame(g frameGeom, body, prompt string) string
```
`render` becomes: `g := m.planFrame(prompt != "")` → `body := fitBlock(s.view(m, g.bodyW, g.bodyH), g.bodyW, g.bodyH)` → popup over body → `composeFrame`. `classic`'s compose calls today's `header()`, `statusBar()`, `keyBarLines()` unchanged.

### 4.2 Optional screen hooks (the only change to a screen)
```go
// frameTitler is implemented by screens that name themselves in a bordered body.
type frameTitler interface{ frameTitle(m *Model) (name, scope string, count int) }
```
A screen without it gets its name from `crumbs()` (already there) and no count. Services, usage and Kafka implement it first; logs shows the pod scope and the line count.

### 4.3 Mouse and offsets (the real coupling)
Screens hard-code that the body starts below **one** header row: `listTop = 3` (journal), `linesTop = 1` (logs), `s.top = 1 + len(head)` (journal call). Changing each to read the geometry touches the logs and journal screens and their tests (the three places found by grep; the other screens were not audited for more).

**Built for `classic` and `dense`:** no translation was needed, both start the body at row 1 (`frameGeom.bodyY`). **For `k9s`, decision:** one translation in `Model.Update`, where mouse messages enter (`model.go`): coordinates are rebased so a screen always sees the *classic* frame (body at row 1, column 0), and a click outside the body is dropped. The screens stay as they are; `TestMouse*` run unchanged on `classic` and get one added check per other layout. Clean-up of the constants is possible later and optional.

### 4.4 The command
- Action `ActCycleFrame` = `cycle_frame`, default keys `f3` and `ctrl+o` (both unused: checked in `keys.go`; `f1` help, `f2` key bar, `f3` frame is a natural row). Group "Global", added to `globalActions`, the actions table, `docs/CONFIG.md`'s key table and every screen's help (`TestEveryActionIsDescribed`, `TestHelpListsEveryKeyOfItsScreen` enforce this).
- Cycles `classic → k9s → dense → classic` (+ `boxed` if kept), flashing `layout k9s`. Session only: **Huginn never writes `ui.yaml`** (it only reads the folder).
- Start-up: `ui.frame` (enum, default `classic`) in `ui.yaml`, passed by bootstrap next to `KeyBar` (`internal/bootstrap/bootstrap.go`), plus `--frame` on the CLI beside `--theme`. `make schema`, `docs/CONFIG.md`, `examples/` updated.
- `f2` (key bar): in `classic` and `dense` unchanged; in `k9s` the hints live in the header, so it flashes "keys are in the header in this layout" and does nothing else.

### 4.5 Theme
Two styles, in `theme.go` only (screens never pick colors): `Frame` (the border: the bar's color family, per D-096; the production color in production) and `FrameTitle` (bold). Under `none`: plain box characters, bold title; the border is not color-dependent. `TestThemeContrast` gets the border on the body background (3:1, a graphic).

### 4.6 Fallbacks and priorities (D-028 style)
Order of what yields when space runs out: logo → info rows beyond 4 → hint columns → the whole k9s frame, which then draws as `classic` for that frame (and the setting is kept, so a larger terminal brings it back). The environment tag and the production chip never go (R6): in `dense` the tag stays on the single row, in `k9s` it is in the info block and the bottom row.

### 4.7 Side effects to accept, and say so in the help
- The body is 2 columns narrower in `k9s`/`boxed`, so width thresholds (thread column at 140, class at 110, the side preview at 200) are met 2 columns later. Documented, not compensated.
- Logs fullscreen (`F`) hides all frame chrome in every layout, as it hides the bars today.
- Popups and `placeOver` work on the body only, unchanged.
- Selection and copy read the model's lines, not the screen: unaffected by the border.

---

## 5. Tests (what makes this safe)

1. **Classic is the proof of no regression:** all existing goldens must pass untouched after phase 1.
2. **Geometry table test:** for every kind × size (`80×24`, `100×30`, `120×30`, `200×50`, `40×10`): `bodyW×bodyH` plus bars equals `width×height`; the output is exactly `h` lines of `w` cells (`checkFrame` exists); the environment name appears; in production the production marker appears.
3. **Fallback test:** `k9s` at `99×30` and `120×29` is drawn as `classic`.
4. **Mouse test:** the same click, the same row, in every layout (§4.3), and a click on the border does nothing.
5. **Goldens** per layout at `120×30` and `160×40` for services, logs, usage; `go test ... -update` then review the diff.
6. **Sweeps:** `TestEveryKeyOnEveryScreen` stays on `classic` (it is already the slowest test); a reduced sweep (services, logs, usage, popups) runs for each other layout.
7. **Perf:** `make bench` before/after; the border adds a prefix and a suffix per body row, no restyling. The budgets of `perf_test.go` (D-091) must hold.
8. **Docs tests:** the new action is in the help and in `CONFIG.md` (existing tests fail otherwise).

---

## 6. Phases (each ships alone)

| Phase | Content | Done when |
|---|---|---|
| 1 | `frameKind`, `planFrame`/`composeFrame`, `classic` only, `ui.frame`, `--frame`, the action and key, mouse rebasing, docs, schema | all goldens unchanged; the command flashes and cycles between one layout |
| 2 | `dense` | tests 2, 4, 5 for it |
| 3 | `k9s`: info block, hint columns (`hintColumns`), border and title, crumbs, `frameTitler` on services, usage, Kafka, logs | tests 2–5 for it; production border visible |
| 4 | Theme styles and contrast test; `boxed` if wanted; D-099 in `docs/DECISIONS.md`; real-terminal check on Windows Terminal and a 100-column tmux pane | `make bench` within budget |

---

## 7. Decisions to take

| # | Question | Recommendation |
|---|---|---|
| 1 | Name: `frame` (no clash with `layouts/`) or `layout`? | `frame` in code and config, "layout" in the help text |
| 2 | Default layout | `classic`, as D-027 decided; `k9s` only by choice |
| 3 | Ship `boxed`? | Only if wanted: it costs one more entry in the cycle, no extra code |
| 4 | The k9s minimum (100×30) and the mark on the right | Keep both; the mark is dropped below 130 columns |
| 5 | `f3` and `ctrl+o` as keys | Yes; they are free today |

---

## 8. Out of scope

User-defined layouts (option C), a side rail, per-screen layouts, writing the choice back to `ui.yaml`, extra info rows from config.
