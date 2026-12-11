#!/bin/sh
# Installs, upgrades or removes Outreach on macOS or Linux: one service that
# runs every agent, the browser environments and the optional publisher
# (architecture-web §5).
#
#   sh install.sh               install, or rebuild and restart in place
#   sh install.sh --domain outreach.example.com [--postiz-domain social.example.com]
#                               install on a server, with HTTPS through Caddy
#   sh install.sh --company-domain example.com
#                               never send from the company's own domain;
#                               combines with the lines above
#   sh install.sh --uninstall   stop and remove the containers, keep the data
#
# It never deletes a volume and changes no line of .env but the domains', so
# it is safe to run any number of times.

set -eu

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

usage="usage: sh install.sh [--domain <name> [--postiz-domain <name>]] [--company-domain <name>] | [--uninstall]"
if [ "${1:-}" = --uninstall ] && [ $# -eq 1 ]; then
	docker compose --profile publishing --profile server down
	say "The containers are removed. Your data is still in these Docker volumes:"
	docker volume ls --quiet --filter label=com.docker.compose.project=outreach
	say "Run sh install.sh to start again with the same data."
	exit 0
fi
domain=
postiz_domain=
company_domain=
while [ $# -gt 0 ]; do
	case $1 in
	--domain | --postiz-domain | --company-domain) [ $# -ge 2 ] || die "$usage" ;;
	*) die "$usage" ;;
	esac
	# A lowercase host name with at least one dot, such as outreach.example.com.
	case $2 in
	*[!a-z0-9.-]* | .* | *. | *..*) die "$usage" ;;
	*.*) ;;
	*) die "$usage" ;;
	esac
	case $1 in
	--domain) domain=$2 ;;
	--postiz-domain) postiz_domain=$2 ;;
	*) company_domain=$2 ;;
	esac
	shift 2
done
if [ -n "$postiz_domain" ] && [ -z "$domain" ]; then
	die "$usage"
fi

# The settings: the machine's time zone, Postiz's secrets and each browser
# environment's view key, which stays with outreach and that browser. Each is
# created once; a later run keeps them and adds only what is missing. Keys an
# older install wrote for its bots stay in .env, unused.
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

# A server (architecture-web §8): the app's address and Postiz's own, by
# default <first label>-postiz.<rest> so a certificate for *.<rest> covers it.
# They replace any an earlier --domain wrote; later runs keep them.
if [ -n "$domain" ]; then
	postiz_domain=${postiz_domain:-${domain%%.*}-postiz.${domain#*.}}
	(
		umask 077
		grep -v -e '^OUTREACH_PUBLIC_URL=' -e '^OUTREACH_POSTIZ_PUBLIC_URL=' .env >.env.new || true
		printf 'OUTREACH_PUBLIC_URL=https://%s\nOUTREACH_POSTIZ_PUBLIC_URL=https://%s\n' "$domain" "$postiz_domain" >>.env.new
		mv .env.new .env
	)
	say "Outreach will answer at https://$domain and the publisher at https://$postiz_domain."
	say "Both names must point at this server, and ports 80 and 443 must be open, for the certificates."
fi
# The company's own domain, which no agent ever sends from (architecture-r9
# §8.1). It replaces any an earlier --company-domain wrote; later runs keep it.
if [ -n "$company_domain" ]; then
	(
		umask 077
		grep -v '^OUTREACH_COMPANY_DOMAIN=' .env >.env.new || true
		printf 'OUTREACH_COMPANY_DOMAIN=%s\n' "$company_domain" >>.env.new
		mv .env.new .env
	)
	say "Outreach will never send from $company_domain or its subdomains."
fi
# Caddy runs whenever .env holds the server's address.
if grep -q '^OUTREACH_PUBLIC_URL=.' .env; then
	set -- --profile server
fi

# Recreating every container restarts outreach after the browsers, so it
# stops the browsers of empty slots again. --remove-orphans removes the
# containers of an older install's fleet and bots, which held the same port;
# volumes are never removed.
docker compose "$@" up --detach --build --force-recreate --remove-orphans

# Create the optional publishing containers without starting them. --no-recreate
# keeps their running or stopped state and their data untouched on a re-run.
say "Creating optional publishing services (off by default; about 5.2 GB on disk)..."
docker compose --profile publishing create --no-recreate postiz-postgres postiz-redis temporal-postgresql temporal postiz

say "Waiting for outreach to start..."
container=$(docker compose ps --quiet outreach)
tries=0
until [ "$(docker inspect --format '{{.State.Health.Status}}' "$container")" = healthy ]; do
	tries=$((tries + 1))
	if [ "$tries" -gt 90 ]; then
		die "Outreach did not start within three minutes. To see why, run: docker compose logs outreach"
	fi
	sleep 2
done

say "Outreach is running."
link=$(docker compose exec -T outreach outreach setup-link)
case $link in
http*)
	say "Open this link in your browser to create the owner account. It works once."
	say "$link"
	;;
*) say "$link" ;;
esac
say "To print this again, run: sh scripts/fleet/open.sh"
