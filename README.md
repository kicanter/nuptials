# nuptials

Self-hosted wedding site.

## Stack
- **Go standard library**: `net/http`, `html/template`, `embed`. Dependencies:
  `golang.org/x/crypto` (bcrypt, for the splash password) and
  `modernc.org/sqlite` (pure-Go SQLite, so the binary still builds without cgo).
- **Light JavaScript, no build step.** Light and dark mode follow the system
  setting via CSS; small inline scripts add the light/dark and motion switches
  (saved per browser) and the phone menu. `garden.js` draws the WebGL backdrop:
  leaf light by day, fireflies by night. It freezes when motion is off or the
  system asks for reduced motion, and the page works without it.
- **Fonts**: Cormorant Garamond and EB Garamond (SIL OFL), self-hosted.
- **homesrv**: runs as its own Docker stack behind homesrv's Caddy (see `docs/deploy.md`)

## Layout
```
src/
  main.go              config, gate, the public and admin servers, graceful shutdown
  gate/                pre-launch splash + shared-password unlock
  store/               guest list and RSVPs in SQLite; CSV import/export, totals
  admin/               the couple's guest list page, on its own private listener
  site/
    wedding.go         names, date, venue, events, travel, FAQ, registry, accent: edit here
    site.go            routes, rendering, middleware
    templates/         layout.html, home.html (every section), rsvp, notfound, splash
    static/            css, js (garden.js backdrop, countdown.js), fonts, icons, og.png
                       (link preview), robots.txt, site.webmanifest; embedded, served
                       at /static/ (icons, robots and manifest also at the root)
scripts/
  hash-password.sh     bcrypt hash for the splash password
compose.yaml           production stack on homesrv
deploy/
  nuptials.caddy       Caddy snippet (canter.wedding, www redirect)
  setup.sh             one-time server setup (dirs, gate secrets)
.github/workflows/     test, then deploy on push to main
docs/deploy.md         homesrv deploy and launch
```

The home page holds every section. `/schedule`, `/travel`, `/faq` and
`/registry` redirect to `/#<section>`, so each has a short link to share.
`/rsvp` is its own page.

## Dev
```sh
make dev     # full site at http://127.0.0.1:4321; template and CSS edits show on refresh
             # (?accent=blue previews the powder blue; ?brown=ganache|cocoa|mocha the browns)
make run     # full site at http://127.0.0.1:4321
make splash  # production behavior: splash gate on, password "dev"
make test
```

`make dev` also serves the admin at http://localhost:4322, with its database in
`data/nuptials.db` (gitignored). `/rsvp/thanks` previews the RSVP confirmation.

## Admin
The guest list, totals, and CSV import/export. It never shares the public
listener: in production it's a Unix socket reached over SSH (see
`docs/deploy.md`), so it has no login of its own. Import a guest list as CSV,
one row per invitation:

```csv
party,guests,max,email
The Smith family,Jane Smith; John Smith; Max Smith,3,jane@example.com
Alex Doe,Alex Doe,2,
```

## Search and previews
Every page sends `noindex` (meta tag and `X-Robots-Tag`), so the site never
shows up in search. `robots.txt` lets search engines in, so they can see that
`noindex`, and turns away AI crawlers. Link previews use `og.png` and the
`og:` tags in `layout.html`.

## Splash gate
On by default. Production shows "coming soon" until launch. Visitors with the
password unlock the full site. Local `make dev`/`make run` set `GATE=off`.
Generate a hash with `scripts/hash-password.sh`.
Deploy and launch steps: `docs/deploy.md`.
