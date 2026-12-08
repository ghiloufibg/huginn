#!/usr/bin/env bash
# M25 N-5 soak: 60 minutes, alone on the cluster, the plain binary cycling every 5 minutes through services (60 s idle),
# usage (60 s), the logs of the chain following the loadgen at 2 requests/s (60 s) and the Kafka records of orders following
# (60 s). RSS, threads, fds and connections every 30 s, with the open pods/log streams of the proxy.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; export CFGX=$CFG; R=$OUT/n; mkdir -p $R; F=$R/soak.tsv
printf 'minute\trss_kb\tthreads\tfds\tconns\topen_log\tphase\n' > $F
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 3
PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1); T0=$(date +%s)
sample() { printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$(( ($(date +%s)-T0)/60 ))" "$(awk '/VmRSS/{print $2}' /proc/$PID/status)" "$(awk '/Threads/{print $2}' /proc/$PID/status)" "$(ls /proc/$PID/fd | wc -l)" "$(ss -tnp 2>/dev/null | grep -c "pid=$PID,")" "$(tail -1 $PX/streams.tsv | cut -f2)" "$1" >> $F; }
hold() { local end=$((SECONDS+$1)); while [ $SECONDS -lt $end ]; do sample "$2"; sleep 30; done; }
while [ $(( $(date +%s) - T0 )) -lt 3600 ]; do
  tkey Escape; tkey Escape; tkey Escape; sleep 1; hold 60 services
  tkey u; sleep 3; hold 60 usage; tkey Escape; sleep 1
  tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 4; hold 60 logs-follow; tkey Escape; tkey Escape; sleep 1
  tkey M; sleep 4; tkey Home; tkey Enter; sleep 4; tkey f; hold 60 kafka-follow; tkey Escape; tkey Escape; tkey Escape; sleep 1
  tkey Escape; tkey / ; tkey Escape; sleep 20; sample idle
done
sample end; tstop; echo "soak done in $(( $(date +%s) - T0 )) s"
