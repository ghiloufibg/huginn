#!/usr/bin/env python3
"""M25 J fixture: log lines whose MESSAGE carries payloads (D-089 looks in the message only).

Writes lines.txt (what the pod prints, as bytes) and expect.jsonl (what every line must show after O).
Each line has the marker PAYLOAD-Pn in its message so a filter finds exactly these lines, in this order.

    payloads-gen.py OUTDIR
"""
import json
import sys
from pathlib import Path

out = Path(sys.argv[1])
out.mkdir(parents=True, exist_ok=True)
lines, expect = [], []


def add(n, message, kind, wants, raw=None, note=""):
    """message: the decoded message text. raw: replace the encoded line (bytes) for invalid UTF-8."""
    rec = {"@timestamp": "2026-12-07T12:00:00.000Z", "level": "INFO", "logger_name": "qa.payloads",
           "message": f"PAYLOAD-P{n} " + message, "traceId": "99999999999999999999999999999999"}
    b = json.dumps(rec, ensure_ascii=False).encode()
    if raw is not None:
        b = raw
    lines.append(b)
    expect.append({"n": n, "kind": kind, "wants": wants, "note": note})


def ws(s):
    return "".join(s.split())


# P1 a JSON object with nested array of objects (Logbook-like body, in the message)
doc1 = '{"id":42,"items":[{"sku":"A1","qty":2},{"sku":"B2","qty":1}],"total":12.50,"big":12345678901234567890}'
add(1, "order created " + doc1, "json", [ws(doc1)], note="numbers kept as written: 12.50 and a 20-digit integer")
# P2 a top-level array of objects
doc2 = '[{"a":1,"b":[{"c":2}]},{"a":3,"b":[]}]'
add(2, "batch " + doc2, "json", [ws(doc2)])
# P3 JSON escaped inside a string: shown unescaped one level
inner3 = '{"id":42,"tags":[{"k":"a"}]}'
add(3, 'got "' + inner3.replace('"', '\\"') + '" from the queue', "json", [ws(inner3)], note="one-level unescape")
# P4 SQL, several clauses
sql4 = "select o.id, o.total from orders o join customers c on c.id = o.customer_id where o.total > ? and c.active = true order by o.id limit 10"
add(4, sql4, "sql", [ws(sql4)])
# P5 SQL with a block comment and a line comment: kept as written
sql5 = "/* select for PaymentEntity */ select p.id from payments p -- trailing note\n where p.amount > ?"
add(5, sql5, "sql", [ws(sql5)], note="comments kept")
# P6 prose that looks like SQL: no payload
add(6, "cannot select node from pool, please retry", "none", [])
add(7, "select the best option from the menu and update the settings", "none", [], note="prose with select/update words")
# P8 four payloads in one message
p8 = ['{"x":1,"y":[{"z":1}]}', '{"u":2,"v":[{"w":2}]}', "select a from t where b = 1", "select c from d where e = 2"]
add(8, f"a {p8[0]} b {p8[1]} c {p8[2]}; d {p8[3]};", "json+sql", [ws(x) for x in p8], note="4 payloads")
# P9 more than 40 rows once pretty printed
doc9 = "{" + ",".join(f'"key{i:02d}":{{"v":{i},"w":[{i}]}}' for i in range(30)) + "}"
add(9, "wide document " + doc9, "json", [], note="folded to 40 rows; the zoom shows all")
# P10 300 KB body
blob = "x" * 300000
doc10 = '{"blob":"' + blob + '","items":[{"i":1}]}'
add(10, "big body " + doc10, "json", [], note="300 KB")
# P11 unicode: wide, combining, RTL, emoji
doc11 = '{"名前":"山田太郎","ar":"مرحبا بالعالم","e":"é","emoji":"\U0001F600","list":[{"k":"全角ＡＢＣ"}]}'
add(11, "unicode " + doc11, "json", [ws(doc11)])
# P12 an ANSI escape INSIDE the body (valid JSON: \u001b): must never reach the terminal
doc12 = '{"a":"' + "\\" + 'u001b[31mred' + "\\" + 'u001b[0m","b":[{"c":1}]}'  # the escaped TEXT of ESC: valid JSON; a raw ESC byte in a string is not
add(12, "ansi " + doc12, "json", [ws(doc12)], note="ESC must not reach the terminal")
# P13 invalid UTF-8 inside the line (raw bytes): not valid JSON, shown as the plain line
raw13 = b'PAYLOAD-P13 raw bytes \xff\xfe in a plain line {"a":1,"b":[{"c":2}]} end'
add(13, "", "json", [], raw=raw13, note="invalid UTF-8 in a plain-text line")

(out / "lines.txt").write_bytes(b"\n".join(lines) + b"\n")
(out / "expect.jsonl").write_text("\n".join(json.dumps(e, ensure_ascii=False) for e in expect) + "\n", encoding="utf-8")
print(f"{len(lines)} lines, {sum(len(l) for l in lines)} bytes")
