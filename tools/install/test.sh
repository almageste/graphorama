#!/usr/bin/env bash
# Tests the installer for real, on a disposable machine (CI): installation, backup, restoration,
# refused backup, update. Uses ports 80 and 443, and needs the image graphorama:ci:
#   docker build -t graphorama:ci . && sudo bash tools/install/test.sh
set -euo pipefail
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
GRAPHORAMA_DIR=$(mktemp -d)/graphorama
export GRAPHORAMA_DIR GRAPHORAMA_IMAGE=graphorama GRAPHORAMA_VERSION=ci GRAPHORAMA_PULL=never
# The GitHub runners sometimes use port 443 of 127.0.0.2 themselves.
export GRAPHORAMA_ADDRESS=127.0.0.1
# The installer and its checksum, as in a GitHub release.
RELEASE=$(mktemp -d)
cp "$HERE/install.sh" "$RELEASE/"
(cd "$RELEASE" && sha256sum install.sh >SHA256SUMS)
export GRAPHORAMA_INSTALLER="file://$RELEASE/install.sh"
CTL=/usr/local/bin/graphorama-server
[[ ! -e "$CTL" ]] || { echo "Graphorama is already installed on this machine" >&2; exit 1; }

sql() { docker exec graphorama-db-1 psql -U graphorama -tAqc "$1" graphorama; }
check() { # check <what> <expected> <got>
  [[ "$2" == "$3" ]] || { echo "FAILED: $1: expected [$2], got [$3]" >&2; exit 1; }
  echo "ok: $1"
}
cleanup() { docker compose -p graphorama down >/dev/null 2>&1 || true; rm -rf "${GRAPHORAMA_DIR%/*}" "$RELEASE" "$CTL" /etc/cron.d/graphorama; }
trap cleanup EXIT

# shellcheck disable=SC2016
account=$(bash "$HERE/install.sh" --domain localhost --name 'Lou · "Ceramics" $HOME' --email lou@example.com --language en --yes)
# shellcheck disable=SC2016
check "name of the site" 'Lou · "Ceramics" $HOME' "$(sql 'SELECT name FROM portfolios')"
check "secrets shown" 1 "$(grep -c '^  Password ' <<<"$account")"
check "site over https" '{"ok":true,"checks":{"database":"ok"}}' "$(curl -fsSk https://localhost/healthz)"
check "http redirected" 308 "$(curl -s -o /dev/null -w '%{http_code}' http://localhost/)"
check "private settings" 600 "$(stat -c %a "$GRAPHORAMA_DIR/.env")"
check "settings file private" 600 "$(stat -c %a "$GRAPHORAMA_DIR/settings.env")"
check "sign-in secrets encrypted" 0 "$(sql "SELECT count(*) FROM users WHERE totp_secret NOT LIKE 'v1:%'")"
check "accounts" 1 "$("$CTL" user list | grep -c '^lou@example.com .*instance_admin')"
[[ -z "$(docker port graphorama-db-1)" ]] || check "database unreachable from outside" "" "$(docker port graphorama-db-1)"

sql "INSERT INTO tags(id, portfolio_id, slug, label) SELECT gen_random_uuid(), id, 'sea', 'Sea' FROM portfolios"
echo photo >"$GRAPHORAMA_DIR/files/web/a.jpg"
echo 'STRIPE_SHIPPING_COUNTRIES=' >>"$GRAPHORAMA_DIR/settings.env"
"$CTL" backup
backup=$(ls "$GRAPHORAMA_DIR"/backups/graphorama-*.tar)
sql "DELETE FROM tags"; rm "$GRAPHORAMA_DIR/files/web/a.jpg"; : >"$GRAPHORAMA_DIR/settings.env"
"$CTL" restore "$backup" --yes
check "database restored" Sea "$(sql 'SELECT label FROM tags')"
check "photo restored" photo "$(cat "$GRAPHORAMA_DIR/files/web/a.jpg")"
check "settings restored" 1 "$(grep -c '^STRIPE_SHIPPING_COUNTRIES=' "$GRAPHORAMA_DIR/settings.env")"

work=$(mktemp -d); tar -xf "$backup" -C "$work"
head -c 20000 "$work/database.dump" >"$work/short"; mv "$work/short" "$work/database.dump"
tar -cf "$work/broken.tar" -C "$work" database.dump settings.env files
if "$CTL" restore "$work/broken.tar" --yes; then echo "FAILED: a truncated backup was accepted" >&2; exit 1; fi
rm -rf "$work"
check "data kept after a refused backup" Sea "$(sql 'SELECT label FROM tags')"

# A second site on the same server, with its own certificate, obtained at the first visit.
mkdir -p "$GRAPHORAMA_DIR/caddy-test"
sed 's/^\t\ton_demand$/\t\ton_demand\n\t\tissuer internal/' "$GRAPHORAMA_DIR/Caddyfile" >"$GRAPHORAMA_DIR/caddy-test/Caddyfile"
printf 'services:\n  web:\n    volumes: ["./caddy-test/Caddyfile:/etc/caddy/Caddyfile:ro"]\n' >"$GRAPHORAMA_DIR/compose.override.yaml"
docker compose --project-directory "$GRAPHORAMA_DIR" -f "$GRAPHORAMA_DIR/compose.yaml" -f "$GRAPHORAMA_DIR/compose.override.yaml" up -d --wait web
title() { curl -sk --noproxy '*' --retry 5 --retry-all-errors --resolve "$1:443:127.0.0.1" "https://$1/" | grep -o '<title>[^<]*' | cut -c8-; }
second=$("$CTL" portfolio create -name 'Photo Club' -hostname club.example.test -email club@example.com -language en)
check "sign-in address of the second site" 1 "$(grep -c 'https://club.example.test/admin' <<<"$second")"
check "second site" 'Photo Club' "$(title club.example.test)"
check "first site unchanged" 200 "$(curl -sk -o /dev/null -w '%{http_code}' https://localhost/)"
check "accounts kept apart" 0 "$("$CTL" user list | grep -c club@example.com || true)"
check "no certificate for an unknown domain name" "" "$(curl -sk --noproxy '*' --max-time 10 --resolve other.example.test:443:127.0.0.1 https://other.example.test/ || true)"
rm "$GRAPHORAMA_DIR/compose.override.yaml"
if "$CTL" user revoke lou@example.com; then echo "FAILED: the last instance admin was withdrawn" >&2; exit 1; fi
check "instance admin shown on every site" 1 "$("$CTL" user list -portfolio club-example-test | grep -c '^lou@example.com .*instance_admin')"
"$CTL" portfolio delete club-example-test
check "site deleted" 1 "$(sql 'SELECT count(*) FROM portfolios')"

echo 'SMTP_PORT=wrong' >>"$GRAPHORAMA_DIR/settings.env"
check "reason of a refused setting" 1 "$("$CTL" restart 2>&1 | grep -c 'sudo graphorama-server logs' || true)"
sed -i '/^SMTP_PORT=/d' "$GRAPHORAMA_DIR/settings.env"
"$CTL" restart

# The messages follow the language of the site.
check "command in English" 1 "$("$CTL" help | grep -c '^Usage: ')"
sed -i 's/^SITE_LANGUAGE=.*/SITE_LANGUAGE=fr/' "$GRAPHORAMA_DIR/.env"
check "update in French" 1 "$("$CTL" update | grep -c '^Graphorama est à jour')"
check "command in French" 1 "$("$CTL" help | grep -c '^Utilisation : ')"
check "installer in French" 1 "$(bash "$HERE/install.sh" --language fr --wrong 2>&1 | grep -c 'option inconnue : --wrong' || true)"
sed -i 's/^SITE_LANGUAGE=.*/SITE_LANGUAGE=en/' "$GRAPHORAMA_DIR/.env"

echo '# altered' >>"$RELEASE/install.sh"
if "$CTL" update; then echo "FAILED: an installer that does not match its checksum was run" >&2; exit 1; fi
cp "$HERE/install.sh" "$RELEASE/"

# An installation from before the encryption of the sign-in secrets.
key=$(grep '^SECRETS_KEY=' "$GRAPHORAMA_DIR/settings.env")
sed -i '/^SECRETS_KEY=/d' "$GRAPHORAMA_DIR/settings.env"
sql "UPDATE users SET totp_secret = 'JBSWY3DPEHPK3PXP'"
secrets=$(md5sum <"$GRAPHORAMA_DIR/.env")
updated=$("$CTL" update)
check "secrets kept by the update" "$secrets" "$(md5sum <"$GRAPHORAMA_DIR/.env")"
check "key added by the update" 1 "$(grep -cE '^SECRETS_KEY=[0-9a-f]{64}$' "$GRAPHORAMA_DIR/settings.env")"
[[ "$key" != "$(grep '^SECRETS_KEY=' "$GRAPHORAMA_DIR/settings.env")" ]] || { echo "FAILED: same key as before" >&2; exit 1; }
check "existing sign-in secrets encrypted" 0 "$(sql "SELECT count(*) FROM users WHERE totp_secret NOT LIKE 'v1:%'")"
key=$(grep '^SECRETS_KEY=' "$GRAPHORAMA_DIR/settings.env")
check "no password shown by the update" 0 "$(grep -c '^  Password ' <<<"$updated" || true)"
check "data kept by the update" Sea "$(sql 'SELECT label FROM tags')"
check "site after the update" 200 "$(curl -sk -o /dev/null -w '%{http_code}' https://localhost/)"

# Behind a home router, the server cannot reach its own domain name: the update succeeds all the same.
mv "$GRAPHORAMA_DIR/.env" "$GRAPHORAMA_DIR/env.saved"
sed 's/^SITE_DOMAIN=.*/SITE_DOMAIN=home.example.test/' "$GRAPHORAMA_DIR/env.saved" >"$GRAPHORAMA_DIR/.env"
check "update without reaching its own domain name" 1 "$("$CTL" update 2>&1 | grep -c 'Graphorama is up to date')"
mv "$GRAPHORAMA_DIR/env.saved" "$GRAPHORAMA_DIR/.env"
check "key kept by the next update" "$key" "$(grep '^SECRETS_KEY=' "$GRAPHORAMA_DIR/settings.env")"

# An update after which the application does not answer: reported, with the way back.
printf 'services:\n  app:\n    image: postgres:18-alpine\n    entrypoint: ["sleep", "600"]\n    healthcheck: { disable: true }\n' >"$GRAPHORAMA_DIR/compose.override.yaml"
if broken=$("$CTL" update 2>&1); then echo "FAILED: an update without an answering site succeeded" >&2; exit 1; fi
check "way back after a broken update" 1 "$(grep -c 'To go back to the previous version' <<<"$broken")"
echo "All checks passed."
