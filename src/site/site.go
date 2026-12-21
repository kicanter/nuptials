// Package site serves the wedding site: one home page with every section,
// an RSVP page, and the embedded static files.
package site

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nuptials/src/store"
)

//go:embed templates static
var embedded embed.FS

// Sections of the home page. /<id> redirects to /#<id>, so each one has a short
// URL to share.
type section struct{ ID, Label string }

var sections = []section{
	{"schedule", "The Day"},
	{"travel", "Travel"},
	{"faq", "FAQ"},
	{"registry", "Registry"},
}

type Site struct {
	log *slog.Logger
	fs  fs.FS
	dev bool // read templates and static files from disk on every request
}

// New serves from the embedded files, or from src/site on disk when dev is set
// so template and CSS edits show up on refresh.
func New(log *slog.Logger, dev bool) *Site {
	var fsys fs.FS = embedded
	if dev {
		fsys = os.DirFS("src/site")
	}
	return &Site{log: log, fs: fsys, dev: dev}
}

// Static is the site's static files (CSS, fonts, icons), for the admin pages
// to share the same look.
func (s *Site) Static() fs.FS {
	static, _ := fs.Sub(s.fs, "static")
	return static
}

// codeRe is a household code, as the store makes them.
var codeRe = regexp.MustCompile(`^[` + store.CodeAlphabet + `]{6}$`)

// Wrapper guards the routes, e.g. the pre-launch gate. nil means none.
type Wrapper interface {
	Wrap(http.Handler) http.Handler
}

func (s *Site) Handler(gate Wrapper) http.Handler {
	mux := http.NewServeMux()

	static, _ := fs.Sub(s.fs, "static")
	var files http.Handler = http.StripPrefix("/static/", http.FileServerFS(static))
	if s.dev {
		files = noCache(files)
	}
	mux.Handle("GET /static/", files)

	mux.HandleFunc("GET /{$}", s.page("home", http.StatusOK))
	mux.HandleFunc("GET /rsvp", s.page("rsvp", http.StatusOK))
	// A household's link, from the QR code on its invitation. Codes arrive in
	// upper case from the QR; any case works. The form that uses the code
	// comes with the RSVP; until then it's the RSVP page.
	rsvp, notFound := s.page("rsvp", http.StatusOK), s.page("notfound", http.StatusNotFound)
	mux.HandleFunc("GET /rsvp/{code}", func(w http.ResponseWriter, r *http.Request) {
		if !codeRe.MatchString(strings.ToUpper(r.PathValue("code"))) {
			notFound(w, r)
			return
		}
		rsvp(w, r)
	})
	// The confirmation a guest lands on after replying. Until the RSVP form
	// exists it's only reachable in dev, to preview it (and its petals).
	if s.dev {
		mux.HandleFunc("GET /rsvp/thanks", s.page("thanks", http.StatusOK))
	}
	for _, sec := range sections {
		mux.Handle("GET /"+sec.ID, http.RedirectHandler("/#"+sec.ID, http.StatusFound))
	}
	// Browsers and apps ask for these at the root, whatever the page links.
	for path, file := range rootFiles {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, s.fs, file)
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("/", s.page("notfound", http.StatusNotFound))

	var h http.Handler = mux
	if gate != nil {
		h = gate.Wrap(h)
	}
	return s.logRequests(secureHeaders(h))
}

type pageData struct {
	W        Wedding
	Sections []section
	Accent   string
	Brown    string // dev preview only
	Next     string // splash: where to go after unlocking
	Error    string // splash
}

func (s *Site) data(r *http.Request) pageData {
	d := pageData{W: Details, Sections: sections, Accent: Details.Accent}
	// Preview locally with ?accent=blue and ?brown=ganache|cocoa|mocha.
	if s.dev && r != nil {
		if a := r.URL.Query().Get("accent"); a != "" {
			d.Accent = a
		}
		d.Brown = r.URL.Query().Get("brown")
	}
	return d
}

func (s *Site) page(name string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.render(w, status, name, "layout", s.data(r))
	}
}

// Splash renders the pre-launch page; the gate calls it.
func (s *Site) Splash(w http.ResponseWriter, r *http.Request, status int, next, msg string) {
	d := s.data(r)
	d.Next, d.Error = next, msg
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, status, "splash", "splash", d)
}

var funcs = template.FuncMap{
	"date": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format("Monday, January 2, 2006")
	},
	"countdown": countdown,
	"iso":       func(t time.Time) string { return t.Format("2006-01-02") },
	"time": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format("3:04 PM")
	},
}

// Go doesn't know the web app manifest's type; browsers want it exact.
func init() { mime.AddExtensionType(".webmanifest", "application/manifest+json") }

// rootFiles are served at the site root, where browsers, iOS and crawlers
// look for them without being told.
var rootFiles = map[string]string{
	"/favicon.ico":                      "static/icons/favicon.ico",
	"/apple-touch-icon.png":             "static/icons/apple-touch-icon.png",
	"/apple-touch-icon-precomposed.png": "static/icons/apple-touch-icon.png",
	"/robots.txt":                       "static/robots.txt",
	"/site.webmanifest":                 "static/site.webmanifest",
}

// countdown is the line under the date: "889 days to go", "Tomorrow",
// "Today's the day", then nothing once it's past. countdown.js keeps it current.
func countdown(t time.Time) string {
	switch n := daysUntil(t); {
	case n < 0:
		return ""
	case n == 0:
		return "Today's the day"
	case n == 1:
		return "Tomorrow"
	default:
		s := strconv.Itoa(n)
		for i := len(s) - 3; i > 0; i -= 3 {
			s = s[:i] + "," + s[i:]
		}
		return s + " days to go"
	}
}

// daysUntil counts calendar days from today, in the wedding's time zone, to t.
// It's negative once t has passed.
func daysUntil(t time.Time) int {
	now := time.Now().In(t.Location())
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return int(day(t).Sub(day(now)).Hours() / 24)
}

var cache = map[string]*template.Template{}

// render executes entry from templates/layout.html plus templates/<name>.html.
// Templates are parsed once, or on every request in dev.
func (s *Site) render(w http.ResponseWriter, status int, name, entry string, d pageData) {
	t, ok := cache[name]
	if !ok || s.dev {
		var err error
		t, err = template.New("").Funcs(funcs).ParseFS(s.fs, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			s.fail(w, err)
			return
		}
		if !s.dev {
			cache[name] = t
		}
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, entry, d); err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Site) fail(w http.ResponseWriter, err error) {
	s.log.Error("render", "err", err)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}

// Parse every page at startup so a broken template fails the deploy, not a
// visitor. Also fills the cache before requests arrive, so it's never written
// concurrently.
func (s *Site) Check() error {
	for _, name := range []string{"home", "rsvp", "thanks", "notfound", "splash"} {
		t, err := template.New("").Funcs(funcs).ParseFS(s.fs, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return err
		}
		cache[name] = t
	}
	return nil
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		// A private wedding site: fetched by link previews, never listed by search.
		h.Set("X-Robots-Tag", "noindex")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Site) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start))
	})
}

// noCache makes the browser check back for every file, so edits on disk show
// on a plain reload in dev.
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}
