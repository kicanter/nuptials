# nuptials

Self-hosted wedding site.

## Stack
- **Go `net/http`**: routing, static files, server
- **templ**: type-checked HTML components for pages and htmx fragments
- **htmx 4.0.2**: vendored as `static/js/htmx.min.js`; partial page updates without a JS framework
- **goldmark**: Markdown for FAQ answers
- **SQLite** (`modernc.org/sqlite`, pure Go): guests and RSVPs
- **Caddy** on homesrv proxies to the container (see `docs/deploy.md`)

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
docs/deploy.md         homesrv deploy
```

The SQLite DB lives in `data/` (or `DATABASE_PATH`), created on first run. It's
gitignored and never committed: it holds guest data and lives on the server.

Generated `*_templ.go` files are gitignored; `make` targets regenerate them.

## Dev
```sh
make dev     # live reload at http://127.0.0.1:7331
make build   # bin/nuptials
make vet
```
