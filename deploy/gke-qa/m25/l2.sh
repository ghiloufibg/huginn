#!/usr/bin/env bash
# M25 L-2: a closed time range of range-emitter (2 pods, numbered lines) read in pages of 1000 (logs.buffer_lines),
# each page saved with ctrl+s; the union of the pages is compared with `kubectl logs --timestamps` for the same range:
# missing, extra, duplicated. Plain binary, through the proxy.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; R=$OUT/b/l2; rm -rf $R; mkdir -p $R; rm -f ~/huginn-gke-qa-saves/*; export KUBECONFIG=$HOME/m25/kubeconfig
rm -rf ~/m25/cfg-l2; cp -r $CFG ~/m25/cfg-l2; sed -i 's/buffer_lines: .*/buffer_lines: 1000/' ~/m25/cfg-l2/huginn.yaml; export CFGX=$HOME/m25/cfg-l2
FROM_UTC=$(date -u -d "-170 sec" +%Y-%m-%dT%H:%M:%S); TO_UTC=$(date -u -d "-110 sec" +%Y-%m-%dT%H:%M:%S)
FROM_L=$(date -d "-170 sec" +"%Y-%m-%d %H:%M:%S"); TO_L=$(date -d "-110 sec" +"%Y-%m-%d %H:%M:%S")
echo "range UTC [$FROM_UTC, $TO_UTC)  local [$FROM_L, $TO_L)"
# the oracle, read first so that both see the same lines (a pod's log only grows at its end)
for p in 0 1; do kubectl --context=huginn-reader -n qa-rec logs range-emitter-$p --timestamps | awk -v a="$FROM_UTC" -v b="$TO_UTC" '{ t = substr($1, 1, 19); if (t >= a && t < b) print }' > $R/oracle-$p.txt; done
echo "oracle: pod0 $(wc -l < $R/oracle-0.txt), pod1 $(wc -l < $R/oracle-1.txt) lines"
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50 --repo range-emitter --from "'$FROM_L'" --to "'$TO_L'"; twait logs 40 || sleep 5; sleep 8
page=0
while :; do
  page=$((page+1)); st=$(tmux -L m25 capture-pane -t hg -p | grep -aE "RANGE|PAGE|page" | head -1 | tr -s ' ' | cut -c1-150); echo "page $page: $st"
  tkey C-s; sleep 2
  if ! tmux -L m25 capture-pane -t hg -p | grep -aqE "more after|page [0-9]+"; then break; fi
  tkey ']'; sleep 6; [ $page -ge 12 ] && break
done
tmux -L m25 capture-pane -t hg -p > $R/last.txt; tmux -L m25 kill-server 2>/dev/null
ls ~/huginn-gke-qa-saves | wc -l | sed 's/^/saved files: /'
cat ~/huginn-gke-qa-saves/*.log > $R/pages.txt 2>/dev/null; echo "page lines: $(wc -l < $R/pages.txt)"; head -2 $R/pages.txt | cut -c1-140
