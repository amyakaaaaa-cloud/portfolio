#!/usr/bin/env bash
# Runs real deploys of a locally built image on this machine: deploy/test.sh <image>. CI only: takes ports 80 and 443.
set -Eeuo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo=ghcr.io/amyakaaaaa-cloud/portfolio
APP_DIR="$(mktemp -d)"
src="$(mktemp -d)"
export APP_DIR HEALTH_TRIES=20
trap 'cd "$APP_DIR" && docker compose logs --no-color --tail 30' ERR

cp "$here"/{compose.yaml,prod-remote.sh,backup.sh} "$src"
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
dumps() { [ "$(find "$APP_DIR/backups" -maxdepth 1 -name 'site-*.dump' | wc -l)" = "$1" ]; }
# The dumps are readable only for root.
backup() { docker compose -f "$APP_DIR/compose.yaml" exec -T backup sh /backup.sh "$1"; }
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
[ "$(docker run --rm -v portfolio_tmp:/t alpine stat -c %a /t)" = 1777 ]

dumps 1

echo "== backup: new pictures, 30 days, restore into a temporary database, stale one fails /healthz"
docker run --rm -v portfolio_images:/images alpine sh -c 'echo picture >/images/a.jpg'
sudo touch -d '32 days ago' "$APP_DIR/backups/site-20200101-000000.dump"
sudo touch -d '29 days ago' "$APP_DIR/backups/site-20200102-000000.dump"
sleep 1 # dump names have one-second resolution
backup once
[ "$(sudo cat "$APP_DIR/backups/images/a.jpg")" = picture ]
[ ! -e "$APP_DIR/backups/site-20200101-000000.dump" ]
[ -e "$APP_DIR/backups/site-20200102-000000.dump" ]
sudo rm "$APP_DIR/backups/site-20200102-000000.dump"
backup restore-check
[ -z "$(sql "SELECT 1 FROM pg_database WHERE datname = 'restore_check'")" ]
docker compose -f "$APP_DIR/compose.yaml" exec -T backup touch -d '2020-01-01 00:00' /status/ok
[ "$(curl -ks -o /dev/null -w '%{http_code}' --resolve '*:443:127.0.0.1' https://amiryusupov.uz/healthz)" = 503 ]

echo "== failed check brings the previous image and config back, after a dump"
sql "CREATE TABLE marker AS SELECT 1 AS x" >/dev/null
echo "# new config" >>"$src/compose.yaml"
fails deaf
running good
answers https://amiryusupov.uz/healthz "200 "
grep -q '^SITE_TAG=good$' "$APP_DIR/.env"
if grep -q "new config" "$APP_DIR/compose.yaml"; then false; fi
dumps 3

echo "== failed migration does not restart the site"
started="$(docker inspect -f '{{.State.StartedAt}}' portfolio-site)"
sleep 1 # dump names have one-second resolution
fails broken
running good
[ "$(docker inspect -f '{{.State.StartedAt}}' portfolio-site)" = "$started" ]
dumps 4

echo "== recovery from a dump, as in README.md"
sql "DROP TABLE marker" >/dev/null
cd "$APP_DIR"
dump="$(find backups -maxdepth 1 -name 'site-*.dump' | sort | tail -1)"
docker compose stop site
docker compose exec -T db dropdb -U site --force site
docker compose exec -T db createdb -U site site
sudo cat "$dump" | docker compose exec -T db pg_restore -U site -d site --exit-on-error
docker compose up -d
[ "$(sql "SELECT x FROM marker")" = 1 ]
answers https://amiryusupov.uz/healthz "200 "
echo "deploy test: ok"
