#!/bin/sh
# Moves a version 1 bot into the fleet as bot 1 (architecture-fleet §12).
#
#   sh scripts/fleet/upgrade-from-v1.sh [--dry-run] [data-dir]
#
# data-dir defaults to version 1's ~/Library/Application Support/Outreach.
# The original stays where it is, unchanged. Run it before sh install.sh.

set -eu

# The image's user (Dockerfile): bot 1 must own its copied data.
bot_uid=65532
# A tiny image that can copy files into a volume and set their owner.
helper=busybox:1.37.0
label=com.clientoutreach.outreach
project=${COMPOSE_PROJECT_NAME:-outreach}
volume=${project}_bot-1-data

say() { printf '%s\n' "$*"; }
die() {
	printf '%s\n' "$*" >&2
	exit 1
}

dry_run=false
if [ "${1:-}" = --dry-run ]; then
	dry_run=true
	shift
fi
src=${1:-$HOME/Library/Application Support/Outreach}

if command -v launchctl >/dev/null 2>&1 &&
	launchctl list 2>/dev/null | awk -v l="$label" '$3 == l { found = 1 } END { exit !found }'; then
	die "The version 1 service is still loaded. Stop it first with: outreach service uninstall"
fi
if [ ! -f "$src/outreach.db" ]; then
	die "No version 1 database at $src/outreach.db. Pass its data directory: sh scripts/fleet/upgrade-from-v1.sh <data-dir>"
fi
# Docker mounts need an absolute path.
src=$(cd "$src" && pwd)
case $0 in */*) cd "${0%/*}/../.." ;; *) cd ../.. ;; esac

if docker volume inspect "$volume" >/dev/null 2>&1 &&
	docker run --rm -v "$volume:/data:ro" "$helper" test -e /data/outreach.db; then
	die "Bot 1 already has a database in the volume $volume; nothing was copied."
fi
copy_secrets=false
if [ -f "$src/secrets.env" ] && [ ! -s secrets/bot-1.env ]; then
	copy_secrets=true
fi

say "Copy every file in $src except secrets.env into the volume $volume, owned by the bots' user."
if $copy_secrets; then
	say "Copy $src/secrets.env to secrets/bot-1.env, readable only by you."
fi
if $dry_run; then
	say "Dry run: nothing was changed."
	exit 0
fi

docker volume create --label com.docker.compose.project="$project" --label com.docker.compose.volume=bot-1-data "$volume" >/dev/null
docker run --rm -v "$src:/from:ro" -v "$volume:/data" "$helper" \
	sh -c "cp -a /from/. /data/ && rm -f /data/secrets.env && chown -R $bot_uid:$bot_uid /data && chmod 700 /data"
if $copy_secrets; then
	mkdir -p secrets
	chmod 700 secrets
	(
		umask 077
		cat "$src/secrets.env" >secrets/bot-1.env
	)
fi

say "Done. The original in $src is untouched."
say "Next: run sh install.sh. Bot 1 opens the copied database and appears on the fleet screen."
