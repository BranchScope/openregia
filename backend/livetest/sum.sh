#!/usr/bin/env bash
# What the parts of a round say, put together:  ./sum.sh FOLDER PARTS   (in the folder, one for each part with its .results)
# On GitHub the failures also become notes that everybody can read, without opening the logs.
cd "$1" || exit 1
bad=0; cat part-*/done 2>/dev/null | sort -k1,1V > all.txt
for i in $(seq 1 "$2"); do [ -s "part-$i/done" ] || { bad=1; echo "::error title=part $i::it did not run: see its log"; }; done
note() { tr -d '\r' | sed 's/%/%25/g' | sed ':a;N;$!ba;s/\n/%0A/g'; } # several lines in one note
for f in part-*/out.txt; do
  n=$(sed -n '/^######## \|^data races\|^copy .*did not start/,$p' "$f" | grep -v '^THERE ARE\|^ALL GOOD\|tests, .* checks' | cut -c1-500 | head -60)
  [ -z "$n" ] || { bad=1; echo "::error title=${f%%/*}::$(echo "$n" | note)"; }
done
n=$(cat part-*/out.txt | grep -A3 'passed when tried again\|passed alone' | cut -c1-300 | head -40); [ -z "$n" ] || echo "::warning title=passed the second time::$(echo "$n" | note)"
echo "::notice title=round::$(awk '{n++; ok+=$2; bad+=$3; s+=$4} END {printf "%d tests, %d checks, %d failed at least once, %d minutes one after the other", n, ok, bad, s/60}' all.txt)%0A$(awk '{print $1, $4}' all.txt | tr '\n' ',')"
exit $bad
