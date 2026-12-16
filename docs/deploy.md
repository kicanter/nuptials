# Deploying to homesrv

Not wired up yet. The whole site is one container; Caddy proxies to it.

## Compose service
Add to `homesrv/docker-compose.yaml` on `kicanter_net`. Do **not** publish a
host port; only Caddy talks to it, over the Docker network.

```yaml
nuptials:
  build: ../nuptials           # or image: git.kicanter.dev/<user>/nuptials:latest
  container_name: nuptials
  restart: always
  user: "${PUID}:${PGID}"      # so it can write the bind-mounted data dir
  volumes:
    - ./nuptials/data:/data    # SQLite lives here; back this up
  networks:
    - kicanter_net
```

## Caddy
```caddyfile
{$WEDDING_DOMAIN} {
    encode zstd gzip
    reverse_proxy nuptials:4321
}
```

Add `WEDDING_DOMAIN` to `homesrv/.env` and to Caddy's `environment:`, plus a
DNS record in Porkbun and `ddclient.conf`.

## Before going live
Admin and RSVP-results routes need auth that fails closed. Check that
anonymous requests to them are denied before putting real guest data in the
database.
