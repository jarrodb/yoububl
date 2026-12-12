#!/bin/sh
# Writes the runtime files nginx serves, from env:
#   /tmp/config/config.json            YOUBUBL_AUTH_DOMAIN, YOUBUBL_AUTH_CLIENT_ID,
#                                      YOUBUBL_AUTH_AUDIENCE
#   /tmp/config/security-headers.conf  CSP and the other security headers; the
#                                      CSP allows the Auth0 origin
# Only /tmp is writable (read-only root filesystem).
set -eu

fail() {
  echo "$1" >&2
  exit 1
}

need() {
  eval "value=\${$1:-}"
  [ -n "$value" ] || fail "$1 must be set"
  case "$value" in
    *'
'*) fail "$1 must be a single line" ;;
  esac
}

json_string() {
  printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g'
}

need YOUBUBL_AUTH_DOMAIN
need YOUBUBL_AUTH_CLIENT_ID
need YOUBUBL_AUTH_AUDIENCE

# The Auth0 origin for the CSP: accepts a host or an origin.
case "$YOUBUBL_AUTH_DOMAIN" in
  http://* | https://*) auth=$(printf '%s' "$YOUBUBL_AUTH_DOMAIN" | sed -E 's#^(https?://[^/]+).*#\1#') ;;
  *) auth="https://${YOUBUBL_AUTH_DOMAIN%%/*}" ;;
esac
printf '%s' "$auth" | grep -Eq '^https?://[A-Za-z0-9.-]+(:[0-9]+)?$' ||
  fail "YOUBUBL_AUTH_DOMAIN must be an origin or host, got: $auth"

mkdir -p /tmp/config

cat > /tmp/config/config.json <<JSON
{
  "authDomain": "$(json_string "$YOUBUBL_AUTH_DOMAIN")",
  "authClientId": "$(json_string "$YOUBUBL_AUTH_CLIENT_ID")",
  "authAudience": "$(json_string "$YOUBUBL_AUTH_AUDIENCE")"
}
JSON

csp="default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' $auth; frame-src $auth; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"
cat > /tmp/config/security-headers.conf <<EOF2
add_header Content-Security-Policy "$csp" always;
add_header Strict-Transport-Security "max-age=31536000" always;
add_header X-Content-Type-Options "nosniff" always;
add_header X-Frame-Options "DENY" always;
add_header Referrer-Policy "strict-origin-when-cross-origin" always;
add_header Permissions-Policy "camera=(), microphone=(), geolocation=()" always;
EOF2

exec "$@"
