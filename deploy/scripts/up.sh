#!/usr/bin/env bash
# up.sh [compose up flags...] — the way to start or update the stack: runs
# the preflight checks (.env present, mode 600, no placeholders, bind
# addresses valid), then `docker compose up -d` and waits for Veta and
# Caddy to report healthy.
#   sudo deploy/scripts/up.sh            # start / apply .env changes
#   sudo deploy/scripts/up.sh --build    # rebuild the images first
set -euo pipefail

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

preflight
log "docker compose up -d $*"
compose up -d "$@"
wait_healthy veta 180 || die "veta did not become healthy: docker compose logs migrate veta"
wait_healthy caddy 60 || die "caddy did not become healthy: docker compose logs caddy"
log "stack up and healthy"
