#!/usr/bin/env bash
# M25 N-20 / N-21 / N-25: the correlation search against the volume fixture (40 containers, 30 of them 4.8 MB).
# `huginn trace` (the same engine as the TUI) at max_parallel 4, 16 and 32, 3 runs each, with the plain binary.
# Per run: wall time, lines of the answer, peak RSS (/usr/bin/time), pods/log requests and bytes, the highest number of
# open pods/log streams (proxy streams.tsv), and the API server's /readyz latency sampled every second beside it.
#   n20.sh ID EXPECTED_LINES
cd "$(dirname "$0")"; . ./p3-lib.sh
ID=$1; WANT=$2; BIN=${BIN:-/tmp/m25/huginn-plain}; R=$OUT/n20; mkdir -p $R; : > $R/runs.tsv
printf 'max_parallel\trun\twall_s\tlines\twant\tpeak_rss_kb\tpods_log\tmb_received\tmax_open\treadyz_ms_p50\treadyz_ms_max\n' > $R/runs.tsv
for P in 4 16 32; do
  rm -rf ~/m25/cfg-n20; cp -r $CFG ~/m25/cfg-n20; sed -i "s/max_parallel: .*/max_parallel: $P/" ~/m25/cfg-n20/huginn.yaml
  for run in 1 2 3; do
    : > $R/lat.txt; ( while :; do s=$(date +%s%3N); KUBECONFIG=$PX/kubeconfig kubectl --context=gke_huginn-kube-tui_us-east1_huginn-qa get --raw '/readyz' >/dev/null 2>&1; echo $(( $(date +%s%3N) - s )) >> $R/lat.txt; sleep 1; done ) &
    LP=$!
    pmark; t0=$(date +%s%3N)
    KUBECONFIG=$PX/kubeconfig /usr/bin/time -f '%M' -o $R/rss.txt "$BIN" trace "$ID" -e rec --yes --since 6h --config ~/m25/cfg-n20 > $R/out.txt 2> $R/err.txt
    t1=$(date +%s%3N); kill $LP 2>/dev/null; wait $LP 2>/dev/null
    lines=$(wc -l < $R/out.txt); rss=$(tail -1 $R/rss.txt)
    logs=$(plog); bytes=$(tail -n +$((PMARK + 1)) $PX/requests.tsv | awk -F'\t' '$3=="log"{b+=$6} END{printf "%.1f", b/1048576}')
    mo=$(awk -F'\t' -v a=$t0 -v b=$t1 '$1>=a && $1<=b+1000 {if ($2>m) m=$2} END{print m+0}' $PX/streams.tsv)
    p50=$(sort -n $R/lat.txt | awk '{a[NR]=$1} END{print a[int((NR+1)/2)]}'); mx=$(sort -n $R/lat.txt | tail -1)
    printf '%s\t%s\t%.1f\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' $P $run $(echo "($t1-$t0)/1000" | bc -l) $lines $WANT $rss $logs $bytes $mo $p50 $mx | tee -a $R/runs.tsv
    sleep 5
  done
done
