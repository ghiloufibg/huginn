#!/usr/bin/env python3
"""M26 QA oracle (docs/plan/M26-service-journal.md §10): the calls a service received, read WITHOUT Huginn.

    oracle.py journal MODE NS APP FROM TO SAVED_FILE     compare the journal Huginn saved (ctrl+s) with kubectl logs
    oracle.py trace   MODE NS APP TRACE_ID SAVED_FILE    compare the audit of one call (ctrl+s on a call) with its lines

MODE: shop (JSON, Logbook-shaped http object, traceId), access (one text line a call), legacy (JSON, no trace, threads).
FROM and TO are RFC 3339 UTC. Calls whose request is within EDGE seconds of either end are left out of the comparison on
both sides: the reply of the last ones, and the request of the first ones' replies, are on the other side of the range.
Exit 0 when the journal is what the logs say, 1 otherwise; every difference is printed.
"""
import collections, datetime as dt, json, re, subprocess, sys

EDGE = 4.0
TOKEN = re.compile(r"access_token=[0-9a-f]+")


def kubectl(*a):
    return subprocess.run(["kubectl", *a], capture_output=True, text=True).stdout


def ts(s):
    return dt.datetime.fromisoformat(s.replace("Z", "+00:00"))


def pods_of(ns, app):
    return kubectl("-n", ns, "get", "pods", "-l", "app=" + app, "-o", "jsonpath={range .items[*]}{.metadata.name}{\"\\n\"}{end}").split()


def read_logs(ns, app, since):
    """[(pod, parsed-or-text-line)] for every pod of the service, from since."""
    out = []
    for pod in pods_of(ns, app):
        for raw in kubectl("-n", ns, "logs", pod, "--since-time=" + since).splitlines():
            out.append((pod, raw))
    return out


def fmt_dur(ms):
    return None if ms is None else ms


def parse_took(s):
    s = s.strip().lstrip("~")
    if not s:
        return None
    m = re.fullmatch(r"([\d.]+) (ms|s)", s)
    if not m:
        return None
    v = float(m.group(1))
    return v if m.group(2) == "ms" else v * 1000.0


class Call:
    def __init__(self, **k):
        self.__dict__.update(k)
        self.errors = self.warns = 0
        self.outbound = 0
        self.shared = False
        self.by_thread = False

    def key(self):
        return (self.method, TOKEN.sub("access_token=[redacted]", self.target), self.status, self.caller or "")


def json_calls(lines, mode):
    """Inbound calls of a JSON service, paired by (pod, correlation), plus the per-trace facts the flags need."""
    rows = []
    for pod, raw in lines:
        try:
            e = json.loads(raw)
        except ValueError:
            continue
        rows.append((pod, e))
    reqs, reps, trace_lines, outs = {}, {}, collections.defaultdict(list), collections.defaultdict(list)
    for pod, e in rows:
        h = e.get("http")
        tr = e.get("traceId")
        if tr:
            trace_lines[tr].append(e)
        if not h:
            continue
        k = (pod, h["correlation"])
        if h["origin"] == "remote" and h["type"] == "request":
            reqs[k] = e
        elif h["origin"] == "local" and h["type"] == "response":
            reps[k] = e
        elif h["origin"] == "local" and h["type"] == "request":
            if tr:
                outs[tr].append(e)
    received = collections.Counter(e.get("traceId") for e in reqs.values() if e.get("traceId"))
    calls = []
    for k, rq in reqs.items():
        rp = reps.get(k)
        h = rq["http"]
        if h["uri"].startswith("/actuator/"):
            continue
        c = Call(start=ts(rq["@timestamp"]), method=h["method"], target=h["uri"], caller=h.get("remote", ""),
                 status=str(rp["http"]["status"]) if rp else "no reply",
                 took=float(rp["http"]["duration"]) if rp else None, trace=rq.get("traceId"), pod=k[0],
                 thread=rq.get("thread_name"), end=ts(rp["@timestamp"]) if rp else None)
        if c.trace:
            c.shared = received[c.trace] > 1
            for e in trace_lines[c.trace]:
                if e.get("http"):
                    continue
                if e["level"] == "ERROR":
                    c.errors += 1
                elif e["level"] == "WARN":
                    c.warns += 1
            if not c.shared:
                c.outbound = len(outs[c.trace])
        calls.append(c)
    return calls, rows


ACCESS = re.compile(r"^(\S+) (\w+) \[([^\]]+)\] (\S+) - completed ([A-Z]+) (\S+) for (\S+), (\d{3}) .* in ([\d.]+)ms$")


def access_calls(lines):
    calls = []
    for pod, raw in lines:
        m = ACCESS.match(raw)
        if not m:
            continue
        end = ts(m.group(1))
        d = float(m.group(9))
        calls.append(Call(start=end - dt.timedelta(milliseconds=d), method=m.group(5), target=m.group(6), caller=m.group(7),
                          status=m.group(8), took=d, trace=None, pod=pod, thread=m.group(3), end=end))
    return [c for c in calls if not c.target.startswith("/actuator/")], []


SAVED = re.compile(r"^(?P<ts>\S+)  (?P<method>\S*)  (?P<target>\S+)  (?P<status>no reply|\d{3}|\S+)  ?(?P<took>~?[\d.]+ (?:ms|s))?  ?(?P<caller>\S*?)(?:  \[(?P<marks>.*)\])?$")


def read_saved(path):
    out = []
    head = ""
    for i, raw in enumerate(open(path, encoding="utf-8").read().splitlines()):
        if i == 0:
            head = raw
            continue
        if not raw.strip():
            continue
        m = SAVED.match(raw)
        if not m:
            print("UNPARSED saved line:", repr(raw))
            continue
        d = m.groupdict()
        marks = {}
        for part in (d["marks"] or "").split("; "):
            if part:
                k, _, v = part.partition(" ")
                marks[k if not v else part.rsplit(" ", 1)[0] if v.isdigit() else part] = v
        out.append(Call(start=ts(d["ts"]), method=d["method"], target=d["target"], status=d["status"],
                        took=parse_took(d["took"] or ""), caller=d["caller"], marks=d["marks"] or ""))
    return head, out


def compare_rows(expect, got, label):
    ok = True
    exp, act = collections.defaultdict(list), collections.defaultdict(list)
    for c in expect:
        exp[c.key()].append(c)
    for c in got:
        act[c.key()].append(c)
    missing = [k for k in exp for _ in range(max(len(exp[k]) - len(act.get(k, [])), 0))]
    extra = [k for k in act for _ in range(max(len(act[k]) - len(exp.get(k, [])), 0))]
    print(f"{label}: expected {len(expect)} calls, journal has {len(got)}; missing {len(missing)}, extra {len(extra)}")
    for k in missing[:6]:
        print("   MISSING", k)
    for k in extra[:6]:
        print("   EXTRA  ", k)
    ok &= not missing and not extra
    # durations: within the rounding of what is drawn (ms exact, seconds to 10 ms)
    bad = 0
    for k in exp:
        a = sorted((c.took if c.took is not None else -1) for c in exp[k])
        b = sorted((c.took if c.took is not None else -1) for c in act.get(k, []))
        for x, y in zip(a, b):
            if x == -1 and y == -1:
                continue
            if x == -1 or y == -1 or abs(x - y) > (6 if x >= 1000 else 0.51):
                bad += 1
                if bad <= 5:
                    print(f"   DURATION {k}: logged {x} ms, journal {y} ms")
    print(f"{label}: duration mismatches {bad}")
    return ok and not bad


def marks_of(c):
    out = set()
    if c.outbound:
        out.add(f"calls made {c.outbound}")
    if c.errors:
        out.add(f"errors {c.errors}")
    if c.warns:
        out.add(f"warnings {c.warns}")
    if c.shared:
        out.add("trace shared")
    if c.by_thread:
        out.add("lines by thread, inferred")
    return out


def journal(mode, ns, app, frm, to, saved):
    lines = read_logs(ns, app, frm)
    calls, rows = (access_calls(lines) if mode == "access" else json_calls(lines, mode))
    lo, hi = ts(frm) + dt.timedelta(seconds=EDGE), ts(to) - dt.timedelta(seconds=EDGE)
    expect = [c for c in calls if lo <= c.start < hi]
    head, got_all = read_saved(saved)
    got = [c for c in got_all if lo <= c.start < hi]
    print("saved journal header:", head[:200])
    ok = compare_rows(expect, got, f"{app} [{lo:%H:%M:%S}, {hi:%H:%M:%S})")
    if mode == "shop":
        # flags: what each call did, by its own lines. Compare as multisets keyed by the row.
        exp_marks, got_marks = collections.defaultdict(list), collections.defaultdict(list)
        for c in expect:
            exp_marks[c.key()].append(tuple(sorted(marks_of(c))))
        for c in got:
            got_marks[c.key()].append(tuple(sorted(x.strip() for x in c.marks.split(";") if x.strip())))
        diff = 0
        for k in exp_marks:
            if sorted(exp_marks[k]) != sorted(got_marks.get(k, [])):
                diff += 1
                if diff <= 6:
                    print("   FLAGS", k, "expected", sorted(exp_marks[k])[:4], "journal", sorted(got_marks.get(k, []))[:4])
        print(f"{app}: rows whose flags differ: {diff}")
        ok &= diff == 0
        print("calls with no reply:", sum(1 for c in expect if c.status == "no reply"), "| shared traces:", sum(1 for c in expect if c.shared),
              "| with errors:", sum(1 for c in expect if c.errors), "| made calls:", sum(1 for c in expect if c.outbound))
    skipped = sum(1 for pod, raw in lines if '"uri":"/actuator/' in raw and '"type":"request"' in raw and '"origin":"remote"' in raw)
    print(f"probes in the logs (skipped by the rule): {skipped}")
    return ok


def trace(mode, ns, app, trace_id, saved):
    lines = read_logs(ns, app, "2020-01-01T00:00:00Z")
    mine = []
    for pod, raw in lines:
        if trace_id in raw:
            try:
                mine.append((pod, json.loads(raw)))
            except ValueError:
                pass
    text = open(saved, encoding="utf-8").read()
    tl = text.split("TIMELINE\n", 1)[1].splitlines() if "TIMELINE\n" in text else []
    tl = [x for x in tl if x.strip()]
    http = [e for _, e in mine if e.get("http")]
    other = [e for _, e in mine if not e.get("http")]
    ok = True
    print(f"trace {trace_id}: logs say {len(mine)} lines ({len(http)} exchange lines, {len(other)} others); audit timeline has {len(tl)}")
    ok &= len(tl) == len(mine)
    got_msgs = collections.Counter(re.sub(r"^\s*[+-][\d.]+ (?:ms|s)\s+(?:DEBUG|INFO|WARN|ERROR|TRACE)?\s*\S+: ", "", x) for x in tl)
    for e in other:
        if e["message"] not in got_msgs:
            print("   MISSING line:", e["level"], e["message"][:90])
            ok = False
    exp_times = [e["@timestamp"] for _, e in mine]
    print("   first/last in logs:", min(exp_times)[11:23], max(exp_times)[11:23], "| header:", text.splitlines()[0][:120])
    errs = sum(1 for e in other if e["level"] == "ERROR")
    if errs:
        print(f"   ERROR lines in the logs: {errs}; DID says: {[l.strip() for l in text.splitlines() if 'error' in l.lower() and l.strip().startswith('✗')]}")
    return ok


if __name__ == "__main__":
    cmd = sys.argv[1]
    if cmd == "journal":
        sys.exit(0 if journal(*sys.argv[2:8]) else 1)
    if cmd == "trace":
        sys.exit(0 if trace(*sys.argv[2:7]) else 1)
    print(__doc__)
    sys.exit(2)
