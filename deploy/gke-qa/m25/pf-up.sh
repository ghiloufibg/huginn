#!/usr/bin/env bash
# M25: the broker and registry port-forwards of phase 3, detached, with logs. Admin context (a port-forward is a
# create on pods/portforward, which the reader must not have).  pf-up.sh | pf-up.sh down
export CLOUDSDK_CONFIG=${CLOUDSDK_CONFIG:-/mnt/c/Users/PC/AppData/Roaming/gcloud}
export KUBECONFIG=${KUBECONFIG:-$HOME/m25/kubeconfig}
A=gke_huginn-kube-tui_us-east1_huginn-qa
for p in $(pgrep -f 'kubectl --context=gke.* port-forward'); do kill "$p" 2>/dev/null; done
[ "${1:-}" = down ] && { echo "port-forwards stopped"; exit 0; }
sleep 1
for spec in "kafka-qa 9094:9094" "karapace 8081:8081"; do
  set -- $spec
  setsid nohup kubectl --context=$A -n qa-kafka port-forward svc/$1 $2 > "$HOME/m25/pf-$1.log" 2>&1 < /dev/null &
done
sleep 8
cat "$HOME/m25/pf-kafka-qa.log" "$HOME/m25/pf-karapace.log" | head -4
ss -ltn | grep -E ':9094|:8081' | awk '{print $4}' | tr '\n' ' '; echo
