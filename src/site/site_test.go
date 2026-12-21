package site

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
		{"/rsvp/k7m2qx", "Will you join us?", 200}, // a household's link, any case
		{"/rsvp/thank-you", "Lost on the way", 404}, // not a code; /rsvp/thanks is dev-only
		{"/rsvp/ABC", "Lost on the way", 404},
		{"/admin", "Lost on the way", 404},       // the admin has its own listener, never this one
		{"/static/css/site.css", "light-dark", 200},
		{"/healthz", "ok", 200},
		{"/", "days to go", 200},
		{"/", `property="og:image" content="https://canter.wedding/static/og.png"`, 200},
		{"/robots.txt", "GPTBot", 200},
		{"/site.webmanifest", "icon-512.png", 200},
		{"/favicon.ico", "", 200},
		{"/apple-touch-icon.png", "", 200},
		{"/static/og.png", "", 200},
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

func TestCountdown(t *testing.T) {
	now := time.Now().In(tz)
	day := func(n int) time.Time { return time.Date(now.Year(), now.Month(), now.Day()+n, 0, 0, 0, 0, tz) }
	for n, want := range map[int]string{-1: "", 0: "Today's the day", 1: "Tomorrow", 2: "2 days to go", 1234: "1,234 days to go"} {
		if got := countdown(day(n)); got != want {
			t.Errorf("%d days out: got %q, want %q", n, got, want)
		}
	}
}

func TestNoindex(t *testing.T) {
	rec := httptest.NewRecorder()
	New(slog.New(slog.NewTextHandler(io.Discard, nil)), false).Handler(nil).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("X-Robots-Tag = %q, want noindex", rec.Header().Get("X-Robots-Tag"))
	}
}
