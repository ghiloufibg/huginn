#!/usr/bin/env python3
"""M25 walk driver (docs/plan/M25-gke-full-qa.md §5): presses every key of the keymap
on every screen it can reach, one fresh process per (screen, key), and writes what it
found in the ledger's format for `qa-inventory record`.

    m25-walk.py --bin ./huginn-plain --repo REPO --work /tmp/m25/walk [--jobs 6] [--only SCREEN]
                [--config DIR -e ENV]        (default: --demo)

Cases:
  key     a screen is reached, ONE key is pressed, then esc x3 and ctrl+c. Pass: no panic, no
          crash signal, the screen was reached. A process that does not quit by itself is noted.
  help    ? on each screen shows that screen's help group title.
  matrix  each theme x size starts, shows the services and the logs screen, and quits with the
          terminal restored (alternate screen left, mouse and paste modes off, cursor shown).
  quit    q and ctrl+c on the services screen exit with status 0 and a restored terminal.

Outputs in --work: cases/<id>/ (the PTY driver's files), and
    walk.tsv      kind, screen, key, result, detail      one line per case
    updates.tsv   item, kind, test_id, evidence, result, reason   for qa-inventory record
"""
import argparse
import concurrent.futures as cf
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
PTY = os.path.join(HERE, "m25-pty.py")
REPO = os.environ.get("HUGINN_REPO", os.path.join(HERE, "..", ".."))
TUI = os.path.join(REPO, "internal", "adapters", "driving", "tui")

# screen -> (keys that reach it from the services screen, marker text of the screen)
SCREENS = {
    "services": ([], "synced"),
    "preview": (["p", "p"], None),
    "filter": (["/"], "ctrl+u erase"),
    "help": (["?"], "esc close"),
    "env picker": (["ctrl+e"], "enter switch"),
    "logs": (["enter"], "n/N match"),
    "zoom": (["enter", "wait n/N match 6", "enter"], "J/K next/prev entry"),
    "pod selector": (["enter", "S"], "tab pods/containers"),
    "window picker": (["enter", "T"], "enter load"),
    "level picker": (["enter", "l"], "e errors"),
    "columns picker": (["enter", "C"], "z message only"),
    "range picker": (["enter", "b"], None),
    "logs paused": (["enter", "space"], "space resume"),
    "logs selecting": (["enter", "V"], None),
    "logs fullscreen": (["enter", "F"], None),
    "logs filtered with context": (["enter", "/", "e", "r", "r", "o", "r", "enter", "X"], None),
    "usage": (["u"], "sampled"),
    "usage graphic": (["u", "v"], "sampled"),
    "kafka topics": (["j", "M"], "read only"),
    "kafka records": (["j", "M", "wait read only 6", "enter"], "isolation"),
    "kafka zoom": (["j", "M", "wait read only 6", "enter", "wait isolation 6", "enter"], "J/K next/previous record"),
}
HELP_TITLE = {"Services": [], "Logs": ["enter"], "Zoom": ["enter", "enter"], "Usage": ["u"],
              "Kafka topics": ["j", "M"], "Kafka records": ["j", "M", "enter"],
              "Kafka record": ["j", "M", "enter", "enter"], "Pod selector": ["enter", "S"]}
THEMES = ["auto", "light", "dark", "accessible", "classic", "none"]
SIZES = ["40x10", "80x24", "120x30", "220x50"]
NOT_KEYS = {"q", "ctrl+c"}  # tested on their own
LABEL = "(dry-run, --demo)"  # "(cluster)" when --config is given: the final gate accepts only the second
EVID = "m25/dry-run/walk.tsv"
PREFIX = os.environ.get("WALK_PREFIX", "").split()  # keys that put the cursor on the service the screens need (a real cluster has other rows than --demo)


def default_keys():
    src = open(os.path.join(TUI, "keys.go"), encoding="utf-8").read()
    consts = dict(re.findall(r'(Act\w+)\s+Action\s*=\s*"(\w+)"', src))
    block = src[src.index("var defaultKeys"):]
    block = block[:block.index("\n}\n")]
    actions = {}
    for ident, body in re.findall(r"(Act\w+):\s*\{([^}]*)\}", block):
        keys = [a or b for a, b in re.findall(r'"((?:[^"\\]|\\.)*)"|`([^`]*)`', body)]
        actions[consts[ident]] = [k.replace('\\"', '"') for k in keys]
    return actions


class Case:
    def __init__(self, cid, kind, screen, key, steps, argv_extra=(), size="120x30", expect_exit=None):
        self.cid, self.kind, self.screen, self.key = cid, kind, screen, key
        self.steps, self.argv_extra, self.size, self.expect_exit = steps, list(argv_extra), size, expect_exit


def tail(reach, marker, last):
    out = ["wait synced 15"]
    for k in reach:
        out.append(k if k.startswith(("wait ", "sleep ")) else "key " + k)
    if marker and reach:
        out.append(f"wait {marker} 6")
    elif reach:
        out.append("sleep 0.6")
    return out + last


def run_case(c, binary, base_cmd, work):
    d = os.path.join(work, "cases", c.cid)
    os.makedirs(d, exist_ok=True)
    sf = os.path.join(d, "steps.txt")
    open(sf, "w", encoding="utf-8").write("\n".join(c.steps) + "\n")
    cmd = [sys.executable, "-I", PTY, "--out", d, "--size", c.size, sf, "--", binary] + base_cmd + c.argv_extra
    try:
        subprocess.run(cmd, capture_output=True, timeout=90)
    except subprocess.TimeoutExpired:
        return c, "FAIL", "driver timed out"
    return c, *judge(c, d)


def judge(c, d):
    try:
        res = [l.rstrip("\n").split("\t") for l in open(os.path.join(d, "results.tsv"), encoding="utf-8")][1:]
        summ = dict(l.rstrip("\n").split("\t", 1) for l in open(os.path.join(d, "summary.txt"), encoding="utf-8"))
        raw = open(os.path.join(d, "raw.bin"), "rb").read()
    except OSError as e:
        return "FAIL", f"no evidence: {e}"
    if b"panic:" in raw or b"goroutine " in raw or b"fatal error:" in raw:
        return "FAIL", "panic or fatal error in the output"
    status = summ.get("status", "")
    if status.startswith("signal") and "15" not in status:
        return "FAIL", status
    notes = []
    for r in res:
        step, ok, detail = r[1], r[2], r[4] if len(r) > 4 else ""
        if ok == "FAIL":
            if step.startswith("quit"):
                notes.append("did not quit with esc x3 + ctrl+c")
            elif step.startswith("wait"):
                return "REACH", f"{step}: {detail}"
            else:
                return "FAIL", f"{step}: {detail}"
    if status.startswith("exit") and any(v == "NO" for k, v in summ.items() if k.endswith(("_left", "_off", "_shown"))):
        return "FAIL", "terminal not restored: " + ",".join(k for k, v in summ.items() if v == "NO")
    if c.expect_exit is not None and status != f"exit {c.expect_exit}":
        return "FAIL", f"{status}, wanted exit {c.expect_exit}"
    return "pass", "; ".join(notes)


def build_cases(only):
    cases = []
    actions = default_keys()
    keys = sorted({k for ks in actions.values() for k in ks} - NOT_KEYS)
    for screen, (reach, marker) in SCREENS.items():
        if only in ("matrix", "helpgroups") or (only and screen != only):
            continue
        if PREFIX and screen not in ("services", "filter", "help", "env picker"):
            reach = PREFIX + [r for r in reach if not (screen.startswith("kafka") and r == "j")]
            # a real cluster answers in seconds, not at once: wait longer, and let the lines arrive before
            # an enter that needs one (the first run reached zoom and the Kafka records in 0 of 306 cases)
            reach = [re.sub(r" 6$", " 25", r) if r.startswith("wait ") else r for r in reach]
            if screen in ("zoom", "kafka records", "kafka zoom"):
                reach = [x for i, r in enumerate(reach) for x in (["sleep 4", r] if r == "enter" and i >= len(PREFIX) else [r])]
        for i, k in enumerate(keys):
            steps = tail(reach, marker, [f"key {k}", "sleep 0.4", "key esc", "key esc", "key esc", "key ctrl+c", "quit 3"])
            cases.append(Case(f"key-{screen.replace(' ', '_')}-{i:03d}", "key", screen, k, steps))
    if only and only not in ("matrix", "helpgroups"):
        return cases, actions
    if not only or only == "helpgroups":
        for title, reach in HELP_TITLE.items():
            if PREFIX and title != "Services":
                reach = PREFIX + [r for r in reach if not (title.startswith("Kafka") and r == "j")]
                reach = [x for i, r in enumerate(reach) for x in (["sleep 4", r] if r == "enter" and i >= len(PREFIX) else [r])]
            steps = tail(reach, None, ["key ?", f"wait {title.upper()} {25 if PREFIX else 6}", "key esc", "key esc", "key ctrl+c", "quit 3"])
            cases.append(Case("help-" + title.replace(" ", "_"), "help", title, "?", steps))
    for theme in THEMES:
        for size in SIZES:
            steps = ["wait huginn 15", "sleep 1.5", "key enter", "sleep 0.8", "key esc", "sleep 0.3", "key q", "quit 5"]
            cases.append(Case(f"matrix-{theme}-{size}", "matrix", f"theme={theme} size={size}", "", steps,
                              ["--theme", theme], size, expect_exit=0))
    if only:
        return cases, actions
    for k in ("q", "ctrl+c"):
        cases.append(Case("quit-" + k.replace("+", "_"), "quit", "services", k,
                          ["wait synced 15", f"key {k}", "quit 5"], expect_exit=0))
    return cases, actions


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--bin", required=True)
    ap.add_argument("--work", required=True)
    ap.add_argument("--jobs", type=int, default=6)
    ap.add_argument("--only")
    ap.add_argument("--config")
    ap.add_argument("-e", dest="env")
    a = ap.parse_args()
    base = ["--config", a.config, "-e", a.env] if a.config else ["--demo"]
    global LABEL, EVID
    if a.config:
        LABEL, EVID = "(cluster)", "m25/run/walk-cluster/walk.tsv"
    cases, actions = build_cases(a.only)
    print(f"{len(cases)} cases, {a.jobs} at a time", file=sys.stderr, flush=True)
    done = []
    with cf.ThreadPoolExecutor(a.jobs) as ex:
        for n, fut in enumerate(cf.as_completed([ex.submit(run_case, c, a.bin, base, a.work) for c in cases]), 1):
            done.append(fut.result())
            if n % 100 == 0:
                print(f"{n}/{len(cases)}", file=sys.stderr, flush=True)
    if a.only:
        done = merge_previous(a.work, a.only, done)
    done.sort(key=lambda r: (r[0].kind, r[0].screen, r[0].key))
    with open(os.path.join(a.work, "walk.tsv"), "w", encoding="utf-8") as f:
        f.write("kind\tscreen\tkey\tresult\tdetail\n")
        for c, res, detail in done:
            f.write(f"{c.kind}\t{c.screen}\t{c.key}\t{res}\t{detail}\n")
    write_updates(a.work, done, actions)
    bad = [(c, r, d) for c, r, d in done if r == "FAIL"]
    reach = [(c, r, d) for c, r, d in done if r == "REACH"]
    print(f"{len(done)} cases: {sum(1 for _, r, _ in done if r == 'pass')} pass, {len(bad)} FAIL, {len(reach)} screen not reached", file=sys.stderr)
    for c, r, d in bad[:20]:
        print(f"FAIL  {c.kind} {c.screen!r} key {c.key!r}: {d}", file=sys.stderr)
    return 1 if bad else 0


def merge_previous(work, only, done):
    """With --only, the results of the other screens come from the walk.tsv already in --work,
    so one screen can be run again without running the 2,000 other cases."""
    path = os.path.join(work, "walk.tsv")
    if not os.path.exists(path):
        return done
    kept = []
    with open(path, encoding="utf-8") as f:
        next(f)
        for line in f:
            kind, screen, key, res, detail = (line.rstrip("\n").split("\t") + [""] * 5)[:5]
            if (kind == "key" and screen == only) or (kind == "matrix" and only == "matrix") or (kind == "help" and only == "helpgroups") or (kind == "matrix" and only == "helpgroups"):
                continue
            kept.append((Case("", kind, screen, key, []), res, detail))
    return kept + done


def write_updates(work, done, actions):
    ev = EVID
    rows = []
    by_screen = {}
    for c, res, detail in done:
        if c.kind == "key":
            by_screen.setdefault(c.screen, []).append((c.key, res, detail))
    for screen, rs in by_screen.items():
        reached = sum(1 for _, r, _ in rs if r != "REACH")
        fails = [k for k, r, _ in rs if r == "FAIL"]
        if reached == 0:
            rows.append((screen, "screen", "", "", "", "not reached " + LABEL))
        else:
            rows.append((screen, "screen", "W-walk", ev, "FAIL" if fails else "pass " + LABEL, ""))
    ok_keys = {k for rs in by_screen.values() for k, r, _ in rs if r == "pass"}
    bad_keys = {k for rs in by_screen.values() for k, r, _ in rs if r == "FAIL"}
    quit_ok = {c.key for c, r, _ in done if c.kind == "quit" and r == "pass"}
    for name, ks in actions.items():
        got = [k for k in ks if k in ok_keys or k in quit_ok]
        if any(k in bad_keys for k in ks):
            rows.append((name, "action", "W-walk", ev, "FAIL", ""))
        elif got:
            rows.append((name, "action", "W-walk", ev, "pass " + LABEL, ""))
    for c, res, detail in done:
        if c.kind == "help":
            rows.append((c.screen, "help", "W-help", ev, "pass " + LABEL if res == "pass" else res, ""))  # detail stays in walk.tsv: a reason would exempt the row from the final gate
        if c.kind == "matrix":
            rows.append((c.screen, "matrix", "W-matrix", ev, "pass " + LABEL if res == "pass" else res, ""))
    with open(os.path.join(work, "updates.tsv"), "w", encoding="utf-8") as f:
        f.write("item\tkind\ttest_id\tevidence\tresult\treason\n")
        for item, kind, tid, evid, result, reason in rows:
            f.write(f"{item}\t{kind}\t{tid}\t{evid}\t{result}\t{reason}\n")


if __name__ == "__main__":
    sys.exit(main())
