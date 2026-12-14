#!/bin/sh
# M26 QA fixture: a service that writes the logs of RATE calls a second, in windows of two seconds (emit.awk).
# MODE=shop|access|legacy, RATE=calls a second. The window is always in the past (3 s), so no line is in the future
# and the stream is in time order.
MODE=${MODE:-shop}
RATE=${RATE:-2}
ORD=$(( $(echo "${HOSTNAME:-pod}" | cksum | cut -d' ' -f1) % 1000 ))
next=$(( $(date +%s) - 3 ))
ctr=0
win=0
while :; do
  now=$(date +%s)
  if [ "$now" -ge $((next + 3)) ]; then
    awk -v mode="$MODE" -v base="$next" -v n=$((RATE * 2)) -v ctr="$ctr" -v ord="$ORD" -v win="$win" -f /emit/emit.awk
    ctr=$((ctr + RATE * 2))
    win=$((win + 1))
    next=$((next + 2))
  else
    sleep 1
  fi
done
