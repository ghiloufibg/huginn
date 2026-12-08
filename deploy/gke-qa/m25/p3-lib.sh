#!/usr/bin/env bash
# M25 phase 3 helpers. Source it in WSL: . p3-lib.sh
#   hug ARGS...        huginn (cover binary) through the proxy, as huginn-reader, config-m25
#   plog               number of pods/log requests in the proxy log since the last pmark, optionally per namespace
#   pmark              start counting from here
#   pns NS             pods/log requests of one namespace since pmark
# The cover binary writes its profile to $COVER (merged at the end of the session into the ledger).
export PATH=/usr/local/go/bin:$HOME/bin:$PATH
export CLOUDSDK_CONFIG=${CLOUDSDK_CONFIG:-/mnt/c/Users/PC/AppData/Roaming/gcloud}
REPO=${REPO:-/mnt/c/Users/PC/IdeaProjects/huginn}
CFG=$REPO/deploy/gke-qa/config-m25
PX=${PX:-$HOME/m25/proxy}
BIN=${BIN:-/tmp/m25/huginn-cover}
COVER=${COVER:-$HOME/m25/cover}; mkdir -p "$COVER"
OUT=${OUT:-$REPO/deploy/gke-qa/m25/run/phase3}; mkdir -p "$OUT"
export GOCOVERDIR=$COVER
hug() { KUBECONFIG=$PX/kubeconfig "$BIN" "$@" --config "$CFG"; }
pmark() { PMARK=$(wc -l < "$PX/requests.tsv"); }
plog() { tail -n +$((PMARK + 1)) "$PX/requests.tsv" | awk -F'\t' '$3=="log"' | wc -l; }
pns() { tail -n +$((PMARK + 1)) "$PX/requests.tsv" | awk -F'\t' -v ns="$1" '$3=="log" && $8==ns' | wc -l; }
pall() { tail -n +$((PMARK + 1)) "$PX/requests.tsv"; }
