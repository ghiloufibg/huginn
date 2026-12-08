#!/usr/bin/env bash
# M25 N-22 / N-23 / N-14: CPU of the plain binary (utime+stime from /proc, over a window) in the logs screen of the chain
# under the loadgen at 2 and at 20 requests/s, with and without the request tree and an opened payload.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; R=$OUT/n; mkdir -p $R; export CFGX=$CFG; K="kubectl --context=gke_huginn-kube-tui_us-east1_huginn-qa -n qa-rec"
printf 'load\tscreen\tcpu_pct_of_a_core\trss_kb\tstatus\n' > $R/n22.tsv
cpu() { # window seconds: percent of one core
  local a b; a=$(awk '{print $14+$15}' /proc/$PID/stat); sleep $1; b=$(awk '{print $14+$15}' /proc/$PID/stat); echo "scale=2; ($b-$a)/$1" | bc -l; echo "  ticks $((b-a)) in $1 s (CLK_TCK=$(getconf CLK_TCK))" >> $R/n22.txt; }
for load in 2 20; do
  if [ $load = 2 ]; then W=1; P=0.5; else W=8; P=0.35; fi
  $K set env deploy/loadgen COUNT=0 'FAILS=-' REUSE_EVERY=0 PAUSE=$P WORKERS=$W >/dev/null; $K scale deploy/loadgen --replicas=0 >/dev/null; $K scale deploy/loadgen --replicas=1 >/dev/null
  $K wait --for=condition=Ready pod -l app=loadgen --timeout=120s >/dev/null; sleep 15
  tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 3; PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1)
  tkey /; ttype order-orch; tkey Enter; tkey Enter; twait logs 20; sleep 12
  st() { tmux -L m25 capture-pane -t hg -p | grep -aE "[0-9]+/[0-9]+ lines|LIVE" | head -1 | tr -s ' ' | cut -c1-110; }
  c=$(cpu 60); echo "load=$load/s following the logs:        cpu ${c}%  rss $(awk '/VmRSS/{print $2}' /proc/$PID/status) KB | $(st)" | tee -a $R/n22.txt
  printf '%s\tlogs follow\t%s\t%s\t%s\n' $load $c $(awk '/VmRSS/{print $2}' /proc/$PID/status) "$(st)" >> $R/n22.tsv
  tkey G; sleep 1; tkey Up; tkey Up; tkey h; sleep 3
  c=$(cpu 60); echo "load=$load/s request tree open:          cpu ${c}%  rss $(awk '/VmRSS/{print $2}' /proc/$PID/status) KB" | tee -a $R/n22.txt
  printf '%s\trequest tree\t%s\t%s\t\n' $load $c $(awk '/VmRSS/{print $2}' /proc/$PID/status) >> $R/n22.tsv
  tkey Escape; sleep 1; tkey G; sleep 1; tkey Up; tkey Up; tkey O; sleep 3
  c=$(cpu 60); echo "load=$load/s a payload open under the cursor: cpu ${c}%  rss $(awk '/VmRSS/{print $2}' /proc/$PID/status) KB" | tee -a $R/n22.txt
  printf '%s\tpayload open\t%s\t%s\t\n' $load $c $(awk '/VmRSS/{print $2}' /proc/$PID/status) >> $R/n22.tsv
  tstop
done
$K scale deploy/loadgen --replicas=0 >/dev/null
cat $R/n22.tsv
