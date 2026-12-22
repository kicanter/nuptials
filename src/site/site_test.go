package site

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nuptials/src/store"
)

func newSite(t *testing.T) (*Site, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), st, false), st
}

func TestPages(t *testing.T) {
	s, _ := newSite(t)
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
		{"/rsvp/k7m2qx", "an invitation with the code K7M2QX", 404}, // looks like a code, isn't one
		{"/rsvp/thank-you", "Lost on the way", 404},                               // not a code; /rsvp/thanks is dev-only
		{"/rsvp/ABC", "Lost on the way", 404},
		{"/admin", "Lost on the way", 404}, // the admin has its own listener, never this one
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
	s, _ := newSite(t)
	s.Handler(nil).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("X-Robots-Tag = %q, want noindex", rec.Header().Get("X-Robots-Tag"))
	}
}

func TestRSVP(t *testing.T) {
	s, st := newSite(t)
	h := s.Handler(nil)
	ctx := context.Background()
	two := 2
	p := store.Party{Name: "Doe family", Country: "US", Seats: &two, Guests: []store.Guest{{Name: "Alex Doe"}}}
	p.Clean()
	if err := st.Add(ctx, &p); err != nil {
		t.Fatal(err)
	}
	p, _ = st.ByCode(ctx, p.Code)
	do := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req := httptest.NewRequest(method, path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Search by a guest's name finds the party, and never shows its code.
	rec := do("GET", "/rsvp/search?q=alex", nil)
	if !strings.Contains(rec.Body.String(), `"name":"Doe family"`) || strings.Contains(rec.Body.String(), p.Code) {
		t.Fatalf("search: %s", rec.Body.String())
	}
	if rec := do("GET", "/rsvp/search?q=al", nil); rec.Body.String() != "[]" {
		t.Errorf("short search: %s", rec.Body.String())
	}
	if rec := do("GET", "/rsvp?q=doe", nil); !strings.Contains(rec.Body.String(), "/rsvp/find?id=") {
		t.Errorf("search without JS: %s", rec.Body.String())
	}

	// Picking it asks for the code; a wrong one is refused.
	find := "/rsvp/find"
	if rec := do("POST", find, url.Values{"id": {itoa(p.ID)}, "code": {"ABCDEF"}}); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong code: %d", rec.Code)
	}
	if rec := do("POST", find, url.Values{"id": {itoa(p.ID)}, "code": {strings.ToLower(p.Code[:3]) + "-" + p.Code[3:]}}); rec.Header().Get("Location") != "/rsvp/"+p.Code {
		t.Errorf("right code: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := do("GET", "/rsvp/go?code="+strings.ToLower(p.Code), nil); rec.Header().Get("Location") != "/rsvp/"+p.Code {
		t.Errorf("typed code: %q", rec.Header().Get("Location"))
	}

	// The form, a reply missing an answer, then a full one with a plus-one.
	form := "/rsvp/" + strings.ToLower(p.Code)
	if rec := do("GET", form, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Alex Doe") || !strings.Contains(rec.Body.String(), "one more seat") {
		t.Fatalf("form: %d", rec.Code)
	}
	g := "g" + itoa(p.Guests[0].ID) + "."
	if rec := do("POST", form, url.Values{"extra_rows": {"1"}}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "whether Alex Doe can come") {
		t.Errorf("incomplete reply: %d", rec.Code)
	}
	rec = do("POST", form, url.Values{g + "attending": {"yes"}, g + "dietary": {"no nuts"}, "extra_rows": {"1"}, "x0.name": {"Pat Doe"}, "email": {"alex@example.com", " "}})
	if rec.Header().Get("Location") != "/rsvp/"+p.Code+"/thanks" {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("GET", "/rsvp/"+p.Code+"/thanks", nil); !strings.Contains(rec.Body.String(), "two guests coming") || !strings.Contains(rec.Body.String(), "petals.js") {
		t.Errorf("thanks: %s", rec.Body.String())
	}
	got, _ := st.ByCode(ctx, p.Code)
	if len(got.Guests) != 2 || got.Guests[0].Dietary != "no nuts" || !got.Guests[1].PlusOne {
		t.Errorf("saved: %+v", got.Guests)
	}
	// Coming back shows the reply, plus-one included.
	if body := do("GET", form, nil).Body.String(); !strings.Contains(body, `value="Pat Doe"`) || !strings.Contains(body, `value="yes" checked`) {
		t.Error("the form doesn't show the saved reply")
	}

	// Guessing codes runs into the limit.
	var last int
	for range 25 {
		last = do("GET", "/rsvp/ZZZZZZ", nil).Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("guessing codes: got %d after 25 tries", last)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
