#!/usr/bin/env bash
# M25 group C (CLI), the non-TUI half: exit codes and messages, one line per case, TSV: id, result, detail.
# The TUI half (open directly on a window, themes) is driven separately. Run in WSL.
cd "$(dirname "$0")"; . ./p3-lib.sh
mkdir -p "$OUT/c"; R=$OUT/c/c.tsv; : > "$R"
H() { KUBECONFIG=$PX/kubeconfig "$BIN" "$@"; }
rec() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" | tee -a "$R"; }
chk() { # id want-exit got-exit detail
  [ "$2" = "$3" ] && rec "$1" pass "exit $3; $4" || rec "$1" FAIL "want exit $2, got $3; $4"; }
CIDS=$(KUBECONFIG=$PX/kubeconfig "$BIN" --demo --help >/dev/null 2>&1; echo)

# C-8
out=$(H --version 2>&1); chk C-8a 0 $? "$out"
H --help >/dev/null 2>&1; chk C-8b 0 $? "--help"
for sub in kafka trace completion; do H $sub --help >/dev/null 2>&1; chk C-8c-$sub 0 $? "$sub --help"; done

# C-1 environments (no TTY here: a valid env fails later on the missing terminal; an unknown env must fail first with exit 2 and the list)
out=$(H -e nosuchenv --config $CFG </dev/null 2>&1); code=$?
echo "$out" | grep -q "rec" && lst=lists-known || lst=NO-LIST; chk C-1a 1 $code "unknown env: $(echo "$out" | head -c 160 | tr '\n' ' ') [$lst]"
out=$(H nosuchenv --config $CFG </dev/null 2>&1); chk C-1b 1 $? "positional unknown env: $(echo "$out" | head -c 100 | tr '\n' ' ')"
out=$(HUGINN_ENV=nosuchenv H --config $CFG </dev/null 2>&1); chk C-1c 1 $? "HUGINN_ENV unknown: $(echo "$out" | head -c 100 | tr '\n' ' ')"

# C-5 no TTY
out=$(H --config $CFG -e rec </dev/null 2>&1); code=$?; esc=$(printf '%s' "$out" | grep -c $'\x1b')
chk C-5a 2 $code "stdin /dev/null: $(echo "$out" | head -c 140 | tr '\n' ' ') escapes=$esc"
out=$(H --config $CFG -e rec 2>&1 </dev/null | cat); [ "$(printf '%s' "$out" | grep -c $'\x1b')" = 0 ] && rec C-5b pass "piped: no escape sequence" || rec C-5b FAIL "piped output holds escape sequences"

# C-2 bad values
for args in "--since nonsense" "--since 0" "--from notatime" "--containers bogus" "--theme bogus"; do
  out=$(H --config $CFG -e rec --repo order-orchestrator $args </dev/null 2>&1); code=$?
  [ $code -eq 1 ] && rec "C-2 [$args]" pass "exit 1 (README: bad argument): $(echo "$out" | head -c 120 | tr '\n' ' ')" || rec "C-2 [$args]" FAIL "exit $code: $(echo "$out" | head -c 120 | tr '\n' ' ')"
done

# C-4 broken config: one error per file kind, file:line:column
B=$HOME/m25/cfg-broken; rm -rf $B
mk() { rm -rf $B; cp -r $CFG $B; }
check4() { # name, what we break
  out=$(KUBECONFIG=$PX/kubeconfig "$BIN" --config $B -e rec </dev/null 2>&1); code=$?
  if [ $code -eq 2 ] && echo "$out" | grep -qE "[a-z0-9_.-]+\.yaml:[0-9]+(:[0-9]+)?"; then rec "C-4 $1" pass "exit 2, $(echo "$out" | grep -oE "[a-z0-9_/.-]+\.yaml:[0-9]+(:[0-9]+)?" | head -1)"
  elif [ $code -eq 2 ]; then rec "C-4 $1" partial "exit 2 but no file:line in: $(echo "$out" | head -c 200 | tr '\n' ' ')"
  else rec "C-4 $1" FAIL "exit $code: $(echo "$out" | head -c 160 | tr '\n' ' ')"; fi; }
mk; printf 'version: 1\nenvironments:\n  rec: [\n' > $B/environments.yaml; check4 environments.yaml-syntax
mk; sed -i 's/^version: 1/version: 99/' $B/environments.yaml; check4 environments.yaml-version
mk; sed -i 's/^  tail_lines: 500/  tail_lines: lots/' $B/huginn.yaml; check4 huginn.yaml-type
mk; printf 'version: 1\nresolve: [labels\nlabel_keys: x\n' > $B/services.yaml; check4 services.yaml-syntax
mk; printf 'version: 1\ndecoder: bogus\n' > $B/formats/99-bad.yaml; check4 formats-unknown-decoder
mk; printf 'version: 1\nsomething_unknown: 1\n' > $B/ui.yaml; check4 ui.yaml-unknown-key
mk; printf 'version: 1\nmatch:\n  repos: [x]\nconnection: {security: bogus}\n' > $B/kafka/99-bad.yaml; check4 kafka-bad-security
rm -rf $B

# C-6 debug log: never on screen; scan for tokens / kubeconfig / record values
export HUGINN_DEBUG=1
H trace 00000000-0000-4000-8000-000000000000 --config $CFG -e rec --yes --log-level debug >/dev/null 2>$OUT/c/debug.stderr
echo "debug stderr bytes: $(wc -c < $OUT/c/debug.stderr)"
unset HUGINN_DEBUG
L=$(find ~/.cache/huginn ~/.local/state/huginn "${XDG_CACHE_HOME:-/nonexistent}" -name "*.log" -mmin -3 2>/dev/null | head -3); echo "debug log files: ${L:-none}"
for f in $L; do
  n=$(grep -ciE "ya29\.|eyJ[A-Za-z0-9_-]{20,}|Bearer [A-Za-z0-9._-]{20,}|client-key-data|BEGIN (RSA |EC )?PRIVATE|access_token" "$f"); rec "C-6 secrets in $(basename $f)" $([ "$n" = 0 ] && echo pass || echo FAIL) "$n suspicious lines of $(wc -l < $f)"; done
[ -z "$L" ] && rec C-6 "not exercised" "no debug log file found where expected"
echo "---"; cat $R | cut -c1-200 | awk -F'\t' '{print $2}' | sort | uniq -c

# C-2, reversed range, quoted
out=$(H --config $CFG -e rec --repo order-orchestrator --from "2026-12-07 10:00" --to "2026-12-07 09:00" </dev/null 2>&1); code=$?
[ $code -eq 1 ] && rec "C-2 [from after to]" pass "exit 1: $(echo "$out" | head -c 120 | tr '\n' ' ')" || rec "C-2 [from after to]" FAIL "exit $code: $(echo "$out" | head -c 120 | tr '\n' ' ')"
