#!/usr/bin/env bash
# M26 QA: create the namespaces, the emitter ConfigMap (the two files) and the fixtures. Admin credentials: this
# CREATES objects, so it is never run as the reader.   apply.sh [apply|delete|status]
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
CTX=${CTX:-gke_huginn-kube-tui_us-east1_huginn-qa}
K="kubectl --context=$CTX"
case "${1:-apply}" in
apply)
  $K apply -f "$HERE/fixtures.yaml" --dry-run=server >/dev/null || true
  $K create namespace qa-m26 --dry-run=client -o yaml | $K apply -f -
  $K create namespace qa-m26-prd --dry-run=client -o yaml | $K apply -f -
  for ns in qa-m26 qa-m26-prd; do
    $K -n "$ns" create configmap m26-emitter --from-file="$HERE/emit.awk" --from-file="$HERE/run.sh" --dry-run=client -o yaml | $K apply -f -
  done
  $K apply -f "$HERE/fixtures.yaml"
  ;;
delete) $K delete namespace qa-m26 qa-m26-prd --ignore-not-found ;;
status) $K get pods -A -l m26/fixture=true -o wide ;;
esac
