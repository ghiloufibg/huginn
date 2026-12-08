#!/usr/bin/env bash
# M25 J-1/J-2: O on the SQL lines of one plain request. For each SQL line of the trace in the logs view
# the screen after O is compared, whitespace removed, with the logged message (kubectl logs + jq), and the
# two key bars are read. Run right after the traffic: the logs window is 15 minutes.
#   p3-j.sh TRACE_ID
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
TID=$1; mkdir -p "$OUT/j"; export KUBECONFIG=$HOME/m25/kubeconfig
nows() { tr -d ' \t\r\n'; }
# the logged messages of the SQL lines of the trace, in order
kubectl --context=huginn-reader -n qa-rec logs deploy/order-orchestrator --since=15m | grep -aF "$TID" \
  | $HOME/bin/jq -r 'select(.logger_name=="org.hibernate.SQL") | .message | @json' > "$OUT/j/sql-logged.jsonl"
echo "SQL lines logged for the trace: $(wc -l < "$OUT/j/sql-logged.jsonl")"
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x70; twait synced 60; sleep 1
tkey /; ttype order-orch; tkey Enter; tkey Enter; twait "logs" 20; sleep 4
tkey /; ttype "$TID"; tkey Enter; sleep 2; tkey Home; sleep 0.4
tsnap "$OUT/j/j-logs.txt" >/dev/null
echo "key bar on the first (Logbook) line: $(tail -1 "$OUT/j/j-logs.txt" | tr -s ' ' | cut -c1-170)"
n=0
while read -r logged; do
  n=$((n + 1)); tkey Down; sleep 0.4
  bar=$(tmux -L m25 capture-pane -t "$T" -p | tail -2 | tr -s ' ' | tr '\n' '|' | cut -c1-200)
  tkey O; sleep 1.2; tsnap "$OUT/j/j2-sql$n.txt" >/dev/null
  want=$(printf '%s' "$logged" | $HOME/bin/jq -r . | nows)
  # the screen between the line's header and the key bar, whitespace removed
  got=$(grep -av "^ huginn\|^ pods\|LIVE\|/ filter\|^ *$" "$OUT/j/j2-sql$n.txt" | nows)
  if grep -qF "$want" <<<"$got"; then r=ok; else r=MISMATCH; fi
  printf 'sql#%s\t%s\twant-len=%s\tbar=%s\n' "$n" "$r" "${#want}" "$bar"
  tkey R; sleep 0.3
done < "$OUT/j/sql-logged.jsonl"
tstop
