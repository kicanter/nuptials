# nuptials

Self-hosted wedding site.

## Stack
- **Go `net/http`**: routing, static files, server
- **templ**: type-checked HTML components for pages and htmx fragments
- **htmx 4.0.2**: vendored as `src/static/js/htmx.min.js`; partial page updates without a JS framework
- **goldmark**: Markdown for FAQ answers
- **SQLite** (`modernc.org/sqlite`, pure Go): guests and RSVPs
- **homesrv**: runs as its own Docker stack behind homesrv's Caddy (see `docs/deploy.md`)

## Layout
```
src/
  main.go              config, DB, http.Server, graceful shutdown
  content/             wedding.go (names, date, venue, events, registry: edit first)
    faq/               NN-slug.md, first line "# Question"
  gate/                pre-launch splash + shared-password unlock
  server/              routes, handlers, middleware
  static/              css, js (htmx), favicon; embedded, served at /static/
  views/               *.templ components (layout + pages)
scripts/
  hash-password.sh     bcrypt hash for the splash password
compose.yaml           production stack on homesrv
deploy/
  nuptials.caddy       Caddy snippet (canter.wedding, www redirect)
  setup.sh             one-time server setup (dirs, gate secrets)
.github/workflows/     test, then deploy on push to main
docs/deploy.md         homesrv deploy, launch, backups
```

The SQLite DB lives in `data/` (or `DATABASE_PATH`), created on first run. It's
gitignored and never committed: it holds guest data and lives on the server.

Generated `*_templ.go` files are gitignored; `make` targets regenerate them.

## Dev
```sh
make dev     # full site, live reload at http://127.0.0.1:7331
make run     # full site at http://127.0.0.1:4321
make splash  # production behavior: splash gate on, password "dev"
make test
```

## Splash gate
On by default. Production shows "coming soon" until launch. Visitors with the
password unlock the full site. Local `make dev`/`make run` set `GATE=off`.
Generate a hash with `scripts/hash-password.sh`.
Deploy and launch steps: `docs/deploy.md`.
