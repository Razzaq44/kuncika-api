#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
deploy_root="${PROVISION_ROOT:-/opt/rentcar}"
slug_pattern='^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$'
port_pattern='^[0-9]+$'

usage() {
	cat >&2 <<'EOF'
usage: restore.sh <slug> <backup-file> --yes

Replaces the database of one partner deployment with a backup made by backup.sh or upgrade.sh.

  <slug>          the partner to restore
  <backup-file>   a .sql.gz file, for example /opt/rentcar/acme/backups/backup-20261128T023000Z-4242.sql.gz
  --yes           required: this deletes everything now in the database

Before anything is deleted, a safety copy of the current database is made (pre-restore-*). The API is stopped
while the database is replaced, then the migrations run (so a backup from an older version fits the running
code) and the API starts again.

Environment: PROVISION_ROOT (default /opt/rentcar) is where partner folders live.
EOF
}

fail() {
	echo "restore: $*" >&2
	exit 2
}

slug=""
backup_file=""
confirmed=""

while [[ $# -gt 0 ]]; do
	case "$1" in
	-h | --help)
		usage
		exit 0
		;;
	--yes)
		confirmed=1
		shift
		;;
	-*) fail "unknown option $1" ;;
	*)
		if [[ -z $slug ]]; then
			slug="$1"
		elif [[ -z $backup_file ]]; then
			backup_file="$1"
		else
			fail "too many arguments"
		fi
		shift
		;;
	esac
done

[[ -n $slug && -n $backup_file ]] || {
	usage
	exit 2
}
[[ $slug =~ $slug_pattern ]] || fail "the slug must be 1 to 30 lower-case letters, digits or dashes"

dir="$deploy_root/$slug"
for file in docker-compose.yml .env partner.conf; do
	[[ -f $dir/$file ]] || fail "$dir/$file is missing; $slug was not provisioned by provision.sh"
done
port="$(sed -n 's/^port=//p' "$dir/partner.conf")"
[[ $port =~ $port_pattern ]] || fail "$dir/partner.conf has no valid port"

[[ -f $backup_file && -r $backup_file ]] || fail "cannot read the backup file $backup_file"
command -v docker >/dev/null 2>&1 || fail "docker is not installed"
docker compose version >/dev/null 2>&1 || fail "the docker compose plugin is not installed"
command -v curl >/dev/null 2>&1 || fail "curl is not installed"
command -v gzip >/dev/null 2>&1 || fail "gzip is not installed"
if ! gzip -t "$backup_file" 2>/dev/null || [[ "$(gzip -dc "$backup_file" | wc -c)" -lt 50 ]]; then
	fail "$backup_file is not a usable gzip-compressed dump"
fi
[[ -n $confirmed ]] || fail "this replaces the whole database of $slug; run it again with --yes to confirm"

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

echo "restore: making a safety copy of the current database"
if ! safety="$(bash "$root/scripts/backup.sh" "$slug" --label pre-restore)"; then
	echo "restore: the safety copy failed; nothing was changed" >&2
	exit 1
fi
echo "$safety"
safety_path="$(printf '%s\n' "$safety" | sed -n 's/^backup: \(.*\.sql\.gz\) (.*$/\1/p' | head -n 1)"

echo "restore: stopping the API and replacing the database"
compose stop api
compose exec -T db psql -U rentcar -d postgres -v ON_ERROR_STOP=1 -c 'DROP DATABASE rentcar WITH (FORCE)' -c 'CREATE DATABASE rentcar'
if ! gzip -dc "$backup_file" | compose exec -T db psql -U rentcar -d rentcar -v ON_ERROR_STOP=1 -q; then
	echo "restore: loading $backup_file failed, so the database may be incomplete and the API stays stopped." >&2
	echo "restore: restore the safety copy (${safety_path:-see above}) or another backup with this script." >&2
	exit 1
fi

compose run --rm -T migrate
compose up -d
if ! wait_healthy; then
	echo "restore: the database was restored but the API did not become healthy; see: docker compose --project-directory '$dir' logs api" >&2
	exit 1
fi

cat <<EOF

Partner "$slug" is restored from $backup_file.
The previous database is kept as the safety copy: ${safety_path:-see above}
EOF
