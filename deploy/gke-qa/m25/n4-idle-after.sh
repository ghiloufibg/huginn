#!/usr/bin/env bash
# M25 N-4/N-19 follow-up: does RSS keep rising while Huginn idles after a correlation search?
# Variants, each in a fresh process (plain binary, PID = child of the tmux pane), sampled every 10 s for 240 s
# after the action: control (nothing), search (one search to its end, esc back), cancel (a search cancelled at 3 s),
# tree (logs + request tree opened and closed, no search). Per sample: RSS, threads, fds, conns, open pods/log streams.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=${BIN:-/tmp/m25/huginn-plain}; export CFGX=$CFG; R=$OUT/n; mkdir -p $R; OUTF=$R/n4-idle-after-$(basename $BIN).tsv
printf 'binary\tvariant\tt_s\trss_kb\tthreads\tfds\tconns\topen_log\n' > $OUTF
for variant in ${VARIANTS:-control search cancel tree}; do
  tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 4
  PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1)
  case $variant in
    search) tkey C-x; ttype aaaaaaaa-1111-4111-8111-000000000001; tkey Enter; sleep 0.6; tkey Enter; twait CORRELATION 20; sleep 35; tkey Escape; sleep 1;;
    cancel) tkey C-x; ttype aaaaaaaa-1111-4111-8111-000000000001; tkey Enter; sleep 0.6; tkey Enter; sleep 3; tkey Escape; sleep 1;;
    tree) tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 4; tkey h; sleep 1; tkey Escape; tkey Escape; tkey Escape; sleep 1;;
  esac
  for t in $(seq 0 10 240); do
    printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$(basename $BIN)" $variant $t "$(awk '/VmRSS/{print $2}' /proc/$PID/status)" "$(awk '/Threads/{print $2}' /proc/$PID/status)" \
      "$(ls /proc/$PID/fd | wc -l)" "$(ss -tnp 2>/dev/null | grep -c "pid=$PID,")" "$(tail -1 $PX/streams.tsv | cut -f2)" >> $OUTF
    sleep 10
  done
  awk -F'\t' -v v=$variant '$2==v && ($3==0 || $3==60 || $3==120 || $3==240){printf "%s t=%3ss rss=%s thr=%s fds=%s conns=%s open_log=%s\n", $2,$3,$4,$5,$6,$7,$8}' $OUTF
done
tstop
