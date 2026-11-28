#!/usr/bin/env bash
set -euo pipefail

deploy_root="${PROVISION_ROOT:-/opt/rentcar}"
slug_pattern='^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$'
image_pattern='^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,199}$'
port_pattern='^[0-9]+$'

usage() {
	cat >&2 <<'EOF'
usage: upgrade.sh <slug> [--image <name:tag>]

Upgrades one partner deployment that scripts/provision.sh created.

  <slug>            the partner to upgrade
  --image <name>    the published image to run, for example ghcr.io/owner/rentcar-api:v1.2.0.
                    Without it a partner built from a checkout is rebuilt from that checkout.

The database is backed up first (backups/ inside the partner's folder). If the new version does not
come up healthy, the previous configuration is restored and started again; the database is not restored.

Environment: PROVISION_ROOT (default /opt/rentcar) is where partner folders live.
EOF
}

fail() {
	echo "upgrade: $*" >&2
	exit 2
}

slug=""
image=""

while [[ $# -gt 0 ]]; do
	case "$1" in
	-h | --help)
		usage
		exit 0
		;;
	--image)
		[[ $# -ge 2 && -n $2 ]] || fail "--image needs a value"
		image="$2"
		shift 2
		;;
	-*) fail "unknown option $1" ;;
	*)
		[[ -z $slug ]] || fail "only one slug is allowed"
		slug="$1"
		shift
		;;
	esac
done

[[ -n $slug ]] || {
	usage
	exit 2
}
[[ $slug =~ $slug_pattern ]] || fail "the slug must be 1 to 30 lower-case letters, digits or dashes"
if [[ -n $image && ! $image =~ $image_pattern ]]; then fail "--image is not a valid image name"; fi

dir="$deploy_root/$slug"
for file in docker-compose.yml .env partner.conf; do
	[[ -f $dir/$file ]] || fail "$dir/$file is missing; $slug was not provisioned by provision.sh"
done
port="$(sed -n 's/^port=//p' "$dir/partner.conf")"
current_image="$(sed -n 's/^image=//p' "$dir/partner.conf")"
[[ $port =~ $port_pattern ]] || fail "$dir/partner.conf has no valid port"

if [[ -z $image && $current_image != build ]]; then
	fail "$slug runs the image $current_image; pass --image to choose the version to upgrade to"
fi
if [[ -z $image ]] && ! grep -q '^    build: "' "$dir/docker-compose.yml"; then
	fail "$dir/docker-compose.yml has no build entry to rebuild"
fi

command -v docker >/dev/null 2>&1 || fail "docker is not installed"
docker compose version >/dev/null 2>&1 || fail "the docker compose plugin is not installed"
command -v curl >/dev/null 2>&1 || fail "curl is not installed"
command -v gzip >/dev/null 2>&1 || fail "gzip is not installed"

compose() {
	docker compose --project-directory "$dir" "$@"
}

wait_healthy() {
	for _ in $(seq 1 "${PROVISION_POLL_TRIES:-60}"); do
		if curl -fsS -o /dev/null "http://127.0.0.1:$port/healthz" 2>/dev/null; then
			return 0
		fi
		sleep "${PROVISION_POLL_SECONDS:-2}"
	done
	return 1
}

stamp="$(date -u +%Y%m%dT%H%M%SZ)-$$"
saved="$dir/docker-compose.yml.before-$stamp"
backup="$dir/backups/pre-upgrade-$stamp.sql.gz"

umask 077
mkdir -p "$dir/backups"
echo "upgrade: backing up the database to $backup"
if ! compose exec -T db pg_dump -U rentcar -d rentcar --no-owner | gzip >"$backup" || [[ "$(gzip -dc "$backup" | wc -c)" -lt 50 ]]; then
	rm -f "$backup"
	echo "upgrade: the backup failed; nothing was changed" >&2
	exit 1
fi

cp "$dir/docker-compose.yml" "$saved"
chmod 644 "$saved"
if [[ -n $image ]]; then
	sed -E "s#^(    )(image|build): \".*\"\$#\\1image: \"$image\"#" "$saved" >"$dir/docker-compose.yml"
	chmod 644 "$dir/docker-compose.yml"
	if [[ "$(grep -c '^    image: "' "$dir/docker-compose.yml")" -ne 2 ]]; then
		cp "$saved" "$dir/docker-compose.yml"
		echo "upgrade: could not find the migrate and api image entries to change; nothing was changed" >&2
		exit 1
	fi
fi

apply() {
	if [[ -n $image ]]; then
		compose up -d --remove-orphans
	else
		compose up -d --build --remove-orphans
	fi
}

roll_back() {
	if [[ -z $image ]]; then
		echo "upgrade: the rebuilt version did not come up; it was built from a checkout, so there is no previous image to return to. The backup is $backup" >&2
		return
	fi
	echo "upgrade: the new version did not come up; restoring the previous configuration" >&2
	cp "$saved" "$dir/docker-compose.yml"
	if compose up -d --remove-orphans && wait_healthy; then
		echo "upgrade: rolled back, the previous version is running again. The database was not restored; the backup is $backup" >&2
	else
		echo "upgrade: the rollback did not come up either; restore the database from $backup and see the README" >&2
	fi
}

echo "upgrade: starting ${image:-the rebuilt checkout} for $slug"
if ! { apply && wait_healthy; }; then
	roll_back
	exit 1
fi

reported="$(curl -fsS "http://127.0.0.1:$port/healthz" 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')"
if [[ -n $image ]]; then
	sed "s#^image=.*#image=$image#" "$dir/partner.conf" >"$dir/partner.conf.new"
	mv "$dir/partner.conf.new" "$dir/partner.conf"
	chmod 644 "$dir/partner.conf"
fi

cat <<EOF

Partner "$slug" is upgraded.
Image:    ${image:-rebuilt from the checkout} (was $current_image)
Version:  ${reported:-unknown}
Backup:   $backup
Previous configuration kept as $saved
EOF
