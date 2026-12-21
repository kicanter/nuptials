# Deploying to homesrv (canter.wedding)

nuptials runs as its own stack on [homesrv](https://github.com/kicanter/homesrv),
like kicanter.dev and Forgejo. homesrv provides Caddy (TLS, routing), the
`edge` network, and `caddy-site`; nothing in homesrv changes for this site.

Until launch the splash gate is on: every page shows "coming soon" with a
password field, and the right password unlocks the full site for 1 day.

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
  secrets/   gate_password_hash, gate_session_key
  data/      nuptials.db: the guest list and RSVPs (back this up)
  run/       admin.sock: the admin page, reachable only over SSH
```

## First-time setup
1. **homesrv migration done** (`caddy-site` and the `edge` network exist).
1. **Server:** clone this repo anywhere and run `sudo deploy/setup.sh`. It
   creates the directories and secrets, and asks for the splash password
   (or a hash from `scripts/hash-password.sh` if `htpasswd` isn't installed).
1. **DNS (Porkbun):** enable API access for `canter.wedding` and add it to
   homesrv's `DDNS_HOSTS` so ddclient keeps its `A` record current (see
   homesrv's README). Add a `CNAME` from `www.canter.wedding` to
   `canter.wedding`.
1. **GitHub repo settings → Secrets and variables → Actions:**
   - secrets: `SERVER_SSH_PRIVATE_KEY`, `SERVER_USER`, `SERVER_KNOWN_HOSTS`
     (same values as kicanter.dev)
   - variables: `SERVER_HOST` (e.g. `kicanter.dev`, matching the host in
     `SERVER_KNOWN_HOSTS`), `SERVER_SSH_PORT`
1. **Push to `main`** (or run the Deploy workflow).

## Verify
From outside the server:

```sh
curl -s https://canter.wedding/ | grep -c 'name="password"'               # 1 (splash)
curl -s https://canter.wedding/rsvp | grep -c 'name="password"'           # 1 (splash)
curl -s -o /dev/null -w '%{http_code}\n' https://canter.wedding/healthz   # 200
curl -s -o /dev/null -w '%{http_code}\n' https://www.canter.wedding/      # 301 → apex
```

The splash answers 200, not 401, so link previews (iMessage, Slack, ...) still
show the title and image. Check a preview with any link debugger, then open it
in a browser and unlock with the password.

## Changing the password
On the server: delete `/opt/stacks/nuptials/secrets/gate_password_hash`, re-run
`sudo deploy/setup.sh`, then `docker restart nuptials`. Replacing the session
key the same way logs everyone out.

## Launch
Set `GATE=off` in `compose.yaml` and push. No other changes.

## Admin
The admin page (guest list, responses, CSV import and export) has no public
address. The app serves it on a Unix socket, `/opt/stacks/nuptials/run/admin.sock`,
which only your user's group can open. SSH forwards a local port to it:

```sh
ssh -N -L 4322:/opt/stacks/nuptials/run/admin.sock kieran@kicanter.dev
```

Then open http://localhost:4322 and press Ctrl-C in the terminal when done.
Your SSH key is the login. Anyone else who needs it (Larissa) needs an SSH
account on the server in your group.

The page refuses requests whose host isn't `localhost`, and form posts that
come from another site, so a web page open in the same browser can't read or
change it.

If `run/` is missing (setup predates the admin), re-run `sudo deploy/setup.sh`
and `docker restart nuptials`. Until then the site runs and the log says
"admin unavailable".

## Backups
`/opt/stacks/nuptials/data/nuptials.db` holds the guest list and every RSVP.
Back it up offsite (e.g. Litestream, or a scheduled `sqlite3 ... .backup`)
before real RSVPs arrive. Admin → Guests → Export households is a quick manual snapshot.
