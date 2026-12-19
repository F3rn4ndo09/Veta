#!/usr/bin/env bash
# alert.sh <failed unit or subject> [message]
#
# Called by veta-alert@.service (OnFailure= of the backup units). Always
# writes the alert to the journal (tag veta-alert, priority err) and to
# stderr; if VETA_ALERT_WEBHOOK is set (in the environment or deploy/.env),
# also POSTs a short plain-text message to it, for example a self-hosted
# ntfy topic reachable over Tailscale. Keep tokens out of the repository:
# they belong in deploy/.env only.
set -euo pipefail

# shellcheck source=deploy/scripts/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

[ "$#" -ge 1 ] || {
	echo "usage: $(basename "$0") <unit> [message]" >&2
	exit 2
}
unit=$1
detail=${2:-}
if [ -z "$detail" ] && command -v journalctl >/dev/null 2>&1; then
	detail=$(journalctl -u "$unit" -n 5 --no-pager -o cat 2>/dev/null || true)
fi
msg="Veta $(hostname): $unit FAILED at $(date '+%F %T %Z')${detail:+
$detail}"

printf '%s\n' "$msg" >&2
if command -v logger >/dev/null 2>&1; then
	logger -t veta-alert -p user.err -- "$msg" || true
fi

webhook=${VETA_ALERT_WEBHOOK:-}
if [ -z "$webhook" ] && [ -f "$ENV_FILE" ]; then
	webhook=$(env_value VETA_ALERT_WEBHOOK)
fi
[ -n "$webhook" ] || exit 0
command -v curl >/dev/null 2>&1 || die "VETA_ALERT_WEBHOOK is set but curl is not installed"
curl -fsS --max-time 15 --retry 3 -H 'Title: Veta backup alert' -H 'Priority: high' \
	--data-binary "$msg" "$webhook" >/dev/null || die "could not deliver the alert to the webhook"
