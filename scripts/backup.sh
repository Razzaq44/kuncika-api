#!/usr/bin/env bash
set -euo pipefail

deploy_root="${PROVISION_ROOT:-/opt/rentcar}"
slug_pattern='^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$'
number_pattern='^[0-9]+$'
upgrade_keep=5
lock_minutes=180

usage() {
	cat >&2 <<'EOF'
usage: backup.sh <slug> [--keep <n>] [--dest <folder>] [--label backup|pre-restore]

Dumps the database of one partner deployment that scripts/provision.sh created.

  <slug>            the partner to back up
  --keep <n>        how many backups of this kind to keep, default 14 (the oldest are deleted)
  --dest <folder>   also copy the backup to this folder, for example a mounted disk, and keep <n> there too
  --label <name>    backup (default) or pre-restore, which restore.sh uses for its safety copy

Backups are gzip-compressed SQL files in the partner's backups/ folder, mode 600. Older ones made before an
upgrade (pre-upgrade-*) and before a restore (pre-restore-*) are trimmed to the newest 5 each time.
Nothing is ever deleted when the new backup failed.

Environment: PROVISION_ROOT (default /opt/rentcar) is where partner folders live.
EOF
}

fail() {
	echo "backup: $*" >&2
	exit 2
}

slug=""
keep=14
dest=""
label="backup"

while [[ $# -gt 0 ]]; do
	case "$1" in
	-h | --help)
		usage
		exit 0
		;;
	--keep | --dest | --label)
		[[ $# -ge 2 && -n $2 ]] || fail "$1 needs a value"
		case "$1" in
		--keep) keep="$2" ;;
		--dest) dest="$2" ;;
		--label) label="$2" ;;
		esac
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
[[ $keep =~ $number_pattern ]] && ((keep >= 1 && keep <= 3650)) || fail "--keep must be a number from 1 to 3650"
[[ $label == backup || $label == pre-restore ]] || fail "--label must be backup or pre-restore"

dir="$deploy_root/$slug"
for file in docker-compose.yml .env partner.conf; do
	[[ -f $dir/$file ]] || fail "$dir/$file is missing; $slug was not provisioned by provision.sh"
done
command -v docker >/dev/null 2>&1 || fail "docker is not installed"
docker compose version >/dev/null 2>&1 || fail "the docker compose plugin is not installed"
command -v gzip >/dev/null 2>&1 || fail "gzip is not installed"

umask 077
folder="$dir/backups"
mkdir -p "$folder"

lock="$folder/.lock"
if ! mkdir "$lock" 2>/dev/null; then
	if [[ -n "$(find "$lock" -maxdepth 0 -mmin +"$lock_minutes" 2>/dev/null)" ]]; then
		rmdir "$lock"
		mkdir "$lock"
	else
		echo "backup: another backup of $slug seems to be running ($lock); if it is not, remove that folder" >&2
		exit 1
	fi
fi

stamp="$(date -u +%Y%m%dT%H%M%SZ)-$$"
partial="$folder/.partial-$stamp"
final="$folder/$label-$stamp.sql.gz"
cleanup() {
	rm -f "$partial"
	rmdir "$lock" 2>/dev/null || true
}
trap cleanup EXIT

if ! docker compose --project-directory "$dir" exec -T db pg_dump -U rentcar -d rentcar --no-owner | gzip >"$partial" ||
	! gzip -t "$partial" 2>/dev/null || [[ "$(gzip -dc "$partial" | wc -c)" -lt 50 ]]; then
	echo "backup: the dump of $slug failed or is empty; no backup was kept and nothing was deleted" >&2
	exit 1
fi
mv "$partial" "$final"

size="$(gzip -dc "$final" | wc -c | tr -d ' ')"

prune() {
	local from="$1" family="$2" count="$3" keep_name="${4:-}"
	local limit="$count"
	if [[ -n $keep_name && -f $from/$keep_name ]]; then
		limit=$((count - 1))
	fi
	ls -1 "$from" 2>/dev/null |
		grep -E "^$family-[0-9]{8}T[0-9]{6}Z(-[0-9]+)?\.sql\.gz\$" |
		grep -vxF "$keep_name" |
		sort -r | tail -n +"$((limit + 1))" |
		while IFS= read -r old; do rm -f "$from/$old"; done || true
}

final_name="$(basename "$final")"
prune "$folder" "$label" "$keep" "$final_name"
if [[ $label == backup ]]; then
	prune "$folder" "pre-upgrade" "$upgrade_keep"
	prune "$folder" "pre-restore" "$upgrade_keep"
fi

echo "backup: $final ($size bytes of SQL)"

if [[ -n $dest ]]; then
	if ! mkdir -p "$dest" || ! cp "$final" "$dest/"; then
		echo "backup: the backup was made, but copying it to $dest failed" >&2
		exit 1
	fi
	prune "$dest" "$label" "$keep" "$final_name"
	echo "backup: copied to $dest"
fi
