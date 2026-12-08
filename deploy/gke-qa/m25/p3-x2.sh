#!/usr/bin/env bash
# M25 X-2: ctrl+x, a pasted id, from every screen. The paste is dirty on purpose (D-083): tab, line breaks,
# spaces and a newline around the id. Expect "N lines" equal to the oracle's total on every screen.
#   p3-x2.sh ID EXPECTED
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
ID=$1; WANT=$2; mkdir -p "$OUT/x"; R=$OUT/x/x2.tsv; : > "$R"
tmux -L m25 kill-server >/dev/null 2>&1
tstart rec 200x50; twait synced 60 || { echo "no sync"; exit 1; }
back() { for _ in 1 2 3 4; do tkey Escape; done; sleep 0.5; }
search() { # screen
  tkey C-x; sleep 0.6
  tmux -L m25 set-buffer -b x2 "$(printf '\t  %s \n\n' "$ID")"; tmux -L m25 paste-buffer -p -t "$T" -b x2; sleep 0.6
  tsnap "$OUT/x/x2-$1-prompt.txt" >/dev/null
  tkey Enter; sleep 1; pmark
  tsnap "$OUT/x/x2-$1-confirm.txt" >/dev/null
  tkey Enter                                              # the confirmation
  # wait until the line count stops changing for 20 s (or reaches WANT), at most 150 s: a snapshot taken while
  # containers are still being read shows a part of the lines, which is not a result
  local last="" same=0 i cur
  for ((i = 0; i < 150; i++)); do
    cur=$(tmux -L m25 capture-pane -t "$T" -p | grep -a "CORRELATION" | sed -n 's/.*· \([0-9]*\) lines ·.*/\1/p' | head -1)
    [ "${cur:-}" = "$WANT" ] && break
    if [ "${cur:-}" = "$last" ] && [ -n "${cur:-}" ]; then same=$((same + 1)); else same=0; fi
    [ $same -ge 20 ] && break
    last=${cur:-}; sleep 1
  done
  local st; st=$(tmux -L m25 capture-pane -t "$T" -p | grep -a "CORRELATION" | head -1 | tr -s ' ' | cut -c1-200)
  tsnap "$OUT/x/x2-$1-view.txt" >/dev/null
  got=$(sed -n 's/.*· \([0-9]*\) lines ·.*/\1/p' <<<"$st" | head -1)
  printf '%s\t%s\t%s\t%s\n' "$1" "${got:-none}" "$WANT" "$([ "${got:-}" = "$WANT" ] && echo ok || echo MISMATCH)" | tee -a "$R"
  back
}
# services
search services
# logs, then zoom
tkey /; ttype order-orch; tkey Enter; tkey Enter; twait "logs" 20; sleep 4
search logs
tkey Enter; sleep 1; tmux -L m25 capture-pane -t "$T" -p | grep -aq "zoom\|ZOOM" && search zoom || printf 'zoom\tnot reached\t%s\tskipped\n' "$WANT" | tee -a "$R"
back
# usage
tkey u; twait "USAGE" 20 || sleep 5
search usage
back
tstop
