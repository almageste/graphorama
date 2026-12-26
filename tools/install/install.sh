#!/usr/bin/env bash
# Installs Graphorama on a server (VPS) with its database and automatic HTTPS (F-56).
#
#   curl -fsSL https://graphorama.app/install.sh | sudo bash
#
# To check it before running it, see "Check the installer first" in the installation guide.
#
# Running it again updates an existing installation and keeps its settings, photos and accounts.
#
# It asks four questions; each one can also be answered by an option:
#   --domain <name>      domain name of the site, already pointing to this server
#   --name <text>        name of the site
#   --email <address>    email address of the first account
#   --language en|fr     language of the gallery and the administration
#   --yes                do not ask for confirmation
#
# Everything lives in /opt/graphorama (GRAPHORAMA_DIR to choose another folder). On a server with
# several addresses, GRAPHORAMA_ADDRESS=192.0.2.10 only takes ports 80 and 443 of that one.
set -euo pipefail

DIR=${GRAPHORAMA_DIR:-/opt/graphorama}
COMMAND=${GRAPHORAMA_COMMAND:-/usr/local/bin/graphorama-server}
DOMAIN='' NAME='' EMAIL='' LANGUAGE='' YES=''

say() { printf '%s\n' "$*"; }
step() { printf '\n== %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() { printf '\nerror: %s\n' "$*" >&2; exit 1; }

# The script itself arrives on standard input (curl | bash): questions go through the terminal.
has_terminal() { { : </dev/tty; } 2>/dev/null; }
ask() { # ask <variable> <question> <option name> [default]
  local answer=''
  has_terminal || die "no terminal to ask questions: add the option $3"
  while [[ -z "$answer" ]]; do
    printf '%s%s: ' "$2" "${4:+ [$4]}" >/dev/tty
    IFS= read -r answer </dev/tty || die "installation cancelled"
    answer=${answer:-${4:-}}
  done
  printf -v "$1" '%s' "$answer"
}
confirm() { # confirm <question>: yes by default
  local answer=''
  [[ -z "$YES" ]] || return 0
  has_terminal || die "no terminal to confirm: add the option --yes"
  printf '%s [Y/n] ' "$1" >/dev/tty
  IFS= read -r answer </dev/tty || return 1
  [[ ! "$answer" =~ ^[Nn] ]]
}

compose() {
  local override=()
  [[ ! -f "$DIR/compose.override.yaml" ]] || override=(--file "$DIR/compose.override.yaml")
  docker compose --progress quiet --project-directory "$DIR" --file "$DIR/compose.yaml" "${override[@]}" "$@" </dev/null
}
one_line() { tr '\n' ' ' <<<"$1" | sed 's/ *$//'; }
setting() { sed -n "s/^$1=//p" "$DIR/.env" | tail -n 1; }

parse_options() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --yes) YES=1; shift; continue ;;
      --domain|--name|--email|--language) [[ $# -ge 2 && -n "$2" ]] || die "$1 expects a value" ;;
      *) die "unknown option: $1 (options: --domain, --name, --email, --language, --yes)" ;;
    esac
    case "$1" in
      --domain) DOMAIN=$2 ;;
      --name) NAME=$2 ;;
      --email) EMAIL=$2 ;;
      --language) LANGUAGE=$2 ;;
    esac
    shift 2
  done
}

check_machine() {
  [[ "$(uname -s)" == Linux ]] || die "Graphorama installs on a Linux server"
  [[ "$(id -u)" == 0 ]] || die "administrator rights are required: run the command with sudo"
  case "$(uname -m)" in
    x86_64|amd64|aarch64|arm64) ;;
    *) die "unsupported processor: $(uname -m) (x86-64 or ARM 64-bit required)" ;;
  esac
  command -v curl >/dev/null || die "curl is required: apt install curl"
  mkdir -p "$DIR"
  local free
  free=$(df -Pk "$DIR" | awk 'NR == 2 { print $4 }')
  [[ "$free" -ge 2000000 ]] || die "not enough disk space in $DIR: 2 GB required, $((free / 1000)) MB free"
}

check_domain() { # lowercase name without https:// nor path
  DOMAIN=${DOMAIN#http://}; DOMAIN=${DOMAIN#https://}; DOMAIN=${DOMAIN%%/*}; DOMAIN=${DOMAIN,,}
  [[ "$DOMAIN" == localhost || "$DOMAIN" =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$ ]] || return 1
}
check_email() { [[ "$EMAIL" =~ ^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$ ]]; }
check_language() { LANGUAGE=${LANGUAGE,,}; [[ "$LANGUAGE" == en || "$LANGUAGE" == fr ]]; }

ask_questions() {
  local default_language=en
  [[ "${LANG:-}" == fr* ]] && default_language=fr
  if [[ -n "$DOMAIN" ]]; then
    check_domain || die "invalid domain name (expected something like photos.example.com)"
  else
    say "The domain name must already point to this server (see the installation guide)."
    until [[ -n "$DOMAIN" ]] && check_domain; do
      [[ -z "$DOMAIN" ]] || say "This is not a domain name. Expected something like photos.example.com"
      ask DOMAIN "Domain name of the site" --domain
    done
  fi
  [[ -n "$NAME" ]] || ask NAME "Name of the site, for example Lou Martin · Photographs" --name
  if [[ -n "$EMAIL" ]]; then
    check_email || die "invalid email address"
  else
    until [[ -n "$EMAIL" ]] && check_email; do
      [[ -z "$EMAIL" ]] || say "This is not an email address."
      ask EMAIL "Your email address, to sign in" --email
    done
  fi
  if [[ -n "$LANGUAGE" ]]; then
    check_language || die "the language must be en or fr"
  else
    until [[ -n "$LANGUAGE" ]] && check_language; do
      [[ -z "$LANGUAGE" ]] || say "Answer en or fr."
      ask LANGUAGE "Language of the site, en or fr" --language "$default_language"
    done
  fi
}

# Without the domain name pointing here, the HTTPS certificate cannot be issued.
check_dns() {
  [[ "$DOMAIN" == localhost ]] && return 0
  local found own
  found=$(getent ahosts "$DOMAIN" | awk '{ print $1 }' | sort -u || true)
  if [[ -z "$found" ]]; then
    warn "$DOMAIN does not point to any server yet. Create the DNS record first, then wait a few minutes."
    confirm "Continue anyway? The site will answer once the record exists." || die "installation cancelled"
    return 0
  fi
  own=$(ip -o addr show scope global 2>/dev/null | awk '{ sub(/\/.*/, "", $4); print $4 }' || true)
  if [[ -n "$own" ]] && ! grep -qxFf <(printf '%s\n' "$own") <<<"$found"; then
    warn "$DOMAIN points to $(one_line "$found"), and this server has the address $(one_line "$own")."
    say "This is normal if your provider places the server behind another address."
    confirm "Continue?" || die "installation cancelled"
  fi
}

check_ports() {
  command -v ss >/dev/null || return 0
  local busy
  # Address, then program: 0.0.0.0:80 nginx. With a chosen address, the others do not matter.
  busy=$(ss -Hltnp '( sport = :80 or sport = :443 )' | awk -v own="${GRAPHORAMA_ADDRESS:-}" '
    { address = $4; sub(/:[0-9]+$/, "", address); split($6, p, "\"") }
    own == "" || address == own || address == "0.0.0.0" || address == "*" || address == "[::]" { print $4 (p[2] ? " " p[2] : "") }' | sort -u)
  [[ -z "$busy" ]] || die "another web server already uses port 80 or 443 on this machine ($(one_line "$busy")).
Graphorama needs both. Use a server of its own, or run it behind your web server: https://graphorama.app/proxy/"
}

install_docker() {
  if docker compose version >/dev/null 2>&1; then
    docker info >/dev/null 2>&1 || die "Docker is installed but does not run: systemctl start docker"
    return 0
  fi
  local id codename
  # shellcheck disable=SC1091
  { id=$(. /etc/os-release && echo "$ID"); codename=$(. /etc/os-release && echo "${VERSION_CODENAME:-}"); }
  [[ ( "$id" == debian || "$id" == ubuntu ) && -n "$codename" ]] ||
    die "Docker is missing. The installer sets it up on Debian and Ubuntu only: install Docker with its Compose plugin, then run this command again."
  step "Installing Docker"
  confirm "Docker, which runs Graphorama, is missing. Install it from download.docker.com?" || die "installation cancelled"
  # Official package repository of Docker, signed with its key.
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq </dev/null
  apt-get install -y -qq ca-certificates curl </dev/null >/dev/null
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL "https://download.docker.com/linux/$id/gpg" -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/$id $codename stable" >/etc/apt/sources.list.d/docker.list
  apt-get update -qq </dev/null
  apt-get install -y -qq docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin </dev/null >/dev/null
  docker info >/dev/null 2>&1 || die "Docker was installed but does not run: systemctl status docker"
}

random_secret() { od -An -N32 -tx1 /dev/urandom | tr -d ' \n'; }

write_settings() {
  (
    umask 077
    cat >"$DIR/.env" <<EOF
# Written by the installer. Keep this file private: it contains secrets.
SITE_DOMAIN=$DOMAIN
# Address to listen on, followed by ":"; empty: all of them.
LISTEN=${GRAPHORAMA_ADDRESS:+$GRAPHORAMA_ADDRESS:}
DB_PASSWORD=$(random_secret)
FILE_SIGNING_SECRET=$(random_secret)
GRAPHORAMA_IMAGE=${GRAPHORAMA_IMAGE:-ghcr.io/almageste/graphorama}
# "latest", or a version number to stay on it.
GRAPHORAMA_VERSION=${GRAPHORAMA_VERSION:-latest}
GRAPHORAMA_INSTALLER=${GRAPHORAMA_INSTALLER:-https://github.com/almageste/graphorama/releases/latest/download/install.sh}
EOF
    cat >"$DIR/settings.env" <<'EOF'
# Optional settings of Graphorama, one NAME=value per line: emails (SMTP_...), sales (STRIPE_...),
# tags suggested by AI (GRAPHORAMA_AI_KEY).
# The list is in the documentation. Apply a change with: sudo graphorama-server restart
EOF
  )
}

# Key that encrypts the sign-in secrets in the database (S-07). In settings.env, so that a full backup
# carries it with the database: one is of no use without the other.
ensure_secrets_key() {
  ! grep -q '^SECRETS_KEY=.' "$DIR/settings.env" 2>/dev/null || return 0
  (
    umask 077
    printf '%s\n' "# Encrypts the sign-in secrets in the database. Never change it: the codes of the accounts would stop working." \
      "SECRETS_KEY=$(random_secret)" >>"$DIR/settings.env"
  )
}

# Files that belong to the installer: replaced at each update. Changes go in settings.env, or in a
# compose.override.yaml file.
write_files() {
  mkdir -p "$DIR/db" "$DIR/files" "$DIR/caddy"
  # The application runs as an unprivileged user (nonroot, 65532).
  chown 65532:65532 "$DIR/files"
  # The backups contain the accounts and the orders.
  install -d -m 0700 "$DIR/backups"
  cat >"$DIR/compose.yaml" <<'EOF'
# Written by the Graphorama installer and replaced at each update: put your changes in
# compose.override.yaml.
name: graphorama
x-common: &common
  restart: unless-stopped
  security_opt: ["no-new-privileges:true"]
  logging:
    driver: json-file
    options: { max-size: "10m", max-file: "3" }

services:
  db:
    <<: *common
    image: postgres:18-alpine
    environment:
      POSTGRES_USER: graphorama
      POSTGRES_PASSWORD: ${DB_PASSWORD}
      POSTGRES_DB: graphorama
    volumes:
      - ./db:/var/lib/postgresql
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U graphorama -d graphorama -h 127.0.0.1"]
      interval: 3s
      timeout: 3s
      retries: 40

  app:
    <<: *common
    image: ${GRAPHORAMA_IMAGE}:${GRAPHORAMA_VERSION}
    depends_on:
      db: { condition: service_healthy }
    read_only: true
    cap_drop: [ALL]
    env_file: [settings.env]
    environment:
      DATABASE_URL: postgres://graphorama:${DB_PASSWORD}@db:5432/graphorama
      PUBLIC_BASE_URL: https://${SITE_DOMAIN}
      FILE_SIGNING_SECRET: ${FILE_SIGNING_SECRET}
      BEHIND_PROXY: "true"
    volumes:
      - ./files:/data

  # Web server in front: obtains and renews the HTTPS certificate by itself.
  web:
    <<: *common
    image: caddy:2-alpine
    depends_on: [app]
    environment:
      SITE_DOMAIN: ${SITE_DOMAIN}
    ports: ["${LISTEN:-}80:80", "${LISTEN:-}443:443", "${LISTEN:-}443:443/udp"]
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - ./caddy:/data
EOF
  cat >"$DIR/Caddyfile" <<'EOF'
# Written by the Graphorama installer and replaced at each update.
{
	on_demand_tls {
		# Certificates only for the domain names of a site of this server.
		ask http://app:8080/domain-check
	}
}
(site) {
	encode zstd gzip
	reverse_proxy app:8080
}
{$SITE_DOMAIN} {
	import site
}
# The other sites ("graphorama-server portfolio create"): certificate obtained at the first visit.
https:// {
	tls {
		on_demand
	}
	import site
}
EOF
  sed "s|@DIR@|$DIR|" >"$COMMAND.new" <<'EOF'
#!/usr/bin/env bash
# Command of the server, written by the Graphorama installer and replaced at each update.
set -euo pipefail
DIR='@DIR@'

die() { echo "error: $*" >&2; exit 1; }
compose() { docker compose --progress quiet --project-directory "$DIR" --file "$DIR/compose.yaml" "${OVERRIDE[@]}" "$@"; }
setting() { sed -n "s/^$1=//p" "$DIR/.env" | tail -n 1; }
usage() {
  cat <<'HELP'
Usage: sudo graphorama-server <command>

  status                      state of the site
  logs                        latest messages of the site (Ctrl+C to stop)
  start | stop | restart      restart also applies settings.env
  update                      install the latest version (after a backup of the database)
  backup                      full backup: photos, texts, accounts, orders, settings (kept until you delete it)
  backup --database           database only (done every night, kept for 14 days)
  restore <file>              put a full backup back, on this server or on a new one
  portfolio list              sites of this server
  portfolio create ...        add another site, with its own domain name and account
  portfolio delete <site>     remove a site created by mistake, without photos
  user | token ...            accounts and tokens: see "user" and "token" in the documentation
HELP
}

backup() {
  local name target work
  umask 077
  name=$(date +%Y%m%d-%H%M%S)
  if [[ "${1:-}" == --database ]]; then
    target="$DIR/backups/database-$name.dump"
    compose exec -T db pg_dump -U graphorama -Fc graphorama </dev/null >"$target.partial" || { rm -f "$target.partial"; die "database backup failed"; }
    mv "$target.partial" "$target"
    find "$DIR/backups" -name 'database-*.dump' -mtime +14 -delete
  else
    target="$DIR/backups/graphorama-$name.tar"
    work=$(mktemp -d "$DIR/backups/.work-XXXXXX")
    # shellcheck disable=SC2064
    trap "rm -rf '$work' '$target.partial'" EXIT
    # Database first: a photo added meanwhile leaves an unused file, never a missing one.
    compose exec -T db pg_dump -U graphorama -Fc graphorama </dev/null >"$work/database.dump" || die "database backup failed"
    tar -cf "$target.partial" -C "$work" database.dump -C "$DIR" settings.env files
    mv "$target.partial" "$target"
  fi
  echo "Backup written: $target ($(($(wc -c <"$target") / 1000)) kB)"
}

restore() {
  local file=${1:-} work answer
  [[ -f "$file" ]] || die "usage: restore <file written by \"backup\">"
  tar -tf "$file" database.dump files/ >/dev/null 2>&1 || die "$file is not a full backup of Graphorama"
  if [[ "${2:-}" != --yes ]]; then
    printf 'This replaces the photos, texts, accounts and orders of this site. Continue? [y/N] '
    read -r answer
    [[ "$answer" =~ ^[Yy] ]] || die "nothing changed"
  fi
  backup --database
  work=$(mktemp -d "$DIR/.restore-XXXXXX")
  tar -xpf "$file" -C "$work" --same-owner
  compose stop app
  # Into a new database, swapped at the end: on failure, the current data stays as it was.
  db() { compose exec -T db "$@"; }
  if ! { db dropdb -U graphorama --if-exists graphorama_new </dev/null &&
         db createdb -U graphorama graphorama_new </dev/null &&
         db pg_restore -U graphorama --no-owner --exit-on-error -d graphorama_new <"$work/database.dump" &&
         db psql -U graphorama -d postgres -q -v ON_ERROR_STOP=1 --single-transaction </dev/null \
           -c 'ALTER DATABASE graphorama RENAME TO graphorama_old' -c 'ALTER DATABASE graphorama_new RENAME TO graphorama'; }; then
    rm -rf "$work"
    compose up -d app
    die "the database could not be restored: nothing changed"
  fi
  db dropdb -U graphorama graphorama_old </dev/null
  mv "$DIR/files" "$work/previous-files"
  mv "$work/files" "$DIR/files"
  [[ ! -f "$work/settings.env" ]] || mv "$work/settings.env" "$DIR/settings.env"
  compose up -d --wait
  rm -rf "$work"
  echo "Backup restored. Sign in with the accounts it contains."
}

update() {
  local url work expected got
  url=$(setting GRAPHORAMA_INSTALLER)
  # Full backup before the first encryption of the sign-in secrets, otherwise the database is enough.
  if grep -q '^SECRETS_KEY=.' "$DIR/settings.env"; then backup --database; else backup; fi
  work=$(mktemp -d)
  # The installer runs as root: it must match the checksum published with the same version.
  { curl -fsSL "$url" -o "$work/install.sh" && curl -fsSL "${url%/*}/SHA256SUMS" -o "$work/SHA256SUMS"; } ||
    { rm -rf "$work"; die "the new version could not be downloaded: nothing changed"; }
  expected=$(awk '$2 == "install.sh" || $2 == "*install.sh" { print $1 }' "$work/SHA256SUMS")
  got=$(sha256sum "$work/install.sh" | cut -d ' ' -f 1)
  [[ -n "$expected" && "$got" == "$expected" ]] ||
    { rm -rf "$work"; die "the installer downloaded does not match its published checksum: nothing changed. Try again later, and report it if it lasts"; }
  GRAPHORAMA_DIR=$DIR bash "$work/install.sh" --yes
  rm -rf "$work"
}

[[ $# -gt 0 ]] || { usage; exit 2; }
[[ "$(id -u)" == 0 ]] || die "administrator rights are required: sudo graphorama-server $*"
OVERRIDE=()
[[ ! -f "$DIR/compose.override.yaml" ]] || OVERRIDE=(--file "$DIR/compose.override.yaml")
command=$1; shift
case "$command" in
  status) compose ps --format 'table {{.Service}}\t{{.Status}}' "$@" ;;
  logs) compose logs --tail 100 --follow "$@" ;;
  start|restart)
    { compose up -d --wait --force-recreate app && compose up -d --wait; } ||
      die "the site does not start: a setting of $DIR/settings.env may be wrong. The reason is in: sudo graphorama-server logs" ;;
  stop) compose stop ;;
  update|backup|restore) "$command" "$@" ;;
  user|token|portfolio)
    interactive=(); [[ -t 0 ]] || interactive=(-T)
    compose exec "${interactive[@]}" app /usr/local/bin/graphorama-server "$command" "$@" ;;
  help|-h|--help) usage ;;
  *) usage >&2; exit 2 ;;
esac
EOF
  chmod 0755 "$COMMAND.new"
  # Atomic replacement: the running "update" command keeps reading its former version.
  mv "$COMMAND.new" "$COMMAND"
  if [[ -d /etc/cron.d ]]; then
    printf '%s\n' "# Nightly backup of the Graphorama database." \
      "17 3 * * * root $COMMAND backup --database >/dev/null" >/etc/cron.d/graphorama
    chmod 0644 /etc/cron.d/graphorama
  fi
}

# The nightly backup needs cron, missing from some minimal systems.
nightly_backup_ready() {
  has_cron() { command -v cron >/dev/null || command -v crond >/dev/null; }
  has_cron || { command -v apt-get >/dev/null && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq cron </dev/null >/dev/null 2>&1; } || true
  [[ -f /etc/cron.d/graphorama ]] && has_cron
}

pull_images() {
  # GRAPHORAMA_IMAGE_FILE: image copied to this machine by "docker save", when it is not published.
  if [[ -n "${GRAPHORAMA_IMAGE_FILE:-}" ]]; then
    docker load --quiet --input "$GRAPHORAMA_IMAGE_FILE" >/dev/null || die "the image $GRAPHORAMA_IMAGE_FILE could not be loaded"
    GRAPHORAMA_PULL=never
  fi
  # GRAPHORAMA_PULL=never: try an image built on this machine.
  [[ "${GRAPHORAMA_PULL:-}" != never ]] || { compose pull --quiet db web; return 0; }
  compose pull --quiet || die "the images could not be downloaded: check the Internet access of the server, then run the command again"
}

wait_for_site() { # wait_for_site [<address>]: address to use instead of the one of the domain name
  local options=(-fsS -o /dev/null --max-time 5)
  [[ "$DOMAIN" != localhost ]] || options+=(--insecure)
  [[ -z "${1:-}" ]] || options+=(--noproxy '*' --resolve "$DOMAIN:443:$1")
  for _ in $(seq 30); do
    curl "${options[@]}" "https://$DOMAIN/healthz" 2>/dev/null && return 0
    sleep 2
  done
  return 1
}

main() {
  parse_options "$@"
  check_machine
  local update='' account=''
  if [[ -f "$DIR/.env" ]]; then
    update=1
    [[ -z "$DOMAIN$NAME$EMAIL$LANGUAGE" ]] || warn "Graphorama is already installed: the options are ignored, the site keeps its settings"
    DOMAIN=$(setting SITE_DOMAIN)
    step "Updating Graphorama in $DIR ($DOMAIN)"
  else
    [[ ! -d "$DIR/db" || -z "$(ls -A "$DIR/db")" ]] ||
      die "$DIR contains a database but no .env file: put the file back, or move the folder away before a new installation"
    step "Installing Graphorama in $DIR"
    ask_questions
    check_dns
    check_ports
    confirm "Install the site https://$DOMAIN now?" || die "installation cancelled"
  fi
  install_docker
  [[ -n "$update" ]] || write_settings
  ensure_secrets_key
  write_files

  step "Downloading Graphorama"
  pull_images
  step "Starting the database"
  compose up -d --wait --quiet-pull db
  if [[ -z "$update" ]]; then
    # A failure here (refused name…) must not leave a half-installed site: the next run asks again.
    account=$(compose run --rm --no-deps -T app init -name "$NAME" -email "$EMAIL" -language "$LANGUAGE" -hostname "$DOMAIN") ||
      { compose down >/dev/null 2>&1; rm -f "$DIR/.env"; rm -rf "$DIR/db"; die "the site could not be created"; }
  fi
  step "Starting the site"
  compose up -d --wait --remove-orphans || die "the site does not start. Its messages: sudo $COMMAND logs"
  # The web server does not see by itself that its file changed.
  [[ -z "$update" ]] || compose exec -T web caddy reload --config /etc/caddy/Caddyfile 2>/dev/null || compose restart web
  local answers='' listen=''
  if [[ -n "$update" ]]; then
    # On the server itself: behind a home router, it often cannot reach its own domain name.
    listen=$(setting LISTEN)
    listen=${listen%:}
    ! wait_for_site "${listen:-127.0.0.1}" || answers=1
  else
    ! wait_for_site || answers=1
  fi
  # Without a certificate yet, the domain name is to blame. Otherwise, the new version: its former
  # image stays on the server.
  [[ -z "$update" || -n "$answers" ]] || compose exec -T web wget -q -O /dev/null http://app:8080/healthz 2>/dev/null || die "the new version is installed, but https://$DOMAIN does not answer.
Its messages: sudo $COMMAND logs
To go back to the previous version: https://graphorama.app/maintain/#go-back-to-the-previous-version"
  [[ -z "$answers" ]] || say "https://$DOMAIN answers."
  nightly_backup_ready || warn "cron is missing: the database is not backed up every night. Install cron, then run this command again"
  if [[ -n "$update" ]]; then
    [[ -n "$answers" ]] || warn "the site runs, but https://$DOMAIN does not answer: check the domain name and the certificate (docker logs graphorama-web-1)"
    docker image prune -f --filter "label=org.opencontainers.image.title=Graphorama" >/dev/null || true
    say "Graphorama is up to date."
    return 0
  fi
  say "$account"
  say ""
  # Last, to stay visible below the QR code.
  [[ -n "$answers" ]] || warn "https://$DOMAIN does not answer yet. Check that the domain name points to this server and that ports 80 and 443 are open at your provider. The certificate is retried automatically."
  say "Useful commands: sudo ${COMMAND##*/} help"
}

main "$@"
