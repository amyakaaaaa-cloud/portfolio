#!/usr/bin/env bash
# Server half of prod.ps1, runs as root: prod-remote.sh <image tag>
# Backup, migrations, new image, /healthz check; on failure the previous image and config come back.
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
config_from() {
    local f
    for f in compose.yaml Caddyfile backup.sh; do
        [ ! -f "$1/$f" ] || cat "$1/$f" >"$f" || return 1
    done
}

start() {
    docker compose up -d --wait || return 1
    if [ -n "$(docker compose ps -q caddy)" ]; then
        docker compose exec -T caddy caddy reload --config /etc/caddy/Caddyfile || return 1
    fi
    healthy
}

release() {
    # The backup runs next to the old database container, before a new PostgreSQL image replaces it.
    config_from "$src" \
        && { [ -n "$old" ] || docker compose up -d --wait db; } \
        && docker compose run --rm -T --no-deps backup once \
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
    config_from last-good
    docker compose up -d --wait db
else
    echo "first deploy: nothing to roll back to"
fi

if release; then
    mkdir -p last-good && cp compose.yaml Caddyfile backup.sh last-good/
    sed -i '/^SITE_TAG=/d' .env && echo "SITE_TAG=$SITE_TAG" >>.env
    echo "DEPLOY_OK $SITE_TAG"
    exit 0
fi

docker compose logs --no-color --tail 60 site db backup || true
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
