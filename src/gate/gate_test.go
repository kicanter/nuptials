package gate

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func newTestGate(t *testing.T) http.Handler {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	splash := func(w http.ResponseWriter, _ *http.Request, status int, _, _ string) {
		w.WriteHeader(status)
		io.WriteString(w, "SPLASH")
	}
	g, err := New(string(hash), []byte(strings.Repeat("k", 32)), slog.New(slog.NewTextHandler(io.Discard, nil)), splash)
	if err != nil {
		t.Fatal(err)
	}
	site := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "SITE") })
	return g.Wrap(site)
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func unlockReq(pw, next string) *http.Request {
	form := url.Values{"password": {pw}, "next": {next}}
	req := httptest.NewRequest("POST", "/unlock", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestAnonymousSeesSplash(t *testing.T) {
	h := newTestGate(t)
	for _, p := range []string{"/", "/schedule", "/static/img/us.jpg"} {
		rec := do(h, httptest.NewRequest("GET", p, nil))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "SITE") {
			t.Errorf("%s: got %d %q, want the splash", p, rec.Code, rec.Body.String())
		}
	}
	// What the splash and link previews need gets through without a password.
	for _, p := range []string{"/static/css/site.css", "/static/og.png", "/robots.txt", "/favicon.ico", "/apple-touch-icon.png", "/static/icons/icon-192.png"} {
		if rec := do(h, httptest.NewRequest("GET", p, nil)); rec.Body.String() != "SITE" {
			t.Errorf("%s should be public", p)
		}
	}
}

func TestUnlockFlow(t *testing.T) {
	h := newTestGate(t)

	if rec := do(h, unlockReq("wrong", "/")); rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: got %d with cookies %v", rec.Code, rec.Result().Cookies())
	}

	rec := do(h, unlockReq("hunter2", "/schedule"))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/schedule" {
		t.Fatalf("right password: got %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]

	req := httptest.NewRequest("GET", "/schedule", nil)
	req.AddCookie(cookie)
	if rec := do(h, req); rec.Body.String() != "SITE" {
		t.Fatalf("with cookie: got %d %q", rec.Code, rec.Body.String())
	}

	tampered := *cookie
	tampered.Value = "9999999999" + cookie.Value[strings.Index(cookie.Value, "."):]
	req = httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&tampered)
	if rec := do(h, req); strings.Contains(rec.Body.String(), "SITE") {
		t.Fatalf("tampered cookie: got the site (%d)", rec.Code)
	}
}

func TestOpenRedirectBlocked(t *testing.T) {
	h := newTestGate(t)
	for _, next := range []string{"//evil.example", "https://evil.example", "/\\evil.example"} {
		if loc := do(h, unlockReq("hunter2", next)).Header().Get("Location"); loc != "/" {
			t.Errorf("next=%q redirected to %q", next, loc)
		}
	}
}

func TestRateLimit(t *testing.T) {
	h := newTestGate(t)
	var last int
	for range 11 {
		last = do(h, unlockReq("wrong", "/")).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("11th attempt: got %d, want 429", last)
	}
}

func TestMissingHashFailsClosed(t *testing.T) {
	if _, err := New("", nil, slog.Default(), nil); err == nil {
		t.Fatal("expected error with no password hash")
	}
}
