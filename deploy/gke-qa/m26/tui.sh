#!/usr/bin/env bash
# M26 QA: drives the real Huginn TUI in tmux (WSL). Source it:  . tui.sh
#   start ARGS...      start huginn (env rec unless -e is in ARGS) in session m26, 200x50
#   keys KEY...        send keys (tmux names: Enter, Escape, C-s, C-g, Space, ...) ; literal text with -l via type
#   type TEXT          send literal text
#   screen             print the screen
#   waitfor REGEX [S]  wait until the screen matches (default 40 s); returns 1 on timeout
#   stop               quit huginn and close the session
#   pid                pid of the huginn process
export CLOUDSDK_CONFIG=${CLOUDSDK_CONFIG:-/mnt/c/Users/PC/AppData/Roaming/gcloud}
export KUBECONFIG=${KUBECONFIG:-$HOME/m26/kubeconfig}
M26=${M26:-$HOME/m26}
SES=${SES:-m26}
COLS=${COLS:-200}
ROWS=${ROWS:-50}
SAVES=${SAVES:-$HOME/huginn-gke-qa-saves}

start() {
  tmux kill-session -t "$SES" 2>/dev/null || true
  local env=(-e rec); for a in "$@"; do [ "$a" = -e ] && env=(); done
  tmux new-session -d -s "$SES" -x "$COLS" -y "$ROWS" \
    "cd $M26 && CLOUDSDK_CONFIG=$CLOUDSDK_CONFIG KUBECONFIG=$KUBECONFIG HUGINN_CONFIG=$M26/config $M26/huginn ${env[*]} --log-level debug $* 2>$M26/huginn.stderr; echo EXITED \$? ; sleep 600"
}
keys() { tmux send-keys -t "$SES" "$@"; }
type() { tmux send-keys -t "$SES" -l "$1"; }
screen() { tmux capture-pane -t "$SES" -p; }
waitfor() {
  local re=$1 t=${2:-40} i=0
  while [ $i -lt $((t * 4)) ]; do
    screen | grep -qE "$re" && return 0
    sleep 0.25; i=$((i + 1))
  done
  echo "TIMEOUT waiting for: $re" >&2; screen | tail -20 >&2; return 1
}
pid() { pgrep -f "$M26/huginn" | head -1; }
stop() { keys q 2>/dev/null; sleep 1; tmux kill-session -t "$SES" 2>/dev/null || true; }
# newest saved file matching a glob in $SAVES
latest() { ls -t "$SAVES"/$1 2>/dev/null | head -1; }
