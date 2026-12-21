#!/usr/bin/env bash
# upgrade.sh [--pull | --local] <version>
#
# Upgrades Veta from the VETA_VERSION in .env to <version>:
#   1. checks that the current image (the rollback target) is present locally;
#   2. builds the new image from the checked-out source, tagged <version>
#      (run `git checkout <version>` first), or with --pull pulls
#      $VETA_IMAGE:<version> from the registry, or with --local uses that
#      image as already present (e.g. after `docker load`);
#   3. full pgBackRest backup (its label is printed);
#   4. writes <version> to .env, runs the migrations, restarts and checks
#      health.
# Any failure or interruption after step 4 starts puts the previous version
# (saved in deploy/.previous-version) back into .env, restarts it and exits
# non-zero. Before that, nothing has changed and .env is untouched.
#
# Migrations are not rolled back with "down": if the new version migrated the
# schema and the data must go back, restore the pre-upgrade backup with
# pgBackRest (the label is printed; see docs/ops/despliegue-proxmox.md).
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=deploy/scripts/lib.sh
. "$SCRIPT_DIR/lib.sh"

usage() {
	echo "usage: $(basename "$0") [--pull | --local] <version>" >&2
	exit 2
}

source=build
case "${1:-}" in
--pull | --local)
	source=${1#--}
	shift
	;;
esac
[ "$#" -eq 1 ] || usage
new=$1
[[ "$new" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ ]] || die "invalid version tag: $new"

preflight
repo=$(env_value VETA_IMAGE)
repo=${repo:-ghcr.io/f3rn4ndo09/veta} # same default as docker-compose.yml
current=$(env_value VETA_VERSION)
[ -n "$current" ] || die "VETA_VERSION is not set in $ENV_FILE"
[ "$current" != "$new" ] || die "already on $new"
docker image inspect "$repo:$current" >/dev/null 2>&1 ||
	die "rollback image $repo:$current is not present locally: build or pull it before upgrading"
[ -n "$(compose ps -q --status running db)" ] || die "the db service is not running"

# The new tag only for these commands: the shell environment overrides the
# env file in compose interpolation, and .env still names the old version.
if [ "$source" = pull ]; then
	log "pulling $repo:$new"
	VETA_VERSION=$new compose pull veta
elif [ "$source" = build ]; then
	log "building $repo:$new from $(cd "$DEPLOY_DIR/.." && git describe --tags --always --dirty 2>/dev/null || echo 'the working tree')"
	VETA_VERSION=$new compose build veta
fi
docker image inspect "$repo:$new" >/dev/null 2>&1 || die "image $repo:$new is not present locally"

log "pre-upgrade full backup"
VETA_BACKUP_SOURCE=upgrade "$SCRIPT_DIR/backup.sh" full
label=$(pgbr_info_json | last_backup .label full)
[ -n "$label" ] || die "could not read the label of the pre-upgrade backup"

set_version() {
	local tmp
	tmp=$(mktemp "$ENV_FILE.XXXXXX")
	# Keep the env file's permissions (600) on the rewritten copy.
	chmod --reference="$ENV_FILE" "$tmp"
	sed "s/^VETA_VERSION=.*/VETA_VERSION=$1/" "$ENV_FILE" >"$tmp"
	mv "$tmp" "$ENV_FILE"
}

phase=prepared
migrated=0
finish() {
	local rc=$?
	set +e
	trap - EXIT INT TERM
	[ "$phase" = changed ] || exit "$rc"
	local previous
	previous=$(cat "$STATE_DIR/.previous-version")
	log "upgrade to $new FAILED or was interrupted: rolling back to $previous"
	set_version "$previous"
	if compose up -d && wait_healthy veta 180; then
		log "Veta $previous is running again"
	else
		log "Veta $previous did not come back healthy either: check 'docker compose logs veta'"
	fi
	if [ "$migrated" -eq 1 ]; then
		cat >&2 <<MSG
The migrations of $new may already have been applied. If $previous does not
work against the migrated schema, restore the pre-upgrade backup $label:
  docs/ops/despliegue-proxmox.md, section 11.2
  (pgbackrest --stanza=$STANZA --delta --set=$label --type=immediate --target-action=promote restore)
MSG
	fi
	exit 1
}
trap finish EXIT
trap 'exit 130' INT TERM

printf '%s\n' "$current" >"$STATE_DIR/.previous-version"
phase=changed
set_version "$new"
log "upgrading Veta $current -> $new (pre-upgrade backup $label; previous version in .previous-version)"

log "veta migrate up"
migrated=1
compose run --rm migrate
log "docker compose up -d"
compose up -d
wait_healthy veta 180
wait_healthy caddy 60
compose exec -T veta /usr/local/bin/veta healthcheck
phase=succeeded
log "Veta $new is up and healthy (pre-upgrade backup: $label)"
