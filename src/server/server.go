// Package server wires HTTP routes to templ views.
package server

import (
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"nuptials/src/content"
	"nuptials/src/gate"
	"nuptials/src/static"
	"nuptials/src/views"
)

type Server struct {
	db   *sql.DB
	log  *slog.Logger
	faq  []content.FAQ
	gate *gate.Gate // nil means the full site is public
}

func New(db *sql.DB, log *slog.Logger, g *gate.Gate) (*Server, error) {
	faq, err := content.LoadFAQ()
	if err != nil {
		return nil, err
	}
	return &Server{db: db, log: log, faq: faq, gate: g}, nil
}

func (s *Server) Handler() http.Handler {
	w := content.Details
	mux := http.NewServeMux()

	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static.FS)))

	mux.Handle("GET /{$}", templ.Handler(views.Home(w)))
	mux.Handle("GET /schedule", templ.Handler(views.Schedule(w)))
	mux.Handle("GET /travel", templ.Handler(views.Travel(w)))
	mux.Handle("GET /registry", templ.Handler(views.Registry(w)))
	mux.Handle("GET /faq", templ.Handler(views.FAQ(s.faq)))
	mux.Handle("GET /rsvp", templ.Handler(views.RSVP(w)))

	mux.HandleFunc("GET /healthz", s.health)
	mux.Handle("/", templ.Handler(views.NotFound(), templ.WithStatus(http.StatusNotFound)))

	var h http.Handler = mux
	if s.gate != nil {
		h = s.gate.Wrap(h)
	}
	return s.logRequests(secureHeaders(h))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.db.PingContext(r.Context()); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok\n"))
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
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

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start))
	})
}
