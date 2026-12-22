package site

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCalendar(t *testing.T) {
	w := Wedding{Couple: [2]string{"Kieran", "Larissa"}, URL: "https://canter.wedding", Date: at(2028, time.June, 2, 0, 0)}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	// No times yet: an all-day event, the end the day after.
	ics := string(w.ICS(now))
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "DTSTART;VALUE=DATE:20280602\r\n", "DTEND;VALUE=DATE:20280603\r\n",
		"SUMMARY:Kieran & Larissa's wedding\r\n", "UID:" + calendarUID + "\r\n", "DTSTAMP:20261221T120000Z\r\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("all-day ics lacks %q:\n%s", want, ics)
		}
	}
	if strings.Contains(ics, "LOCATION") {
		t.Error("placeholder venue shouldn't be a location")
	}
	g, _ := url.Parse(w.GoogleCalendarURL())
	if d := g.Query().Get("dates"); d != "20280602/20280603" {
		t.Errorf("google dates = %q", d)
	}

	// With times and a venue: first start to three hours past the last, in UTC.
	w.Events = []Event{{Title: "Ceremony", Start: at(2028, time.June, 2, 16, 30)}, {Title: "Dinner", Start: at(2028, time.June, 2, 18, 0)}}
	w.Venue = Venue{Name: "The Garden", Address: "1 Rose Lane, Hudson, NY"}
	ics = string(w.ICS(now))
	for _, want := range []string{"DTSTART:20280602T203000Z\r\n", "DTEND:20280603T010000Z\r\n", `LOCATION:The Garden\, 1 Rose Lane\, Hudson\, NY` + "\r\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("timed ics lacks %q:\n%s", want, ics)
		}
	}
	g, _ = url.Parse(w.GoogleCalendarURL())
	if d := g.Query().Get("dates"); d != "20280602T203000Z/20280603T010000Z" || g.Query().Get("location") == "" {
		t.Errorf("google = %s", g)
	}

	// Long lines fold at 75 octets.
	for _, l := range strings.Split(string(Wedding{Couple: w.Couple, URL: w.URL, Date: w.Date, Venue: Venue{Name: strings.Repeat("Garden ", 30), Address: "x"}}.ICS(now)), "\r\n") {
		if len(l) > 75 {
			t.Errorf("unfolded line (%d): %q", len(l), l)
		}
	}
}

func TestCalendarRoute(t *testing.T) {
	s, _ := newSite(t)
	h := s.Handler(nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/calendar.ics", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/calendar") || !strings.Contains(rec.Body.String(), "BEGIN:VEVENT") {
		t.Fatalf("calendar.ics: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(rec.Body.String(), `href="/calendar.ics"`) || !strings.Contains(rec.Body.String(), "calendar.google.com") || !strings.Contains(rec.Body.String(), "outlook.live.com") {
		t.Error("home page has no add-to-calendar links")
	}
}
