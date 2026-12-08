#!/usr/bin/env bash
# M25: run again, in the existing walk directory, the screens a first pass could not reach (waits too short for a
# real cluster). `--only` keeps the other screens' results from walk.tsv. Detached:  walk-rerun.sh SCREEN...
cd "$(dirname "$0")"; . ./p3-lib.sh
W=${W:-$HOME/m25/walk-cluster}; ./pf-up.sh > "$W/pf.log" 2>&1
export HUGINN_REPO=$REPO KUBECONFIG=$PX/kubeconfig WALK_PREFIX="/ o r d e r - o enter"
for s in "$@"; do
  python3 ../m25-walk.py --bin "$BIN" --work "$W" --jobs 6 --only "$s" --config "$CFG" -e rec >> "$W/rerun.log" 2>&1
  echo "done: $s" >> "$W/rerun.log"
done
echo "exit=all" >> "$W/rerun.log"
