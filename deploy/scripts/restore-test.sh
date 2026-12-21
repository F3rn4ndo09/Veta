#!/usr/bin/env bash
# restore-test.sh [--target "YYYY-MM-DD HH:MM:SS+00"] [--target-timeline current|N]
#
# Restores the latest pgBackRest backup (or the point in time given with
# --target) into a throwaway PostgreSQL container and checks that users and
# audit_log have rows. --target-timeline is passed to pgBackRest: after an
# in-place point-in-time restore of production (which archives a new
# timeline), use "current" to rehearse a later target on the timeline of the
# backup instead of following the newest timeline. It first checks that the
# Docker volume filesystem has room for the restore. Prints RESTORE OK on success; exits non-zero on any
# failure. The container and its scratch volume are always removed.
#
# Production is never touched: the backup repository is mounted read-only,
# the production data volume is not mounted at all, the container has no
# network, and the restored cluster runs with archive_mode=off.
set -euo pipefail

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

usage() {
	echo "usage: $(basename "$0") [--target \"YYYY-MM-DD HH:MM:SS+00\"] [--target-timeline current|N]" >&2
	exit 2
}

target=""
timeline=""
while [ "$#" -gt 0 ]; do
	case "$1" in
	--target)
		[ "$#" -ge 2 ] && [ -n "$2" ] || usage
		target=$2
		shift 2
		;;
	--target-timeline)
		[ "$#" -ge 2 ] && [[ "$2" =~ ^(current|latest|[0-9]+)$ ]] || usage
		timeline=$2
		shift 2
		;;
	*) usage ;;
	esac
done

preflight

# The db container (running or stopped) tells us the image and the
# repository volume of this compose project.
db_id=$(compose ps -a -q db)
[ -n "$db_id" ] || die "no db container in this compose project"
image=$(docker inspect -f '{{.Config.Image}}' "$db_id")
repo_volume=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/pgbackrest"}}{{.Name}}{{end}}{{end}}' "$db_id")
[ -n "$repo_volume" ] || die "the db container has no volume at /var/lib/pgbackrest"

name="veta-restore-test-$$-$RANDOM"
scratch="$name-data"
pgdata=/var/lib/postgresql/data

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm -f "$scratch" >/dev/null 2>&1 || true
}
trap cleanup EXIT

log "restoring from volume $repo_volume (read-only) with image $image"
docker volume create --label veta.restore-test=1 "$scratch" >/dev/null
docker run -d --name "$name" --network none \
	-v "$repo_volume:/var/lib/pgbackrest:ro" \
	-v "$scratch:$pgdata" \
	--entrypoint sleep "$image" infinity >/dev/null

# Room for the restore: the scratch volume lives on Docker's filesystem.
size=$(docker exec "$name" pgbackrest --stanza="$STANZA" info --output=json | last_backup .info.size)
[ -n "$size" ] || die "the repository has no backup to restore"
root_dir=$(docker info -f '{{.DockerRootDir}}')
avail=$(df --output=avail -B1 "$root_dir" | tail -n 1 | tr -d ' ')
need=$((size + size / 5 + 1073741824)) # database size + 20 % (WAL replay) + 1 GiB
log "database size $((size / 1048576)) MiB, free on $root_dir $((avail / 1048576)) MiB"
[ "$avail" -ge "$need" ] || die "not enough free space on $root_dir: need $((need / 1048576)) MiB"

restore_args=(--stanza="$STANZA" restore --archive-mode=off)
if [ -n "$target" ]; then
	restore_args+=(--type=time "--target=$target" --target-action=promote)
fi
if [ -n "$timeline" ]; then
	restore_args+=("--target-timeline=$timeline")
fi
docker exec "$name" pgbackrest "${restore_args[@]}"

log "starting the restored cluster (recovery)"
if ! docker exec "$name" pg_ctl -D "$pgdata" -l /tmp/restore.log -w -t 600 \
	-o "-c config_file=/etc/veta-postgres/postgresql.conf -c archive_mode=off -c listen_addresses=''" start; then
	docker exec "$name" cat /tmp/restore.log >&2 || true
	die "the restored cluster did not start"
fi

psql_veta() {
	docker exec "$name" psql -X -v ON_ERROR_STOP=1 -U postgres -d veta -Atc "$1"
}

deadline=$((SECONDS + 600))
until [ "$(psql_veta 'SELECT pg_is_in_recovery()')" = f ]; do
	if [ "$SECONDS" -ge "$deadline" ]; then
		docker exec "$name" cat /tmp/restore.log >&2 || true
		die "recovery did not finish in 600s"
	fi
	sleep 2
done

users=$(psql_veta 'SELECT count(*) FROM users')
audit=$(psql_veta 'SELECT count(*) FROM audit_log')
log "restored: users=$users audit_log=$audit"
[ "$users" -gt 0 ] || die "users is empty in the restored database"
[ "$audit" -gt 0 ] || die "audit_log is empty in the restored database"
echo "RESTORE OK"
