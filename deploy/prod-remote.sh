#!/usr/bin/env bash
# Server half of prod.ps1, runs as root: prod-remote.sh <image tag>
# Dump, migrations, new image, /healthz check; on failure the previous image and config come back.
set -Eeuo pipefail

export SITE_TAG="${1:?usage: prod-remote.sh <image tag>}" # wins over .env, which keeps the last good tag
src="$(cd "$(dirname "$0")" && pwd)"
app="${APP_DIR:-/opt/portfolio}"
image="ghcr.io/amyakaaaaa-cloud/portfolio:$SITE_TAG"
mkdir -p "$app" && cd "$app"
exec 9>.lock
flock -n 9 || { echo "another deploy is running" >&2; exit 1; }
# A lost SSH connection must not stop the deploy before its rollback.
trap '' HUP INT PIPE
exec > >(tee -p deploy.log) 2>&1

healthy() {
    local ip
    for _ in $(seq "${HEALTH_TRIES:-60}"); do
        ip="$(docker inspect -f '{{(index .NetworkSettings.Networks "portfolio_web").IPAddress}}' portfolio-site)" \
            && curl -fsS -m 3 "http://$ip:8080/healthz" >/dev/null 2>&1 && return 0
        sleep 1
    done
    echo "/healthz does not answer 200" >&2
    return 1
}

# Written in place: a new inode would stay invisible to the running Caddy.
config_from() { cat "$1/compose.yaml" >compose.yaml && cat "$1/Caddyfile" >Caddyfile; }

start() {
    docker compose up -d --wait || return 1
    if [ -n "$(docker compose ps -q caddy)" ]; then
        docker compose exec -T caddy caddy reload --config /etc/caddy/Caddyfile || return 1
    fi
    healthy
}

release() {
    config_from "$src" \
        && docker compose up -d --wait db \
        && docker compose run --rm -T site migrate \
        && start
}

docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image"
docker network inspect portfolio_web >/dev/null 2>&1 || docker network create portfolio_web >/dev/null

touch .env && chmod 600 .env
grep -q '^POSTGRES_PASSWORD=' .env \
    || echo "POSTGRES_PASSWORD=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')" >>.env
old="$(sed -n 's/^SITE_TAG=//p' .env)"

if [ -n "$old" ]; then
    config_from last-good # the dump comes before a new PostgreSQL image too
    docker compose up -d --wait db
    install -d -m 700 backups
    dump="backups/pre-deploy-$(date -u +%Y%m%d-%H%M%S).dump"
    (umask 077 && docker compose exec -T db pg_dump -U site -Fc site >"$dump.tmp")
    mv "$dump.tmp" "$dump"
    echo "dump: $app/$dump"
else
    echo "first deploy: nothing to roll back to"
fi

if release; then
    mkdir -p last-good && cp compose.yaml Caddyfile last-good/
    sed -i '/^SITE_TAG=/d' .env && echo "SITE_TAG=$SITE_TAG" >>.env
    echo "DEPLOY_OK $SITE_TAG"
    exit 0
fi

docker compose logs --no-color --tail 60 site db || true
if [ -z "$old" ]; then
    echo "DEPLOY_FAILED $SITE_TAG, there is no previous image" >&2
    exit 1
fi
bad="$SITE_TAG"
unset SITE_TAG
if config_from last-good && start; then
    echo "DEPLOY_FAILED $bad, previous image is back: $old" >&2
else
    echo "DEPLOY_FAILED $bad, ROLLBACK FAILED TOO: the site may be down, previous image $old" >&2
fi
exit 1
