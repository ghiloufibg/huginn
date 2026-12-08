#!/usr/bin/env bash
# M25 batch 4: H-10 (the tree under live lines), N-9 (A/B with baseline-m22), N-6 (idle bytes per screen), T-11.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
export CFGX=$CFG; R=$OUT/b; : > $R/b4.tsv; export KUBECONFIG=$HOME/m25/kubeconfig; C=gke_huginn-kube-tui_us-east1_huginn-qa
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a $R/b4.tsv; }
sn() { tmux -L m25 capture-pane -t hg -p; }
BIN=/tmp/m25/huginn-plain
# T-11: the unicode payload screen of J: no replacement character, no cut in the middle of a character
bad=$(grep -lac '�' $OUT/j3/o11.txt $OUT/j3/z11.txt 2>/dev/null | wc -l); rec T-11 "$([ "$bad" = 0 ] && echo pass || echo CHECK)" "the unicode payload (wide, combining, RTL, emoji) opened with O and in zoom: files with a U+FFFD: $bad; lines: $(grep -ac . $OUT/j3/o11.txt)"
# H-10: the tree open on a call while the loadgen runs; the cursor's call must stay selected, rows stable
kubectl --context=$C -n qa-rec set env deploy/loadgen COUNT=0 'FAILS=-' REUSE_EVERY=0 PAUSE=0.5 WORKERS=1 >/dev/null; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=0 >/dev/null; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=1 >/dev/null; kubectl --context=$C -n qa-rec wait --for=condition=Ready pod -l app=loadgen --timeout=120s >/dev/null; sleep 10
tmux -L m25 kill-server 2>/dev/null; tstart rec 200x50; twait synced 60; sleep 2; tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 6; tkey G; sleep 1; tkey Up; tkey Up; tkey Up; tkey h; sleep 2
first=$(sn | grep -a "in POST\|out POST" | head -1 | tr -s ' ' | cut -c1-80); tot=0; chg=0
for i in $(seq 1 60); do sleep 1; row=$(sn | grep -a "in POST\|out POST" | head -1 | tr -s ' ' | cut -c1-80); tot=$((tot+1)); [ "$row" != "$first" ] && chg=$((chg+1)); done
rec H-10 "$([ "$chg" = 0 ] && echo pass || echo CHECK)" "tree open 60 s at 2 req/s: the first row [$first] changed in $chg of $tot samples; the screen kept the request (new requests do not enter a tree of one trace)"
tmux -L m25 kill-server 2>/dev/null
# N-6: bytes written per second when idle, per screen (PTY driver, 30 s windows, quiet pod for logs)
kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=0 >/dev/null; sleep 5
for scr in services usage logs-quiet; do
  case $scr in services) reach="";; usage) reach="key u\nsleep 8";; logs-quiet) reach="key /\ntype payloads\nkey enter\nkey enter\nwait n/N match 20\nsleep 30";; esac
  printf "wait synced 60\nsleep 2\n$reach\nsleep 5\nmark\nsleep 30\nkey esc\nkey esc\nkey q\nquit 6\n" > $R/n6.steps
  python3 ../m25-pty.py --out $R/n6-$scr --size 200x50 --env KUBECONFIG=$PX/kubeconfig $R/n6.steps -- $BIN --config $CFG -e rec >/dev/null 2>&1
  python3 - $R/n6-$scr $scr <<PY | tee -a $R/b4.tsv
import sys
rows=[l.rstrip("\n").split("\t") for l in open(sys.argv[1]+"/timeline.tsv")][1:]
ins=[float(r[0]) for r in rows if r[1]=="in"]; end=ins[-3]
w=[r for r in rows if r[1]=="out" and end-30000<=float(r[0])<end]
print("N-6 idle %-11s\tinfo\t%d bytes in %d writes over 30 s = %d B/s" % (sys.argv[2], sum(int(r[2]) for r in w), len(w), sum(int(r[2]) for r in w)/30))
PY
done
# N-9: A/B with the M22 binary (a config it can read), services idle and logs loaded, CPU and RSS over 60 s
rm -rf ~/m25/cfg-m22; cp -r $CFG ~/m25/cfg-m22; F=~/m25/cfg-m22/formats/20-spring-json.yaml; n=$(grep -n '^exchanges:' $F | cut -d: -f1); awk -v n=$n 'NR<n' $F > /tmp/f2.yaml; awk -v n=$n 'NR>=n' $F | awk 'NR>1 && /^[a-z_]+:/ {p=1} p' >> /tmp/f2.yaml; cp /tmp/f2.yaml $F
sed -i -E 's/, *width: *[0-9]+//g; s/, *align: *[a-z]+//g; s/width: *[0-9]+, *//g; s/align: *[a-z]+, *//g' ~/m25/cfg-m22/layouts/spring.yaml
sed -i '/^correlation:/,/^[a-z]/{/^correlation:/d;/^  /d}' ~/m25/cfg-m22/huginn.yaml 2>/dev/null; sed -i '/hide_workloads/d' ~/m25/cfg-m22/services.yaml
KUBECONFIG=$PX/kubeconfig timeout 8 /tmp/m25/huginn-baseline-m22 --config ~/m25/cfg-m22 -e rec </dev/null 2>&1 | head -4 | cut -c1-160
kubectl --context=$C -n qa-rec set env deploy/loadgen COUNT=0 'FAILS=-' REUSE_EVERY=0 PAUSE=0.5 WORKERS=1 >/dev/null; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=0 >/dev/null; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=1 >/dev/null; kubectl --context=$C -n qa-rec wait --for=condition=Ready pod -l app=loadgen --timeout=120s >/dev/null; sleep 10
for who in new:/tmp/m25/huginn-plain:$CFG m22:/tmp/m25/huginn-baseline-m22:$HOME/m25/cfg-m22; do lab=${who%%:*}; rest=${who#*:}; bin=${rest%%:*}; cfg=${rest#*:}
  for scen in services logs; do
    tmux -L m25 kill-server 2>/dev/null; tmux -L m25 new-session -d -s hg -x 200 -y 50 "KUBECONFIG=$PX/kubeconfig $bin --config $cfg -e rec; sleep 300"; sleep 14
    PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1)
    [ $scen = logs ] && { tkey /; ttype order-orch; tkey Enter; tkey Enter; sleep 10; }
    a=$(awk '{print $14+$15}' /proc/$PID/stat); sleep 60; b=$(awk '{print $14+$15}' /proc/$PID/stat)
    rec "N-9 $lab $scen" info "cpu $(echo "scale=2; ($b-$a)/60" | bc -l)% of a core, rss $(awk '/VmRSS/{print $2}' /proc/$PID/status) KB, threads $(awk '/Threads/{print $2}' /proc/$PID/status), fds $(ls /proc/$PID/fd | wc -l)"
  done; done
tmux -L m25 kill-server 2>/dev/null; kubectl --context=$C -n qa-rec scale deploy/loadgen --replicas=0 >/dev/null
echo done-b4
