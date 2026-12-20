#!/usr/bin/env bash
# backup-check.sh — daily health check of the pgBackRest setup, run by
# veta-backup-check.timer after the backup window. Fails (and so triggers
# veta-alert@ through OnFailure=) when:
#   - `pgbackrest check` fails (archiving or repository broken);
#   - the newest successful backup is older than VETA_BACKUP_MAX_AGE_HOURS
#     (environment, else deploy/.env, else 36);
#   - WAL archiving is failing now (last_failed_time after
#     last_archived_time in pg_stat_archiver) or failed_count grew since the
#     previous run (state in deploy/.backup-check-state).
set -euo pipefail

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

# The environment wins over deploy/.env; then the default.
max_age_h=${VETA_BACKUP_MAX_AGE_HOURS:-$(env_value VETA_BACKUP_MAX_AGE_HOURS 2>/dev/null || true)}
max_age_h=${max_age_h:-36}
[[ "$max_age_h" =~ ^[0-9]+$ ]] || die "VETA_BACKUP_MAX_AGE_HOURS must be a whole number of hours"
state_file=$STATE_DIR/.backup-check-state

preflight
[ -n "$(compose ps -q --status running db)" ] || die "the db service is not running"

problems=()

log "pgbackrest check"
pgbr check || problems+=("pgbackrest check failed")

stop=$(pgbr_info_json | last_backup .timestamp.stop)
if [ -z "$stop" ]; then
	problems+=("the repository has no backup")
else
	age_h=$((($(date +%s) - stop) / 3600))
	log "newest backup finished $(date -d "@$stop" '+%F %T %Z') (${age_h} h ago)"
	[ "$age_h" -lt "$max_age_h" ] || problems+=("newest backup is ${age_h} h old (limit ${max_age_h} h)")
fi

archiver=$(compose exec -T db psql -X -v ON_ERROR_STOP=1 -U postgres -d postgres -Atc \
	"SELECT failed_count, coalesce(last_failed_time > coalesce(last_archived_time, '-infinity'), false) FROM pg_stat_archiver" || true)
failed=${archiver%%|*}
failing=${archiver#*|}
if ! [[ "$failed" =~ ^[0-9]+$ ]]; then
	problems+=("could not read pg_stat_archiver")
else
	log "pg_stat_archiver: failed_count=$failed failing_now=$failing"
	[ "$failing" = f ] || problems+=("WAL archiving is failing (pg_stat_archiver last_failed_time is newer than last_archived_time)")
	previous=$(cat "$state_file" 2>/dev/null || echo "")
	# A lower count means the statistics were reset: just remember it.
	if [[ "$previous" =~ ^[0-9]+$ ]] && [ "$failed" -gt "$previous" ]; then
		problems+=("WAL archiving failed $((failed - previous)) time(s) since the previous check")
	fi
	printf '%s\n' "$failed" >"$state_file"
fi

if [ "${#problems[@]}" -gt 0 ]; then
	printf 'backup-check: %s\n' "${problems[@]}" >&2
	exit 1
fi
log "backup check OK"
