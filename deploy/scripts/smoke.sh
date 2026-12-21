#!/usr/bin/env bash
# smoke.sh — end-to-end test of the deployment (make smoke, CI deploy-smoke).
#
# Builds and starts the compose stack under its own project name with a
# throwaway env file and state directory, then:
#   - creates an admin through the CLI;
#   - imports a small Shopify snapshot (published products and their images
#     into the veta-files volume), issues a service token with
#     `veta admin issue-token` and reads /api/internal/v1/catalog and one
#     image with it through Caddy (and 401 without it);
#   - checks https://localhost/healthz through Caddy on both published
#     addresses (LAN and the stand-in for Tailscale) and that Veta trusts
#     X-Forwarded-For from Caddy;
#   - runs backup.sh full and backup-check.sh (and that the latter fails
#     when the newest backup is too old), and alert.sh against a local
#     webhook;
#   - checks a point-in-time restore (restore-test.sh --target);
#   - upgrades to a second tag with upgrade.sh, and checks that a failed
#     pull leaves .env alone and an unhealthy image is rolled back;
#   - finally restores the latest state with restore-test.sh, which prints
#     RESTORE OK.
# Everything it created (containers, volumes, networks, env file, state) is
# removed on exit, also on failure. Never run it on the production VM, and
# never with the production project name.
#
# Only for a build host behind a TLS-intercepting proxy: set SMOKE_BUILD_CA to
# the proxy's CA bundle (and HTTPS_PROXY). smoke.sh then derives throwaway
# base images (ubuntu, node, golang + that CA, tagged veta-smoke-base-*) and
# passes them to the unchanged production Dockerfiles through their
# base-image build args, with the proxy as build arg and the host network.
# Nothing of it reaches the committed Dockerfiles, compose file or the
# production images.
set -euo pipefail

work=$(mktemp -d)
export VETA_ENV_FILE="$work/.env"
export VETA_STATE_DIR="$work"
export COMPOSE_PROJECT_NAME=${SMOKE_PROJECT:-veta-smoke}

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
SCRIPT_DIR="$DEPLOY_DIR/scripts"

# The cleanup below runs `compose down -v`: it must never point at the
# production stack.
if [ "$COMPOSE_PROJECT_NAME" = "$PRODUCTION_PROJECT" ]; then
	rm -rf "$work"
	die "SMOKE_PROJECT must not be the production project name ($PRODUCTION_PROJECT)"
fi

ok=0
hook_pid=""
cleanup() {
	if [ "$ok" -ne 1 ]; then
		log "smoke FAILED; container logs follow"
		compose logs --no-color --tail=80 >&2 2>&1 || true
	fi
	[ -z "$hook_pid" ] || kill "$hook_pid" 2>/dev/null || true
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
	log "deriving proxy-aware base images with the CA in $SMOKE_BUILD_CA"
	base="$work/base"
	mkdir -p "$base"
	cp "$SMOKE_BUILD_CA" "$base/ca.crt"
	# apt only talks HTTPS through the proxy: switch the sources to https.
	docker build -q -t veta-smoke-base-ubuntu:26.04 -f - "$base" >/dev/null <<'DOCKERFILE'
FROM ubuntu:26.04
COPY ca.crt /etc/smoke-proxy-ca.crt
RUN echo 'Acquire::https::CAInfo "/etc/smoke-proxy-ca.crt";' > /etc/apt/apt.conf.d/99smoke-proxy-ca && \
    sed -i 's|http://|https://|g' /etc/apt/sources.list.d/ubuntu.sources
DOCKERFILE
	docker build -q -t veta-smoke-base-node:22 -f - "$base" >/dev/null <<'DOCKERFILE'
FROM node:22
COPY ca.crt /etc/smoke-proxy-ca.crt
ENV NODE_EXTRA_CA_CERTS=/etc/smoke-proxy-ca.crt
DOCKERFILE
	docker build -q -t veta-smoke-base-go:1.27 -f - "$base" >/dev/null <<'DOCKERFILE'
FROM golang:1.27
COPY ca.crt /etc/smoke-proxy-ca.crt
ENV SSL_CERT_FILE=/etc/smoke-proxy-ca.crt
DOCKERFILE
	override="$work/build-proxy.yml"
	cat >"$override" <<YML
services:
  db:
    build:
      network: host
      args:
        HTTPS_PROXY: "$HTTPS_PROXY"
        UBUNTU_IMAGE: veta-smoke-base-ubuntu:26.04
YML
	for svc in migrate veta; do
		cat >>"$override" <<YML
  $svc:
    build:
      network: host
      args:
        HTTPS_PROXY: "$HTTPS_PROXY"
        NODE_IMAGE: veta-smoke-base-node:22
        GO_IMAGE: veta-smoke-base-go:1.27
YML
	done
	export COMPOSE_FILE="$COMPOSE_FILE:$override"
fi

"$SCRIPT_DIR/up.sh" --build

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
spa=$(curl_caddy -f https://localhost/) || die "the SPA is not served at /"
grep -q '<div id="root">' <<<"$spa" || die "the SPA is not served at /"

log "catalog: import a Shopify snapshot, then read the published catalog with a service token"
snap="$work/shopify"
cp -R "$DEPLOY_DIR/../internal/importer/shopify/testdata" "$snap"
chmod -R a+rX "$snap"
compose run --rm --no-deps -T -v "$snap:/snapshot:ro" veta import shopify --dir /snapshot
token=$(compose run --rm --no-deps -T veta admin issue-token --name smoke --scope catalog:read)
[[ "$token" =~ ^vt_[A-Za-z0-9_-]{43}$ ]] || die "issue-token did not print a token"
code=$(curl_caddy -o /dev/null -w '%{http_code}' https://localhost/api/internal/v1/catalog)
[ "$code" = 401 ] || die "the internal catalog answered $code without a token, want 401"
curl_caddy -f -H "Authorization: Bearer $token" -o "$work/catalog.json" https://localhost/api/internal/v1/catalog ||
	die "the internal catalog did not answer 200 with the token"
sha=$(python3 - "$work/catalog.json" <<'PY'
import json, sys
snap = json.load(open(sys.argv[1]))
slugs = {p["slug"] for p in snap["products"]}
assert "sofa-flavio" in slugs, f"sofa-flavio not published: {sorted(slugs)}"
images = [i["sha256"] for p in snap["products"] for i in p["images"]]
assert images, "no published image"
print(images[0])
PY
) || die "the catalog snapshot is missing the imported product or its images"
ctype=$(curl_caddy -f -H "Authorization: Bearer $token" -o /dev/null -w '%{content_type}' "https://localhost/api/internal/v1/files/$sha") ||
	die "published image $sha not served to the token"
[[ "$ctype" == image/* ]] || die "image $sha served as $ctype"
echo "catalog: $(grep -o '"slug"' "$work/catalog.json" | wc -l) published products, image $sha ($ctype)"

# This proves Veta uses the X-Forwarded-For set by Caddy (the recorded IP is
# not Caddy's). It cannot prove the address is the real client's: from this
# host, Docker's port publishing presents the bridge gateway as the client.
log "veta is attached only to internal networks"
for net in $(docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}' "$(compose ps -q veta)"); do
	[ "$(docker network inspect -f '{{.Internal}}' "$net")" = true ] || die "veta is on the non-internal network $net"
done

log "client IP behind Caddy"
code=$(curl_caddy -o /dev/null -w '%{http_code}' -H 'Origin: https://localhost' \
	-H 'Content-Type: application/json' -d '{"email":"nadie@supellex.co","password":"incorrecta"}' \
	https://localhost/api/v1/auth/login)
[ "$code" = 401 ] || die "failed login answered $code, want 401"
ip=$(psql_db "SELECT host(ip) FROM audit_log WHERE action = 'auth.login_failed' ORDER BY id DESC LIMIT 1")
[ -n "$ip" ] && [ "$ip" != "$caddy_ip" ] || die "audit_log recorded ip '$ip': X-Forwarded-For from Caddy is not trusted"
echo "login_failed recorded from $ip (not the proxy $caddy_ip)"

"$SCRIPT_DIR/backup.sh" full
runs=$(psql_db "SELECT count(*) FROM backup_runs WHERE kind = 'full' AND status = 'ok' AND source = 'timer' AND label <> ''")
[ "$runs" = 1 ] || die "backup.sh did not record its run in backup_runs (found $runs ok full runs)"
echo "backup run recorded in backup_runs"

log "backup-check.sh (expect OK)"
"$SCRIPT_DIR/backup-check.sh"
log "backup-check.sh with a 0 h age limit (expect failure)"
if VETA_BACKUP_MAX_AGE_HOURS=0 "$SCRIPT_DIR/backup-check.sh" 2>"$work/check.err"; then
	die "backup-check.sh did not fail on a stale backup"
fi
grep -q 'newest backup is' "$work/check.err" || die "backup-check.sh failed for another reason: $(cat "$work/check.err")"
log "backup-check.sh with a 0 h age limit in .env (expect failure)"
printf 'VETA_BACKUP_MAX_AGE_HOURS=0\n' >>"$VETA_ENV_FILE"
if "$SCRIPT_DIR/backup-check.sh" 2>"$work/check.err"; then
	die "backup-check.sh ignored VETA_BACKUP_MAX_AGE_HOURS from .env"
fi
grep -q 'newest backup is' "$work/check.err" || die "backup-check.sh failed for another reason: $(cat "$work/check.err")"
sed -i '/^VETA_BACKUP_MAX_AGE_HOURS=/d' "$VETA_ENV_FILE"

log "alert.sh to a local webhook"
cat >"$work/hook.py" <<'PY'
import http.server, sys
class Hook(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        with open(sys.argv[2], "ab") as f:
            f.write(body)
        self.send_response(200)
        self.end_headers()
    def log_message(self, *args):
        pass
http.server.HTTPServer(("127.0.0.1", int(sys.argv[1])), Hook).serve_forever()
PY
python3 "$work/hook.py" 18089 "$work/alert.txt" &
hook_pid=$!
for _ in $(seq 25); do
	curl -s -o /dev/null --noproxy '*' http://127.0.0.1:18089/ && break
	sleep 0.2
done
VETA_ALERT_WEBHOOK=http://127.0.0.1:18089/ "$SCRIPT_DIR/alert.sh" veta-smoke.service "smoke alert test" 2>/dev/null
grep -q 'veta-smoke.service FAILED' "$work/alert.txt" || die "the webhook did not receive the alert"

# Point in time: a user created after the target must not be restored.
sleep 1
target=$(psql_db "SELECT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') || '+00'")
sleep 1
create_user contador@supellex.co "Contador Smoke" contador
# check forces a WAL switch and waits until the segment is archived.
pgbr check

log "point-in-time restore to $target on the backup's timeline (expect 1 user)"
pitr=$("$SCRIPT_DIR/restore-test.sh" --target "$target" --target-timeline current 2>&1) || {
	printf '%s\n' "$pitr" >&2
	die "point-in-time restore-test failed"
}
printf '%s\n' "$pitr"
grep -q 'restored: users=1 ' <<<"$pitr" || die "PITR to $target did not stop before the second user"

log "upgrade.sh smoke -> smoke2"
"$SCRIPT_DIR/upgrade.sh" smoke2
[ "$(env_value VETA_VERSION)" = smoke2 ] || die "upgrade.sh did not set VETA_VERSION=smoke2"
[ "$(cat "$VETA_STATE_DIR/.previous-version")" = smoke ] || die ".previous-version is not smoke"
[ "$(docker inspect -f '{{.Config.Image}}' "$(compose ps -q veta)")" = veta-smoke:smoke2 ] ||
	die "veta does not run veta-smoke:smoke2 after the upgrade"
log "upgrade.sh --pull to a tag no registry has (expect failure, .env untouched)"
if "$SCRIPT_DIR/upgrade.sh" --pull smoke-missing >"$work/upgrade.err" 2>&1; then
	die "upgrade.sh --pull of a missing image succeeded"
fi
[ "$(env_value VETA_VERSION)" = smoke2 ] || die "a failed upgrade.sh changed VETA_VERSION"
log "upgrade.sh --local to an image that never gets healthy (expect rollback to smoke2)"
printf 'FROM veta-smoke:smoke2\nHEALTHCHECK --interval=2s --timeout=2s --start-period=1s --retries=1 CMD ["/usr/local/bin/veta", "healthcheck", "broken"]\n' |
	docker build -q -t veta-smoke:broken - >/dev/null
if "$SCRIPT_DIR/upgrade.sh" --local broken >"$work/upgrade.err" 2>&1; then
	die "upgrade.sh to an unhealthy image succeeded"
fi
grep -q 'Veta smoke2 is running again' "$work/upgrade.err" || {
	cat "$work/upgrade.err" >&2
	die "upgrade.sh did not roll back to smoke2"
}
[ "$(env_value VETA_VERSION)" = smoke2 ] || die "the rollback did not restore VETA_VERSION=smoke2"
[ "$(docker inspect -f '{{.Config.Image}}' "$(compose ps -q veta)")" = veta-smoke:smoke2 ] ||
	die "veta does not run veta-smoke:smoke2 after the rollback"
docker rmi veta-smoke:broken >/dev/null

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
