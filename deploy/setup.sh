#!/bin/bash
# One-time server setup for the nuptials stack on homesrv: directories,
# splash-gate secrets, and the admin sign-in's secrets and allowlist. Run from a checkout of this repo on the server:
#   sudo deploy/setup.sh
# Re-running is safe; existing secrets are kept. To change the password,
# delete /opt/stacks/nuptials/secrets/gate_password_hash, re-run, then
# `docker restart nuptials`.
set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m'

if [ "$EUID" -ne 0 ]; then
    echo -e "${RED}Please run with sudo${NC}"
    exit 1
fi

if ! command -v caddy-site &>/dev/null || ! docker network inspect edge &>/dev/null; then
    echo -e "${RED}homesrv platform not found (caddy-site / edge network). Run homesrv's setup.sh first.${NC}"
    exit 1
fi

STACK_DIR="/opt/stacks/nuptials"
SECRETS_DIR="$STACK_DIR/secrets"
APP_UID=65532 # the distroless "nonroot" user the image runs as
REAL_USER=${SUDO_USER:-$USER}
cd "$(dirname "$0")/.."

echo -e "${BLUE}Creating $STACK_DIR...${NC}"
mkdir -p "$STACK_DIR/src"
chown "$REAL_USER:$REAL_USER" "$STACK_DIR" "$STACK_DIR/src" # deploys rsync into src/
install -d -o "$APP_UID" -g "$APP_UID" -m 750 "$STACK_DIR/data"
# The admin socket lives here. The app owns it; your group can connect (setgid,
# so the socket inherits the group), and nobody else can even list it.
install -d -o "$APP_UID" -g "$(id -gn "$REAL_USER")" -m 2770 "$STACK_DIR/run"
install -d -m 711 "$SECRETS_DIR" # compose (as you) must reach the files; only the app can read them

if [ ! -s "$SECRETS_DIR/gate_session_key" ]; then
    echo -e "${BLUE}Generating cookie signing key...${NC}"
    openssl rand -hex 32 >"$SECRETS_DIR/gate_session_key"
fi

if [ ! -s "$SECRETS_DIR/gate_password_hash" ]; then
    echo -e "${BLUE}Setting the splash password...${NC}"
    if command -v htpasswd &>/dev/null; then
        scripts/hash-password.sh >"$SECRETS_DIR/gate_password_hash"
    else
        echo "htpasswd isn't installed here. On your laptop, run scripts/hash-password.sh"
        printf 'and paste the hash: '
        read -r hash
        case "$hash" in
        '$2'*) printf '%s\n' "$hash" >"$SECRETS_DIR/gate_password_hash" ;;
        *) echo -e "${RED}That doesn't look like a bcrypt hash${NC}"; exit 1 ;;
        esac
    fi
fi

# admin.canter.wedding sign-in (nuptials-auth).
if [ ! -s "$SECRETS_DIR/admin_emails" ]; then
    echo -e "${BLUE}Who may sign in to admin.canter.wedding?${NC}"
    printf 'Email addresses, separated by spaces: '
    read -r -a emails
    [ "${#emails[@]}" -gt 0 ] || { echo -e "${RED}Need at least one address${NC}"; exit 1; }
    printf '%s\n' "${emails[@]}" >"$SECRETS_DIR/admin_emails"
fi
if [ ! -s "$SECRETS_DIR/oauth2_cookie_secret" ]; then
    openssl rand 32 >"$SECRETS_DIR/oauth2_cookie_secret" # raw bytes, as oauth2-proxy wants
fi
if [ ! -s "$SECRETS_DIR/oauth2_client_secret" ]; then
    echo -e "${BLUE}Cognito → App clients → nuptials-admin → Client secret (Show).${NC}"
    printf 'Paste it (hidden): '
    read -r -s client_secret
    echo
    [ -n "$client_secret" ] || { echo -e "${RED}No secret given${NC}"; exit 1; }
    printf '%s' "$client_secret" >"$SECRETS_DIR/oauth2_client_secret" # no trailing newline
fi

chown "$APP_UID:$APP_UID" "$SECRETS_DIR"/gate_* "$SECRETS_DIR"/admin_emails "$SECRETS_DIR"/oauth2_*
chmod 400 "$SECRETS_DIR"/gate_* "$SECRETS_DIR"/admin_emails "$SECRETS_DIR"/oauth2_*

echo -e "${GREEN}nuptials setup complete!${NC}"
echo -e "Next: push to main (or run the Deploy workflow) to build, start, and register the site."
