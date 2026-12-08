#!/usr/bin/env bash
# M25 group L on real data: the logs of order-orchestrator (the chain's entry, SQL and Logbook on most lines).
# Each case compares the TUI's line count (status line "N/M lines") with an oracle over `kubectl logs` of the same
# window. The orchestrator must be idle (no loadgen) so that both sides read the same lines.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
mkdir -p "$OUT/l"; R=$OUT/l/l.tsv; : > "$R"; export KUBECONFIG=$HOME/m25/kubeconfig; JQ=$HOME/bin/jq
K="kubectl --context=huginn-reader -n qa-rec"
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a "$R"; }
shown() { tmux -L m25 capture-pane -t "$T" -p | grep -aE "[0-9]+/[0-9]+ lines" | head -1 | sed -n 's/.*· *\([0-9][0-9]*\)\/\([0-9][0-9]*\) lines.*/\1 \2/p'; }
cmp_() { # id label want
  local got; read -r got _ < <(shown); [ "${got:-x}" = "$3" ] && rec "$1" pass "$2: $got = oracle $3" || rec "$1" FAIL "$2: TUI ${got:-none}, oracle $3"; }
opened() { tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50 "$@"; twait synced 60; sleep 1; tkey /; ttype order-orch; tkey Enter; tkey Enter; twait logs 20; sleep 5; }
all=$($K logs deploy/order-orchestrator --since=15m | grep -ac .); echo "oracle: $all lines in 15 m (kubectl logs --since=15m)"
opened
# L-1 windows: the default (15m), then t picker presets by number keys
cmp_ L-1a "default window 15m" "$all"
for pair in "1 15m" "2 30m" "3 40m" "4 45m" "5 1h"; do set -- $pair; tkey "$1"; sleep 2.5
  want=$($K logs deploy/order-orchestrator --since=$2 | grep -ac .); cmp_ "L-1 key $1" "window $2" "$want"; done
tkey 0; sleep 2; l=$(shown); rec "L-1 key 0" info "tail window: ${l:-none}"
# L-4 filters on the 1h window
tkey 5; sleep 2.5
tkey /; ttype "payments"; tkey Enter; sleep 1.5; want=$($K logs deploy/order-orchestrator --since=1h | grep -aci "payments"); cmp_ L-4a "/ payments (text, case-insensitive?)" "$want"
tkey Escape; sleep 0.5
tkey /; ttype "order [0-9]+ stored"; tkey C-r; sleep 0.3; tkey Enter; sleep 1.5
want=$($K logs deploy/order-orchestrator --since=1h | $JQ -R -r 'fromjson? | .message' 2>/dev/null | grep -acE "order [0-9]+ stored"); cmp_ L-4b "ctrl+r regex 'order [0-9]+ stored'" "$want"
tkey Escape; sleep 0.5
tkey /; ttype "(unclosed"; tkey C-r; sleep 0.3; tkey Enter; sleep 1.5; msg=$(tmux -L m25 capture-pane -t "$T" -p | grep -ai "invalid\|regex\|error parsing\|missing" | head -1 | tr -s ' ' | cut -c1-100)
alive=$(tmux -L m25 capture-pane -t "$T" -p | grep -ac "LIVE\|logs"); [ "$alive" -gt 0 ] && rec L-4c pass "invalid regex: still running; message: ${msg:-none shown}" || rec L-4c FAIL "invalid regex killed the screen"
tkey Escape; tkey Escape; sleep 0.5
# L-5 levels
for lv in ERROR WARN; do
  want=$($K logs deploy/order-orchestrator --since=1h | $JQ -R -r 'fromjson? | select(.level=="'$lv'") | .level' 2>/dev/null | grep -ac .); echo "oracle $lv: $want"; done
tkey e; sleep 1.5; want=$($K logs deploy/order-orchestrator --since=1h | $JQ -R -r 'fromjson? | select(.level=="ERROR") | .level' 2>/dev/null | grep -ac .); cmp_ L-5a "e = errors only" "$want"
tkey a; sleep 1.5; cmp_ L-5b "a = all levels" "$($K logs deploy/order-orchestrator --since=1h | grep -ac .)"
tkey w; sleep 1.5; want=$($K logs deploy/order-orchestrator --since=1h | $JQ -R -r 'fromjson? | select(.level=="WARN" or .level=="ERROR") | .level' 2>/dev/null | grep -ac .); cmp_ L-5c "w = warnings and above" "$want"
tkey a; sleep 1
tstop
