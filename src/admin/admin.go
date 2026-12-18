// Package admin is the couple's private view of the guest list: totals, every
// party and guest, and CSV import and export.
//
// It has no login of its own. It runs on a separate listener that never faces
// the internet: a Unix socket on the server, reached through an SSH tunnel, or
// loopback in dev. SSH is the access control. The handler still refuses
// requests that don't look like they came from that tunnel (see guard).
package admin

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"nuptials/src/store"
)

//go:embed templates
var embedded embed.FS

type Admin struct {
	log    *slog.Logger
	store  *store.Store
	static fs.FS
	fs     fs.FS
	dev    bool
	names  string
}

// New serves the admin pages. static is the site's static files; names is the
// couple, for the page title.
func New(log *slog.Logger, st *store.Store, static fs.FS, names string, dev bool) *Admin {
	var fsys fs.FS = embedded
	if dev {
		fsys = os.DirFS("src/admin")
	}
	return &Admin{log: log, store: st, static: static, fs: fsys, dev: dev, names: names}
}

func (a *Admin) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(a.static)))
	mux.HandleFunc("GET /{$}", a.dashboard)
	mux.HandleFunc("POST /import", a.importCSV)
	mux.HandleFunc("GET /export.csv", a.exportCSV)
	return guard(mux)
}

// guard turns away anything that didn't come through the tunnel.
//   - Host must be loopback: a web page can't use DNS rebinding to read
//     the admin through a visitor's browser.
//   - Changes must come from the admin page itself: another site open in the
//     same browser can't submit forms here (CSRF).
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Cache-Control", "no-store")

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

type dashboardData struct {
	Names   string
	Parties []store.Party
	Totals  store.Totals
	Flash   string
	Error   string
}

func (a *Admin) dashboard(w http.ResponseWriter, r *http.Request) {
	parties, err := a.store.Parties(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	q := r.URL.Query()
	a.render(w, "dashboard", dashboardData{
		Names:   a.names,
		Parties: parties,
		Totals:  store.Tally(parties),
		Flash:   q.Get("flash"),
		Error:   q.Get("error"),
	})
}

func (a *Admin) importCSV(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	f, _, err := r.FormFile("csv")
	if err != nil {
		back(w, r, "error", "Choose a CSV file to import.")
		return
	}
	defer f.Close()
	res, err := a.store.ImportCSV(r.Context(), f)
	if err != nil {
		back(w, r, "error", "Nothing was imported. "+err.Error())
		return
	}
	a.log.Info("guest list imported", "added", res.Added, "skipped", len(res.Skipped))
	msg := fmt.Sprintf("Added %d %s.", res.Added, plural(res.Added, "party", "parties"))
	if n := len(res.Skipped); n > 0 {
		msg += fmt.Sprintf(" %d already on the list, left as they were: %s.", n, strings.Join(res.Skipped, ", "))
	}
	back(w, r, "flash", msg)
}

func (a *Admin) exportCSV(w http.ResponseWriter, r *http.Request) {
	parties, err := a.store.Parties(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	var buf bytes.Buffer
	if err := store.ExportCSV(&buf, parties); err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="guests-`+time.Now().Format("2006-01-02")+`.csv"`)
	w.Write(buf.Bytes())
}

// back redirects to the dashboard with a message (post/redirect/get, so a
// refresh doesn't import twice).
func back(w http.ResponseWriter, r *http.Request, kind, msg string) {
	http.Redirect(w, r, "/?"+url.Values{kind: {msg}}.Encode(), http.StatusSeeOther)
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
	"open": func(p store.Party) int { return p.MaxGuests - len(p.Guests) },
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

func (a *Admin) render(w http.ResponseWriter, name string, data any) {
	t, err := template.New("").Funcs(funcs).ParseFS(a.fs, "templates/"+name+".html")
	if err != nil {
		a.fail(w, err)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// Check parses the templates, so a broken one fails at startup.
func (a *Admin) Check() error {
	_, err := template.New("").Funcs(funcs).ParseFS(a.fs, "templates/*.html")
	return err
}
