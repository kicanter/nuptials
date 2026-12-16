# Deploying to homesrv (canter.wedding)

nuptials runs as its own stack on [homesrv](https://github.com/kicanter/homesrv),
like kicanter.dev and Forgejo. homesrv provides Caddy (TLS, routing), the
`edge` network, and `caddy-site`; nothing in homesrv changes for this site.

Until launch the splash gate is on: every page shows "coming soon" with a
password field, and the right password unlocks the full site for 30 days.

## How a deploy works
Pushing to `main` runs `.github/workflows/deploy.yaml`:

1. `make vet test`
1. rsync the repo to `/opt/stacks/nuptials/src` on the server
1. `docker compose -f /opt/stacks/nuptials/src/compose.yaml up -d --build`
1. `caddy-site install nuptials .../deploy/nuptials.caddy` (`canter.wedding`, plus `www` → apex)

On the server:

```
/opt/stacks/nuptials/
  src/       this repo (replaced on every deploy)
  data/      SQLite (kept across deploys; back it up)
  secrets/   gate_password_hash, gate_session_key
```

## First-time setup
1. **homesrv migration done** (`caddy-site` and the `edge` network exist).
1. **Server:** clone this repo anywhere and run `sudo deploy/setup.sh`. It
   creates the directories and secrets, and asks for the splash password
   (or a hash from `scripts/hash-password.sh` if `htpasswd` isn't installed).
1. **DNS (Porkbun):** point `canter.wedding` at the server: an `ALIAS` to your
   dynamic host (e.g. `home.kicanter.dev`), or add it to homesrv's `DDNS_HOSTS`
   (enable Porkbun API access for the domain). `www.canter.wedding`: `CNAME` to
   the same host.
1. **GitHub repo settings → Secrets and variables → Actions:**
   - secrets: `SERVER_SSH_PRIVATE_KEY`, `SERVER_USER`, `SERVER_KNOWN_HOSTS`
     (same values as kicanter.dev)
   - variables: `SERVER_HOST` (e.g. `kicanter.dev`, matching the host in
     `SERVER_KNOWN_HOSTS`), `SERVER_SSH_PORT`
1. **Push to `main`** (or run the Deploy workflow).

## Verify
From outside the server:

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/          # 401 (splash)
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/schedule  # 401 (splash)
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/healthz   # 200
curl -s -o /dev/null -w '%{http_code}\n' https://www.canter.wedding/      # 308 → apex
```

Then open it in a browser and unlock with the password.

## Changing the password
On the server: delete `/opt/stacks/nuptials/secrets/gate_password_hash`, re-run
`sudo deploy/setup.sh`, then `docker restart nuptials`. Replacing the session
key the same way logs everyone out.

## Launch
Set `GATE=off` in `compose.yaml` and push. No other changes.

## Backups
Everything stateful is in `/opt/stacks/nuptials/data`. Copy it offsite
regularly (e.g. `sqlite3 nuptials.db ".backup ..."` or Litestream) before real
RSVPs arrive.

## Before real guest data
Admin and RSVP-results routes need their own auth (the splash password is a
shared soft gate, not access control). Check that anonymous requests to them
are denied before putting guest data in the database.
