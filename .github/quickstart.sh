#!/usr/bin/env bash
# Follows the README and docs/configuration.md with the given image: the compose
# file starts as written, a backup can be taken and restored, and a folder that
# belongs to root is refused with an error that says what to do. Last, a server
# of an old version is updated.
# Usage: .github/quickstart.sh IMAGE   (needs Docker with compose, curl)
set -euo pipefail
image=$1
root=$(cd "$(dirname "$0")/.." && pwd)
fail() { echo "FAIL: $*" >&2; docker compose logs --tail 50 >&2 || true; exit 1; }
up() {
  docker compose up -d
  for _ in $(seq 30); do
    if [ "$(curl -sf --max-time 5 http://localhost:8000/healthz)" = ok ]; then return; fi
    sleep 1
  done
  fail "ikki did not start"
}
user() { docker compose exec -T ikki /ikki user create -name "$1" -password quickstart-test; }

for readme in README.md README.ja.md; do
  echo "== $readme"
  dir=$(mktemp -d)
  cd "$dir"
  # The first yaml block of the README is the compose file.
  awk '/^```yaml$/{on=1;next} /^```$/{if(on)exit} on' "$root/$readme" >compose.yml
  grep -q 'image: ghcr.io/ruruthegeek/ikki:' compose.yml || fail "no compose file in $readme"
  sed -i "s#image: ghcr.io/ruruthegeek/ikki:.*#image: $image#" compose.yml
  up
  user before
  out=$(docker compose exec -T ikki /ikki-plugin </dev/null 2>&1 || true)
  grep -q server.js <<<"$out" || fail "the program for plugins does not start"
  docker compose exec -T ikki /ikki backup /data/backup.db
  docker compose cp ikki:/data/backup.db .
  user after

  # Restore, with the commands of docs/configuration.md.
  awk '/^### Restoring a backup$/{s=1} s&&/^```sh$/{on=1;next} /^```$/{if(on)exit} on' \
    "$root/docs/configuration.md" >restore.sh
  grep -q backup.db restore.sh || fail "no restore commands"
  bash -e restore.sh
  up
  if user before; then fail "the restored database lost a user"; fi
  user after || fail "the restored database is not the backup, or cannot be written to"
  docker compose down -v
done

echo "== a folder that belongs to root"
sed -i 's#data:/data#./data:/data#' compose.yml
docker compose up -d
sleep 5
docker compose logs | grep -q 'not writable by user 65532' || fail "no helpful error"
docker compose down -v
sudo chown 65532:65532 data
up
docker compose down -v

echo "== an update from 0.1.2"
sed -i 's#\./data:/data#data:/data#' compose.yml
docker compose run --rm ikki version # makes the volume; 0.1.2 could not
sed -i "s#image: .*#image: ghcr.io/ruruthegeek/ikki:0.1.2#" compose.yml
up
user before
sed -i "s#image: .*#image: $image#" compose.yml
up
if user before; then fail "the update lost a user"; fi
docker compose cp ikki:/data/ikki-before-0002.db . || fail "no copy was made before the update"
docker compose exec -T ikki /ikki user reset-password -name before -password quickstart-new || fail "no password reset"
docker compose down -v
echo OK
