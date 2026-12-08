#!/usr/bin/env bash
# M25 phase 3: the walk driver on the real cluster (every key on every screen it can reach, help groups,
# theme x size, quit), with the cover binary, as huginn-reader through the proxy. Results: $W/walk.tsv and
# $W/updates.tsv (for `qa-inventory record`). Run in WSL, detached:  walk-cluster.sh [JOBS]
cd "$(dirname "$0")"; . ./p3-lib.sh
W=${W:-$HOME/m25/walk-cluster}; JOBS=${1:-6}
export HUGINN_REPO=$REPO KUBECONFIG=$PX/kubeconfig WALK_PREFIX="/ o r d e r - o enter"
rm -rf "$W"; mkdir -p "$W"
python3 ../m25-walk.py --bin "$BIN" --work "$W" --jobs "$JOBS" --config "$CFG" -e rec > "$W/run.log" 2>&1
echo "exit=$?" >> "$W/run.log"
