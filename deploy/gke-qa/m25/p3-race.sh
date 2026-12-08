#!/usr/bin/env bash
# M25 R-1 / R-15: the race binary through the search, the request tree, payloads and key mashing, on the cluster.
# Every `DATA RACE` report goes to $OUT/race/race.* (GORACE log_path); any file there is a P0.
#   p3-race.sh TRACE_ID_OF_A_FRESH_REQUEST
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-race; TID=$1; RD=$OUT/race; rm -rf $RD; mkdir -p $RD
export GORACE="log_path=$RD/race history_size=7 halt_on_error=0"
unset GOCOVERDIR
echo "binary: $($BIN --version)"
note() { echo "[$(date +%T)] $*"; }
alive() { tmux -L m25 has-session -t "$T" 2>/dev/null && tmux -L m25 capture-pane -t "$T" -p | grep -aq "huginn"; }

note "CLI: huginn trace x3 (workers, progress counter)"
for i in 1 2 3; do KUBECONFIG=$PX/kubeconfig $BIN trace "$TID" -e rec --yes --since 6h --config $CFG >/dev/null 2>&1; echo "  trace $i exit=$?"; done

note "TUI: search, cancel mid-search, search to the end, order, zoom, filter, back"
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 1
for round in 1 2 3; do
  tkey C-x; sleep 0.4; ttype "$TID"; tkey Enter; sleep 0.8; tkey Enter; sleep 2; tkey Escape; sleep 1       # cancelled while running
  tkey Escape; sleep 0.5
done
tkey C-x; sleep 0.4; ttype "$TID"; tkey Enter; sleep 0.8; tkey Enter; twait CORRELATION 20; sleep 40
for k in o o o Down Down Enter J K Escape / payment Enter Escape Escape; do tkey $k; done; sleep 1
alive && echo "  search flow: alive" || echo "  search flow: DEAD"
tkey Escape; tkey Escape; sleep 1

note "TUI: request tree and payloads under live lines"
tkey /; ttype order-orch; tkey Enter; tkey Enter; twait logs 20; sleep 4
tkey /; ttype "$TID"; tkey Enter; sleep 2; tkey Home; sleep 0.4; tkey h; sleep 1.5
for k in j j j Enter Enter k k Enter Escape; do tkey $k; done; sleep 1; tkey Escape; sleep 1
for k in Down Down Down O O R Down O R; do tkey $k; done
alive && echo "  tree + payloads: alive" || echo "  tree + payloads: DEAD"
tstop

note "R-14 mashing: 1500 random keys at about 100/s into the logs screen, then the services screen"
python3 - "$RD/mash.steps" <<'EOF'
import random, sys
random.seed(14)
keys = list("abcdefghijklmnopqrstuvwxyz0123456789/?<>[]=!") + ["up", "down", "left", "right", "enter", "esc", "tab", "space", "pgup", "pgdown", "home", "end", "ctrl+r", "ctrl+t", "ctrl+f"]
keys = [k for k in keys if k not in ("q", "ctrl+c")]
out = ["wait synced 60", "sleep 1", "key /", "type order-orch", "key enter", "key enter", "sleep 4"]
for i in range(1500):
    out.append("key " + random.choice(keys))
    if i % 10 == 9:
        out.append("sleep 0.1")
out += ["sleep 1", "key esc", "sleep 0.3", "key esc", "key esc", "key esc", "sleep 0.5", "key q", "quit 8"]
open(sys.argv[1], "w").write("\n".join(out) + "\n")
EOF
python3 ../m25-pty.py --out $RD/mash --size 160x45 --env KUBECONFIG=$PX/kubeconfig --env GORACE="log_path=$RD/race history_size=7" $RD/mash.steps -- $BIN --config $CFG -e rec > $RD/mash.log 2>&1
echo "  mash exit=$? $(grep -E 'status|restored|left|off|shown' $RD/mash/summary.txt | tr '\t\n' ' ' | cut -c1-200)"
echo "  panic in output: $(grep -ac 'panic:\|fatal error' $RD/mash/raw.bin)"

note "result"
ls $RD/race.* 2>/dev/null | wc -l | sed 's/^/DATA RACE reports: /'
for f in $RD/race.*; do [ -e "$f" ] && head -12 "$f"; done
