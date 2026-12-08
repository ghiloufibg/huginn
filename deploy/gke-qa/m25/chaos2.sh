#!/usr/bin/env bash
# M25 R-2: cut the network (the proxy's `cut` flag drops every connection and refuses new ones) for 120 s on each
# screen, then restore. Screen text is captured at +20 s, +100 s, and +20 s and +60 s after the restore; RSS,
# threads, fds before and after. Plain binary.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; export CFGX=$CFG; R=$OUT/r; mkdir -p $R
hdr() { tmux -L m25 capture-pane -t hg -p | head -1 | tr -s ' ' | grep -o "kubernetes.*" | cut -c1-70; }
body() { tmux -L m25 capture-pane -t hg -p | grep -aE "stale|unreachable|retry|network|since|offline" | head -2 | tr -s ' ' | cut -c1-120 | tr '\n' '|'; }
for screen in services usage logs; do
  tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 3
  PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1)
  case $screen in usage) tkey u; sleep 20;; logs) tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 8;; esac
  snapv() { printf '    rss=%s thr=%s fds=%s conns=%s\n' "$(awk '/VmRSS/{print $2}' /proc/$PID/status)" "$(awk '/Threads/{print $2}' /proc/$PID/status)" "$(ls /proc/$PID/fd | wc -l)" "$(ss -tnp 2>/dev/null | grep -c "pid=$PID,")"; }
  echo "== R-2 on $screen"; echo "  before:  $(hdr)"; snapv
  touch $PX/cut; sleep 20; echo "  cut +20s:  $(hdr) | $(body)"; sleep 80; echo "  cut +100s: $(hdr) | $(body)"
  tmux -L m25 capture-pane -t hg -p > $R/r2-$screen-cut.txt
  sleep 20; rm -f $PX/cut; sleep 20; echo "  restored +20s: $(hdr)"; sleep 40; echo "  restored +60s: $(hdr)"; snapv
  alive=$(tmux -L m25 has-session -t hg 2>/dev/null && echo yes || echo NO); echo "  alive: $alive"
  tstop
done
