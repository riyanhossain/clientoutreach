#!/bin/sh
# Prints the one-time link that creates the owner account while there is
# none, and otherwise the address to sign in at (architecture-web §8).
#
#   sh scripts/fleet/open.sh

set -eu

case $0 in */*) cd "${0%/*}/../.." ;; *) cd ../.. ;; esac

if ! link=$(docker compose exec -T outreach outreach setup-link 2>/dev/null); then
	printf '%s\n' "Outreach is not running: run sh install.sh first." >&2
	exit 1
fi
case $link in
http*)
	printf '%s\n' "Open this link in your browser to create the owner account. It works once."
	printf '%s\n' "$link"
	;;
*) printf '%s\n' "$link" ;;
esac
