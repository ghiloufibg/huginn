#!/usr/bin/env bash
# M25 phase 3: the recording proxy between Huginn and the API server, and the kubeconfig Huginn uses.
# Run in WSL. Writes $P (default ~/m25/proxy): requests.tsv, streams.tsv, proxy.log, kubeconfig.
#
#   proxy-up.sh        build and start the proxy (tmux session "pxy"), write the kubeconfig, prove the identity
#   proxy-up.sh down   stop it
#
# THE IDENTITY. config-m25/environments.yaml names the admin context (gke_huginn-kube-tui_us-east1_huginn-qa)
# for most environments. Huginn must run as huginn-reader, whose RBAC phase 1 proved, or a missing right would
# never show. In THIS kubeconfig that context name is bound to the reader's credentials (the M14 footgun on
# purpose, in a file nothing else uses), and the script fails unless `auth whoami` through the proxy says so.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
export PATH=/usr/local/go/bin:$PATH
export CLOUDSDK_CONFIG=${CLOUDSDK_CONFIG:-/mnt/c/Users/PC/AppData/Roaming/gcloud}
REAL=${REAL:-$HOME/m25/kubeconfig}
P=${P:-$HOME/m25/proxy}
CTX=gke_huginn-kube-tui_us-east1_huginn-qa
SA=huginn-reader@huginn-kube-tui.iam.gserviceaccount.com
PORT=${PORT:-8443}

if [ "${1:-}" = down ]; then tmux kill-session -t pxy 2>/dev/null && echo "proxy stopped" || echo "no proxy"; exit 0; fi

mkdir -p "$HOME/m25/bin" "$P"
(cd "$HERE/../tools" && go build -o "$HOME/m25/bin/m25-apiproxy" m22-apiproxy.go)
SERVER=$(KUBECONFIG=$REAL kubectl config view --raw --minify --context "$CTX" -o jsonpath='{.clusters[0].cluster.server}')
KUBECONFIG=$REAL kubectl config view --raw --minify --context "$CTX" -o jsonpath='{.clusters[0].cluster.certificate-authority-data}' | base64 -d > "$P/api-ca.pem"
rm -f "$P/proxy-ca.pem" "$P/cut" "$P/metrics503" "$P/throttle"
tmux kill-session -t pxy 2>/dev/null || true
tmux new-session -d -s pxy "$HOME/m25/bin/m25-apiproxy -upstream $SERVER -upstream-ca $P/api-ca.pem -dir $P 2>&1 | tee $P/proxy.log; sleep 86400"
for _ in $(seq 1 30); do [ -s "$P/proxy-ca.pem" ] && break; sleep 1; done
[ -s "$P/proxy-ca.pem" ] || { echo "the proxy did not start"; cat "$P/proxy.log"; exit 1; }

# the reader's context from the real file, renamed to the admin's name, server and CA replaced
KUBECONFIG=$REAL kubectl config view --raw --minify --context huginn-reader > "$P/kubeconfig"
CA=$(base64 -w0 "$P/proxy-ca.pem")
sed -i "s#^    server: .*#    server: https://127.0.0.1:$PORT#; /certificate-authority-data/d; s#^    server: https#    certificate-authority-data: $CA\n    server: https#" "$P/kubeconfig"
export KUBECONFIG=$P/kubeconfig
kubectl config rename-context huginn-reader "$CTX" >/dev/null
who=$(kubectl --context "$CTX" auth whoami -o jsonpath='{.status.userInfo.username}' 2>&1)
[ "$who" = "$SA" ] || { echo "FAIL: the context $CTX authenticates as '$who', not $SA"; exit 1; }
: > "$P/requests.tsv"
echo "proxy up on :$PORT; context $CTX is $who (through the proxy); logs in $P"
