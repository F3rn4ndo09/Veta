#!/usr/bin/env bash
# backup.sh full|diff — pgBackRest backup of the Veta database, then a
# verification of the repository. Exits non-zero if either step fails.
# Run on the VM from any directory (systemd: veta-backup.service).
set -euo pipefail

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

usage() {
	echo "usage: $(basename "$0") full|diff" >&2
	exit 2
}

[ "$#" -eq 1 ] || usage
type=$1
case "$type" in
full | diff) ;;
*) usage ;;
esac

started=$(date +%s)
label=""
# Record the outcome whatever happens from here (die exits non-zero).
on_exit() {
	local rc=$?
	if [ "$rc" -eq 0 ]; then
		record_backup "$type" ok "$label" "$started" ""
	else
		record_backup "$type" failed "$label" "$started" "backup.sh exited with status $rc"
	fi
	return "$rc"
}
trap on_exit EXIT

preflight
[ -n "$(compose ps -q --status running db)" ] || die "the db service is not running"

log "pgbackrest backup --type=$type"
pgbr backup --type="$type"

# verify reports problems in its output but exits 0, so check the status.
log "pgbackrest verify"
out=$(pgbr verify --output=text --verbose)
printf '%s\n' "$out"
if ! grep -q 'status: ok' <<<"$out" || grep -q 'status: error' <<<"$out"; then
	die "pgbackrest verify did not report status: ok"
fi

pgbr info
label=$(pgbr_info_json | last_backup .label)
log "backup $type OK: $label"
