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
  store/               guest list and RSVPs in SQLite; parties, import preview, CSV export, totals
  admin/               the couple's guest list page, on its own private listener
  site/
    wedding.go         names, date, venue, events, travel, FAQ, registry, accent: edit here
    site.go            routes, rendering, middleware
    templates/         layout.html, home.html (every section), rsvp*, thanks, notfound, splash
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
`/rsvp` is its own page: guests find their invitation by name (with
suggestions) and confirm with the code on their card, or scan the card's QR,
which opens `/rsvp/<code>` directly. The code is what lets a party reply;
finding a party by name never does. Replies can change until `RSVPBy` in
`wedding.go`; `Meals` there turns on the meal question.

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
The guest list (add, edit and delete parties; record replies that came by
phone), totals, responses, and CSV import/export. It never shares the public
listener: in production it's a Unix socket reached over SSH, and
admin.canter.wedding behind oauth2-proxy with Cognito sign-in and an email
allowlist (see `docs/deploy.md`). It has no login of its own.

Each party gets a six-character code, its key. Import the guest list sheet
as CSV, one row per party:

```csv
party,addressed_to,adults,children,seats,emails,phones,address1,address2,city,state,zip,country,side,group,notes,code
Smith family,Mr. and Mrs. John Smith,Jane Smith; John Smith,Max Smith,4,jane@example.com,,1 Main St,,Austin,TX,78701,United States,Kieran,college,,
```

The import shows a preview first: new rows (possible duplicates need a tick),
changes to parties whose code matches, and parties missing from the
sheet (removed only if ticked). Imports never change replies. Export
parties afterwards and paste the codes into the sheet.

Each party's page shows its QR code (SVG for print, PNG), which opens
`canter.wedding/rsvp/<code>`; Guests → QR codes downloads them all, with a CSV
of codes and links. The parties export has an `rsvp_url` column for print
shops and mail merge.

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
