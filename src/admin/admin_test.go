package admin

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"nuptials/src/store"
)

func newTestAdmin(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := New(slog.New(slog.NewTextHandler(io.Discard, nil)), st, fstest.MapFS{}, [2]string{"A", "B"}, "https://example.com", false)
	if err := a.Check(); err != nil {
		t.Fatal(err)
	}
	return a.Handler()
}

func upload(t *testing.T, csv string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("csv", "guests.csv")
	io.WriteString(fw, csv)
	mw.Close()
	req := httptest.NewRequest("POST", "http://localhost:4322/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return req
}

func post(path string, form url.Values) *http.Request {
	req := httptest.NewRequest("POST", "http://localhost:4322"+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return req
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	return serve(h, httptest.NewRequest("GET", "http://localhost:4322"+path, nil))
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const sheet = "party,adults,seats,country\nThe Smiths,Jane Smith; John Smith,3,US\n"

func TestImport(t *testing.T) {
	h := newTestAdmin(t)
	// The upload shows a preview and changes nothing yet.
	rec := serve(h, upload(t, sheet))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "1 new") {
		t.Fatalf("preview: %d\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(get(h, "/guests").Body.String(), "No guests yet") {
		t.Fatal("the preview imported something")
	}
	rec = serve(h, post("/import/apply", url.Values{"csv": {sheet}}))
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.Contains(loc, "Added+1") {
		t.Fatalf("apply: %d -> %q", rec.Code, loc)
	}
	body := get(h, "/guests").Body.String()
	for _, want := range []string{"The Smiths", "Jane Smith", "+1 open seat", "no reply"} {
		if !strings.Contains(body, want) {
			t.Errorf("guests page is missing %q", want)
		}
	}
	if rec := get(h, "/export/guests.csv"); !strings.Contains(rec.Body.String(), "The Smiths,John Smith") {
		t.Errorf("guests export: %q", rec.Body.String())
	}
	if rec := get(h, "/export/parties.csv"); !strings.HasPrefix(rec.Body.String(), "party,addressed_to") {
		t.Errorf("parties export: %q", rec.Body.String())
	}
	// A bad sheet shows its errors and offers no import button.
	rec = serve(h, upload(t, "party,adults,country\nNo country,X,\n"))
	if !strings.Contains(rec.Body.String(), "needs a country") || strings.Contains(rec.Body.String(), "/import/apply") {
		t.Errorf("bad sheet preview:\n%s", rec.Body.String())
	}
}

func TestPartyForm(t *testing.T) {
	h := newTestAdmin(t)
	if rec := get(h, "/guests/new"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="g0.name"`) {
		t.Fatalf("new form: %d", rec.Code)
	}
	form := url.Values{"name": {"Doe"}, "country": {"USA"}, "seats": {"2"}, "guest_rows": {"3"},
		"g0.name": {"Alex Doe"}, "g1.name": {"Sam Doe"}, "g1.child": {"yes"}, "emails": {"alex@example.com\nsam@example.com"}}
	// A problem re-shows the form with what was typed.
	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("seats", "1")
	if rec := serve(h, post("/guests", bad)); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "seats is 1 but 2 guests") || !strings.Contains(rec.Body.String(), "Sam Doe") {
		t.Fatalf("bad form: %d", rec.Code)
	}
	rec := serve(h, post("/guests", form))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
	m := regexp.MustCompile(`code ([A-Z0-9]{6})`).FindStringSubmatch(loc)
	if m == nil {
		t.Fatalf("no code in %q", loc)
	}
	page := "/guests/" + m[1]
	if rec := get(h, "/guests"); !strings.Contains(rec.Body.String(), `href="`+page+`"`) {
		t.Errorf("list doesn't link to %s", page)
	}
	edit := get(h, page)
	if edit.Code != 200 || !strings.Contains(edit.Body.String(), `value="United States"`) || !strings.Contains(edit.Body.String(), "alex@example.com\nsam@example.com") {
		t.Fatalf("edit form: %d\n%s", edit.Code, edit.Body.String())
	}
	// Record Alex's reply, remove Sam, add a guest.
	upd := url.Values{"name": {"Doe family"}, "country": {"United States"}, "seats": {"2"}, "guest_rows": {"5"},
		"g0.id": {"1"}, "g0.name": {"Alex Doe"}, "g0.reply": {"yes"}, "g0.meal": {"Fish"},
		"g1.id": {"2"}, "g1.name": {"Sam Doe"}, "g1.remove": {"yes"},
		"g2.name": {"Pat Doe"}}
	if rec := serve(h, post(page, upd)); rec.Code != http.StatusSeeOther {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	body := get(h, "/guests").Body.String()
	if !strings.Contains(body, "Doe family") || strings.Contains(body, "Sam Doe") || !strings.Contains(body, "Pat Doe") || !strings.Contains(body, "attending") {
		t.Errorf("after update:\n%s", body)
	}
	// Deleting needs the box ticked.
	if rec := serve(h, post(page+"/delete", nil)); !strings.Contains(rec.Header().Get("Location"), "error=") {
		t.Errorf("delete without confirm: %q", rec.Header().Get("Location"))
	}
	serve(h, post(page+"/delete", url.Values{"confirm": {"yes"}}))
	if rec := get(h, page); rec.Code != http.StatusNotFound {
		t.Errorf("after delete: %d", rec.Code)
	}
}

func TestGuard(t *testing.T) {
	h := newTestAdmin(t)
	// A page on another host name (DNS rebinding) gets nothing.
	if rec := serve(h, httptest.NewRequest("GET", "http://evil.example:4322/", nil)); rec.Code != http.StatusForbidden {
		t.Errorf("foreign host: got %d", rec.Code)
	}
	// Another site can't post an import through the browser.
	req := upload(t, sheet)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if rec := serve(h, req); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site post: got %d", rec.Code)
	}
	req = upload(t, sheet)
	req.Header.Del("Sec-Fetch-Site")
	req.Header.Set("Origin", "https://evil.example")
	if rec := serve(h, req); rec.Code != http.StatusForbidden {
		t.Errorf("foreign origin post: got %d", rec.Code)
	}
}

func TestPages(t *testing.T) {
	h := newTestAdmin(t)
	for path, want := range map[string]string{
		"/":          "No replies yet",
		"/guests":    "No guests yet",
		"/responses": "Nobody has said yes yet",
		"/seating":   "Not built yet",
		"/gifts":     "thank-you",
		"/email":     "Amazon SES",
	} {
		rec := serve(h, httptest.NewRequest("GET", "http://localhost:4322"+path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) || !strings.Contains(rec.Body.String(), `aria-current="page"`) {
			t.Errorf("%s: got %d, want %q and the nav marking it current", path, rec.Code, want)
		}
	}
}

func TestProxyGuard(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := New(slog.New(slog.NewTextHandler(io.Discard, nil)), st, fstest.MapFS{}, [2]string{"A", "B"}, "https://example.com", false)
	h := a.ProxyHandler("admin.example.com", []string{"Kieran@Example.com", "larissa@example.com"}, "/oauth2/sign_out")
	req := func(host, email string) *http.Request {
		r := httptest.NewRequest("GET", "http://"+host+"/", nil)
		if email != "" {
			r.Header.Set("X-Forwarded-Email", email)
		}
		return r
	}
	for _, c := range []struct {
		host, email string
		want        int
	}{
		{"admin.example.com", "kieran@example.com", 200},
		{"admin.example.com", "LARISSA@example.com", 200},
		{"admin.example.com", "", 403},                    // not signed in
		{"admin.example.com", "someone@example.com", 403}, // signed in, not allowed
		{"evil.example", "kieran@example.com", 403},       // wrong host
		{"localhost:4322", "kieran@example.com", 403},     // the tunnel's host isn't this listener's
	} {
		if rec := serve(h, req(c.host, c.email)); rec.Code != c.want {
			t.Errorf("%s as %q: got %d, want %d", c.host, c.email, rec.Code, c.want)
		}
	}
	if body := serve(h, req("admin.example.com", "kieran@example.com")).Body.String(); !strings.Contains(body, "Sign out") {
		t.Error("no Sign out link behind the proxy")
	}
	if body := get(newTestAdmin(t), "/").Body.String(); strings.Contains(body, "Sign out") {
		t.Error("Sign out link over the tunnel")
	}
	// Cross-site posts are refused here too.
	r := httptest.NewRequest("POST", "http://admin.example.com/guests", nil)
	r.Header.Set("X-Forwarded-Email", "kieran@example.com")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if rec := serve(h, r); rec.Code != 403 {
		t.Errorf("cross-site post: %d", rec.Code)
	}
	// No allowlist: nobody.
	if rec := serve(a.ProxyHandler("admin.example.com", nil, ""), req("admin.example.com", "kieran@example.com")); rec.Code != 403 {
		t.Errorf("empty allowlist: %d", rec.Code)
	}
}
