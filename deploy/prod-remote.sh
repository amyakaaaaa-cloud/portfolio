#!/usr/bin/env bash
# Server half of prod.ps1, runs as root: prod-remote.sh <image tag>
# Backup, migrations, new image, /healthz check; on failure the previous image and config come back.
set -Eeuo pipefail

export SITE_TAG="${1:?usage: prod-remote.sh <image tag>}" # wins over .env, which keeps the last good tag
src="$(cd "$(dirname "$0")" && pwd)"
app="${APP_DIR:-/opt/portfolio}"
image="ghcr.io/amyakaaaaa-cloud/portfolio:$SITE_TAG"
umami_website=6f0c1b52-3f0e-4c57-9a7d-2b8e41d5c960 # the same as umamiWebsite in site.go
mkdir -p "$app" && cd "$app"
exec 9>.lock
flock -n 9 || { echo "another deploy is running" >&2; exit 1; }
# A lost SSH connection must not stop the deploy before its rollback.
trap '' HUP INT PIPE
exec > >(tee -p deploy.log) 2>&1

ip_of() { docker inspect -f '{{(index .NetworkSettings.Networks "portfolio_web").IPAddress}}' "$1"; }

healthy() {
    local ip
    for _ in $(seq "${HEALTH_TRIES:-60}"); do
        ip="$(ip_of portfolio-site)" \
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

secret() { sed -n "s/^$1=//p" .env; }

# Umami's own role and database; the role cannot open the database of the site.
umami_db() {
    docker compose exec -T db psql -qU site -d postgres -v ON_ERROR_STOP=1 <<SQL
SELECT 'CREATE ROLE umami' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'umami') \gexec
ALTER ROLE umami LOGIN PASSWORD '$(secret UMAMI_DB_PASSWORD)';
SELECT 'CREATE DATABASE umami OWNER umami' WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'umami') \gexec
REVOKE CONNECT, TEMPORARY ON DATABASE site FROM PUBLIC;
SQL
}

# umami_api <path> <token or empty>, JSON body on stdin
umami_api() {
    curl -fsS -m 20 -H 'Content-Type: application/json' ${2:+-H "Authorization: Bearer $2"} -d @- \
        "http://$(ip_of portfolio-umami):3000/api/$1"
}
umami_login() { umami_api auth/login "" <<<"{\"username\":\"admin\",\"password\":\"$1\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p'; }

# Replaces the well-known first password and adds the website the pages of the site report to.
# Safe to repeat: a password or a website changed later in Umami stays.
umami_setup() {
    local token password found
    password="$(secret UMAMI_ADMIN_PASSWORD)"
    if token="$(umami_login umami 2>/dev/null)"; then
        umami_api me/password "$token" <<<"{\"currentPassword\":\"umami\",\"newPassword\":\"$password\"}" >/dev/null || return 1
    fi
    found="$(docker compose exec -T db psql -U site -d umami -tAc "SELECT 1 FROM website WHERE website_id = '$umami_website'")" || return 1
    [ -z "$found" ] || return 0
    token="$(umami_login "$password")" || {
        echo "cannot log in to Umami to add the website: UMAMI_ADMIN_PASSWORD in .env must be its current password" >&2
        return 1 # going on could leave the first password in place
    }
    umami_api websites "$token" <<<"{\"id\":\"$umami_website\",\"name\":\"amiryusupov.uz\",\"domain\":\"amiryusupov.uz\"}" >/dev/null
}

start() {
    # Orphans: after a rollback to a compose.yaml without Umami its container must not stay.
    docker compose up -d --wait --remove-orphans || return 1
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
        && umami_db \
        && docker compose up -d --wait umami \
        && umami_setup \
        && start
}

docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image"
docker network inspect portfolio_web >/dev/null 2>&1 || docker network create portfolio_web >/dev/null

touch .env && chmod 600 .env
for name in POSTGRES_PASSWORD UMAMI_DB_PASSWORD UMAMI_APP_SECRET UMAMI_ADMIN_PASSWORD; do
    grep -q "^$name=" .env || echo "$name=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')" >>.env
done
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

docker compose logs --no-color --tail 60 site db backup umami || true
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
