# M26 QA fixture (docs/plan/M26-service-journal.md §10): one window of two seconds of a service's logs.
#
#   awk -v mode=shop|access|legacy -v base=EPOCH -v n=CALLS -v ctr=FIRST_CALL_NUMBER -v ord=POD_NUMBER -v win=WINDOW_NUMBER -f emit.awk
#
# Every line of a window is inside [base, base+2): the lines come out in time order, so the stream is what a
# service writes, not a replay with the clock out of order. A call is a pure function of its number (i % k
# decides its kind), so a run can be reasoned about; the ORACLE of the QA is still kubectl logs + jq, not this file.
#
#   shop    JSON lines with a Logbook-shaped "http" object and a traceId (the chain's shape, M25)
#   access  text lines, one per call, written when it ended: "completed GET /x for 1.2.3.4:5, 200 OK in 12.3ms"
#   legacy  JSON lines with a thread and NO trace id; one call at a time per thread, except one overlapping pair

function stamp(sec,   z, era, doe, yoe, y, doy, mp, d, m, s) {
  z = int(sec / 86400) + 719468; s = sec % 86400
  era = int(z / 146097); doe = z - era * 146097
  yoe = int((doe - int(doe / 1460) + int(doe / 36524) - int(doe / 146096)) / 365)
  y = yoe + era * 400; doy = doe - (365 * yoe + int(yoe / 4) - int(yoe / 100))
  mp = int((5 * doy + 2) / 153); d = doy - int((153 * mp + 2) / 5) + 1
  m = (mp < 10) ? mp + 3 : mp - 9; if (m <= 2) y++
  return sprintf("%04d-%02d-%02dT%02d:%02d:%02d", y, m, d, int(s / 3600), int((s % 3600) / 60), int(s % 60))
}
function hex(len,   s, k) { s = ""; for (k = 0; k < len; k++) s = s sprintf("%x", int(rand() * 16)); return s }
function uuid() { return hex(8) "-" hex(4) "-4" hex(3) "-8" hex(3) "-" hex(12) }
function at(ms) { return stamp(base + int(ms / 1000)) sprintf(".%03dZ", ms % 1000) }
function put(ms, line) { ms = int(ms); if (ms < 0) ms = 0; if (ms > 1999) ms = 1999; bucket[ms] = bucket[ms] line "\n" }
function jline(ms, lvl, logger, thread, msg, trace, http,   l) {
  l = sprintf("{\"@timestamp\":\"%s\",\"level\":\"%s\",\"logger_name\":\"%s\",\"thread_name\":\"%s\",\"message\":\"%s\"", at(ms), lvl, logger, thread, msg)
  if (trace != "") l = l ",\"traceId\":\"" trace "\""
  if (http != "") l = l ",\"http\":{" http "}"
  put(ms, l "}")
}
function sqltext(kind, k) {
  if (kind == "insert") return k == 0 ? "insert into orders (id,status,amount) values (?,?,?)" : "insert into order_lines (order_id,sku,qty) values (?,?,?)"
  if (kind == "update") return "update order_lines set qty=?,updated_at=? where id=?"
  if (kind == "delete") return "delete from orders where id=?"
  return "select o1_0.id,o1_0.status,o1_0.amount from orders o1_0 where o1_0.id=?"
}

BEGIN {
  srand(ord * 7919 + base)
  noisy = (win % 3 == 0)
  if (mode == "legacy") { legacy(); flush(); exit }
  for (j = 0; j < n; j++) {
    i = ctr + j; k = i % 100
    trace = (mode == "shop") ? uuid() : ""
    cr = "c" ord "-" i; thr = "exec-" (1 + i % 8)
    caller = "10.45." (1 + i % 3) "." (2 + i % 200)
    method = "GET"; id = 1000 + int(rand() * 9000); uri = "/v1/orders/" id; status = 200; dur = 4 + int(rand() * 40)
    nsql = 0; sqlk = ""; out = 0; ostatus = 200; odur = 18; err = ""; warn = ""; noreply = 0; dup = 0; probe = 0
    if (k < 36) { nsql = 1; sqlk = "select" }
    else if (k < 40) { status = 404; uri = "/v1/orders/" (90000 + i) }
    else if (k < 55) { method = "POST"; uri = "/v1/orders"; status = 201; dur = 60 + int(rand() * 100); nsql = 3; sqlk = "insert"; out = 1 }
    else if (k < 65) { method = "PUT"; uri = "/v1/orders/" id "/lines/" (1 + i % 5); dur = 20 + int(rand() * 60); nsql = 2; sqlk = "update" }
    else if (k < 70) { method = "DELETE"; status = 204; nsql = 1; sqlk = "delete" }
    else if (k < 75) { uri = "/v1/export?access_token=" hex(12) "&from=2026-01-01"; dur = 700 + int(rand() * 700) }
    else if (k < 85) { uri = "/actuator/health/liveness"; dur = 1; probe = 1 }
    else if (k < 90) { method = "OPTIONS"; uri = "/v1/orders"; status = 204; dur = 1 }
    else { uri = "/v1/orders?page=" (i % 7); nsql = 2; sqlk = "select" }
    if (!probe) {
      if (i % 53 == 0) { status = 500; err = "ledger unavailable: connection reset" }
      if (i % 47 == 0) { status = 502; out = 1; ostatus = 504; odur = 30; dur += 40; err = "payment gateway timed out" }
      if (i % 61 == 0) noreply = 1
      if (i % 71 == 0 && mode == "shop") dup = 1
      if (i % 29 == 0 && method == "POST") { status = 409; warn = "duplicate order detected" }
    }
    if (dur > 1500) dur = 1500
    st = int(rand() * (2000 - dur - 90))
    if (mode == "access") {
      if (!noreply) put(st + dur, sprintf("%s INFO [%s] i.g.a.AccessLog - completed %s %s for %s:%d, %d OK in %d.%dms", at(st + dur), thr, method, uri, caller, 40000 + i % 20000, status, dur, i % 10))
      if (noisy && j == 0) put(st, sprintf("%s INFO [%s] i.g.a.Cache - cache refreshed (%d entries)", at(st), thr, 100 + i % 50))
      continue
    }
    http = sprintf("\"origin\":\"remote\",\"type\":\"request\",\"correlation\":\"%s\",\"method\":\"%s\",\"uri\":\"%s\",\"remote\":\"%s\"", cr, method, uri, caller)
    jline(st, "INFO", "org.zalando.logbook.Logbook", thr, "Incoming Request: " cr, trace, http)
    for (s = 0; s < nsql; s++) jline(st + 2 + s, "DEBUG", "org.hibernate.SQL", thr, sqltext(sqlk, s), trace, "")
    if (out) {
      oc = "o" ord "-" i
      jline(st + 8, "INFO", "org.zalando.logbook.Logbook", thr, "Outgoing Request: " oc, trace,
        sprintf("\"origin\":\"local\",\"type\":\"request\",\"correlation\":\"%s\",\"method\":\"GET\",\"uri\":\"http://payment/v1/charges/%d\"", oc, id))
      jline(st + 8 + odur, "INFO", "org.zalando.logbook.Logbook", thr, "Incoming Response: " oc, trace,
        sprintf("\"origin\":\"remote\",\"type\":\"response\",\"correlation\":\"%s\",\"status\":%d,\"duration\":%d", oc, ostatus, odur))
    }
    if (warn != "") jline(st + dur - 6, "WARN", "i.g.s.OrderService", thr, warn, trace, "")
    if (err != "") jline(st + dur - 3, "ERROR", "i.g.s.OrderService", thr, err, trace, "")
    if (!noreply) jline(st + dur, "INFO", "org.zalando.logbook.Logbook", thr, "Outgoing Response: " cr, trace,
      sprintf("\"origin\":\"local\",\"type\":\"response\",\"correlation\":\"%s\",\"status\":%d,\"duration\":%d", cr, status, dur))
    if (dup) { # a retry: the same trace received again by this service
      cr2 = cr "r"
      jline(st + dur + 30, "INFO", "org.zalando.logbook.Logbook", thr, "Incoming Request: " cr2, trace,
        sprintf("\"origin\":\"remote\",\"type\":\"request\",\"correlation\":\"%s\",\"method\":\"%s\",\"uri\":\"%s\",\"remote\":\"%s\"", cr2, method, uri, caller))
      jline(st + dur + 45, "INFO", "org.zalando.logbook.Logbook", thr, "Outgoing Response: " cr2, trace,
        sprintf("\"origin\":\"local\",\"type\":\"response\",\"correlation\":\"%s\",\"status\":200,\"duration\":15", cr2))
    }
  }
  flush()
}

# legacy: no trace id. Two calls a window, one in each second, each on its own thread; every tenth window an async
# pair shares one thread at the same time, and a line of that thread falls inside both.
function legacy(   j, i, st, dur, thr, cr, id, a, b) {
  for (j = 0; j < 2; j++) {
    i = ctr + j; thr = "exec-" (1 + j); cr = "l" ord "-" i; id = 100 + int(rand() * 800)
    dur = 30 + int(rand() * 200); st = j * 1000 + 50 + int(rand() * 300)
    jline(st, "INFO", "org.zalando.logbook.Logbook", thr, "Incoming Request: " cr, "",
      sprintf("\"origin\":\"remote\",\"type\":\"request\",\"correlation\":\"%s\",\"method\":\"POST\",\"uri\":\"/legacy/invoices/%d/post\",\"remote\":\"10.46.0.%d\"", cr, id, 2 + i % 50))
    jline(st + 4, "DEBUG", "org.hibernate.SQL", thr, "insert into invoice_posting (invoice_id,state) values (?,?)", "", "")
    jline(st + 9, "DEBUG", "org.hibernate.SQL", thr, "update invoices set state=? where id=?", "", "")
    jline(st + dur, "INFO", "org.zalando.logbook.Logbook", thr, "Outgoing Response: " cr, "",
      sprintf("\"origin\":\"local\",\"type\":\"response\",\"correlation\":\"%s\",\"status\":200,\"duration\":%d", cr, dur))
    jline(st + 5, "INFO", "i.g.l.Scheduler", "sched-1", "heartbeat", "", "") # another thread, inside the call: not its line
  }
  if (win % 10 == 0) {
    a = "la" ord "-" ctr; b = "lb" ord "-" ctr
    jline(1100, "INFO", "org.zalando.logbook.Logbook", "exec-9", "Incoming Request: " a, "",
      sprintf("\"origin\":\"remote\",\"type\":\"request\",\"correlation\":\"%s\",\"method\":\"POST\",\"uri\":\"/legacy/async/a\",\"remote\":\"10.46.0.9\"", a))
    jline(1300, "INFO", "org.zalando.logbook.Logbook", "exec-9", "Incoming Request: " b, "",
      sprintf("\"origin\":\"remote\",\"type\":\"request\",\"correlation\":\"%s\",\"method\":\"POST\",\"uri\":\"/legacy/async/b\",\"remote\":\"10.46.0.9\"", b))
    jline(1500, "INFO", "i.g.l.Worker", "exec-9", "whose line is this", "", "")
    jline(1700, "INFO", "org.zalando.logbook.Logbook", "exec-9", "Outgoing Response: " a, "",
      sprintf("\"origin\":\"local\",\"type\":\"response\",\"correlation\":\"%s\",\"status\":202,\"duration\":600", a))
    jline(1800, "INFO", "org.zalando.logbook.Logbook", "exec-9", "Outgoing Response: " b, "",
      sprintf("\"origin\":\"local\",\"type\":\"response\",\"correlation\":\"%s\",\"status\":202,\"duration\":500", b))
  }
}

function flush(   ms) { for (ms = 0; ms < 2000; ms++) if (ms in bucket) printf "%s", bucket[ms] }
