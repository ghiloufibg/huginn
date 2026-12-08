#!/bin/sh
# M25 correlation volume fixture (docs/plan/M25-gke-full-qa.md §3.2). busybox sh and awk only.
# Each pod of the StatefulSet writes LINES JSON lines at once (timestamps spread over the last SPAN
# seconds), then one line every TRICKLE seconds. Planted ids give a search an exact oracle.
#
#   NS       namespace, set by the manifest (downward API)
#   ORD      the pod's ordinal, from the hostname
#   LINES    default 40000      SPAN default 600     TRICKLE default 300
#
# Planted lines (ordinals 0..14 in each of qa-rec and qa-rec2):
#   A aaaaaaaa-1111-4111-8111-000000000001  field traceId       ord%5==0, lines 1000 and 30000
#                                           => 3 pods x 2 ns x 2 lines = 12 lines
#   B bbbbbbbb-2222-4222-8222-000000000002  field traceId       qa-rec2 ord 7, the last three lines (n-2..n)
#                                           => 3 lines, all in ONE container, late in the log
#   C cccccccc-3333-4333-8333-000000000003  in the MESSAGE only qa-rec ord 3, lines 5000 and 5001
#                                           => 2 lines the correlation search cannot map to a field
#   D dddddddd-4444-4444-8444-000000000004  field correlationId ord 1 of each ns, line 2000
#                                           => 2 lines, found through correlation.id_fields
ORD=${HOSTNAME##*-}
NS=${NS:-unknown}
LINES=${LINES:-40000}
SPAN=${SPAN:-600}
TRICKLE=${TRICKLE:-300}
now=$(date +%s)

awk -v ord="$ORD" -v ns="$NS" -v n="$LINES" -v span="$SPAN" -v now="$now" -v chunk="${CHUNK:-5000}" '
function stamp(t,   days, sec, z, era, doe, yoe, y, doy, mp, d, m) {
  days = int(t / 86400); sec = t - days * 86400
  z = days + 719468; era = int(z / 146097); doe = z - era * 146097
  yoe = int((doe - int(doe / 1460) + int(doe / 36524) - int(doe / 146096)) / 365)
  y = yoe + era * 400; doy = doe - (365 * yoe + int(yoe / 4) - int(yoe / 100))
  mp = int((5 * doy + 2) / 153); d = doy - int((153 * mp + 2) / 5) + 1
  m = (mp < 10) ? mp + 3 : mp - 9; if (m <= 2) y++
  return sprintf("%04d-%02d-%02dT%02d:%02d:%02d", y, m, d, int(sec / 3600), int((sec % 3600) / 60), int(sec % 60))
}
function hex32(   s, k) { s = ""; for (k = 0; k < 4; k++) s = s sprintf("%08x", int(rand() * 2147483647)); return s }
BEGIN {
  srand(ord * 7919 + now)
  split("INFO INFO INFO INFO DEBUG WARN INFO INFO ERROR INFO", lv, " ")
  for (i = 1; i <= n; i++) {
    t = now - span + i * span / n
    sec = int(t); if (sec != lastsec) { head = stamp(sec); lastsec = sec }
    ms = int((t - sec) * 1000)
    trace = hex32(); extra = ""; msg = "v " i
    if (ord % 5 == 0 && (i == 1000 || i == 30000)) trace = "aaaaaaaa-1111-4111-8111-000000000001"
    if (ns == "qa-rec2" && ord == 7 && (i >= n - 2)) trace = "bbbbbbbb-2222-4222-8222-000000000002"
    # C: the id in the MESSAGE and NO trace_id at all. Huginn counts a line as "mentions the id but no field
    # maps it" only then (a line with another trace_id is deliberately not a hit), so this is what X-8 needs.
    if (ns == "qa-rec" && ord == 3 && (i == 5000 || i == 5001)) { msg = "retrying order cccccccc-3333-4333-8333-000000000003 after a timeout"; trace = "" }
    if (ord == 1 && i == 2000) extra = ",\"correlationId\":\"dddddddd-4444-4444-8444-000000000004\""
    tid = (trace == "") ? "" : ",\"traceId\":\"" trace "\""
    printf "{\"@timestamp\":\"%s.%03dZ\",\"level\":\"%s\",\"message\":\"%s\"%s%s}\n", head, ms, lv[i % 10 + 1], msg, tid, extra
    # Paced: the kubelet checks the log size every 10 s and rotates at 10 MiB, and kubectl logs serves
    # what the rotation kept. 33 MB written in 3 s left 7 lines (measured). CHUNK lines, then a second.
    if (i % chunk == 0) { fflush(); system("sleep 1") }
  }
  printf "{\"@timestamp\":\"%s.000Z\",\"level\":\"INFO\",\"message\":\"burst done: %d lines\",\"traceId\":\"%s\"}\n", stamp(now), n, hex32()
}'

# then a slow trickle, so the live view and the search tail have something to read
i=0
while true; do
  i=$((i + 1))
  printf '{"@timestamp":"%s.000Z","level":"INFO","logger_name":"qa.volume","message":"trickle %d of pod %s","traceId":"%08x%08x%08x%08x"}\n' \
    "$(date -u +%Y-%m-%dT%H:%M:%S)" "$i" "$ORD" "$i" "$ORD" "$i" "$$"
  sleep "$TRICKLE"
done
