#!/usr/bin/env bash
# M25 R-4 (metrics 503 simulated; the grant revoked for real), R-5 (throttle + a competing kubectl loop on the usage screen),
# R-3 (a followed pod deleted, a deployment scaled 3 -> 0 -> 3 under the usage screen). Plain binary.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; export CFGX=$CFG; R=$OUT/r; mkdir -p $R; A=gke_huginn-kube-tui_us-east1_huginn-qa; ADM="kubectl --context=$A"
hdr() { tmux -L m25 capture-pane -t hg -p | head -1 | tr -s ' ' | grep -o "kubernetes.*" | cut -c1-60; }
usage_rows() { tmux -L m25 capture-pane -t hg -p | grep -aE "usage-mem|usage-cpu|no metrics|no access|stale|forbidden|Forbidden" | head -4 | tr -s ' ' | cut -c1-150; }
tmux -L m25 kill-server 2>/dev/null; tstart usage 200x50; twait synced 60; sleep 2; tkey u; sleep 25
echo "== R-4a metrics API answers 503 (simulated; Autopilot forbids removing metrics-server)"
echo " before: $(usage_rows | head -2 | tr '\n' '|')"
touch $PX/metrics503; sleep 50; echo " 503 +50s: $(hdr) | $(usage_rows | tr '\n' '|')"; sleep 70; echo " 503 +120s: $(usage_rows | tr '\n' '|')"
tmux -L m25 capture-pane -t hg -p > $R/r4-503.txt
rm -f $PX/metrics503; sleep 25; echo " restored +25s: $(usage_rows | head -2 | tr '\n' '|')"; tkey r; sleep 6; echo " after r: $(usage_rows | head -2 | tr '\n' '|')"
echo "== R-4b the metrics.k8s.io grant revoked from qa-usage's Role (real), then restored"
$ADM -n qa-usage patch role huginn-reader --type=json -p '[{"op":"remove","path":"/rules/3"}]' 2>&1 | tail -1
sleep 45; echo " revoked +45s: $(usage_rows | tr '\n' '|')"; tmux -L m25 capture-pane -t hg -p > $R/r4-revoked.txt; tkey r; sleep 6; echo " after r: $(usage_rows | head -3 | tr '\n' '|')"
$ADM apply -f ../../m25-rbac.yaml 2>&1 | grep -i "role.*huginn-reader" | head -2; sleep 45; tkey r; sleep 8; echo " restored: $(usage_rows | head -2 | tr '\n' '|')"
echo "== R-5 throttle 30% + a competing client (kubectl get loop, 5/s) for 60 s"
pmark; echo 30 > $PX/throttle; (for i in $(seq 1 300); do KUBECONFIG=$HOME/m25/kubeconfig kubectl --context=huginn-reader -n qa-rec get pods >/dev/null 2>&1 & sleep 0.2; done) & LP=$!
sleep 60; echo " 60 s: $(hdr) | $(usage_rows | head -2 | tr '\n' '|')"; tmux -L m25 capture-pane -t hg -p > $R/r5.txt; rm -f $PX/throttle; wait $LP 2>/dev/null
echo " metrics requests during: $(pall | awk -F'\t' '$4 ~ /metrics/' | wc -l), of which 429: $(pall | awk -F'\t' '$4 ~ /metrics/ && $5==429' | wc -l)"
echo "== R-3 scale usage-mem 3 -> 0 -> 3 under the usage screen"
tkey Escape; tkey u; sleep 20
$ADM -n qa-usage scale deploy usage-mem --replicas=0 >/dev/null; sleep 50; echo " at 0: $(usage_rows | head -2 | tr '\n' '|')"
$ADM -n qa-usage scale deploy usage-mem --replicas=3 >/dev/null; sleep 90; echo " back at 3: $(usage_rows | head -2 | tr '\n' '|')"
tmux -L m25 capture-pane -t hg -p > $R/r3-scale.txt
echo "== R-3 delete the followed pod"
tkey Escape; tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 8
OLD=$($ADM -n qa-rec get pod -l app=order-orchestrator -o jsonpath='{.items[0].metadata.name}'); $ADM -n qa-rec delete pod $OLD --wait=false >/dev/null
for t in 15 45 90; do sleep $((t==15?15:t==45?30:45)); echo " +${t}s: $(tmux -L m25 capture-pane -t hg -p | grep -aE "pods +all|no logs|waiting|ended" | head -2 | tr -s ' ' | cut -c1-100 | tr '\n' '|')"; done
alive=$(tmux -L m25 has-session -t hg 2>/dev/null && echo yes || echo NO); echo " alive: $alive"; tstop
