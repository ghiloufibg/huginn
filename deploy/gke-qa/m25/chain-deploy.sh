#!/usr/bin/env bash
# M25 phase 2 (docs/plan/M25-gke-full-qa.md §3.1): the HTTP chain on the cluster.
#
#   qa-rec    order-orchestrator, loadgen (0 replicas)
#   qa-rec2   payment-service, ledger-stub          (the orchestrator reaches payment across namespaces)
#   qa-prd    the whole chain, a copy (scope, D-081; production confirmation, X-3, X-4)
#
#   chain-deploy.sh render   print the manifests
#   chain-deploy.sh apply    apply them, and the loadgen script as a ConfigMap
#   chain-deploy.sh wait     wait for every chain pod to be Ready
#   chain-deploy.sh delete   remove the chain (namespaces stay)
#
# KUBECONFIG and the admin context come from the caller (the same one as the RBAC apply): this script
# CREATES objects, so it is never run as huginn-reader.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
IMG=${IMG:-us-east1-docker.pkg.dev/huginn-kube-tui/huginn-qa}
TAG=${TAG:-m25}
CTX=${CTX:-gke_huginn-kube-tui_us-east1_huginn-qa}

# deployment NAME NAMESPACE PART-OF HEAP-ENV... : one JVM service. Requests are what Autopilot would
# round up to anyway (250m / 512Mi), written out so the usage bars of the chain are predictable.
svc() { # name ns env-lines
  local name=$1 ns=$2 env=$3
  cat <<EOF
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: $name
  namespace: $ns
  labels: {app.kubernetes.io/part-of: $name, m25/fixture: chain}
spec:
  replicas: 1
  selector: {matchLabels: {app: $name}}
  template:
    metadata:
      labels: {app: $name, app.kubernetes.io/part-of: $name, m25/fixture: chain}
    spec:
      containers:
        - name: $name
          image: $IMG/$name:$TAG
          ports: [{containerPort: 8080}]
          env:
            - {name: JAVA_OPTS, value: "-Xmx300m"}
$env
          resources:
            requests: {cpu: 250m, memory: 512Mi}
            limits: {cpu: 500m, memory: 512Mi}
          startupProbe:
            httpGet: {path: /actuator/health/liveness, port: 8080}
            periodSeconds: 5
            failureThreshold: 60
          readinessProbe:
            httpGet: {path: /actuator/health/readiness, port: 8080}
            periodSeconds: 10
---
apiVersion: v1
kind: Service
metadata: {name: $name, namespace: $ns}
spec:
  selector: {app: $name}
  ports: [{port: 8080, targetPort: 8080}]
EOF
}

loadgen() { # ns target
  cat <<EOF
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: loadgen
  namespace: $1
  labels: {app.kubernetes.io/part-of: loadgen, m25/fixture: chain}
spec:
  replicas: 0            # scaled up by the case that needs it: PAUSE, WORKERS, FAILS, REUSE_EVERY are env
  selector: {matchLabels: {app: loadgen}}
  template:
    metadata:
      labels: {app: loadgen, app.kubernetes.io/part-of: loadgen, m25/fixture: chain}
    spec:
      containers:
        - name: loadgen
          image: busybox:1.36
          command: [sh, /loadgen/loadgen.sh]
          env:
            - {name: TARGET, value: "$2"}
            - {name: PAUSE, value: "0.5"}
          volumeMounts: [{name: script, mountPath: /loadgen}]
          resources:
            requests: {cpu: 50m, memory: 64Mi}
            limits: {cpu: 100m, memory: 64Mi}
      volumes:
        - name: script
          configMap: {name: loadgen-script}
EOF
}

render() {
  svc ledger-stub qa-rec2 ""
  svc payment-service qa-rec2 '            - {name: LEDGER_URL, value: "http://ledger-stub:8080"}'
  # qa-rec produces to the orders topic of qa-kafka (in-cluster listener 9095); the qa-prd copy does not.
  svc order-orchestrator qa-rec '            - {name: BACKLOG_ENABLED, value: "false"}
            - {name: PAYMENT_URL, value: "http://payment-service.qa-rec2.svc.cluster.local:8080"}
            - {name: KAFKA_ENABLED, value: "true"}
            - {name: KAFKA_BOOTSTRAP, value: "kafka-qa.qa-kafka.svc.cluster.local:9095"}
            - {name: KAFKA_TOPIC, value: "orders"}'
  loadgen qa-rec "http://order-orchestrator:8080/orders"
  svc ledger-stub qa-prd ""
  svc payment-service qa-prd '            - {name: LEDGER_URL, value: "http://ledger-stub:8080"}'
  svc order-orchestrator qa-prd '            - {name: BACKLOG_ENABLED, value: "false"}
            - {name: PAYMENT_URL, value: "http://payment-service:8080"}'
  loadgen qa-prd "http://order-orchestrator:8080/orders"
}

K="kubectl --context=$CTX"
case "${1:-}" in
  render) render ;;
  apply)
    for ns in qa-rec qa-prd; do
      $K -n $ns create configmap loadgen-script --from-file=loadgen.sh="$HERE/loadgen.sh" --dry-run=client -o yaml | $K apply -f -
    done
    render | $K apply -f - ;;
  wait)
    for ns in qa-rec qa-rec2 qa-prd; do
      $K -n $ns wait --for=condition=Available deployment -l m25/fixture=chain --timeout=600s \
        || { $K -n $ns get pods; exit 1; }
    done
    $K get pods -A -l m25/fixture=chain -o wide ;;
  delete) render | $K delete --ignore-not-found -f - ;;
  *) echo "usage: $0 render|apply|wait|delete" >&2; exit 2 ;;
esac
