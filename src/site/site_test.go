package site

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPages(t *testing.T) {
	s := New(slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	h := s.Handler(nil)

	for _, tc := range []struct {
		path, want string
		status     int
	}{
		{"/", "Larissa", 200},
		{"/rsvp", "Will you join us?", 200},
		{"/nope", "Lost on the way", 404},
		{"/static/css/site.css", "light-dark", 200},
		{"/healthz", "ok", 200},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: got %d, want %d containing %q", tc.path, rec.Code, tc.status, tc.want)
		}
	}

	for _, sec := range sections {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/"+sec.ID, nil))
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || loc != "/#"+sec.ID {
			t.Errorf("/%s: got %d to %q, want 302 to /#%s", sec.ID, rec.Code, loc, sec.ID)
		}
	}

	rec := httptest.NewRecorder()
	s.Splash(rec, httptest.NewRequest("GET", "/", nil), http.StatusUnauthorized, "/rsvp", "nope")
	if body := rec.Body.String(); rec.Code != 401 || !strings.Contains(body, `value="/rsvp"`) || !strings.Contains(body, "nope") {
		t.Errorf("splash: got %d %q", rec.Code, body)
	}
}
