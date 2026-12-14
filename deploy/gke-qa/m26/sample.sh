#!/usr/bin/env bash
# M26 QA: samples the huginn process every INTERVAL seconds into a TSV: time, rss_kb, %cpu (since last sample),
# threads, open fds, goroutines are not visible from outside: threads and fds are the leak signals (M25 N-4).
#   sample.sh OUT.tsv [INTERVAL] [SECONDS]
OUT=$1; IV=${2:-5}; DUR=${3:-600}
printf "t\trss_kb\tcpu_pct\tthreads\tfds\n" > "$OUT"
end=$(( $(date +%s) + DUR ))
while [ "$(date +%s)" -lt "$end" ]; do
  pid=$(pgrep -f "$HOME/m26/huginn" | head -1)
  if [ -n "$pid" ] && [ -r /proc/$pid/stat ]; then
    printf "%s\t%s\t%s\t%s\t%s\n" "$(date +%s)" "$(awk '/VmRSS/{print $2}' /proc/$pid/status)" \
      "$(ps -o pcpu= -p $pid | tr -d ' ')" "$(awk '/Threads/{print $2}' /proc/$pid/status)" "$(ls /proc/$pid/fd 2>/dev/null | wc -l)" >> "$OUT"
  fi
  sleep "$IV"
done
