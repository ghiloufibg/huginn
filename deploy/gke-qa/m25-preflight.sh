#!/usr/bin/env bash
# M25 phase 0: fail-fast check of the tools the QA session needs (docs/plan/M25-gke-full-qa.md §2).
# Run inside WSL. Prints each tool's version so the report can quote it.
# A C compiler is taken from $CC, then gcc, then ~/bin/zigcc (zig cc, user-space, no root).
set -u
export PATH="$HOME/bin:$HOME/go/bin:/usr/local/go/bin:$PATH"
fail=0
check() { # name, version command
  local name=$1; shift
  if command -v "$name" >/dev/null 2>&1; then
    printf '%-14s %s\n' "$name" "$("$@" 2>&1 | head -1)"
  else
    printf '%-14s MISSING\n' "$name"; fail=1
  fi
}
check go go version
check jq jq --version
check python3 python3 --version
check tmux tmux -V
check ss ss --version
check bc bc --version
check benchstat sh -c 'echo present'
check docker docker --version
check gcloud sh -c 'gcloud --version | head -1'
check kubectl sh -c 'kubectl version --client 2>&1 | head -1'

cc=${CC:-}
[ -z "$cc" ] && command -v gcc >/dev/null 2>&1 && cc=gcc
[ -z "$cc" ] && command -v zigcc >/dev/null 2>&1 && cc=zigcc
if [ -n "$cc" ]; then printf '%-14s %s (%s)\n' "cgo compiler" "$cc" "$($cc --version 2>&1 | head -1)"; else echo "cgo compiler   MISSING"; fail=1; fi

# kcat is the independent oracle of the Kafka cases; without it they are "not exercised".
if command -v kcat >/dev/null 2>&1 || command -v kafkacat >/dev/null 2>&1; then echo "kcat           present"; else echo "kcat           MISSING (Kafka CLI cases not exercised)"; fi

echo "account        $(gcloud config get-value account 2>/dev/null)"
echo "project        $(gcloud config get-value project 2>/dev/null)"
echo "clusters       $(gcloud container clusters list --format='value(name,location)' 2>/dev/null | wc -l) existing"
exit $fail
