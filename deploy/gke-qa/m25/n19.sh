#!/usr/bin/env bash
# M25 N-19 (D-091, buffers grow with their lines): the same session on the plain binary and on baseline-buf (83f4900,
# before lazy buffers): open the logs of 20 services in turn (the chain, volume, payloads...: the same workloads
# repeated is fine, each open allocates a screen), close each, 10 trace views, 5 correlation searches. RSS after each
# group and after a settle. Both binaries read the SAME cluster in the same minutes, one after the other.
#   n19.sh
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
R=$OUT/n; mkdir -p $R; export CFGX=${CFGX:-$CFG}; [ "${WHICH:-both}" = baseline ] || : > $R/n19.tsv
[ "${WHICH:-both}" = baseline ] || printf "binary	phase	rss_kb	threads
" > $R/n19.tsv
run() { # label binary
  BIN=$2
  tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 3
  PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1)
  s() { printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$(awk '/VmRSS/{print $2}' /proc/$PID/status)" "$(awk '/Threads/{print $2}' /proc/$PID/status)" | tee -a $R/n19.tsv; }
  s $1 start
  for i in $(seq 1 20); do tkey /; ttype "$(printf '%s' order-orchestrator payment-service edge-lines payloads volume dense | tr ' ' '\n' | sed -n "$((i % 6 + 1))p")"; tkey Enter; tkey Enter; sleep 3.5; tkey 5; sleep 2; tkey Escape; tkey Escape; sleep 0.5; done
  s $1 after-20-logs-closed; sleep 20; s $1 settled-20s
  for i in $(seq 1 10); do tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 3; tkey Down; tkey Down; tkey v; sleep 1; tkey Escape; tkey Escape; tkey Escape; sleep 0.4; done
  s $1 after-10-trace-views; sleep 20; s $1 settled-20s
  for i in 1 2 3 4 5; do tkey C-x; ttype aaaaaaaa-1111-4111-8111-000000000001; tkey Enter; sleep 0.5; tkey Enter; sleep 30; tkey Escape; tkey Escape; sleep 1; done
  s $1 after-5-searches; sleep 30; s $1 settled-30s; sleep 60; s $1 settled-90s
  tstop
}
[ "${WHICH:-both}" != baseline ] && run new /tmp/m25/huginn-plain
run baseline /tmp/m25/huginn-baseline-buf
echo; awk -F'\t' 'NR>1{print}' $R/n19.tsv
