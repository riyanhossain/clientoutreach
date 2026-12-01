#!/bin/sh
# Installs, upgrades or removes the outreach fleet on macOS or Linux.
#
#   sh install.sh               install, or rebuild and restart in place
#   sh install.sh --uninstall   stop and remove the containers, keep the data
#
# It never overwrites an existing file and never deletes a volume, so it is
# safe to run any number of times.

set -eu

# The image's user (Dockerfile); the bots must be able to read their secrets.
bot_uid=65532
# A tiny image for a file job the product image has no tools for.
helper=busybox:1.37.0
address=http://127.0.0.1:7878

say() { printf '%s\n' "$*"; }
die() {
	printf '%s\n' "$*" >&2
	exit 1
}

case $0 in */*) cd "${0%/*}" ;; esac

system=$(uname -s)
case $system in
Darwin | Linux) ;;
*) die "This installer runs on macOS and Linux; this machine reports $system." ;;
esac

if ! command -v docker >/dev/null 2>&1; then
	if [ "$system" = Darwin ]; then
		die "Docker is not installed: get Docker Desktop (https://docs.docker.com/desktop/setup/install/mac-install/) or OrbStack (https://orbstack.dev), open it once, then run this line again."
	fi
	die "Docker is not installed: install Docker Engine for your distribution (https://docs.docker.com/engine/install/), then run this line again."
fi
if ! docker compose version >/dev/null 2>&1; then
	if [ "$system" = Darwin ]; then
		die "Docker Compose is missing: update Docker Desktop or OrbStack, which include it, then run this line again."
	fi
	die "The Docker Compose plugin is missing: install the docker-compose-plugin package (https://docs.docker.com/compose/install/linux/), then run this line again."
fi
if ! docker info >/dev/null 2>&1; then
	die "Docker is installed but not answering: start it (or ask whoever manages this machine to let you use it), then run this line again."
fi

if [ "${1:-}" = --uninstall ]; then
	docker compose --profile publishing down
	say "The containers are removed. Your data is still in these Docker volumes:"
	docker volume ls --quiet --filter label=com.docker.compose.project=outreach
	say "Run sh install.sh to start again with the same data."
	exit 0
fi
if [ $# -gt 0 ]; then
	die "usage: sh install.sh [--uninstall]"
fi

# The settings: the machine's time zone; each bot's own private token, which
# proves a call between the fleet and that bot comes from one of them; the
# owner keys; and each browser environment's view key. The fleet's owner key
# reaches the owner's browser once, through the link printed below; each bot's
# and browser's stays with the fleet and that container. Each is created once;
# a later run keeps them and adds only what is missing. The one token an older
# install shared between all bots stays, unused.
if [ ! -e .env ]; then
	zone=$(readlink /etc/localtime 2>/dev/null | sed -n 's|.*/zoneinfo/||p')
	if [ -z "$zone" ] && [ -r /etc/timezone ]; then
		zone=$(cat /etc/timezone)
	fi
	(
		umask 077
		printf 'TZ=%s\n' "${zone:-UTC}" >.env
	)
	say "Created .env (time zone ${zone:-UTC})."
fi
for n in 1 2 3 4 5; do
	if ! grep -q "^OUTREACH_BOT_${n}_TOKEN=" .env; then
		token=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
		printf 'OUTREACH_BOT_%s_TOKEN=%s\n' "$n" "$token" >>.env
	fi
done
for service in FLEET BOT_1 BOT_2 BOT_3 BOT_4 BOT_5; do
	if ! grep -q "^OUTREACH_${service}_OWNER_KEY=" .env; then
		key=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
		printf 'OUTREACH_%s_OWNER_KEY=%s\n' "$service" "$key" >>.env
	fi
done
for secret in POSTIZ_JWT_SECRET POSTIZ_DB_PASSWORD TEMPORAL_DB_PASSWORD; do
	if ! grep -q "^${secret}=" .env; then
		value=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
		printf '%s=%s\n' "$secret" "$value" >>.env
	fi
done
for n in 1 2 3 4 5; do
	if ! grep -q "^OUTREACH_BROWSER_${n}_KEY=" .env; then
		key=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
		printf 'OUTREACH_BROWSER_%s_KEY=%s\n' "$n" "$key" >>.env
	fi
done

# One optional secrets file per bot; keys are normally entered on screen.
mkdir -p secrets
chmod 700 secrets
for n in 1 2 3 4 5; do
	if [ ! -e "secrets/bot-$n.env" ]; then
		(
			umask 077
			: >"secrets/bot-$n.env"
		)
	fi
done

# Some runtimes show a container the files it mounts as its own; Docker Engine
# on Linux shows their real owner, so there they are handed to the bots' user.
if ! docker run --rm --user "$bot_uid:$bot_uid" -v "$PWD/secrets/bot-1.env:/s:ro" "$helper" cat /s >/dev/null 2>&1; then
	docker run --rm -v "$PWD/secrets:/s" "$helper" chown "$bot_uid:$bot_uid" /s/bot-1.env /s/bot-2.env /s/bot-3.env /s/bot-4.env /s/bot-5.env
fi

# Recreating every container restarts the fleet after the bots, so it stops
# the containers of empty slots again. Volumes are never recreated.
docker compose up --detach --build --force-recreate

# Create the optional publishing containers without starting them. --no-recreate
# keeps their running or stopped state and their data untouched on a re-run.
say "Creating optional publishing services (off by default; about 5.2 GB on disk)..."
docker compose --profile publishing create --no-recreate postiz-postgres postiz-redis temporal-postgresql temporal postiz

say "Waiting for the fleet to start..."
fleet=$(docker compose ps --quiet fleet)
tries=0
until [ "$(docker inspect --format '{{.State.Health.Status}}' "$fleet")" = healthy ]; do
	tries=$((tries + 1))
	if [ "$tries" -gt 90 ]; then
		die "The fleet did not start within three minutes. To see why, run: docker compose logs fleet"
	fi
	sleep 2
done

key=$(sed -n 's/^OUTREACH_FLEET_OWNER_KEY=//p' .env)
say "The fleet is running. Open this link in your browser; it lets that browser into every screen:"
say "$address/?key=$key"
say "To print the link again, run: sh scripts/fleet/open.sh"
