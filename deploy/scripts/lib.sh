# shellcheck shell=bash
# Shared helpers for the deploy scripts; source it, do not run it.
#
# Environment overrides (used by smoke.sh; production uses the defaults):
#   VETA_ENV_FILE         env file for compose (default: deploy/.env)
#   COMPOSE_FILE          compose file(s), colon-separated (default: deploy/docker-compose.yml)
#   COMPOSE_PROJECT_NAME  compose project (default: "veta", from the compose file)

DEPLOY_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
ENV_FILE=${VETA_ENV_FILE:-$DEPLOY_DIR/.env}
export COMPOSE_FILE=${COMPOSE_FILE:-$DEPLOY_DIR/docker-compose.yml}
# shellcheck disable=SC2034 # used by the scripts that source this file
STANZA=veta

log() { printf '==> %s\n' "$*" >&2; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

# env_value NAME prints NAME's value from the env file (last assignment wins).
env_value() {
	sed -n "s/^$1=//p" "$ENV_FILE" | tail -n 1
}

# preflight checks the tools and settings every script needs.
preflight() {
	command -v docker >/dev/null 2>&1 || die "docker is not installed"
	docker compose version >/dev/null 2>&1 || die "the docker compose plugin (v2) is not installed"
	[ -f "$ENV_FILE" ] || die "env file not found: $ENV_FILE (copy deploy/.env.example)"
	local bind_ip
	bind_ip=$(env_value VETA_BIND_IP)
	case "$bind_ip" in
	"" | CHANGE_ME) die "VETA_BIND_IP is not set in $ENV_FILE" ;;
	0.0.0.0 | "::") die "VETA_BIND_IP must be the LAN or Tailscale IP, not $bind_ip" ;;
	esac
}

compose() {
	docker compose --project-directory "$DEPLOY_DIR" --env-file "$ENV_FILE" "$@"
}

# wait_healthy SERVICE TIMEOUT_SECONDS waits for the service's container
# health check to report healthy.
wait_healthy() {
	local service=$1 timeout=$2 id status=""
	local deadline=$((SECONDS + timeout))
	while [ "$SECONDS" -lt "$deadline" ]; do
		id=$(compose ps -q "$service" 2>/dev/null || true)
		if [ -n "$id" ]; then
			status=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$id" 2>/dev/null || true)
			[ "$status" = healthy ] && return 0
		fi
		sleep 2
	done
	log "$service is not healthy after ${timeout}s (status: ${status:-no container})"
	return 1
}
