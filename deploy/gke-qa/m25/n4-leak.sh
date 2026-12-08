#!/usr/bin/env bash
# M25 N-4 (leak by cycling) and N-1 (idle footprint): the PLAIN binary in tmux; the PID is the child of the pane's shell
# (not found by command line: M22's first leak run sampled the wrong process). Per phase: RSS, threads, fds,
# connections to the API server, taken after a settle. Cycles: logs -> request tree -> payload -> zoom -> back,
# usage, Kafka topics, the correlation prompt, the correlation search started and cancelled.
#   n4-leak.sh CYCLES
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; N=${1:-200}; R=$OUT/n; mkdir -p $R; export CFGX=$CFG
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 3
PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE -f "huginn-plain" | head -1)
[ -z "$PID" ] && { echo "no pid"; exit 1; }; echo "pid=$PID ($(tr '\0' ' ' < /proc/$PID/cmdline | cut -c1-60))"
sample() { # label
  local rss thr fds conn; rss=$(awk '/VmRSS/{print $2}' /proc/$PID/status); thr=$(awk '/Threads/{print $2}' /proc/$PID/status)
  fds=$(ls /proc/$PID/fd | wc -l); conn=$(ss -tnp 2>/dev/null | grep -c "pid=$PID,")
  printf '%s\t%s\t%s\t%s\t%s\n' "$1" "$rss" "$thr" "$fds" "$conn" | tee -a $R/n4.tsv; }
printf 'phase\trss_kb\tthreads\tfds\tconns\n' > $R/n4.tsv
echo "== N-1 idle: services screen, 60 s, 1 sample / 10 s"; for i in 1 2 3 4 5 6; do sample idle-services-$i; sleep 10; done
tkey /; ttype order-orch; tkey Enter; sleep 1
cyc() { D=0.25
  tkey Enter; sleep 1.2; tkey h; sleep 0.4; tkey Escape; tkey Down; tkey O; tkey O; tkey Enter; sleep 0.3; tkey Escape; tkey Escape
  sleep 0.2; tkey u; sleep 0.8; tkey Escape; tkey M; sleep 0.8; tkey Escape
  tkey C-x; ttype "aaaaaaaa-1111-4111-8111-000000000001"; tkey Enter; sleep 0.3; tkey Enter; sleep 0.5; tkey Escape; tkey Escape; sleep 0.2; }
sample before-cycles
for i in $(seq 1 $N); do cyc; [ $((i % 25)) -eq 0 ] && sample "after-$i-cycles"; done
sleep 30; sample settled-30s; sleep 60; sample settled-90s
echo "alive: $(tmux -L m25 has-session -t hg 2>/dev/null && echo yes || echo NO); screen: $(tmux -L m25 capture-pane -t hg -p | head -1 | cut -c1-80)"
tstop
