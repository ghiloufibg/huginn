#!/usr/bin/env bash
# M25 batch 1: L-3, L-6, L-7, L-8, L-9, L-10, L-11, L-12, L-14, P-1, P-2, P-3, S-6, S-7, T-6, T-7. One line per case:
# id, result, evidence. Plain binary. Run AFTER the soak (the soak must be alone).
cd "$(dirname "$0")"; . ./p3-lib.sh; . ./p3-tui.sh
BIN=/tmp/m25/huginn-plain; export CFGX=$CFG; R=$OUT/b; mkdir -p $R; : > $R/b1.tsv; export KUBECONFIG=$HOME/m25/kubeconfig
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a $R/b1.tsv; }
sn() { tmux -L m25 capture-pane -t hg -p; }
fresh() { tmux -L m25 kill-server 2>/dev/null; tstart "${1:-rec}" "${2:-200x50}"; twait synced 60; sleep 2; }
open_logs() { tkey /; ttype "$1"; tkey Enter; tkey Enter; twait logs 20; sleep ${2:-6}; }
status() { sn | grep -aE "LIVE|PAUSED|STOPPED|RANGE|HEAD|SELECT" | head -1 | tr -s ' ' | cut -c1-150; }

# L-3 previous instance
fresh; open_logs crash-loop 5; tkey P; sleep 4; s=$(sn); echo "$s" > $R/l3-crash.txt
rec L-3a "$(grep -aq "starting crash-loop\|cannot start\|IllegalState" <<<"$s" && echo pass || echo CHECK)" "crash-loop P: $(grep -ao "cannot start[^│]*" <<<"$s" | head -1 | cut -c1-60) | status: $(status) | leak: $(grep -ac 'unable to retrieve container logs' <<<"$s")"
tkey P; sleep 2; rec L-3b info "P again: $(status)"
fresh; open_logs oom 5; tkey P; sleep 4; s=$(sn); rec L-3c "$(grep -aq "oom: allocating" <<<"$s" && echo pass || echo CHECK)" "oom P: $(grep -ao "oom: allocating[^│]*" <<<"$s" | head -1 | cut -c1-50) leak=$(grep -ac 'unable to retrieve container logs' <<<"$s")"

# L-6 pods and containers: tab, S selector, I pod id
fresh; open_logs volume 8; tkey Tab; sleep 1; a=$(sn | grep -a "pods" | head -1 | tr -s ' ' | cut -c1-80); tkey S; sleep 1; b=$(sn | grep -ac "tab pods/containers\|Pods\|containers"); tkey Escape; tkey I; sleep 1
rec L-6 info "tab: [$a]; S selector opened: $b; I (pod id) status: $(status)"

# L-7 display toggles and no residue: a round trip of c C ctrl+t z W F must give the screen back
fresh; open_logs order-orch 6; sn > $R/l7-before.txt; for k in c c c c ctrl+t ctrl+t W W z z F F; do tkey $k; sleep 0.5; done; sleep 1; sn > $R/l7-after.txt
d=$(diff <(sed 's/[0-9][0-9]:[0-9][0-9]:[0-9][0-9]\(\.[0-9]*\)\?//g' $R/l7-before.txt) <(sed 's/[0-9][0-9]:[0-9][0-9]:[0-9][0-9]\(\.[0-9]*\)\?//g' $R/l7-after.txt) | grep -c '^[<>]')
rec L-7 "$([ "$d" -le 6 ] && echo pass || echo CHECK)" "c x4, ctrl+t x2, W x2, z x2, F x2 round trip: $d differing lines (lines arrive meanwhile)"

# L-8 select, copy, save: the saved file must equal the lines as shown
fresh; open_logs order-orch 6; tkey V; sleep 0.4; for i in 1 2 3 4 5 6; do tkey Down; done; sn > $R/l8-screen.txt; before=$(ls -t ~/.local/share/huginn 2>/dev/null | head -1); tkey C-s; sleep 2
f=$(find ~ -newer $R/l8-screen.txt -type f \( -name "*.log" -o -name "*.txt" \) -not -path "*/m25/*" -not -path "*/.cache/*" 2>/dev/null | head -3)
rec L-8 info "selection + ctrl+s; status: $(status); new files: ${f:-none}; mode: $(for x in $f; do stat -c '%a %n' $x; done | head -2 | tr '\n' ' ')"

# L-9 zoom on the 1.1 MB line: no hang, latency of the keys
fresh; open_logs edge-lines 8; tkey Enter; sleep 2; s=$(date +%s%3N); tkey J; sleep 0.3; tkey j; sleep 0.3; e=$(date +%s%3N); rec L-9 "$([ "$(sn | grep -ac ZOOM)" -ge 1 ] && echo pass || echo CHECK)" "zoom on edge-lines (1.1 MB line): alive, ZOOM shown $(sn | grep -ac ZOOM) time, 2 keys took $((e-s)) ms including my sleeps"

# L-10 trace view v
fresh; open_logs order-orch 6; tkey Down; tkey Down; tkey v; sleep 3; rec L-10 "$(sn | grep -aq "TRACE\|trace" && echo pass || echo CHECK)" "v on a line: $(sn | head -1 | grep -o "services.*" | cut -c1-70); $(sn | grep -a "lines" | tail -1 | tr -s ' ' | cut -c1-120)"
tkey Escape; sleep 1; rec L-10b info "esc restores: $(status)"

# L-11 diagnostics d and bug report B: no secret
fresh; open_logs order-orch 5; tkey d; sleep 2; sn > $R/l11-d.txt; tkey Escape; tkey B; sleep 2; sn > $R/l11-B.txt; tkey Escape
n=$(cat $R/l11-d.txt $R/l11-B.txt | grep -aciE "ya29\.|eyJ[A-Za-z0-9_-]{20,}|Bearer [A-Za-z0-9._-]{12,}|client-key|BEGIN (RSA |EC )?PRIVATE|password")
rec L-11 "$([ "$n" = 0 ] && echo pass || echo CHECK)" "d and B screens: $n secret-looking lines of $(cat $R/l11-d.txt $R/l11-B.txt | grep -ac .)"

# L-12 mute: counts muted N
fresh; open_logs order-orch 6; rec L-12 info "muted: $(sn | grep -ao "muted [0-9]*" | head -1); M toggles: $(tkey M; sleep 1; status | grep -ao "muted [0-9]*\|unmuted\|all loggers" | head -1)"

# L-14 environment switch while following
fresh; open_logs order-orch 5; tkey C-e; sleep 1; sn | grep -a "prd\|rec\|usage" | head -3 | tr -s ' ' | cut -c1-60 | tr '\n' '|' > $R/l14.txt; tkey Down; tkey Enter; sleep 6
rec L-14 info "ctrl+e from logs: picker [$(cat $R/l14.txt)]; after switch: $(sn | head -1 | tr -s ' ' | cut -c1-90)"

# P-1 modality: with the help popup open, 1..7, wheel and a screen key do nothing behind it
fresh; open_logs order-orch 5; tkey '?'; sleep 1; w1=$(status); for k in 1 2 3 7 f e; do tkey $k; sleep 0.3; done; w2=$(status); tkey Escape; sleep 0.5
rec P-1 "$([ "$w1" = "$w2" ] && echo pass || echo CHECK)" "help open then 1 2 3 7 f e: status before [$w1] after [$w2] (must be equal)"

# P-2 error panels seen so far: forbidden (usage in qa-restricted? no: pods.metrics.k8s.io is forbidden in qa-prd), not found, network down (R-2), expired credentials (C-9)
fresh prd 200x50; tkey u; sleep 8; rec P-2a info "usage on prd (no metrics grant): $(sn | grep -aiE "forbidden|no access|No usage" | head -2 | tr -s ' ' | cut -c1-140 | tr '\n' '|')"

# P-3 empty states
fresh; open_logs edge-lines 5; tkey /; ttype "zzzz-nothing"; tkey Enter; sleep 1; rec P-3a "$(sn | grep -aiq "no line\|matches" && echo pass || echo CHECK)" "filter matches nothing: $(sn | grep -ai "no line\|matches" | head -1 | tr -s ' ' | cut -c1-90)"
tkey Escape; fresh; tkey /; ttype "zzzz-nothing"; tkey Enter; sleep 1; rec P-3b "$(sn | grep -aiq "no service" && echo pass || echo CHECK)" "services filter matches nothing: $(sn | grep -ai "no service" | head -1 | tr -s ' ' | cut -c1-80)"
fresh; open_logs volume 6; tkey T; sleep 1; tkey Escape; sn >/dev/null

# S-6 ctrl+e: connections do not accumulate across 10 switches
fresh; PANE=$(tmux -L m25 display -p -t hg '#{pane_pid}'); PID=$(pgrep -P $PANE | head -1); c0=$(ss -tnp 2>/dev/null | grep -c "pid=$PID,")
for i in $(seq 1 10); do tkey C-e; sleep 0.6; tkey Down; tkey Enter; sleep 4; tkey C-e; sleep 0.6; tkey Home; tkey Enter; sleep 4; done; sleep 10
c1=$(ss -tnp 2>/dev/null | grep -c "pid=$PID,"); rec S-6 "$([ "$c1" -le $((c0+2)) ] && echo pass || echo CHECK)" "10 round trips rec <-> another environment: connections $c0 -> $c1, fds $(ls /proc/$PID/fd | wc -l), threads $(awk '/Threads/{print $2}' /proc/$PID/status)"

# S-7 ctrl+p find service
fresh; tkey C-p; sleep 0.6; ttype "payl"; sleep 0.6; sn | grep -a "payloads" | head -1 | tr -s ' ' | cut -c1-60 > $R/s7.txt; tkey Enter; sleep 1
rec S-7 info "ctrl+p 'payl': [$(cat $R/s7.txt)] then enter: $(sn | grep -aE "^ *▌|payloads" | head -1 | tr -s ' ' | cut -c1-60)"

# T-6 100 KB paste into a filter prompt
fresh; open_logs order-orch 5; tkey /; sleep 0.4; python3 -c "print('x'*102400, end='')" > $R/p100k.txt; tmux -L m25 load-buffer -b p $R/p100k.txt; s=$(date +%s%3N); tmux -L m25 paste-buffer -p -t hg -b p; sleep 2; e=$(date +%s%3N)
rec T-6 "$(sn | grep -aq "xxxx" && echo pass || echo CHECK)" "100 KB paste into the filter prompt: prompt shows text, alive; $((e-s)) ms; status $(status | cut -c1-60)"
tkey Escape; tkey Escape

# T-7 unicode in logs (edge-lines): wide, combining, RTL, emoji
fresh; open_logs edge-lines 8; sn > $R/t7.txt; rec T-7 info "edge-lines screen has 日本語: $(grep -ac '日本語' $R/t7.txt), RTL: $(grep -ac 'שלום' $R/t7.txt), emoji: $(grep -ac '😀' $R/t7.txt); lines wider than 200 columns: $(awk '{ if (length($0) > 215) n++ } END {print n+0}' $R/t7.txt)"
tstop
