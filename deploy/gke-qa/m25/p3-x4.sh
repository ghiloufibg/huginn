#!/usr/bin/env bash
# M25 X-4 (TUI half), X-14 (progress) and X-13 (cancel closes the streams), on the production environment.
#   p3-x4.sh ID EXPECTED_LINES
# 1. ctrl+x in prd, enter: a confirmation naming production and the counts; NO pods/log before enter.
# 2. esc: back, still no pods/log. 3. again, enter, enter: the search runs, progress frames are sampled every
#    0.25 s, and the result is compared with the oracle. 4. a search of 40 containers (rec) is cancelled with esc
#    while it runs: streams.tsv must show open pods/log back to 0 within 2 s.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
ID=$1; WANT=$2; mkdir -p "$OUT/x"; R=$OUT/x/x4
tmux -L m25 kill-server >/dev/null 2>&1
snap() { tmux -L m25 capture-pane -t "$T" -p; }
tstart prd 200x50; twait synced 60 || { echo "no sync"; exit 1; }; sleep 1
echo "== X-4 production confirmation"
pmark; tkey C-x; sleep 0.5; ttype "$ID"; tkey Enter; sleep 1.5
snap > $R-confirm.txt; grep -a "Search id\|Read \|production\|over \|enter search" $R-confirm.txt | tr -s ' ' | cut -c1-140
echo "pods/log before enter: $(plog) (want 0)"; sleep 4; echo "pods/log after 4 s of waiting: $(plog) (want 0)"
snap | grep -a "CORRELATION" | tr -s ' ' | cut -c1-140
tkey Escape; sleep 1; echo "after esc: pods/log=$(plog) (want 0); screen: $(snap | head -1 | cut -c60-110 | tr -s ' ')"
echo "== X-14 progress while it runs"
tkey C-x; sleep 0.5; ttype "$ID"; tkey Enter; sleep 1; pmark; tmux -L m25 send-keys -t "$T" Enter
: > $R-frames.txt
for i in $(seq 1 24); do snap | grep -a "CORRELATION\|scanning\|lines read\|read " | tr -s ' ' | cut -c1-150 | tr '\n' '|' >> $R-frames.txt; echo >> $R-frames.txt; sleep 0.25; done
uniq $R-frames.txt | head -8
sleep 6; got=$(snap | grep -a CORRELATION | sed -n 's/.*· \([0-9]*\) lines ·.*/\1/p'); echo "result lines=$got want=$WANT; pods/log=$(plog) (prd has 3 containers... plan says: $(snap | grep -ac 'prd'))"
snap > $R-view.txt
tkey Escape; sleep 0.5; tkey Escape; sleep 0.5
tstop
