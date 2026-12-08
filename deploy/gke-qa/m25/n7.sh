#!/usr/bin/env bash
# M25 N-7 (API load per verb and resource, per scenario), N-11 (startup to usable), N-12 (input-to-redraw latency).
# Plain binary, through the proxy. Each scenario: a fresh process, 60 s, the proxy log between two marks, grouped by
# verb and path (object names already replaced by *). N-11 and N-12 use the PTY driver's `wait` latency (the time from
# the write to the first output holding the text), 3 runs each.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; R=$OUT/n; mkdir -p $R; export CFGX=$CFG; : > $R/n7.txt
scen() { # name, keys...
  local name=$1; shift
  tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 3; pmark
  for k in "$@"; do case $k in sleep*) sleep ${k#sleep };; type:*) ttype "${k#type:}";; *) tkey "$k";; esac; done
  sleep 60
  { echo "== N-7 $name (60 s)"; pall | awk -F'\t' '{printf "%s %s %s\n", $2, $3, $4}' | sort | uniq -c | sort -rn | head -12
    echo "   total $(pall | wc -l) requests, bytes $(pall | awk -F'\t' '{b+=$6} END{printf "%.0f KB", b/1024}')"; } >> $R/n7.txt
  tstop; }
scen "services idle"
scen "usage open" u
scen "logs following a quiet pod" "/" "type:edge-lines" Enter Enter
scen "logs following the chain" "/" "type:order-orch" Enter Enter
scen "kafka records" "/" "type:order-orch" Enter M sleep4 Enter
scen "after leaving logs (idle on services)" "/" "type:order-orch" Enter Enter sleep6 Escape Escape
cat $R/n7.txt

echo "== N-11 startup to usable (3 runs): process start to the first frame holding 'synced'"
for i in 1 2 3; do
  printf 'wait synced 60\nkey q\nquit 5\n' > $R/n11.steps
  python3 ../m25-pty.py --out $R/n11-$i --size 200x50 --env KUBECONFIG=$PX/kubeconfig $R/n11.steps -- $BIN --config $CFG -e rec >/dev/null 2>&1
  awk -F'\t' 'NR>1 && $2 ~ /wait synced/ {print "  run '$i': " $4 " ms"}' $R/n11-$i/results.tsv
done
echo "== N-12 key to redraw latency (median of 3): the time to the first frame holding the expected text"
for i in 1 2 3; do
  cat > $R/n12.steps <<'EOF'
wait synced 60
sleep 1
mark
key s
wait sort 5
sleep 0.5
mark
key p
wait WORKLOADS 5
sleep 0.5
mark
key p
sleep 0.5
mark
key /
wait filter 5
sleep 0.3
key esc
sleep 0.5
mark
key u
wait USAGE 15
sleep 0.5
mark
key esc
wait SERVICES 5
sleep 0.5
mark
key ?
wait esc close 5
key esc
sleep 0.5
key q
quit 5
EOF
  python3 ../m25-pty.py --out $R/n12-$i --size 200x50 --env KUBECONFIG=$PX/kubeconfig $R/n12.steps -- $BIN --config $CFG -e rec >/dev/null 2>&1
  awk -F'\t' -v r=$i 'NR>1 && $2 ~ /^wait/ && $2 !~ /synced/ {printf "  run %s %-26s %s ms\n", r, $2, $4}' $R/n12-$i/results.tsv
done
