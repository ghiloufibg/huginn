#!/bin/sh
# M25 loadgen (docs/plan/M25-gke-full-qa.md §3.1). busybox sh and wget only, so it runs in a
# busybox pod on the cluster and in a container next to the local chain alike.
#
#   TARGET        entry of the chain, default http://order-orchestrator:8080/orders
#   PAUSE         seconds between two requests of one worker, default 0.5 (2 requests/s)
#   WORKERS       parallel workers, default 1 (burst mode: raise it, N-14)
#   FAILS         the failures to ask for, in rotation, one per request; "-" is a plain request.
#                 Default: nothing but plain requests. Example: "- - - - payment502 - ledger-silent - retry"
#                 Values: payment502 ledger-silent retry nocorr badbody bigbody exception
#   REUSE_EVERY   every Nth request reuses the correlation id of the previous one under a new
#                 trace, as a client retry does (X-6); default 0 = never
#   COUNT         stop after this many requests per worker; default 0 = run for ever
#
# One line per request on stdout: worker, number, fail, correlation id, HTTP status.
TARGET=${TARGET:-http://order-orchestrator:8080/orders}
PAUSE=${PAUSE:-0.5}
WORKERS=${WORKERS:-1}
FAILS=${FAILS:--}
REUSE_EVERY=${REUSE_EVERY:-0}
COUNT=${COUNT:-0}

uuid() { cat /proc/sys/kernel/random/uuid; }

# One POST. busybox wget prints the status of a failure as "wget: server returned error:
# HTTP/1.1 502 Bad Gateway", and as "  HTTP/1.1 200 OK" on success: take the last "HTTP/x NNN".
request() {
  if [ "$2" = "-" ]; then
    wget -q -S -O /dev/null -T 10 --post-data='' --header="X-Correlation-ID: $1" "$TARGET" 2>&1
  else
    wget -q -S -O /dev/null -T 10 --post-data='' --header="X-Correlation-ID: $1" --header="X-Fail: $2" "$TARGET" 2>&1
  fi | grep -o 'HTTP/[0-9.]* [0-9][0-9][0-9]' | tail -n 1 | cut -d' ' -f2
}

worker() {
  w=$1; n=0; prev=""
  set -- $FAILS
  nfails=$#
  while [ "$COUNT" -eq 0 ] || [ "$n" -lt "$COUNT" ]; do
    n=$((n + 1))
    # the Nth failure of the rotation
    i=$(( (n - 1) % nfails + 1 ))
    eval "fail=\${$i}"
    if [ "$REUSE_EVERY" -gt 0 ] && [ $((n % REUSE_EVERY)) -eq 0 ] && [ -n "$prev" ]; then
      cid=$prev
    else
      cid=$(uuid)
    fi
    prev=$cid
    code=$(request "$cid" "$fail")
    echo "worker=$w n=$n fail=$fail correlation=$cid status=${code:-none}"
    sleep "$PAUSE"
  done
}

w=1
while [ "$w" -le "$WORKERS" ]; do
  worker "$w" &
  w=$((w + 1))
done
wait
