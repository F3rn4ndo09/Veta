#!/usr/bin/env bash
# upgrade.sh [--no-pull] <version>
#
# Upgrades the Veta image to <version>: full backup first, then pull, run the
# migrations, restart and health check. On failure it puts the previous image
# back (saved in deploy/.previous-version) and exits non-zero.
#
# Migrations are not rolled back with "down": if the new version migrated the
# schema and the data must go back, restore the pre-upgrade backup with
# pgBackRest (printed on failure; see docs/ops/despliegue-proxmox.md).
#
# --no-pull: use an image already present locally (built on the VM with
# `docker compose build`) instead of pulling it from the registry.
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=deploy/scripts/lib.sh
. "$SCRIPT_DIR/lib.sh"

usage() {
	echo "usage: $(basename "$0") [--no-pull] <version>" >&2
	exit 2
}

pull=1
if [ "${1:-}" = --no-pull ]; then
	pull=0
	shift
fi
[ "$#" -eq 1 ] || usage
new=$1
[[ "$new" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ ]] || die "invalid version tag: $new"

preflight
if [ "$pull" -eq 0 ]; then
	image="$(env_value VETA_IMAGE):$new"
	[ "$image" != ":$new" ] || image="ghcr.io/f3rn4ndo09/veta:$new"
	docker image inspect "$image" >/dev/null 2>&1 || die "--no-pull: image $image is not present locally"
fi
current=$(env_value VETA_VERSION)
[ -n "$current" ] || die "VETA_VERSION is not set in $ENV_FILE"
[ "$current" != "$new" ] || die "already on $new"

set_version() {
	local tmp
	tmp=$(mktemp "$ENV_FILE.XXXXXX")
	# Keep the env file's permissions (600) on the rewritten copy.
	chmod --reference="$ENV_FILE" "$tmp"
	sed "s/^VETA_VERSION=.*/VETA_VERSION=$1/" "$ENV_FILE" >"$tmp"
	mv "$tmp" "$ENV_FILE"
}

printf '%s\n' "$current" >"$DEPLOY_DIR/.previous-version"
log "upgrading Veta $current -> $new (previous version saved in .previous-version)"

log "pre-upgrade full backup"
"$SCRIPT_DIR/backup.sh" full
label=$(compose exec -T db pgbackrest --stanza="$STANZA" info | grep -o '[0-9]\{8\}-[0-9]\{6\}F' | tail -n 1 || true)

migrated=0
rollback() {
	log "upgrade to $new FAILED: rolling back to $current"
	set_version "$current"
	if compose up -d && wait_healthy veta 180; then
		log "Veta $current is running again"
	else
		log "Veta $current did not come back healthy either: check 'docker compose logs veta'"
	fi
	[ "$migrated" -eq 1 ] || exit 1
	cat >&2 <<MSG
The migrations of $new may already have been applied. If $current does not
work against the migrated schema, restore the pre-upgrade backup ${label:-(see 'pgbackrest info')}:
  docs/ops/despliegue-proxmox.md, section "Restaurar PostgreSQL con pgBackRest"
  (pgbackrest --stanza=$STANZA --delta --set=${label:-<label>} --type=immediate --target-action=promote restore)
MSG
	exit 1
}

set_version "$new"
if [ "$pull" -eq 1 ]; then
	log "docker compose pull"
	compose pull migrate veta || rollback
fi
log "veta migrate up"
migrated=1
compose run --rm migrate || rollback
log "docker compose up -d"
compose up -d || rollback
wait_healthy veta 180 || rollback
compose exec -T veta /usr/local/bin/veta healthcheck || rollback
log "Veta $new is up and healthy"
