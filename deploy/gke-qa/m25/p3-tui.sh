#!/usr/bin/env bash
# M25 phase 3: drive the TUI in tmux -L m25 (screen contents by capture-pane). Source after p3-lib.sh.
#   tstart ENV [COLSxROWS] [extra args]   start huginn (cover binary, proxy, reader) in session "hg"
#   tkey KEY...                            tmux -L m25 send-keys (names as tmux: Enter Escape C-g ...)
#   ttype TEXT                             literal text
#   tsnap [FILE]                           capture-pane (plain) to stdout and FILE
#   twait TEXT [SECONDS]                   poll the pane for TEXT (fixed string), exit 1 on timeout
#   tstop                                  kill the session
T=${T:-hg}
tstart() {
  local env=$1 size=${2:-200x50} w h; w=${size%x*}; h=${size#*x}; shift 2 || shift $#
  tmux -L m25 kill-session -t "$T" 2>/dev/null || true
  tmux -L m25 new-session -d -s "$T" -x "$w" -y "$h" "KUBECONFIG=$PX/kubeconfig GOCOVERDIR=$COVER $BIN --config ${CFGX:-$CFG} -e $env $*; echo EXIT=\$? ; sleep 600"
}
tkey() { tmux -L m25 send-keys -t "$T" "$@"; sleep "${D:-0.4}"; }
ttype() { tmux -L m25 send-keys -t "$T" -l "$1"; sleep "${D:-0.4}"; }
tsnap() { tmux -L m25 capture-pane -t "$T" -p ${2:+-S "$2"} | { if [ -n "${1:-}" ]; then tee "$1"; else cat; fi; }; }
twait() { local i; for ((i = 0; i < ${2:-30} * 2; i++)); do tmux -L m25 capture-pane -t "$T" -p | grep -qF -- "$1" && return 0; sleep 0.5; done; return 1; }
tstop() { tmux -L m25 kill-session -t "$T" 2>/dev/null || true; }
