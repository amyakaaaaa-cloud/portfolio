#!/bin/sh
# Runs in the backup container: loop (daily) | once | restore-check
set -eu
umask 027

# Umami's database is picked up by itself.
databases() {
    psql -d postgres -AtXc "SELECT datname FROM pg_database WHERE NOT datistemplate AND datname NOT IN ('postgres', 'restore_check')"
}

once() {
    stamp="$(date -u +%Y%m%d-%H%M%S)"
    list="$(databases)"
    [ -n "$list" ]
    for db in $list; do
        file="/backups/$db-$stamp.dump"
        pg_dump -Fc -d "$db" -f "$file.tmp"
        pg_restore -f /dev/null "$file.tmp" # reads the whole dump back
        mv "$file.tmp" "$file"
        echo "backup: $file"
    done
    mkdir -p /backups/images
    for file in /images/*.jpg /images/*.png; do # named by content, so a copied one never changes
        copy="/backups/images/${file##*/}"
        if [ -e "$file" ] && [ ! -e "$copy" ]; then
            cp "$file" "$copy.tmp"
            mv "$copy.tmp" "$copy"
        fi
    done
    find /backups -maxdepth 1 -name '*.dump' -mtime +30 -delete
    find /backups -name '*.tmp' -mtime +0 -delete
    touch /status/ok # /healthz looks at its age
}

restore_check() {
    list="$(databases)"
    for db in $list; do
        file="$(ls /backups/"$db"-*.dump | tail -n 1)"
        dropdb --if-exists --force restore_check
        createdb restore_check
        pg_restore -d restore_check --no-owner --exit-on-error "$file"
        tables="$(psql -d restore_check -AtXc "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'")"
        dropdb restore_check
        [ "$tables" -gt 0 ] || { echo "RESTORE_FAILED $file: no tables" >&2; exit 1; }
        echo "RESTORE_OK $file: $tables tables"
    done
}

case "${1:-}" in
    loop)
        # A deploy or a restart makes no extra backup, a failed one is retried in 10 minutes.
        while :; do
            [ -n "$(find /status/ok -mmin -1440 2>/dev/null)" ] || sh "$0" once || echo "BACKUP_FAILED" >&2
            sleep 600
        done
        ;;
    once) once ;;
    restore-check) restore_check ;;
    *) echo "usage: backup.sh loop|once|restore-check" >&2; exit 2 ;;
esac
