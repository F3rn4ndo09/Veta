# shellcheck shell=bash
# Shared helpers for the deploy scripts; source it, do not run it.
#
# Environment overrides (used by smoke.sh; production uses the defaults):
#   VETA_ENV_FILE         env file for compose (default: deploy/.env)
#   COMPOSE_FILE          compose file(s), colon-separated (default: deploy/docker-compose.yml)
#   COMPOSE_PROJECT_NAME  compose project (default: "veta", from the compose file)
#   VETA_STATE_DIR        where .previous-version and .backup-check-state live (default: deploy/)

DEPLOY_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
ENV_FILE=${VETA_ENV_FILE:-$DEPLOY_DIR/.env}
export COMPOSE_FILE=${COMPOSE_FILE:-$DEPLOY_DIR/docker-compose.yml}
# shellcheck disable=SC2034
STATE_DIR=${VETA_STATE_DIR:-$DEPLOY_DIR}
# shellcheck disable=SC2034 # used by the scripts that source this file
STANZA=veta
# Compose project name of the production stack (name: in docker-compose.yml).
# shellcheck disable=SC2034
PRODUCTION_PROJECT=veta

log() { printf '==> %s\n' "$*" >&2; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

# env_value NAME prints NAME's value from the env file (last assignment
# wins, surrounding quotes removed).
env_value() {
	sed -n "s/^$1=//p" "$ENV_FILE" | tail -n 1 | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}

# check_bind_ip NAME VALUE rejects addresses that would publish 443 beyond
# the LAN/Tailscale interfaces.
check_bind_ip() {
	case "$2" in
	0.0.0.0 | "::" | "[::]" | "*") die "$1 must be one interface IP of the VM, not $2" ;;
	esac
}

# require_tools TOOL... fails unless every tool is on PATH.
require_tools() {
	local t
	for t in "$@"; do
		command -v "$t" >/dev/null 2>&1 || die "$t is not installed (sudo apt install $t)"
	done
}

# preflight checks the tools and settings every script needs.
preflight() {
	require_tools docker jq
	docker compose version >/dev/null 2>&1 || die "the docker compose plugin (v2) is not installed"
	[ -f "$ENV_FILE" ] || die "env file not found: $ENV_FILE (copy deploy/.env.example)"
	local mode
	mode=$(stat -c '%a' "$ENV_FILE")
	[ "$mode" = 600 ] || die "$ENV_FILE has mode $mode; it holds secrets: chmod 600 $ENV_FILE"
	if grep -n '=CHANGE_ME$' "$ENV_FILE" >&2; then
		die "placeholders left in $ENV_FILE (lines above)"
	fi
	local lan ts
	lan=$(env_value VETA_BIND_IP_LAN)
	ts=$(env_value VETA_BIND_IP_TS)
	# Caddy publishes 443 on the Tailscale IP (required) and on the LAN IP
	# (empty: Tailscale only).
	[ -n "$ts" ] || die "VETA_BIND_IP_TS is not set in $ENV_FILE (tailscale ip -4)"
	check_bind_ip VETA_BIND_IP_TS "$ts"
	if [ -n "$lan" ]; then
		check_bind_ip VETA_BIND_IP_LAN "$lan"
		[ "$lan" != "$ts" ] || die "VETA_BIND_IP_LAN and VETA_BIND_IP_TS must differ"
	fi
}

compose() {
	docker compose --project-directory "$DEPLOY_DIR" --env-file "$ENV_FILE" "$@"
}

# pgbr ARGS... runs pgbackrest for the stanza inside the running db service.
pgbr() {
	compose exec -T db pgbackrest --stanza="$STANZA" "$@"
}

# pgbr_info_json prints `pgbackrest info --output=json` for the stanza.
pgbr_info_json() {
	pgbr info --output=json
}

# last_backup FIELD [TYPE] prints a field of the newest backup (optionally
# of one type: full, diff, incr) from pgbr_info_json on stdin. FIELD is a jq
# path below the backup object, e.g. .label or .timestamp.stop.
last_backup() {
	jq -r --arg type "${2:-}" \
		"[.[0].backup[] | select(\$type == \"\" or .type == \$type)] | last | if . == null then empty else $1 end"
}

# wait_healthy SERVICE TIMEOUT_SECONDS waits for the service's container
# health check to report healthy; it gives up at once on "unhealthy".
wait_healthy() {
	local service=$1 timeout=$2 id status=""
	local deadline=$((SECONDS + timeout))
	while [ "$SECONDS" -lt "$deadline" ]; do
		id=$(compose ps -q "$service" 2>/dev/null || true)
		if [ -n "$id" ]; then
			status=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$id" 2>/dev/null || true)
			[ "$status" = healthy ] && return 0
			[ "$status" = unhealthy ] && break
		fi
		sleep 2
	done
	log "$service is not healthy after ${timeout}s (status: ${status:-no container})"
	return 1
}

# record_backup KIND STATUS LABEL STARTED_EPOCH MESSAGE stores the outcome of
# a backup run in backup_runs (Gestión TIC «Respaldos»). It is best effort:
# any failure (db down, table missing before the migration) is ignored and
# never changes the backup's own exit status. The source comes from
# VETA_BACKUP_SOURCE (timer by default; upgrade.sh sets "upgrade").
record_backup() {
	# psql interpolates :'var' only in scripts, not in -c, hence stdin.
	printf '%s\n' "INSERT INTO backup_runs (kind, status, source, label, started_at, message)
VALUES (:'kind', :'status', :'source', :'label', to_timestamp(:'started'::bigint), left(:'message', 500));" |
		compose exec -T db psql -X -q -v ON_ERROR_STOP=1 -U postgres -d veta \
			-v kind="$1" -v status="$2" -v source="${VETA_BACKUP_SOURCE:-timer}" \
			-v label="$3" -v started="$4" -v message="$5" -f - >/dev/null 2>&1 || true
}
