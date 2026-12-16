# Deploying to homesrv (canter.wedding)

The whole site is one container; Caddy proxies to it. Until launch, the
splash gate is on: every page shows "coming soon" with a password field, and
the right password unlocks the full site for 30 days via a signed cookie.

## 1. Secrets
On the server, in the `homesrv` directory:

```sh
mkdir -p secrets && chmod 700 secrets
# Password hash: run scripts/hash-password.sh (from the nuptials repo; needs htpasswd)
../nuptials/scripts/hash-password.sh > secrets/nuptials_gate_hash
# Cookie signing key
openssl rand -hex 32 > secrets/nuptials_session_key
chmod 600 secrets/nuptials_*
```

Add `secrets/` to `homesrv/.gitignore`. Changing either file and restarting
the container logs everyone out.

## 2. Compose service
Add to `homesrv/docker-compose.yaml` on `kicanter_net`. Do **not** publish a
host port; only Caddy talks to it, over the Docker network.

```yaml
services:
  nuptials:
    build: ../nuptials           # or image: git.kicanter.dev/<user>/nuptials:latest
    container_name: nuptials
    restart: always
    user: "${PUID}:${PGID}"      # so it can write the bind-mounted data dir
    environment:
      - GATE=on                  # set to off at launch
      - GATE_PASSWORD_HASH_FILE=/run/secrets/nuptials_gate_hash
      - GATE_SESSION_KEY_FILE=/run/secrets/nuptials_session_key
    secrets:
      - nuptials_gate_hash
      - nuptials_session_key
    volumes:
      - ./nuptials/data:/data    # SQLite lives here; back this up
    networks:
      - kicanter_net

secrets:
  nuptials_gate_hash:
    file: ./secrets/nuptials_gate_hash
  nuptials_session_key:
    file: ./secrets/nuptials_session_key
```

If the gate is on and the hash is missing, the container refuses to start
rather than serving the site publicly.

## 3. Caddy
Add `WEDDING_DOMAIN=canter.wedding` to `homesrv/.env` and to the caddy
service's `environment:`, then:

```caddyfile
{$WEDDING_DOMAIN} {
    encode zstd gzip
    reverse_proxy nuptials:4321
}

www.{$WEDDING_DOMAIN} {
    redir https://{$WEDDING_DOMAIN}{uri} permanent
}
```

## 4. DNS (Porkbun)
- `A` records for `canter.wedding` and `www.canter.wedding` pointing at the home IP.
- Enable API access for `canter.wedding` in Porkbun (it's per domain).
- Add both names to the ddclient domain line so they track IP changes.

## 5. Verify
From outside the server:

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/          # 401 (splash)
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/schedule  # 401 (splash)
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/healthz   # 200
```

Then open it in a browser and unlock with the password.

## Launch
Set `GATE=off` in compose and `docker compose up -d nuptials`. No rebuild.

## Before real guest data
Admin and RSVP-results routes need their own auth (the splash password is a
shared soft gate, not access control). Check that anonymous requests to them
are denied before putting guest data in the database.
