#!/usr/bin/env bash
# M25 oracle for the correlation cases (X): the lines of an id, counted WITHOUT Huginn.
# kubectl logs of every container of every pod in the namespaces, jq over each line: a line counts when
# one of the id fields holds the id (traceId, correlationId, X-Correlation-ID: config-m25's id_fields).
#
#   KUBECONFIG=$HOME/m25/kubeconfig trace-oracle.sh ID [NAMESPACE...]     (default: qa-rec qa-rec2)
# stdout: one "namespace/pod/container<TAB>lines" per container with a hit, then "TOTAL<TAB>n".
# ID_FIELDS overrides the fields (space separated).
set -u
ID=$1; shift
NSS=${*:-qa-rec qa-rec2}
CTX=${CTX:-huginn-reader}
FIELDS=${ID_FIELDS:-traceId correlationId X-Correlation-ID}
JQ=${JQ:-$HOME/bin/jq}
sel=""; for f in $FIELDS; do sel="$sel${sel:+ or }(.[\"$f\"]? == \$id)"; done
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
one() { # ns pod container
  n=$(kubectl --context="$CTX" -n "$1" logs "$2" -c "$3" --since=24h 2>/dev/null \
      | grep -aF "$ID" | $JQ -R --arg id "$ID" "fromjson? | select($sel)" 2>/dev/null | grep -c '^{')
  [ "${n:-0}" -gt 0 ] && printf '%s/%s/%s\t%s\n' "$1" "$2" "$3" "$n" > "$tmp/$1.$2.$3"
}
for ns in $NSS; do
  while read -r pod containers; do
    for c in $containers; do one "$ns" "$pod" "$c" & done
  done < <(kubectl --context="$CTX" -n "$ns" get pods -o jsonpath='{range .items[*]}{.metadata.name}{" "}{range .spec.containers[*]}{.name}{" "}{end}{"\n"}{end}')
  wait
done
wait
cat "$tmp"/* 2>/dev/null | sort
cat "$tmp"/* 2>/dev/null | awk -F'\t' '{t+=$2} END {printf "TOTAL\t%d\n", t}'
