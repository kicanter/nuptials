// Package admin is the couple's private tools: an overview, the guest list
// (with CSV import and export), responses, and, as they're built, seating,
// gifts and email. One page per tool, sharing a nav.
//
// It has no login of its own and never shares the public listener. Two ways in:
//   - Handler: a Unix socket reached through an SSH tunnel (loopback in dev).
//     SSH is the access control; guard refuses anything that doesn't look like
//     it came through the tunnel.
//   - ProxyHandler: a second socket that only oauth2-proxy can reach, behind
//     admin.canter.wedding. The proxy signs people in (Cognito) and passes
//     their email; proxyGuard checks it against the allowlist again.
package admin

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"nuptials/src/qr"
	"nuptials/src/store"
)

//go:embed templates static
var embedded embed.FS

// A page in the admin nav. Pages with Soon set aren't built yet; they show
// what's planned.
type navItem struct {
	Path, Label, Soon string
}

var nav = []navItem{
	{"/", "Overview", ""},
	{"/guests", "Guests", ""},
	{"/responses", "Responses", ""},
	{"/seating", "Seating", "Tables with their shape and capacity, guests assigned to them with households kept together, and printable table lists and place cards. Once the venue and its layout are known."},
	{"/gifts", "Gifts", "What each household gave, and whether you've sent a thank-you note. It can import what the registry reports purchased."},
	{"/email", "Email", "Confirmations, reminders to households that haven't replied, and updates to everyone or just those attending, sent through Amazon SES. Every send is logged."},
}

type Admin struct {
	log    *slog.Logger
	store  *store.Store
	static fs.FS
	fs     fs.FS
	dev    bool
	names  string
	couple [2]string
	site   string // the public site's address, for RSVP links
}

// New serves the admin pages. static is the site's static files; couple is
// for the page title and the side a household is on; site is the public
// address the RSVP links and QR codes point at.
func New(log *slog.Logger, st *store.Store, static fs.FS, couple [2]string, site string, dev bool) *Admin {
	var fsys fs.FS = embedded
	if dev {
		fsys = os.DirFS("src/admin")
	}
	return &Admin{log: log, store: st, static: static, fs: fsys, dev: dev, names: couple[0] + " & " + couple[1], couple: couple, site: site}
}

// Handler serves the admin to the SSH tunnel.
func (a *Admin) Handler() http.Handler { return guard(a.routes()) }

// ProxyHandler serves the admin behind oauth2-proxy at host (e.g.
// admin.canter.wedding). Only requests for that host, from an email on the
// allowlist, get through. signOut is where the Sign out link goes.
func (a *Admin) ProxyHandler(host string, emails []string, signOut string) http.Handler {
	return proxyGuard(a.routes(), host, emails, signOut)
}

func (a *Admin) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(a.static)))
	mux.HandleFunc("GET /admin.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, a.fs, "static/admin.css")
	})
	mux.HandleFunc("GET /{$}", a.overview)
	mux.HandleFunc("GET /guests", a.guests)
	mux.HandleFunc("GET /responses", a.responses)
	for _, item := range nav {
		if item.Soon != "" {
			mux.HandleFunc("GET "+item.Path, a.soon(item))
		}
	}
	mux.HandleFunc("GET /guests/new", a.newHousehold)
	mux.HandleFunc("POST /guests", a.createHousehold)
	mux.HandleFunc("GET /guests/{id}", a.editHousehold)
	mux.HandleFunc("POST /guests/{id}", a.updateHousehold)
	mux.HandleFunc("POST /guests/{id}/delete", a.deleteHousehold)
	mux.HandleFunc("POST /import", a.importPreview)
	mux.HandleFunc("POST /import/apply", a.importApply)
	mux.HandleFunc("GET /guests/{id}/qr.svg", a.qrCode("svg"))
	mux.HandleFunc("GET /guests/{id}/qr.png", a.qrCode("png"))
	mux.HandleFunc("GET /export/qr.zip", a.qrZip)
	mux.HandleFunc("GET /export/households.csv", a.export(func(w io.Writer, hs []store.Household) error {
		return store.ExportSheet(w, hs, a.rsvpLink)
	}, "households"))
	mux.HandleFunc("GET /export/guests.csv", a.export(store.ExportGuests, "guests"))
	return mux
}

// guard turns away anything that didn't come through the tunnel.
//   - Host must be loopback: a web page can't use DNS rebinding to read
//     the admin through a visitor's browser.
//   - Changes must come from the admin page itself: another site open in the
//     same browser can't submit forms here (CSRF).
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secureHeaders(w)
		if !loopbackHost(r.Host) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// proxyGuard lets through requests oauth2-proxy has signed in. The proxy is
// the only thing that can reach this listener and it sets X-Forwarded-Email
// itself, but the allowlist is checked here too, so a proxy misconfigured to
// let anyone sign in still lets no one else in. Host must be the admin's own
// name, and changes must come from the admin page (CSRF), as in guard.
func proxyGuard(next http.Handler, host string, emails []string, signOut string) http.Handler {
	allowed := map[string]bool{}
	for _, e := range emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			allowed[e] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secureHeaders(w)
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		email := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Email")))
		if len(allowed) == 0 || !allowed[email] || !strings.EqualFold(stripPort(r.Host), host) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user{email, signOut})))
	})
}

type userKey struct{}

// user is who signed in through the proxy; the tunnel has no user.
type user struct{ Email, SignOut string }

func secureHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Cache-Control", "no-store")
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func loopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "":
		// Older browsers: fall back to Origin, which they send on POST.
		o, err := url.Parse(r.Header.Get("Origin"))
		return err == nil && o.Host == r.Host
	}
	return false
}

// pageData is what every page gets; each page fills in what it shows.
type pageData struct {
	Names, Path, Title string
	Nav                []navItem
	Flash, Error       string
	Couple             [2]string
	RSVPLink           string // the household form: its link, as printed
	User               user   // signed in through the proxy; empty over the tunnel

	Households []store.Household
	Totals     store.Totals
	Recent     []store.Household // overview: latest replies first
	Attending  []guestRow        // responses
	Declined   []guestRow
	Soon       string // pages not built yet: what's planned

	// The household form.
	H          store.Household
	FormGuests []store.Guest // its guests plus blank rows for adding
	Problems   []string
	Warnings   []string
	Seats      string // as typed, blank for open
	Emails     string
	Phones     string
	Groups     string

	// The import preview.
	Plan store.ImportPlan
	CSV  string
}

type guestRow struct {
	Household string
	Guest     store.Guest
}

func (a *Admin) page(r *http.Request, path, title string) pageData {
	q := r.URL.Query()
	u, _ := r.Context().Value(userKey{}).(user)
	return pageData{Names: a.names, Path: path, Title: title, Nav: nav, Couple: a.couple, User: u, Flash: q.Get("flash"), Error: q.Get("error")}
}

// load fills in the guest list and its totals.
func (a *Admin) load(w http.ResponseWriter, r *http.Request, d *pageData) bool {
	hs, err := a.store.Households(r.Context())
	if err != nil {
		a.fail(w, err)
		return false
	}
	d.Households, d.Totals = hs, store.Tally(hs)
	return true
}

func (a *Admin) overview(w http.ResponseWriter, r *http.Request) {
	d := a.page(r, "/", "Overview")
	if !a.load(w, r, &d) {
		return
	}
	for _, h := range d.Households {
		if !h.RespondedAt.IsZero() {
			d.Recent = append(d.Recent, h)
		}
	}
	slices.SortFunc(d.Recent, func(x, y store.Household) int { return y.RespondedAt.Compare(x.RespondedAt) })
	d.Recent = d.Recent[:min(len(d.Recent), 10)]
	a.render(w, "overview", d)
}

func (a *Admin) guests(w http.ResponseWriter, r *http.Request) {
	d := a.page(r, "/guests", "Guests")
	if a.load(w, r, &d) {
		a.render(w, "guests", d)
	}
}

func (a *Admin) responses(w http.ResponseWriter, r *http.Request) {
	d := a.page(r, "/responses", "Responses")
	if !a.load(w, r, &d) {
		return
	}
	for _, h := range d.Households {
		for _, g := range h.Guests {
			switch g.Status() {
			case "yes":
				d.Attending = append(d.Attending, guestRow{h.Name, g})
			case "no":
				d.Declined = append(d.Declined, guestRow{h.Name, g})
			}
		}
	}
	a.render(w, "responses", d)
}

func (a *Admin) soon(item navItem) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d := a.page(r, item.Path, item.Label)
		d.Soon = item.Soon
		a.render(w, "soon", d)
	}
}

// blankGuests is how many empty rows the form offers for adding guests.
const blankGuests = 3

// showForm renders the add/edit form for h, with any problems from saving it.
func (a *Admin) showForm(w http.ResponseWriter, r *http.Request, h store.Household, seats string, problems, warnings []string) {
	title := "Add a household"
	if h.ID != 0 {
		title = h.Name
	}
	d := a.page(r, "/guests", title)
	d.H, d.Problems, d.Warnings, d.Seats = h, problems, warnings, seats
	d.Emails, d.Phones, d.Groups = strings.Join(h.Emails, "\n"), strings.Join(h.Phones, "\n"), strings.Join(h.Groups, ", ")
	d.FormGuests = append(slices.Clone(h.Guests), make([]store.Guest, blankGuests)...)
	if h.Code != "" {
		d.RSVPLink = a.rsvpLink(h.Code)
	}
	if len(problems) > 0 {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	a.render(w, "household", d)
}

func (a *Admin) newHousehold(w http.ResponseWriter, r *http.Request) {
	a.showForm(w, r, store.Household{Country: "United States"}, "", nil, nil)
}

func (a *Admin) editHousehold(w http.ResponseWriter, r *http.Request) {
	h, ok := a.household(w, r)
	if !ok {
		return
	}
	seats := ""
	if h.Seats != nil {
		seats = strconv.Itoa(*h.Seats)
	}
	_, warnings := h.Clean()
	a.showForm(w, r, h, seats, nil, warnings)
}

// household loads the household named in the path, or answers 404.
func (a *Admin) household(w http.ResponseWriter, r *http.Request) (store.Household, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return store.Household{}, false
	}
	h, err := a.store.Household(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return h, false
	}
	if err != nil {
		a.fail(w, err)
		return h, false
	}
	return h, true
}

func (a *Admin) createHousehold(w http.ResponseWriter, r *http.Request) {
	h, seats, problems := readForm(r, store.Household{})
	more, warnings := h.Clean()
	if problems = append(problems, more...); len(problems) > 0 {
		a.showForm(w, r, h, seats, problems, warnings)
		return
	}
	if err := a.store.Add(r.Context(), &h); err != nil {
		a.fail(w, err)
		return
	}
	a.log.Info("household added", "code", h.Code)
	toGuests(w, r, "flash", fmt.Sprintf("Added %s (code %s).", h.Name, h.Code))
}

func (a *Admin) updateHousehold(w http.ResponseWriter, r *http.Request) {
	cur, ok := a.household(w, r)
	if !ok {
		return
	}
	h, seats, problems := readForm(r, cur)
	more, warnings := h.Clean()
	if problems = append(problems, more...); len(problems) > 0 {
		a.showForm(w, r, h, seats, problems, warnings)
		return
	}
	if err := a.store.Save(r.Context(), h); err != nil {
		a.fail(w, err)
		return
	}
	a.log.Info("household saved", "code", h.Code)
	toGuests(w, r, "flash", "Saved "+h.Name+".")
}

func (a *Admin) deleteHousehold(w http.ResponseWriter, r *http.Request) {
	h, ok := a.household(w, r)
	if !ok {
		return
	}
	if r.FormValue("confirm") != "yes" {
		http.Redirect(w, r, fmt.Sprintf("/guests/%d?", h.ID)+url.Values{"error": {"Tick the box to confirm deleting " + h.Name + "."}}.Encode(), http.StatusSeeOther)
		return
	}
	if err := a.store.Delete(r.Context(), h.ID); err != nil {
		a.fail(w, err)
		return
	}
	a.log.Info("household deleted", "code", h.Code)
	toGuests(w, r, "flash", "Deleted "+h.Name+".")
}

// readForm reads the household form over cur, the household as saved (or
// empty when adding). Guests keep their ids, so replies stay with the right
// person; ticked rows are removed.
func readForm(r *http.Request, cur store.Household) (store.Household, string, []string) {
	h := cur
	f := r.FormValue
	h.Name, h.AddressedTo = f("name"), f("addressed_to")
	h.Emails, h.Phones, h.Groups = store.SplitList(f("emails")), store.SplitList(f("phones")), store.SplitList(f("groups"))
	h.Address1, h.Address2, h.City, h.State, h.Zip, h.Country = f("address1"), f("address2"), f("city"), f("state"), f("zip"), f("country")
	h.Side, h.Notes = f("side"), f("notes")
	h.SaveTheDateSent, h.InvitationSent = f("save_the_date_sent"), f("invitation_sent")
	h.AddressConfirmed = f("address_confirmed") == "yes"

	var problems []string
	seats := strings.TrimSpace(f("seats"))
	h.Seats = nil
	if seats != "" {
		n, err := strconv.Atoi(seats)
		if err != nil {
			problems = append(problems, "seats should be a whole number, or blank for open")
		} else {
			h.Seats = &n
		}
	}

	saved := map[int64]store.Guest{}
	for _, g := range cur.Guests {
		saved[g.ID] = g
	}
	h.Guests = nil
	rows, _ := strconv.Atoi(f("guest_rows"))
	for i := range min(rows, 50) {
		p := fmt.Sprintf("g%d.", i)
		if f(p+"remove") == "yes" {
			continue
		}
		var g store.Guest
		if id, err := strconv.ParseInt(f(p+"id"), 10, 64); err == nil {
			var ok bool
			if g, ok = saved[id]; !ok {
				continue // not this household's guest
			}
		}
		g.Name, g.Child, g.Meal, g.Dietary = f(p+"name"), f(p+"child") == "yes", f(p+"meal"), f(p+"dietary")
		switch f(p + "reply") {
		case "yes":
			g.Attending = ptr(true)
		case "no":
			g.Attending = ptr(false)
		default:
			g.Attending = nil
		}
		h.Guests = append(h.Guests, g)
	}
	return h, seats, problems
}

func ptr[T any](v T) *T { return &v }

// importPreview reads the uploaded sheet and shows what importing it would do.
func (a *Admin) importPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	f, _, err := r.FormFile("csv")
	if err != nil {
		toGuests(w, r, "error", "Choose a CSV file to import.")
		return
	}
	defer f.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(f); err != nil {
		toGuests(w, r, "error", "Couldn't read that file.")
		return
	}
	p, err := a.store.PlanImport(r.Context(), bytes.NewReader(buf.Bytes()))
	if err != nil {
		toGuests(w, r, "error", "Nothing was imported. "+err.Error())
		return
	}
	d := a.page(r, "/guests", "Import preview")
	d.Plan, d.CSV = p, buf.String()
	a.render(w, "import", d)
}

func (a *Admin) importApply(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := r.ParseForm(); err != nil {
		toGuests(w, r, "error", "Couldn't read the import.")
		return
	}
	choose := store.ImportChoices{AddDuplicates: map[int]bool{}, Remove: map[string]bool{}, RemoveReplied: r.FormValue("remove_replied") == "yes"}
	for _, v := range r.Form["dup"] {
		if n, err := strconv.Atoi(v); err == nil {
			choose.AddDuplicates[n] = true
		}
	}
	for _, v := range r.Form["remove"] {
		choose.Remove[v] = true
	}
	res, err := a.store.ApplyImport(r.Context(), strings.NewReader(r.FormValue("csv")), choose)
	if err != nil {
		toGuests(w, r, "error", "Nothing was imported. "+err.Error())
		return
	}
	a.log.Info("guest list imported", "added", res.Added, "updated", res.Updated, "removed", res.Removed, "skipped", res.Skipped)
	msg := fmt.Sprintf("Added %d, updated %d, removed %d.", res.Added, res.Updated, res.Removed)
	if res.Skipped > 0 {
		msg += fmt.Sprintf(" Left out %d possible %s.", res.Skipped, plural(res.Skipped, "duplicate", "duplicates"))
	}
	if res.Added > 0 {
		msg += " Export households to copy the new codes into the sheet."
	}
	toGuests(w, r, "flash", msg)
}

func (a *Admin) rsvpLink(code string) string { return qr.Link(a.site, code) }

// qrCode serves a household's QR code, named for the household so a folder
// of downloads stays readable.
func (a *Admin) qrCode(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h, ok := a.household(w, r)
		if !ok {
			return
		}
		body, ctype, err := qrFile(kind, qr.URL(a.site, h.Code))
		if err != nil {
			a.fail(w, err)
			return
		}
		w.Header().Set("Content-Type", ctype)
		if r.URL.Query().Has("download") {
			w.Header().Set("Content-Disposition", `attachment; filename="`+fileName(h)+"."+kind+`"`)
		}
		w.Write(body)
	}
}

func qrFile(kind, text string) ([]byte, string, error) {
	if kind == "png" {
		b, err := qr.PNG(text)
		return b, "image/png", err
	}
	s, err := qr.SVG(text)
	return []byte(s), "image/svg+xml", err
}

// qrZip is every household's QR code, as SVG for print and PNG for anything
// that won't take SVG, plus a CSV of names, codes and links.
func (a *Admin) qrZip(w http.ResponseWriter, r *http.Request) {
	hs, err := a.store.Households(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var list bytes.Buffer // written last: a zip entry can't be added to after the next one starts
	cw := csv.NewWriter(&list)
	cw.Write([]string{"household", "addressed_to", "code", "rsvp_url", "file"})
	for _, h := range hs {
		name := fileName(h)
		cw.Write([]string{h.Name, h.AddressedTo, h.Code, a.rsvpLink(h.Code), name})
		for _, kind := range []string{"svg", "png"} {
			body, _, err := qrFile(kind, qr.URL(a.site, h.Code))
			if err != nil {
				a.fail(w, err)
				return
			}
			f, _ := zw.Create(kind + "/" + name + "." + kind)
			f.Write(body)
		}
	}
	cw.Flush()
	f, _ := zw.Create("codes.csv")
	f.Write(list.Bytes())
	if err := zw.Close(); err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="qr-codes-`+time.Now().Format("2006-01-02")+`.zip"`)
	w.Write(buf.Bytes())
}

// fileName is "Smith family - K7M2QX": the household's name made safe for a
// file name, then its code, so two households of one name don't collide.
func fileName(h store.Household) string {
	safe := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return -1
		}
		return r
	}, h.Name)
	return strings.TrimSpace(safe) + " - " + h.Code
}

func (a *Admin) export(write func(io.Writer, []store.Household) error, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hs, err := a.store.Households(r.Context())
		if err != nil {
			a.fail(w, err)
			return
		}
		var buf bytes.Buffer
		if err := write(&buf, hs); err != nil {
			a.fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`-`+time.Now().Format("2006-01-02")+`.csv"`)
		w.Write(buf.Bytes())
	}
}

// toGuests redirects to the guest list with a message (post/redirect/get, so
// a refresh doesn't submit twice).
func toGuests(w http.ResponseWriter, r *http.Request, kind, msg string) {
	http.Redirect(w, r, "/guests?"+url.Values{kind: {msg}}.Encode(), http.StatusSeeOther)
}

func (a *Admin) fail(w http.ResponseWriter, err error) {
	a.log.Error("admin", "err", err)
	http.Error(w, "Something went wrong; see the server log.", http.StatusInternalServerError)
}

var funcs = template.FuncMap{
	"plural": plural,
	"day": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format("Jan 2")
	},
	"join": strings.Join,
	"seats": func(h store.Household) string {
		if h.Seats == nil {
			return "open"
		}
		return strconv.Itoa(*h.Seats)
	},
	"pct": func(n, of int) string {
		if of == 0 {
			return "0"
		}
		return strconv.Itoa(n * 100 / of)
	},
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (a *Admin) render(w http.ResponseWriter, name string, data pageData) {
	t, err := a.parse(name)
	if err != nil {
		a.fail(w, err)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// parse reads the layout with one page, fresh each time: it's cheap, and in
// dev it means edits show up on refresh.
func (a *Admin) parse(name string) (*template.Template, error) {
	return template.New("").Funcs(funcs).ParseFS(a.fs, "templates/layout.html", "templates/"+name+".html")
}

// Check parses every page, so a broken template fails at startup.
func (a *Admin) Check() error {
	for _, name := range []string{"overview", "guests", "household", "import", "responses", "soon"} {
		if _, err := a.parse(name); err != nil {
			return err
		}
	}
	return nil
}
