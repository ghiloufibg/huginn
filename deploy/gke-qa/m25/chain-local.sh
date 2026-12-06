#!/usr/bin/env bash
# M25 phase 0 (docs/plan/M25-gke-full-qa.md §3.1, §9): build the three chain images and run the
# chain in Docker on this machine, with the loadgen, to see the lines the services really write.
# Nothing here touches GCP. Run in WSL (or anywhere with docker).
#
#   chain-local.sh up      build the images, start ledger-stub, payment-service, order-orchestrator
#   chain-local.sh load    run the loadgen once through every failure mode and plain requests
#   chain-local.sh logs    write each service's log to OUT/<service>.log
#   chain-local.sh down    remove the containers and the network
#
# OUT (default /tmp/m25/chain) receives the logs; the images are tagged :local.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
SVC="$HERE/../services"
OUT=${OUT:-/tmp/m25/chain}
NET=m25-chain

up() {
  for s in ledger-stub payment-service order-orchestrator; do
    echo "== build $s"
    docker build -q -t "huginn-m25/$s:local" "$SVC/$s"
  done
  docker network create "$NET" >/dev/null 2>&1 || true
  docker run -d --name ledger-stub --network "$NET" -e JAVA_OPTS=-Xmx200m huginn-m25/ledger-stub:local >/dev/null
  docker run -d --name payment-service --network "$NET" \
    -e JAVA_OPTS=-Xmx300m -e LEDGER_URL=http://ledger-stub:8080 \
    -e PAYMENT_PROCESSING_INTERVAL_MS=20000 huginn-m25/payment-service:local >/dev/null
  docker run -d --name order-orchestrator --network "$NET" \
    -e JAVA_OPTS=-Xmx300m -e BACKLOG_ENABLED=false -e PAYMENT_URL=http://payment-service:8080 \
    huginn-m25/order-orchestrator:local >/dev/null
  echo "waiting for the three services to answer"
  for s in ledger-stub payment-service order-orchestrator; do
    for _ in $(seq 1 90); do
      docker exec "$s" wget -q -O- http://localhost:8080/actuator/health >/dev/null 2>&1 && break
      sleep 2
    done
    docker exec "$s" wget -q -O- http://localhost:8080/actuator/health >/dev/null 2>&1 || { echo "$s did not come up"; docker logs --tail 40 "$s"; exit 1; }
    echo "$s is up"
  done
}

load() {
  docker run --rm --network "$NET" -v "$HERE/loadgen.sh:/loadgen.sh:ro" \
    -e COUNT="${COUNT:-32}" -e PAUSE=0.3 -e REUSE_EVERY=5 \
    -e FAILS="- - payment502 - ledger-silent - retry - nocorr - badbody - bigbody - exception" \
    busybox:stable sh /loadgen.sh
}

logs() {
  mkdir -p "$OUT"
  for s in ledger-stub payment-service order-orchestrator; do
    docker logs "$s" > "$OUT/$s.log" 2>&1
    echo "$OUT/$s.log: $(wc -l < "$OUT/$s.log") lines"
  done
}

down() {
  docker rm -f ledger-stub payment-service order-orchestrator >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
}

case "${1:-}" in
  up) up ;; load) load ;; logs) logs ;; down) down ;;
  *) echo "usage: $0 up|load|logs|down" >&2; exit 2 ;;
esac
