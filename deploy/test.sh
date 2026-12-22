#!/usr/bin/env bash
# Runs real deploys of a locally built image on this machine: deploy/test.sh <image>. CI only: takes ports 80 and 443.
set -Eeuo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo=ghcr.io/amyakaaaaa-cloud/portfolio
APP_DIR="$(mktemp -d)"
src="$(mktemp -d)"
export APP_DIR HEALTH_TRIES=20
trap 'cd "$APP_DIR" && docker compose logs --no-color --tail 30' ERR

cp "$here"/{compose.yaml,prod-remote.sh} "$src"
{ printf '{\n\tlocal_certs\n}\n'; cat "$here/Caddyfile"; } >"$src/Caddyfile"
echo "COMPOSE_PROFILES=caddy" >"$APP_DIR/.env" # the server without TonyOS

docker tag "$1" "$repo:good"
# Migrates, then listens where nobody looks: fails /healthz.
printf 'FROM %s\nENV ADDR=:9999\n' "$1" | docker build -q -t "$repo:deaf" -
# Fails on migrations.
printf 'FROM %s\nENTRYPOINT ["/nonexistent"]\n' "$1" | docker build -q -t "$repo:broken" -

deploy() { bash "$src/prod-remote.sh" "$1"; }
fails() { if deploy "$1"; then echo "deploy of $1 must fail" >&2; false; fi; }
running() { [ "$(docker inspect -f '{{.Config.Image}}' portfolio-site)" = "$repo:$1" ]; }
dumps() { [ "$(find "$APP_DIR/backups" -name 'pre-deploy-*.dump' | wc -l)" = "$1" ]; }
sql() { docker compose -f "$APP_DIR/compose.yaml" exec -T db psql -U site -d site -tAc "$1"; }
# <url> <expected status and redirect target>
answers() {
    local got
    got="$(curl -ks --retry 10 --retry-all-errors --retry-delay 1 -o /dev/null -w '%{http_code} %{redirect_url}' \
        --resolve '*:80:127.0.0.1' --resolve '*:443:127.0.0.1' "$1")"
    [ "$got" = "$2" ] || { echo "$1: got '$got', want '$2'" >&2; false; }
}

echo "== first deploy"
deploy good
running good
answers https://amiryusupov.uz/healthz "200 "
answers "http://amiryusupov.uz/ru/?a=1" "301 https://amiryusupov.uz/ru/?a=1"
answers http://www.amiryusupov.uz/ru/ "301 https://amiryusupov.uz/ru/"
answers https://www.amiryusupov.uz/ru/ "301 https://amiryusupov.uz/ru/"
# Only Caddy may publish ports.
if docker ps --format '{{.Names}} {{.Ports}}' | grep -v caddy | grep '^portfolio.*->'; then false; fi
# Uploads over 1 MB need a writable /tmp.
[ "$(docker run --rm -v portfolio_tmp:/t postgres:19.0-alpine stat -c %a /t)" = 1777 ]

echo "== failed check brings the previous image and config back, after a dump"
sql "CREATE TABLE marker AS SELECT 1 AS x" >/dev/null
echo "# new config" >>"$src/compose.yaml"
fails deaf
running good
answers https://amiryusupov.uz/healthz "200 "
grep -q '^SITE_TAG=good$' "$APP_DIR/.env"
if grep -q "new config" "$APP_DIR/compose.yaml"; then false; fi
dumps 1

echo "== failed migration does not restart the site"
started="$(docker inspect -f '{{.State.StartedAt}}' portfolio-site)"
sleep 1 # dump names have one-second resolution
fails broken
running good
[ "$(docker inspect -f '{{.State.StartedAt}}' portfolio-site)" = "$started" ]
dumps 2

echo "== recovery from a dump, as in README.md"
sql "DROP TABLE marker" >/dev/null
cd "$APP_DIR"
dump="$(find backups -name '*.dump' | sort | tail -1)"
docker compose stop site
docker compose exec -T db dropdb -U site --force site
docker compose exec -T db createdb -U site site
docker compose exec -T db pg_restore -U site -d site --exit-on-error <"$dump"
docker compose up -d
[ "$(sql "SELECT x FROM marker")" = 1 ]
answers https://amiryusupov.uz/healthz "200 "
echo "deploy test: ok"
