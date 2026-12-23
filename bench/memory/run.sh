#!/usr/bin/env bash
# Memory of ikki, Ryot and Yamtrack, each with every container it needs, a while
# after starting and opening the first page. Prints docker stats' figure (memory
# without file cache) per container and the median of the totals.
# Usage: bench/memory/run.sh [rounds]   (needs Docker with compose, curl, awk)
set -euo pipefail
cd "$(dirname "$0")"
rounds=${1:-3}
declare -A totals
for round in $(seq "$rounds"); do
  for app in ikki ryot yamtrack; do
    dc() { docker compose -p "bench-$app" -f "$app.yml" "$@"; }
    dc up -d --quiet-pull >/dev/null
    ok=
    for _ in $(seq 120); do
      if curl -sfL -o /dev/null --max-time 5 http://localhost:8000/; then ok=1; break; fi
      sleep 2
    done
    [ -n "$ok" ] || { dc logs --tail 50; echo "$app did not start" >&2; exit 1; }
    for _ in 1 2 3 4 5; do curl -sfL -o /dev/null --max-time 20 http://localhost:8000/; done
    sleep 120 # let start-up work finish
    stats=$(docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' $(dc ps -q))
    total=$(echo "$stats" | awk '{v=$2; u=v; gsub(/[0-9.]/,"",u); n=v+0; if(u=="KiB")n/=1024; if(u=="GiB")n*=1024; s+=n} END{printf "%.0f", s}')
    echo "round $round $app: $total MiB"
    echo "$stats" | sed 's/^/    /'
    totals[$app]+="$total "
    dc down -v >/dev/null 2>&1
  done
done
echo
for app in ikki ryot yamtrack; do
  echo "median $app $(tr ' ' '\n' <<<"${totals[$app]}" | grep . | sort -n | awk '{a[NR]=$1} END{print a[int((NR+1)/2)]}') MiB"
done
