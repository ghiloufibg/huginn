#!/usr/bin/env bash
# M25 J-1/J-2 (JSON and SQL): every entry of a trace, in the logs of order-orchestrator, in order.
# kubectl+jq says what each entry is (json: a Logbook body; sql: a Hibernate statement; none) and what its
# payload must be; the TUI is then walked entry by entry: the key bar must offer "O json"/"O sql" exactly on
# those entries, and after O the screen, whitespace removed, must hold the payload, whitespace removed.
#   p3-j2.sh TRACE_ID [NS=qa-rec] [WORKLOAD=order-orchestrator]
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
TID=$1; NS=${2:-qa-rec}; WL=${3:-order-orchestrator}; mkdir -p "$OUT/j"; export KUBECONFIG=$HOME/m25/kubeconfig
JQ=$HOME/bin/jq; nows() { tr -d ' \t\r\n'; }
# one line per entry: kind TAB expected-compact (a JSON string, so a newline cannot split it)
kubectl --context=huginn-reader -n "$NS" logs "deploy/$WL" --since=15m | grep -aF "$TID" | $JQ -c '
  if .logger_name == "org.hibernate.SQL" then ["sql", .message]
  elif (.http? != null and .http.body? != null) then
    ["json", (.http.body | if type == "string" then (try fromjson catch .) else . end | if type == "string" then . else tojson end)]
  else ["none", ""] end' > "$OUT/j/entries.jsonl"
echo "entries: $(wc -l < "$OUT/j/entries.jsonl") (json $(grep -c '^\["json"' "$OUT/j/entries.jsonl"), sql $(grep -c '^\["sql"' "$OUT/j/entries.jsonl"))"
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x70; twait synced 60; sleep 1
tkey /; ttype "$WL"; tkey Enter; tkey Enter; twait "logs" 20; sleep 4
tkey /; ttype "$TID"; tkey Enter; sleep 2; tkey Home; sleep 0.4
n=0; ok=0; bad=0
while read -r rec; do
  n=$((n + 1)); kind=$(printf '%s' "$rec" | $JQ -r '.[0]'); want=$(printf '%s' "$rec" | $JQ -r '.[1]' | nows)
  [ $n -gt 1 ] && tkey Down
  bar=$(tmux -L m25 capture-pane -t "$T" -p | tail -3 | tr -s ' ')
  offers=none; grep -aq "O json" <<<"$bar" && offers=json; grep -aq "O sql" <<<"$bar" && offers=sql
  tkey O; sleep 1.2; tsnap "$OUT/j/e$n.txt" >/dev/null
  if [ "$kind" = none ]; then
    r=$([ "$offers" = none ] && echo ok || echo "BAR-OFFERS-$offers")
    msg=$(tmux -L m25 capture-pane -t "$T" -p | grep -ai "no json\|no sql\|none\|nothing" | head -1 | tr -s ' ' | cut -c1-80)
  else
    got=$(grep -av "^ huginn\|^ pods\|LIVE\|/ filter\|^ *$" "$OUT/j/e$n.txt" | nows)
    r=ok; [ "$offers" = "$kind" ] || r="BAR-WANTS-$kind-OFFERS-$offers"
    grep -qF -- "$want" <<<"$got" || r="$r+PAYLOAD-MISMATCH"
    msg=""
  fi
  [ "$r" = ok ] && ok=$((ok + 1)) || bad=$((bad + 1))
  printf 'entry %2d  %-5s bar=%-5s %s  want-len=%s %s\n' "$n" "$kind" "$offers" "$r" "${#want}" "$msg"
  tkey R; sleep 0.2
done < "$OUT/j/entries.jsonl"
echo "RESULT ok=$ok bad=$bad of $n"
tstop
