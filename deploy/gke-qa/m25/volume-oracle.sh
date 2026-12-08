#!/usr/bin/env bash
# M25: the oracle of the correlation volume fixture. Reads every volume pod's log with kubectl (as
# huginn-reader: the identity Huginn uses) and counts the lines and the planted ids, per pod and in total.
# Expected with 15 pods per namespace and LINES=40000 (see volume-emitter.sh):
#   burst lines 1200000 (C's two lines count as burst lines), A 12, B 3, C 2, D 2, every pod with 60000 burst lines.
#
#   KUBECONFIG=$HOME/m25/kubeconfig CTX=huginn-reader volume-oracle.sh [OUTDIR]
set -u
CTX=${CTX:-huginn-reader}
OUT=${1:-/tmp/m25/volume}
LINES=${LINES:-40000}
mkdir -p "$OUT"; : > "$OUT/volume.tsv"
one() { # ns ord
  local f="$OUT/$1-$2.log"
  kubectl --context="$CTX" -n "$1" logs "volume-$2" > "$f" 2>"$f.err"
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$1" "$2" \
    "$(grep -cE '"message":"(v [0-9]|retrying order)' "$f")" "$(grep -c 'burst done' "$f")" \
    "$(grep -c aaaaaaaa-1111 "$f")" "$(grep -c bbbbbbbb-2222 "$f")" \
    "$(grep -c cccccccc-3333 "$f")" "$(grep -c dddddddd-4444 "$f")" >> "$OUT/volume.tsv"
}
for ns in qa-rec qa-rec2; do for o in $(seq 0 14); do one $ns $o & done; done
wait
sort -k1,1 -k2,2n "$OUT/volume.tsv" -o "$OUT/volume.tsv"
awk -v L="$LINES" '{v+=$3; if ($3 != L) bad++; d+=$4; a+=$5; b+=$6; c+=$7; e+=$8}
  END {printf "pods %d  burst-lines %d  pods-not-%d %d  burst-done %d  A %d  B %d  C %d  D %d\n", NR, v, L, bad+0, d, a, b, c, e}' "$OUT/volume.tsv"
