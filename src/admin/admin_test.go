package admin

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	a := New(slog.New(slog.NewTextHandler(io.Discard, nil)), st, fstest.MapFS{}, "A & B", false)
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

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestImportAndDashboard(t *testing.T) {
	h := newTestAdmin(t)
	rec := serve(h, upload(t, "party,guests,max\nThe Smiths,Jane Smith; John Smith,3\n"))
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/guests?") || !strings.Contains(loc, "Added+1+party") {
		t.Fatalf("import: %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = serve(h, httptest.NewRequest("GET", "http://localhost:4322/guests", nil))
	for _, want := range []string{"The Smiths", "Jane Smith", "+1 open seat", "no reply"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("guests page is missing %q", want)
		}
	}
	rec = serve(h, httptest.NewRequest("GET", "http://127.0.0.1:4322/export.csv", nil))
	if !strings.Contains(rec.Body.String(), "The Smiths,John Smith") {
		t.Errorf("export: %q", rec.Body.String())
	}
}

func TestGuard(t *testing.T) {
	h := newTestAdmin(t)
	// A page on another host name (DNS rebinding) gets nothing.
	if rec := serve(h, httptest.NewRequest("GET", "http://evil.example:4322/", nil)); rec.Code != http.StatusForbidden {
		t.Errorf("foreign host: got %d", rec.Code)
	}
	// Another site can't post an import through the browser.
	req := upload(t, "party,guests\nX,Y\n")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if rec := serve(h, req); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site post: got %d", rec.Code)
	}
	req = upload(t, "party,guests\nX,Y\n")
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
