#!/usr/bin/env bash
# smoke.sh — end-to-end test of the deployment (make smoke, CI deploy-smoke).
#
# Builds and starts the compose stack under its own project name with a
# throwaway env file, creates an admin through the CLI, checks
# https://localhost/healthz through Caddy, runs backup.sh full, checks a
# point-in-time restore (restore-test.sh --target) and finally restores the
# latest state with restore-test.sh, which prints RESTORE OK. Everything it created
# (containers, volumes, networks, env file) is removed on exit, also on
# failure. Do not run it on the production VM.
#
# Only for a build host behind a TLS-intercepting proxy: set SMOKE_BUILD_CA to
# the proxy's CA bundle (and HTTPS_PROXY); the image builds then use the host
# network, the proxy and the CA as a build secret. Nothing of it reaches the
# committed compose file or the images.
set -euo pipefail

work=$(mktemp -d)
export VETA_ENV_FILE="$work/.env"
export COMPOSE_PROJECT_NAME=${SMOKE_PROJECT:-veta-smoke}

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
SCRIPT_DIR="$DEPLOY_DIR/scripts"

ok=0
cleanup() {
	if [ "$ok" -ne 1 ]; then
		log "smoke FAILED; container logs follow"
		compose logs --no-color --tail=80 >&2 2>&1 || true
	fi
	compose down -v --remove-orphans >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

caddy_ip=172.30.251.10
cat >"$VETA_ENV_FILE" <<ENV
VETA_VERSION=smoke
VETA_IMAGE=veta-smoke
VETA_DB_IMAGE=veta-smoke-db
VETA_DB_PASSWORD=$(od -An -tx1 -N24 /dev/urandom | tr -d ' \n')
VETA_ENCRYPTION_KEY=$(head -c 32 /dev/urandom | base64)
VETA_HOSTNAME=localhost
VETA_BIND_IP_LAN=127.0.0.1
VETA_BIND_IP_TS=127.0.0.2
VETA_EDGE_SUBNET=172.30.251.0/28
VETA_CADDY_IP=$caddy_ip
ENV
chmod 600 "$VETA_ENV_FILE"

if [ -n "${SMOKE_BUILD_CA:-}" ]; then
	[ -f "$SMOKE_BUILD_CA" ] || die "SMOKE_BUILD_CA not found: $SMOKE_BUILD_CA"
	[ -n "${HTTPS_PROXY:-}" ] || die "SMOKE_BUILD_CA needs HTTPS_PROXY"
	override="$work/build-proxy.yml"
	{
		echo "services:"
		for svc in db migrate veta; do
			cat <<YML
  $svc:
    build:
      network: host
      args:
        HTTPS_PROXY: "$HTTPS_PROXY"
      secrets: [build_ca]
YML
		done
		cat <<YML
secrets:
  build_ca:
    file: "$SMOKE_BUILD_CA"
YML
	} >"$override"
	export COMPOSE_FILE="$COMPOSE_FILE:$override"
	log "building through the proxy with the CA in $SMOKE_BUILD_CA"
fi

preflight

log "docker compose up -d --build"
compose up -d --build
wait_healthy veta 180 || die "veta did not become healthy"

create_user() {
	printf 'Smoke-%s\n' "$(od -An -tx1 -N12 /dev/urandom | tr -d ' \n')" |
		compose run --rm --no-deps -T veta admin create-user --email "$1" --name "$2" --role "$3"
}
psql_db() {
	compose exec -T db psql -X -v ON_ERROR_STOP=1 -U postgres -d veta -Atc "$1"
}

log "creating the first admin through the CLI"
create_user admin@supellex.co "Administrador Smoke" admin_sistema

curl_caddy() {
	curl --noproxy '*' -ksS --max-time 10 "$@"
}

log "GET https://localhost/healthz through Caddy"
deadline=$((SECONDS + 60))
until body=$(curl_caddy -f https://localhost/healthz 2>/dev/null) && [ "$body" = '{"status":"ok"}' ]; do
	[ "$SECONDS" -lt "$deadline" ] || die "https://localhost/healthz did not answer {\"status\":\"ok\"}"
	sleep 2
done
echo "$body"
# The second published address stands in for the Tailscale IP.
body=$(curl_caddy -f --resolve localhost:443:127.0.0.2 https://localhost/healthz) ||
	die "healthz not reachable on VETA_BIND_IP_TS (127.0.0.2)"
[ "$body" = '{"status":"ok"}' ] || die "healthz on VETA_BIND_IP_TS answered $body"
curl_caddy -f https://localhost/ | grep -q '<div id="root">' || die "the SPA is not served at /"

log "client IP behind Caddy"
code=$(curl_caddy -o /dev/null -w '%{http_code}' -H 'Origin: https://localhost' \
	-H 'Content-Type: application/json' -d '{"email":"nadie@supellex.co","password":"incorrecta"}' \
	https://localhost/api/v1/auth/login)
[ "$code" = 401 ] || die "failed login answered $code, want 401"
ip=$(psql_db "SELECT host(ip) FROM audit_log WHERE action = 'auth.login_failed' ORDER BY id DESC LIMIT 1")
[ -n "$ip" ] && [ "$ip" != "$caddy_ip" ] || die "audit_log recorded ip '$ip': X-Forwarded-For from Caddy is not trusted"
echo "login_failed recorded from $ip (not the proxy $caddy_ip)"

"$SCRIPT_DIR/backup.sh" full

# Point in time: a user created after the target must not be restored.
sleep 1
target=$(psql_db "SELECT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') || '+00'")
sleep 1
create_user contador@supellex.co "Contador Smoke" contador
# check forces a WAL switch and waits until the segment is archived.
compose exec -T db pgbackrest --stanza="$STANZA" check

log "point-in-time restore to $target (expect 1 user)"
pitr=$("$SCRIPT_DIR/restore-test.sh" --target "$target" 2>&1) || {
	printf '%s\n' "$pitr" >&2
	die "point-in-time restore-test failed"
}
printf '%s\n' "$pitr"
grep -q 'restored: users=1 ' <<<"$pitr" || die "PITR to $target did not stop before the second user"

log "latest restore (expect 2 users)"
latest=$("$SCRIPT_DIR/restore-test.sh" 2>&1) || {
	printf '%s\n' "$latest" >&2
	die "restore-test failed"
}
grep -q 'restored: users=2 ' <<<"$latest" || {
	printf '%s\n' "$latest" >&2
	die "latest restore did not include the second user"
}
ok=1
printf '%s\n' "$latest"
