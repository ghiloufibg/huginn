#!/usr/bin/env bash
# M25 phase 2: the correlation volume fixture (docs/plan/M25-gke-full-qa.md §3.2).
# A StatefulSet "volume" in qa-rec and in qa-rec2, REPLICAS pods each (default 15, so 30 containers:
# above confirm_above_containers=20 of config-m25). The planted ids are described in volume-emitter.sh.
#
#   volume-deploy.sh apply [REPLICAS]   volume-deploy.sh delete   volume-deploy.sh status
# Admin context, like chain-deploy.sh: it creates objects.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
CTX=${CTX:-gke_huginn-kube-tui_us-east1_huginn-qa}
K="kubectl --context=$CTX"

render() { # ns replicas
  cat <<EOF
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: volume
  namespace: $1
  labels: {app.kubernetes.io/part-of: volume, m25/fixture: volume}
spec:
  replicas: $2
  podManagementPolicy: Parallel      # 15 pods start together; ordinals still fix what each one plants
  serviceName: volume
  selector: {matchLabels: {app: volume}}
  template:
    metadata:
      labels: {app: volume, app.kubernetes.io/part-of: volume, m25/fixture: volume}
    spec:
      containers:
        - name: volume
          image: busybox:1.36
          command: [sh, /emit/volume-emitter.sh]
          env:
            - name: NS
              valueFrom: {fieldRef: {fieldPath: metadata.namespace}}
            - {name: LINES, value: "40000"}     # 40000 x ~120 B = 4.8 MB: under what the kubelet keeps (~7.5 MB)
            - {name: TRICKLE, value: "300"}     # a slow trickle: a fast one rotates the planted burst away
          volumeMounts: [{name: emit, mountPath: /emit}]
          resources:
            requests: {cpu: 50m, memory: 64Mi}
            limits: {cpu: 250m, memory: 128Mi}
      volumes:
        - name: emit
          configMap: {name: volume-emitter}
EOF
}

case "${1:-}" in
  apply)
    r=${2:-15}
    for ns in qa-rec qa-rec2; do
      $K -n $ns create configmap volume-emitter --from-file=volume-emitter.sh="$HERE/volume-emitter.sh" --dry-run=client -o yaml | $K apply -f -
      render $ns "$r" | $K apply -f -
    done ;;
  delete)
    for ns in qa-rec qa-rec2; do
      $K -n $ns delete statefulset volume --ignore-not-found
      $K -n $ns delete configmap volume-emitter --ignore-not-found
    done ;;
  status) $K get pods -A -l m25/fixture=volume -o wide ;;
  *) echo "usage: $0 apply [REPLICAS] | delete | status" >&2; exit 2 ;;
esac
