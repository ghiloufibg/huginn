#!/usr/bin/env bash
# M25 phase 1 (docs/plan/M25-gke-full-qa.md §9): prove the RBAC boundary of huginn-reader with raw
# kubectl, BEFORE any Huginn run. Every case states what the API server must answer; a mismatch
# fails the script. Run in WSL with the kubeconfig of phase 1:
#
#   CLOUDSDK_CONFIG=/mnt/c/Users/PC/AppData/Roaming/gcloud KUBECONFIG=$HOME/m25/kubeconfig \
#     deploy/gke-qa/m25/rbac-boundary.sh | tee deploy/gke-qa/m25/run/rbac-boundary.txt
#
# The identity is checked first (auth whoami): M14 found a kubeconfig whose "huginn-reader"
# context silently held the admin's credentials, which made every Forbidden below look green
# while proving nothing.
set -u
CTX=${CTX:-huginn-reader}
SA=huginn-reader@huginn-kube-tui.iam.gserviceaccount.com
fail=0
k() { kubectl --context="$CTX" "$@"; }

who=$(k auth whoami -o jsonpath='{.status.userInfo.username}' 2>&1)
if [ "$who" != "$SA" ]; then
  echo "FAIL  context $CTX authenticates as '$who', not $SA: nothing below would prove a boundary"
  exit 1
fi
echo "ok    identity: $who"

# can WHAT-VERBS-RESOURCE [kubectl auth can-i args...]   expects yes|no
can() { # expect, description, args...
  local want=$1 desc=$2; shift 2
  # stdout only: a discovery warning ("the server doesn't have a resource type") goes to stderr.
  # GKE explains a denial as "no - requires one of [...]"; that is a "no". A "yes" must be exact.
  local got; got=$(k auth can-i "$@" 2>/dev/null | tail -n 1)
  case "$got" in yes) ;; no|"no - "*) got=no ;; *) got="error: $got" ;; esac
  if [ "$got" = "$want" ]; then printf 'ok    %-3s %s\n' "$want" "$desc"; else printf 'FAIL  want %s, got %s: %s\n' "$want" "$got" "$desc"; fail=1; fi
}
# status DESC WANT-HTTP-CODE kubectl-get-raw-path
raw() { # expect, description, path
  local want=$1 desc=$2 path=$3 out code
  out=$(k get --raw "$path" 2>&1); code=$?
  # Success is the exit code. Only a failed request is classified by its text: a successful pod list
  # holds any string by chance (a resourceVersion with "503" made this check fail once the cluster had pods).
  if [ $code -eq 0 ]; then got=200; else
    case "$out" in *Forbidden*|*forbidden*) got=403 ;; *"could not be found"*|*NotFound*) got=404 ;; *"service unavailable"*|*ServiceUnavailable*) got=503 ;; *) got="error: ${out:0:70}" ;; esac
  fi
  if [ "$got" = "$want" ]; then printf 'ok    %-3s %s\n' "$want" "$desc"; else printf 'FAIL  want %s, got %s: %s\n' "$want" "$got" "$desc"; fail=1; fi
}

echo "== reads it must have, namespace by namespace"
for ns in qa-rec qa-rec2 qa-usage qa-prd qa-kafka qa-restricted; do
  can yes "list pods in $ns" list pods -n $ns
  can yes "watch pods in $ns" watch pods -n $ns
  can yes "list deployments in $ns" list deployments.apps -n $ns
  can yes "list events in $ns" list events -n $ns
done
for ns in qa-rec qa-rec2 qa-usage qa-prd qa-kafka; do can yes "read pod logs in $ns" get pods --subresource=log -n $ns; done

echo "== pods/log in qa-restricted: one pod only (X-8)"
can yes "log of restricted-ok-0" get pod/restricted-ok-0 --subresource=log -n qa-restricted
can no  "log of restricted-blocked-0" get pod/restricted-blocked-0 --subresource=log -n qa-restricted
can no  "log of any pod (no name)" get pods --subresource=log -n qa-restricted

echo "== the Metrics API grant: yes in qa-rec, qa-rec2, qa-usage; no in qa-prd, qa-kafka, qa-restricted (U-6)"
# A SelfSubjectAccessReview with the group written out. "kubectl auth can-i list pods.metrics.k8s.io"
# is NOT used: while the APIService is not registered (a fresh cluster, ~5 minutes in M22) kubectl cannot
# split the name and asks about a resource called "pods.metrics.k8s.io" in the core group: always "no".
sar() { # expect, description, namespace, verb, group, resource
  local want=$1 desc=$2 ns=$3 verb=$4 group=$5 res=$6 got
  got=$(k create --validate=false -o jsonpath='{.status.allowed}' -f - 2>&1 <<EOF
{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","spec":{"resourceAttributes":{"namespace":"$ns","verb":"$verb","group":"$group","resource":"$res"}}}
EOF
)
  case "$got" in true) got=yes ;; false|"") got=no ;; *) got="error: ${got:0:70}" ;; esac
  if [ "$got" = "$want" ]; then printf 'ok    %-3s %s\n' "$want" "$desc"; else printf 'FAIL  want %s, got %s: %s\n' "$want" "$got" "$desc"; fail=1; fi
}
for ns in qa-rec qa-rec2 qa-usage; do
  sar yes "list pods.metrics.k8s.io in $ns" $ns list metrics.k8s.io pods
  sar yes "get pods.metrics.k8s.io in $ns" $ns get metrics.k8s.io pods
  sar no  "watch pods.metrics.k8s.io in $ns (not granted)" $ns watch metrics.k8s.io pods
done
for ns in qa-prd qa-kafka qa-restricted; do sar no "list pods.metrics.k8s.io in $ns" $ns list metrics.k8s.io pods; done
sar no "list nodes.metrics.k8s.io (cluster-wide)" "" list metrics.k8s.io nodes
raw 403 "raw GET metrics of qa-prd (Forbidden before any proxying)" /apis/metrics.k8s.io/v1beta1/namespaces/qa-prd/pods

echo "== no write verb, no exec, no secrets, nothing cluster-wide"
for ns in qa-rec qa-prd qa-restricted; do
  for v in create update patch delete deletecollection; do
    for r in pods deployments.apps statefulsets.apps jobs.batch configmaps; do can no "$v $r in $ns" $v $r -n $ns; done
  done
  can no "get secrets in $ns" get secrets -n $ns
  can no "exec into pods in $ns" create pods --subresource=exec -n $ns
  can no "port-forward in $ns" create pods --subresource=portforward -n $ns
  can no "get pods/attach in $ns" create pods --subresource=attach -n $ns
done
can no "list pods in default" list pods -n default
can no "list pods in kube-system" list pods -n kube-system
can no "list pods in all namespaces" list pods --all-namespaces
can no "list namespaces" list namespaces
can no "get nodes" get nodes
can no "list secrets in all namespaces" list secrets --all-namespaces

echo "== the same through real requests"
raw 200 "GET pods of qa-rec" /api/v1/namespaces/qa-rec/pods
raw 200 "GET pods of qa-restricted" /api/v1/namespaces/qa-restricted/pods
raw 403 "GET pods of default" /api/v1/namespaces/default/pods
raw 403 "GET nodes" /api/v1/nodes
raw 403 "GET namespaces" /api/v1/namespaces
raw 403 "GET secrets of qa-rec" /api/v1/namespaces/qa-rec/secrets

echo
if [ $fail -eq 0 ]; then echo "RESULT: boundary holds"; else echo "RESULT: BOUNDARY FAILED"; fi
exit $fail
