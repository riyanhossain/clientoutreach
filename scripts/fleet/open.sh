#!/bin/sh
# Prints the link that lets a browser into the fleet's screens again, for a
# new browser or one that forgot it (architecture-fleet §3).
#
#   sh scripts/fleet/open.sh

set -eu

case $0 in */*) cd "${0%/*}/../.." ;; *) cd ../.. ;; esac

key=
if [ -r .env ]; then
	key=$(sed -n 's/^OUTREACH_FLEET_OWNER_KEY=//p' .env)
fi
if [ -z "$key" ]; then
	printf '%s\n' "The fleet has no owner key yet: run sh install.sh first." >&2
	exit 1
fi
printf '%s\n' "Open this link in your browser; it lets that browser into every screen:"
printf '%s\n' "http://127.0.0.1:7878/?key=$key"
