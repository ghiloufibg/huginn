#!/usr/bin/env bash
# M25 J-1..J-7 on the payload fixture (payloads-gen.py, expect.jsonl). Pass 1: O on every entry of the logs
# view (bar offer, payload text). Pass 2: zoom on every entry (JSON / SQL sections). Whitespace removed on both
# sides; the expected texts come from the generator, the lines from kubectl logs.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
mkdir -p "$OUT/j3"; EXP=$OUT/expect.jsonl; JQ=$HOME/bin/jq; nows() { tr -d ' \t\r\n'; }
snapb() { tmux -L m25 capture-pane -t "$T" -p; }
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x70; twait synced 60; sleep 1
tkey /; ttype payloads; tkey Enter; tkey Enter; twait logs 20; sleep 4
tkey /; ttype "PAYLOAD-"; tkey Enter; sleep 2; tkey Home; sleep 0.5
echo "status: $(snapb | grep -a 'LIVE\|PAUSED' | tr -s ' ' | cut -c1-120)"
ok=0; bad=0; n=0
while read -r rec; do
  n=$((n + 1)); kind=$(printf '%s' "$rec" | $JQ -r .kind); note=$(printf '%s' "$rec" | $JQ -r .note)
  [ $n -gt 1 ] && tkey Down
  bar=$(snapb | tail -3 | tr -s ' '); offers=none
  grep -aq "O json" <<<"$bar" && offers=json; grep -aq "O sql" <<<"$bar" && offers=sql
  t0=$(date +%s%3N); tkey O; D0=0.1; t1=$(date +%s%3N)
  for _ in $(seq 1 30); do snapb > "$OUT/j3/o$n.txt"; grep -aq "no JSON or SQL" "$OUT/j3/o$n.txt" && break; [ $(wc -l < "$OUT/j3/o$n.txt") -gt 0 ] && cmp -s "$OUT/j3/o$n.txt" "$OUT/j3/prev.txt" || break; sleep 0.1; done
  cp "$OUT/j3/o$n.txt" "$OUT/j3/prev.txt"
  got=$(grep -av "^ huginn\|^ pods\|LIVE\|/ filter\|^ *$" "$OUT/j3/o$n.txt" | nows)
  r=ok; why=""
  case $kind in
    none) [ "$offers" = none ] || { r=FAIL; why="bar offers $offers on a line with no payload"; } ;;
    *) while read -r w; do [ -z "$w" ] && continue; grep -qF -- "$w" <<<"$got" || { r=FAIL; why="payload text differs (want-len ${#w})"; }; done < <(printf '%s' "$rec" | $JQ -r '.wants[]') ;;
  esac
  rows=$(grep -ac . "$OUT/j3/o$n.txt")
  [ "$r" = ok ] && ok=$((ok + 1)) || bad=$((bad + 1))
  printf 'P%-2s %-9s bar=%-5s %-4s rows-on-screen=%-3s %s | %s\n' "$n" "$kind" "$offers" "$r" "$rows" "$why" "$note"
  tkey R; sleep 0.2
done < "$EXP"
echo "PASS1 ok=$ok bad=$bad of $n"
echo "== pass 2: zoom sections (J-3)"; tkey Home; sleep 0.4; n=0
while read -r rec; do
  n=$((n + 1)); kind=$(printf '%s' "$rec" | $JQ -r .kind); [ $n -gt 1 ] && tkey Down
  tkey Enter; sleep 1; snapb > "$OUT/j3/z$n.txt"
  sec=$(grep -ao "^ *\(JSON\|SQL\)\b[^│]*" "$OUT/j3/z$n.txt" | tr -s ' ' | tr '\n' ';' | cut -c1-60)
  printf 'P%-2s %-9s zoom sections: %s\n' "$n" "$kind" "${sec:-none}"
  tkey Escape; sleep 0.4
done < "$EXP"
tstop
