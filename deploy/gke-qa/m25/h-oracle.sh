#!/usr/bin/env bash
# M25 oracle for the request tree (H): the HTTP exchanges of a trace, paired WITHOUT Huginn.
# Every container of the namespaces is read with kubectl; a Logbook line is one with an "http" object.
# A request and its reply are the lines sharing http.correlation (per container: Logbook's key is local to one
# service). Output, one row per exchange: container, direction (in = origin remote, out = origin local),
# method, uri, status or "none" (no reply line), duration_ms if logged.
#
#   KUBECONFIG=$HOME/m25/kubeconfig h-oracle.sh TRACE_ID [NAMESPACE...]
set -u
ID=$1; shift
NSS=${*:-qa-rec qa-rec2}
CTX=${CTX:-huginn-reader}
JQ=${JQ:-$HOME/bin/jq}
for ns in $NSS; do
  # only the chain pods: the volume and fixture pods carry no HTTP exchange (SELECTOR='' reads every pod)
  kubectl --context="$CTX" -n "$ns" get pods ${SELECTOR-"-l"} ${SELECTOR-"m25/fixture=chain"} -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}' | while read -r pod; do
    kubectl --context="$CTX" -n "$ns" logs "$pod" --since=24h 2>/dev/null | grep -aF "$ID" \
      | $JQ -R -r --arg c "$ns/$pod" --arg id "$ID" '
          fromjson? | select((.traceId? == $id or .correlationId? == $id) and (.http? != null))
          | [$c, .http.origin, .http.type, .http.correlation, (.http.method // ""), (.http.uri // ""), ((.http.status // "") | tostring), ((.http.duration // "") | tostring)] | @tsv' 2>/dev/null
  done
done | sort -t$'\t' -k1,1 -k4,4 -k3,3r | awk -F'\t' '
  { key = $1 "\t" $4
    if ($3 == "request") { dir[key] = ($2 == "remote") ? "in" : "out"; m[key] = $5; u[key] = $6; order[++n] = key }
    else { st[key] = $7; du[key] = $8 } }
  END { for (i = 1; i <= n; i++) { k = order[i]; split(k, a, "\t")
    printf "%s\t%s\t%s\t%s\t%s\t%s\n", a[1], dir[k], m[k], u[k], (k in st ? st[k] : "none"), du[k] } }'
