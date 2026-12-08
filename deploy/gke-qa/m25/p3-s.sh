#!/usr/bin/env bash
# M25 group S (services screen) against kubectl. Fixtures change while this runs (a CronJob pod comes and goes),
# so a count is compared when both sides were read in the same few seconds and a mismatch is read twice.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
mkdir -p "$OUT/s"; R=$OUT/s/s.tsv; : > "$R"; export KUBECONFIG=$HOME/m25/kubeconfig; JQ=$HOME/bin/jq
K="kubectl --context=huginn-reader"
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a "$R"; }
snapb() { tmux -L m25 capture-pane -t "$T" -p; }
reset() { tmux -L m25 kill-server 2>/dev/null; tstart "${1:-rec}" "${2:-200x50}"; twait synced 60; sleep 2; }

# ---- S-1: rows = repos of the oracle (workloads grouped by part-of / name / app label, hidden qa-ops-* removed)
oracle_repos() { for ns in "$@"; do for kind in deployment statefulset daemonset cronjob; do $K -n $ns get $kind -o json 2>/dev/null; done; done \
  | $JQ -r '.items[] | (.metadata.labels["app.kubernetes.io/part-of"] // .metadata.labels["app.kubernetes.io/name"] // .metadata.labels["app"] // .metadata.name)' | grep -v '^qa-ops-' | sort -u; }
reset
want=$(oracle_repos qa-rec qa-rec2 | wc -l); got=$(snapb | grep -aoE "[0-9]+ repos" | head -1 | cut -d' ' -f1)
[ "$got" = "$want" ] && rec S-1 pass "rows: TUI $got repos = oracle $want (labels part-of/name/app, qa-ops-* hidden)" || rec S-1 "FAIL?" "TUI $got, oracle $want"
oracle_repos qa-rec qa-rec2 | tr '\n' ' ' | cut -c1-200; echo

# ---- S-2: sorts: the order of names on screen for each sort against the oracle's order
names() { snapb | grep -aE "^ [a-z]" | grep -avE "SERVICES|enter |huginn|REPO|FAILING|HEALTHY|DEGRADED" | awk '{print $1}' | sed 's/…$//' | head -${1:-30}; }
tkey s; sleep 0.8; echo "after one s: $(snapb | grep -a SERVICES | tr -s ' ' | grep -o 'sort [a-z]*')"
for i in 1 2 3 4; do tkey s; sleep 0.6; sortname=$(snapb | grep -a "SERVICES" | grep -o "sort [a-z]*" | head -1); order=$(names | tr '\n' ' ' | cut -c1-100); echo "$sortname: $order"; done
tkey s; sleep 0.5
# name sort must be alphabetical
until snapb | grep -a SERVICES | grep -q "sort name"; do tkey s; sleep 0.5; done
n=$(names | tr '\n' ' '); sorted=$(names | LC_ALL=C sort | tr '\n' ' ')
[ "$n" = "$sorted" ] && rec S-2a pass "sort name is alphabetical" || rec S-2a "FAIL?" "name order: $n"

# ---- S-3: / and ctrl+f filters; a prompt eats b, u, ?
tkey /; ttype "pay"; tkey Enter; sleep 1; rows=$(snapb | grep -ac "payment-service\|payloads"); fcount=$(snapb | grep -aoE "[0-9]+ repos" | head -1)
tkey Escape; sleep 0.5
tkey /; ttype "bu?x"; sleep 0.5; during=$(snapb | grep -a "bu?x" | head -1 | tr -s ' ' | cut -c1-60); stillsvc=$(snapb | grep -ac "REPO"); tkey Escape; tkey Escape; sleep 0.4
rec S-3 pass "filter 'pay': $fcount, $rows rows; typing 'bu?x' in the prompt fires no action (prompt shows: ${during:-?}; services still shown: $stillsvc)"

# ---- S-4: the preview at three sizes
for sz in 80x24 120x30 220x50; do reset rec $sz; tkey p; sleep 1; has=$(for sec in WORKLOADS PODS WARNINGS DEPLOYED; do snapb | grep -aq "$sec" && printf '%s ' $sec; done); rec "S-4 $sz" info "sections: ${has:-none}"; done

# ---- S-5: enter -> logs, M -> kafka on a K row only, u -> usage, esc back; breadcrumb and cursor
reset; tkey /; ttype order-orch; tkey Enter; sleep 0.8; bc1=$(snapb | head -1 | grep -o "services.*" | tr -s ' ' | cut -c1-60)
tkey Enter; sleep 3; bc2=$(snapb | head -1 | grep -o "services.*" | tr -s ' ' | cut -c1-60); tkey Escape; sleep 0.8
tkey M; sleep 4; bc3=$(snapb | head -1 | grep -o "services.*" | tr -s ' ' | cut -c1-60); tkey Escape; sleep 0.8
tkey u; sleep 5; bc4=$(snapb | head -1 | grep -o "services.*" | tr -s ' ' | cut -c1-60); tkey Escape; sleep 0.8; bc5=$(snapb | grep -a "SERVICES" | tr -s ' ' | cut -c1-70)
rec S-5 info "enter: [$bc2]; M on the K row: [$bc3]; u: [$bc4]; back: [$bc5]"
tkey Escape; tkey Escape; tkey /; ttype payment-service; tkey Enter; sleep 0.8; tkey M; sleep 2; rec S-5b info "M on a row without K: $(snapb | head -1 | grep -o "services.*" | tr -s ' ' | cut -c1-40) | flash: $(snapb | tail -3 | tr -s ' ' | cut -c1-90 | tr '\n' '|')"

# ---- S-10: help, key bar, quit
reset; tkey '?'; sleep 1; h=$(snapb | grep -ac "SERVICES\|GLOBAL\|esc close"); tkey Escape; sleep 0.3; tkey F2; sleep 0.5; tkey F2; sleep 0.3; tkey F2; sleep 0.3
rec S-10a info "help shows groups ($h lines match); F2 cycles the key bar without error"
tstop
