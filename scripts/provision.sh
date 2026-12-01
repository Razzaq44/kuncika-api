#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
deploy_root="${PROVISION_ROOT:-/opt/rentcar}"
allowed_env_keys="MIDTRANS_SERVER_KEY MIDTRANS_SIGNATURE_KEY MIDTRANS_BASE_URL MIDTRANS_API_URL SUPABASE_URL SUPABASE_SERVICE_KEY SUPABASE_BUCKET SUPABASE_PRIVATE_BUCKET SMTP_HOST SMTP_PORT SMTP_USER SMTP_PASSWORD SMTP_FROM APP_URL CORS_ALLOWED_ORIGINS"
proxy_subnet="172.30.77.0/24"

usage() {
	cat >&2 <<'EOF'
usage: provision.sh <slug> --superadmin-email <email> [options]

Sets up one standalone partner deployment (its own database and API) on this host.

  <slug>                      lower-case letters, digits and dashes, at most 30 characters
  --superadmin-email <email>  the partner owner's account, which alone can change settings
  --superadmin-name <name>    default: Superadmin
  --admin-email <email>       also create a back-office admin
  --admin-name <name>         default: Admin
  --settings <file>           a JSON profile with the initial settings (see api/internal/app/testdata/profiles)
  --env-file <file>           KEY=VALUE lines with the partner's own Midtrans, Supabase and SMTP secrets
  --domain <host>             serve HTTPS for this host through Caddy (the DNS record must already point here)
  --port <number>             port of the API on this host, default 8080
  --image <name>              use a published image instead of building from this checkout
  --install-cron              schedule a daily database backup (scripts/backup.sh) in /etc/cron.d; needs root
  --backup-time <HH:MM>       the time of that backup, default 02:30 server time

Environment: PROVISION_ROOT (default /opt/rentcar) is where the partner's folder is created;
CRON_DIR (default /etc/cron.d) is where --install-cron writes its schedule.
EOF
}

fail() {
	echo "provision: $*" >&2
	exit 2
}

random_hex() {
	head -c "$1" /dev/urandom | od -An -vtx1 | tr -d ' \n'
}

slug_pattern='^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$'
domain_pattern='^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$'
email_pattern='^[^@[:space:]]+@[^@[:space:]]+$'
port_pattern='^[0-9]+$'
double_quoted='^"(.*)"$'
single_quoted="^'(.*)'\$"

slug=""
superadmin_email=""
superadmin_name="Superadmin"
admin_email=""
admin_name="Admin"
settings_file=""
env_file=""
domain=""
port="8080"
image=""
install_cron=""
backup_time="02:30"
time_pattern='^([01][0-9]|2[0-3]):[0-5][0-9]$'

while [[ $# -gt 0 ]]; do
	case "$1" in
	-h | --help)
		usage
		exit 0
		;;
	--install-cron)
		install_cron=1
		shift
		;;
	--superadmin-email | --superadmin-name | --admin-email | --admin-name | --settings | --env-file | --domain | --port | --image | --backup-time)
		[[ $# -ge 2 && -n $2 ]] || fail "$1 needs a value"
		case "$1" in
		--superadmin-email) superadmin_email="$2" ;;
		--superadmin-name) superadmin_name="$2" ;;
		--admin-email) admin_email="$2" ;;
		--admin-name) admin_name="$2" ;;
		--settings) settings_file="$2" ;;
		--env-file) env_file="$2" ;;
		--domain) domain="$2" ;;
		--port) port="$2" ;;
		--image) image="$2" ;;
		--backup-time) backup_time="$2" ;;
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
[[ $slug =~ $slug_pattern ]] || fail "the slug must be 1 to 30 lower-case letters, digits or dashes, not starting or ending with a dash"
[[ -n $superadmin_email ]] || fail "--superadmin-email is required"
[[ $superadmin_email =~ $email_pattern ]] || fail "--superadmin-email is not an email address"
if [[ -n $admin_email && ! $admin_email =~ $email_pattern ]]; then fail "--admin-email is not an email address"; fi
[[ $port =~ $port_pattern ]] && ((port >= 1 && port <= 65535)) || fail "--port must be a number from 1 to 65535"
if [[ -n $domain && ! $domain =~ $domain_pattern ]]; then fail "--domain must be a lower-case host name"; fi
if [[ -n $settings_file && ! -r $settings_file ]]; then fail "cannot read the settings file $settings_file"; fi
if [[ -n $env_file && ! -r $env_file ]]; then fail "cannot read the env file $env_file"; fi
if [[ -z $image && ! -f $root/api/Dockerfile ]]; then fail "no api/Dockerfile next to this script; run it from a checkout or pass --image"; fi

extra_env=""
if [[ -n $env_file ]]; then
	while IFS= read -r line || [[ -n $line ]]; do
		line="${line%$'\r'}"
		[[ -z ${line//[[:space:]]/} || $line == \#* ]] && continue
		[[ $line == *=* ]] || fail "$env_file: expected KEY=VALUE, got \"$line\""
		key="${line%%=*}"
		value="${line#*=}"
		case " $allowed_env_keys " in
		*" $key "*) ;;
		*) fail "$env_file: $key is not allowed here (allowed: $allowed_env_keys)" ;;
		esac
		if [[ $value =~ $double_quoted || $value =~ $single_quoted ]]; then value="${BASH_REMATCH[1]}"; fi
		[[ $value != *"'"* ]] || fail "$env_file: the value of $key must not contain a single quote"
		extra_env+="$key='$value'"$'\n'
	done <"$env_file"
fi

[[ $backup_time =~ $time_pattern ]] || fail "--backup-time must be a time like 02:30"
cron_dir="${CRON_DIR:-/etc/cron.d}"
if [[ -n $install_cron && ! -w $cron_dir ]]; then fail "cannot write to $cron_dir; run as root or leave out --install-cron"; fi

command -v docker >/dev/null 2>&1 || fail "docker is not installed"
docker compose version >/dev/null 2>&1 || fail "the docker compose plugin is not installed"
command -v curl >/dev/null 2>&1 || fail "curl is not installed"

dir="$deploy_root/$slug"
[[ ! -e $dir ]] || fail "$dir already exists; a partner is provisioned once (remove it first to start over)"

created=""
on_exit() {
	local status=$?
	if [[ $status -ne 0 && -n $created ]]; then
		echo "provision: failed; to undo it run: docker compose --project-directory '$dir' down -v && rm -rf '$dir'" >&2
	fi
}
trap on_exit EXIT

umask 077
mkdir -p "$dir/backups"
created=1

db_password="$(random_hex 16)"
jwt_secret="$(random_hex 32)"
superadmin_password="$(random_hex 12)"
admin_password="$(random_hex 12)"

{
	echo "DATABASE_URL='postgres://rentcar:$db_password@db:5432/rentcar?sslmode=disable'"
	echo "JWT_SECRET='$jwt_secret'"
	echo "GIN_MODE='release'"
	if [[ -n $domain ]]; then echo "TRUSTED_PROXIES='$proxy_subnet'"; fi
	printf '%s' "$extra_env"
} >"$dir/.env"
{
	echo "POSTGRES_USER=rentcar"
	echo "POSTGRES_DB=rentcar"
	echo "POSTGRES_PASSWORD=$db_password"
} >"$dir/db.env"
chmod 600 "$dir/.env" "$dir/db.env"

if [[ -n $settings_file ]]; then
	cp "$settings_file" "$dir/settings.json"
	chmod 644 "$dir/settings.json"
fi

if [[ -n $image ]]; then
	app_source="image: \"$image\""
else
	app_source="build: \"$root/api\""
fi
api_bind="$port"
if [[ -n $domain ]]; then api_bind="127.0.0.1:$port"; fi

{
	cat <<EOF
name: rentcar-$slug
services:
  db:
    image: postgres:16-alpine
    restart: unless-stopped
    env_file: db.env
    volumes:
      - dbdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U rentcar -d rentcar"]
      interval: 3s
      timeout: 3s
      retries: 20
  migrate:
    $app_source
    command: ["migrate", "up"]
    env_file: .env
    restart: "no"
    depends_on:
      db:
        condition: service_healthy
  api:
    $app_source
    restart: unless-stopped
    env_file: .env
    ports:
      - "$api_bind:8080"
    depends_on:
      migrate:
        condition: service_completed_successfully
    healthcheck:
      test: ["CMD-SHELL", "wget -q -O /dev/null http://127.0.0.1:8080/healthz"]
      interval: 10s
      timeout: 3s
      retries: 6
EOF
	if [[ -n $domain ]]; then
		cat <<EOF
  caddy:
    image: caddy:2-alpine
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy_data:/data
    depends_on:
      - api
EOF
	fi
	cat <<EOF
volumes:
  dbdata:
EOF
	if [[ -n $domain ]]; then
		cat <<EOF
  caddy_data:
networks:
  default:
    ipam:
      config:
        - subnet: $proxy_subnet
EOF
	fi
} >"$dir/docker-compose.yml"
chmod 644 "$dir/docker-compose.yml"

if [[ -n $domain ]]; then
	printf '%s {\n\treverse_proxy api:8080\n}\n' "$domain" >"$dir/Caddyfile"
	chmod 644 "$dir/Caddyfile"
fi

{
	echo "slug=$slug"
	echo "port=$port"
	echo "image=${image:-build}"
} >"$dir/partner.conf"
chmod 644 "$dir/partner.conf"

compose() {
	docker compose --project-directory "$dir" "$@"
}

echo "provision: starting $slug in $dir"
compose up -d

healthy=""
for _ in $(seq 1 "${PROVISION_POLL_TRIES:-60}"); do
	if curl -fsS -o /dev/null "http://127.0.0.1:$port/healthz" 2>/dev/null; then
		healthy=1
		break
	fi
	sleep "${PROVISION_POLL_SECONDS:-2}"
done
if [[ -z $healthy ]]; then
	echo "provision: the API did not become healthy; see: docker compose --project-directory '$dir' logs api" >&2
	exit 1
fi

run_args=(run --rm -T -e STAFF_PASSWORD)
bootstrap_args=(-superadmin-email "$superadmin_email" -superadmin-name "$superadmin_name")
if [[ -n $settings_file ]]; then
	run_args+=(-v "$dir/settings.json:/provision/settings.json:ro")
	bootstrap_args+=(-settings /provision/settings.json)
fi
STAFF_PASSWORD="$superadmin_password" compose "${run_args[@]}" api bootstrap "${bootstrap_args[@]}"

if [[ -n $admin_email ]]; then
	STAFF_PASSWORD="$admin_password" compose run --rm -T -e STAFF_PASSWORD api createuser -email "$admin_email" -name "$admin_name" -role admin
fi

if [[ -n $domain ]]; then
	url="https://$domain"
else
	url="http://localhost:$port"
fi
if [[ -n $install_cron ]]; then
	cron_file="$cron_dir/rentcar-backup-$slug"
	{
		echo "# Daily database backup of the rentcar partner $slug"
		echo "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
		echo "PROVISION_ROOT=$deploy_root"
		echo "$((10#${backup_time#*:})) $((10#${backup_time%%:*})) * * * root bash \"$root/scripts/backup.sh\" \"$slug\" >> \"$dir/backups/backup.log\" 2>&1"
	} >"$cron_file"
	chmod 644 "$cron_file"
	backups="Backups:              daily at $backup_time server time ($cron_file), the newest 14 are kept"
else
	backups="Backups:              none scheduled; run scripts/backup.sh $slug, or provision with --install-cron"
fi
cat <<EOF

Partner "$slug" is ready.
API:                  $url
Configuration:        $dir  (.env holds the secrets; keep it private)
$backups
Superadmin email:     $superadmin_email
Superadmin password:  $superadmin_password
EOF
if [[ -n $admin_email ]]; then
	cat <<EOF
Admin email:          $admin_email
Admin password:       $admin_password
EOF
fi
echo "These passwords are shown once and stored nowhere; change them after the first login."
