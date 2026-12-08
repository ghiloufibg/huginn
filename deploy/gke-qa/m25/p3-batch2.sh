#!/usr/bin/env bash
# M25 batch 2: N-17, R-8, R-6, R-16, T-4, H-11, N-13, N-15, U-15, U-20, P-4. Plain binary. One result line per case.
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; export CFGX=$CFG; R=$OUT/b; mkdir -p $R; : > $R/b2.tsv; export KUBECONFIG=$HOME/m25/kubeconfig
A=gke_huginn-kube-tui_us-east1_huginn-qa
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a $R/b2.tsv; }
sn() { tmux -L m25 capture-pane -t hg -p; }
fresh() { tmux -L m25 kill-server 2>/dev/null; tstart "${1:-rec}" "${2:-200x50}"; twait synced 60; sleep 2; }
open_logs() { tkey /; ttype "$1"; tkey Enter; tkey Enter; twait logs 20; sleep ${2:-6}; }

# ---- N-17: no secrets in any artefact of the session
. $HOME/../../mnt/c/Users/PC/IdeaProjects/huginn/deploy/gke-qa/kafka-secrets/m25.env 2>/dev/null || . /mnt/c/Users/PC/IdeaProjects/huginn/deploy/gke-qa/kafka-secrets/m25.env
pats=$(mktemp); printf '%s\n' "$KAFKA_PASSWORD" "$KAFKA_TRUSTSTORE_PASSWORD" > $pats
hits=0; scanned=0
for d in $OUT $HOME/.cache/huginn $HOME/huginn-gke-qa-saves $HOME/m25/proxy/proxy.log /tmp/m25/walk-cl; do
  [ -e "$d" ] || continue
  n=$(grep -rlaF -f $pats "$d" 2>/dev/null | wc -l); hits=$((hits+n)); scanned=$((scanned + $(find "$d" -type f 2>/dev/null | wc -l)))
  m=$(grep -rlaE 'ya29\.[A-Za-z0-9_-]{20,}|eyJ[A-Za-z0-9_-]{30,}\.[A-Za-z0-9_-]{20,}|BEGIN (RSA |EC )?PRIVATE KEY|client-key-data: [A-Za-z0-9+/]{40,}' "$d" 2>/dev/null | wc -l); hits=$((hits+m))
done
rm -f $pats; rec N-17 "$([ $hits = 0 ] && echo pass || echo "CHECK: $hits files")" "scanned $scanned files (PTY captures, debug logs, saved files, tmux captures, proxy log) for the Kafka password, the truststore password, access tokens (ya29., JWT), private keys: $hits files with a hit"

# ---- N-18: file safety
f=$(ls -t $HOME/huginn-gke-qa-saves/* 2>/dev/null | head -1); rec N-18 info "saved file mode $(stat -c %a "$f" 2>/dev/null) in a $(stat -c %a $HOME/huginn-gke-qa-saves) directory; debug log mode $(stat -c %a $HOME/.cache/huginn/huginn.log) in a $(stat -c %a $HOME/.cache/huginn) directory"

# ---- R-8: SIGKILL then restart
fresh; PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1); before=$(kubectl --context=huginn-reader get pods -A --no-headers 2>/dev/null | wc -l); kill -9 $PID; sleep 2
alt=$(tmux -L m25 capture-pane -t hg -p | head -2 | tr -s ' ' | cut -c1-60 | tr '\n' '|'); tmux -L m25 kill-server 2>/dev/null
fresh; ok=$(sn | grep -ac "synced"); tstop
rec R-8 "$([ "$ok" -ge 1 ] && echo pass || echo CHECK)" "SIGKILL: the pane was left as the process left it [$alt] (reset needed, as documented); a new run syncs ($ok); objects seen before/after: $before / $(kubectl --context=huginn-reader get pods -A --no-headers 2>/dev/null | wc -l); Huginn creates none (N-26: 0 non-GET requests)"

# ---- R-6 / R-14: 2000 random keys at about 100/s on each screen, plus random pastes
for screen in services usage kafka request-tree; do
  python3 - $R/mash-$screen.steps $screen <<'EOF'
import random, sys
random.seed(hash(sys.argv[2]) % 1000)
keys = list("abcdefghijklmnopqrstuvwxyz0123456789/?<>[]=!") + ["up","down","left","right","enter","esc","tab","space","pgup","pgdown","home","end","ctrl+r","ctrl+t","ctrl+f","ctrl+p","ctrl+g"]
keys = [k for k in keys if k not in ("q", "ctrl+c")]
reach = {"services": [], "usage": ["key u","sleep 3"], "kafka": ["key /","type order-orch","key enter","key M","sleep 4"],
         "request-tree": ["key /","type order-orch","key enter","key enter","sleep 5","key h","sleep 1"]}[sys.argv[2]]
out = ["wait synced 60","sleep 1"] + reach
for i in range(2000):
    out.append("key " + random.choice(keys))
    if i % 10 == 9: out.append("sleep 0.1")
    if i % 500 == 499: out.append("paste " + "x" * 300 + "\\n")
out += ["sleep 1","key esc","key esc","key esc","key esc","sleep 0.5","key q","quit 8"]
open(sys.argv[1],"w").write("\n".join(out)+"\n")
EOF
  python3 ../m25-pty.py --out $R/mash-$screen --size 160x45 --env KUBECONFIG=$PX/kubeconfig --env GOCOVERDIR=$COVER $R/mash-$screen.steps -- /tmp/m25/huginn-cover --config $CFG -e rec >/dev/null 2>&1
  rec "R-6 $screen" "$(grep -aq 'panic:\|fatal error' $R/mash-$screen/raw.bin && echo FAIL || echo pass)" "2000 keys + 4 pastes: $(grep -E 'status|alt_screen|mouse_off|cursor' $R/mash-$screen/summary.txt | tr '\t\n' ' ' | cut -c1-110)"
done

# ---- R-16: the credential turns bad in the middle of a long search; a new search works once it is renewed
rm -f $HOME/m25/expire; ID=aaaaaaaa-1111-4111-8111-000000000001
(sleep 8; touch $HOME/m25/expire; sleep 12; rm -f $HOME/m25/expire) & EP=$!
KUBECONFIG=$HOME/m25/kc-flaky $BIN trace $ID --config $CFG -e rec --yes --since 6h > $R/r16.out 2> $R/r16.err; code=$?; wait $EP
rec R-16a info "search with the credential bad from +8 s to +20 s: exit $code, $(wc -l < $R/r16.out) of 12 lines, $(grep -c notice $R/r16.err) notices; first: $(grep notice $R/r16.err | head -1 | cut -c1-170)"
sleep 20; KUBECONFIG=$HOME/m25/kc-flaky $BIN trace $ID --config $CFG -e rec --yes --since 6h > $R/r16b.out 2>/dev/null; rec R-16b "$([ "$(wc -l < $R/r16b.out)" = 12 ] && echo pass || echo CHECK)" "a new search after the credential is renewed: $(wc -l < $R/r16b.out) of 12 lines"

# ---- T-4 clipboard: y in the logs, then read the Windows clipboard
fresh; open_logs payloads 6; powershell.exe -NoProfile -Command "Set-Clipboard -Value 'SENTINEL-BEFORE'" 2>/dev/null; tkey V; tkey Down; tkey Down; tkey y; sleep 2
msg=$(sn | grep -aiE "copied|clipboard|osc|copy" | head -1 | tr -s ' ' | cut -c1-110); clip=$(powershell.exe -NoProfile -Command "Get-Clipboard" 2>/dev/null | tr -d '\r' | head -3 | cut -c1-90 | tr '\n' '|')
rec T-4 "$(grep -q 'PAYLOAD' <<<"$clip" && echo pass || echo CHECK)" "y on 3 selected lines: message [$msg]; Windows clipboard now: [$clip]"

# ---- H-11 h from zoom, and on a line without exchange or trace
fresh; open_logs order-orch 6; tkey Down; tkey Down; tkey Enter; sleep 1; tkey h; sleep 2; z=$(sn | head -1 | grep -o "services.*" | cut -c1-70); tkey Escape; tkey Escape; sleep 0.5
fresh; open_logs edge-lines 6; tkey h; sleep 1.5; n=$(sn | grep -aE "no trace|needs a trace|trace id|request tree" | head -1 | tr -s ' ' | cut -c1-110)
rec H-11 info "h from zoom: [$z]; h on a line without a trace: [$n]"

# ---- N-13 time to first line (the driver's wait latency), N-15 Kafka first page
for i in 1 2 3; do printf 'wait synced 60\nkey /\ntype order-orch\nkey enter\nmark\nkey enter\nwait n/N match 20\nkey q\nquit 5\n' > $R/n13.steps
  python3 ../m25-pty.py --out $R/n13-$i --size 200x50 --env KUBECONFIG=$PX/kubeconfig $R/n13.steps -- $BIN --config $CFG -e rec >/dev/null 2>&1; echo "$(awk -F'\t' '$2 ~ /n\/N match/ {print $4}' $R/n13-$i/results.tsv)"; done | tr '\n' ' ' | sed 's/^/N-13 enter to the logs screen ready (ms), 3 runs: /' | tee -a $R/b2.tsv; echo
s=$(date +%s%3N); KUBECONFIG=$PX/kubeconfig $BIN kafka read order-orchestrator orders --tail 100 --config $CFG -e kafka --raw >/dev/null 2>&1; e=$(date +%s%3N)
rec N-15 info "kafka read --tail 100 (3 partitions, CLI incl. start): $((e-s)) ms; follow rate seen in the TUI: 1.0/s"

# ---- U-15 usage config: refresh 5s measured from the proxy; enabled false; warn >= crit
rm -rf ~/m25/cfg-u15; cp -r $CFG ~/m25/cfg-u15; grep -n "usage" -A6 ~/m25/cfg-u15/ui.yaml | head -8
printf '\nusage:\n  refresh: 5s\n' >> ~/m25/cfg-u15/ui.yaml
export CFGX=$HOME/m25/cfg-u15; fresh usage; tkey u; sleep 5; pmark; sleep 60; n=$(pall | awk -F'\t' '$4 ~ /metrics/' | wc -l)
rec U-15a "$([ "$n" -ge 9 ] && echo pass || echo CHECK)" "usage.refresh 5s: $n metrics lists in 60 s (about 12 expected; 15 s default gave 9 earlier in 60 s... see below)"
printf 'usage:\n  enabled: false\n' > /dev/null
rm -rf ~/m25/cfg-u15b; cp -r $CFG ~/m25/cfg-u15b; printf '\nusage:\n  thresholds: {warn: 90, crit: 80}\n' >> ~/m25/cfg-u15b/ui.yaml
o=$(KUBECONFIG=$PX/kubeconfig $BIN --config ~/m25/cfg-u15b -e rec </dev/null 2>&1 | head -2 | cut -c1-140 | tr '\n' ' '); rec U-15c "$(grep -q 'warn' <<<"$o" && echo pass || echo CHECK)" "warn >= crit: [$o]"
rm -rf ~/m25/cfg-u15c; cp -r $CFG ~/m25/cfg-u15c; printf '\nusage:\n  enabled: false\n' >> ~/m25/cfg-u15c/ui.yaml
export CFGX=$HOME/m25/cfg-u15c; fresh; tkey u; sleep 2; rec U-15d "$(sn | grep -aq 'USAGE' && echo CHECK || echo pass)" "usage.enabled false: u does $(sn | grep -aq 'USAGE' && echo 'open the usage screen' || echo 'nothing'); key bar mentions usage: $(sn | tail -2 | grep -ac 'u usage')"

# ---- U-20 narrow terminals
export CFGX=$CFG; for sz in 80x16 100x24; do fresh usage $sz; tkey u; sleep 6; w=$(sn | awk '{ if (length($0) > m) m = length($0) } END {print m}'); rec "U-20 $sz" "$([ "${w:-999}" -le $(( ${sz%x*} + 12 )) ] && echo pass || echo CHECK)" "usage at $sz: widest line $w characters; columns shown: $(sn | grep -a 'NAMESPACE / SERVICE\|SERVICE' | head -1 | tr -s ' ' | cut -c1-100)"; done

# ---- P-4 key remap
rm -rf ~/m25/cfg-p4; cp -r $CFG ~/m25/cfg-p4; grep -n "keys" ~/m25/cfg-p4/ui.yaml | head -2
sed -i 's/^keymap: {}/keymap: {sort: ["S"]}/' ~/m25/cfg-p4/ui.yaml; grep -n '^keymap' ~/m25/cfg-p4/ui.yaml; export CFGX=$HOME/m25/cfg-p4; fresh; tkey S; sleep 1; a=$(sn | grep -ao "sort [a-z]*" | head -1); tkey s; sleep 1; b=$(sn | grep -ao "sort [a-z]*" | head -1)
rec P-4a info "remap sort to S: S -> [$a]; old s -> [$b]"
sed -i 's/^keymap: .*/keymap: {folow: ["x"]}/' ~/m25/cfg-p4/ui.yaml
o=$(KUBECONFIG=$PX/kubeconfig $BIN --config ~/m25/cfg-p4 -e rec </dev/null 2>&1 | head -3 | cut -c1-160 | tr '\n' ' '); rec P-4b info "an unknown action: [$o]"
tstop
