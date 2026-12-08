#!/usr/bin/env bash
# M25 batch 3: T-1 / T-10 (6 themes x 3 sizes x the screens, one capture per cell, kept under run/phase3/t1/), L-15, P-5, H-10.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; export CFGX=$CFG; R=$OUT/b; T1=$OUT/t1; mkdir -p $T1; : > $R/b3.tsv; export KUBECONFIG=$HOME/m25/kubeconfig
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a $R/b3.tsv; }
sn() { tmux -L m25 capture-pane -t hg -p; }
fresh() { tmux -L m25 kill-server 2>/dev/null; tstart "${1:-rec}" "${2:-200x50}" ${3:+--theme $3}; twait synced 60; sleep 2; }
# the chain traces to open: one with an error, one plain, from a request made just before
C=gke_huginn-kube-tui_us-east1_huginn-qa
TID=$(cat $OUT/h/trace6.id 2>/dev/null)
kubectl --context=$C -n qa-rec set env deploy/loadgen COUNT=6 'FAILS=- payment502 - exception - -' REUSE_EVERY=0 PAUSE=1 WORKERS=1 >/dev/null 2>&1; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=0 >/dev/null; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=1 >/dev/null
kubectl --context=$C -n qa-rec wait --for=condition=Ready pod -l app=loadgen --timeout=120s >/dev/null; sleep 20
cid=$(kubectl --context=$C -n qa-rec logs deploy/loadgen | sed -n 2p | sed 's/.*correlation=\([^ ]*\).*/\1/'); TID=$(kubectl --context=huginn-reader -n qa-rec logs deploy/order-orchestrator --since=5m | grep -aF "$cid" | head -1 | $HOME/bin/jq -r .traceId)
echo "trace for the tree: $TID (payment502 request)"
cells=0; empty=0
for th in auto light dark accessible classic none; do for sz in 80x24 120x30 220x50; do
  fresh rec $sz $th
  cap() { sn > $T1/$1-$th-$sz.txt; cells=$((cells+1)); [ "$(grep -ac . $T1/$1-$th-$sz.txt)" -lt 3 ] && empty=$((empty+1)); }
  cap services
  tkey u; sleep 6; cap usage; tkey Escape
  tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 5; cap logs
  tkey /; ttype "$TID"; tkey Enter; sleep 2; tkey Home; tkey h; sleep 2; cap tree; tkey Enter; sleep 1; cap tree-open; tkey Escape; tkey Escape
  tkey Down; tkey Down; tkey Down; tkey O; sleep 1; cap payload; tkey R; tkey Enter; sleep 1; cap zoom; tkey Escape; tkey Escape; tkey Escape; sleep 0.5
  tkey C-x; ttype aaaaaaaa-1111-4111-8111-000000000001; tkey Enter; sleep 1; cap confirm; tkey Enter; sleep 25; cap correlation; tkey Escape; tkey Escape; sleep 0.5
  tkey Escape; tkey M; sleep 4; cap kafka; tkey Home; tkey Enter; sleep 5; cap kafka-records
done; done
tmux -L m25 kill-server 2>/dev/null
rec T-1/T-10 info "$cells captures kept in run/phase3/t1/ ($empty with fewer than 3 non-empty lines)"
# under none and accessible every state must be a WORD: the services rows carry their state names
for th in none accessible; do for sz in 80x24 120x30 220x50; do
  rec "T-1 words $th $sz" "$([ "$(grep -acE 'Healthy|CrashLoopBackOff|OOMKilled|Degraded' $T1/services-$th-$sz.txt)" -ge 3 ] && echo pass || echo CHECK)" "services: $(grep -aoE 'Healthy|CrashLoopBackOff|OOMKilled|Degraded' $T1/services-$th-$sz.txt | sort | uniq -c | tr '\n' ' ') | tree status words: $(grep -aoE ' 200 | 502 |no reply' $T1/tree-$th-$sz.txt | sort -u | tr '\n' ' ')"
done; done
# no escape sequence of hostile data: not here (J-4). Crashes: any capture containing a panic?
rec T-10 "$([ "$(grep -lac 'panic:' $T1/*.txt 2>/dev/null | wc -l)" = 0 ] && echo pass || echo FAIL)" "panics in $cells captures: $(grep -lac 'panic:' $T1/*.txt 2>/dev/null | wc -l)"

# L-15 the level look on the errors of the chain, dark and none
for th in dark none; do fresh rec 200x50 $th; tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 5; tkey 2; sleep 3; tkey /; ttype "failed"; tkey Enter; sleep 1
  tmux -L m25 capture-pane -t hg -p -e > $R/l15-$th.ansi; sn > $R/l15-$th.txt
  rec "L-15 $th" info "gutter glyphs: $(grep -aoE '▌|▏' $R/l15-$th.txt | sort | uniq -c | tr '\n' ' ') ERROR chip: $(grep -ac ' ERROR ' $R/l15-$th.txt) continuation glyph '↳': $(grep -ac '↳' $R/l15-$th.txt) sgr colour codes: $(grep -aoE $'\x1b\\[[0-9;]*m' $R/l15-$th.ansi | grep -cE '3[0-7]|9[0-7]|38;|48;')"
  tkey Escape; done

# P-5 confirmation at 80x24 for the restricted environment (notices shown at most 3 + n more)
rm -rf ~/m25/cfg-p5; cp -r $CFG ~/m25/cfg-p5; export CFGX=$HOME/m25/cfg-p5; sed -i 's#context: huginn-reader#context: gke_huginn-kube-tui_us-east1_huginn-qa#' ~/m25/cfg-p5/environments.yaml
fresh restricted 80x24; tkey C-x; sleep 0.5; ttype eeeeeeee-5555-4555-8555-000000000005; tkey Enter; sleep 4; sn > $R/p5.txt; rec P-5 info "80x24 confirmation: $(grep -ac . $R/p5.txt) lines, fits: $(awk '{ if (length($0) > 82) w++ } END {print w+0}' $R/p5.txt) lines wider than 80; notices: $(grep -aoE '[0-9]+ more|and [0-9]+ more|\+[0-9]+ more' $R/p5.txt | head -1); modal: $(grep -ac 'enter search' $R/p5.txt)"
tmux -L m25 kill-server 2>/dev/null
echo done-b3
