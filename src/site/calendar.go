package site

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The wedding as a calendar event: an .ics file for Apple Calendar, Outlook
// and the rest, and a link that opens Google Calendar's add-event page filled
// in. Until the schedule has times it's an all-day event on the date; once any
// event has a start, it runs from the first start to three hours past the last.

// calendarUID stays the same across edits, so re-adding the file updates the
// event rather than making a second one.
const calendarUID = "wedding@canter.wedding"

// span is when the event runs. allDay means start and end are dates, and end
// is the day after (calendars treat the end as exclusive).
func (w Wedding) span() (start, end time.Time, allDay bool) {
	for _, e := range w.Events {
		if e.Start.IsZero() {
			continue
		}
		if start.IsZero() || e.Start.Before(start) {
			start = e.Start
		}
		if e.Start.After(end) {
			end = e.Start
		}
	}
	if !start.IsZero() {
		return start, end.Add(3 * time.Hour), false
	}
	d := w.Date.In(tz)
	start = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, tz)
	return start, start.AddDate(0, 0, 1), true
}

func (w Wedding) calendarTitle() string { return w.Names() + "'s wedding" }

func (w Wedding) calendarDetails() string {
	return "Details and RSVP: " + w.URL
}

// calendarLocation is the venue, once it has an address. The placeholder
// name alone isn't a place.
func (w Wedding) calendarLocation() string {
	if w.Venue.Address == "" {
		return ""
	}
	return w.Venue.Name + ", " + w.Venue.Address
}

// GoogleCalendarURL opens Google Calendar's add-event page with the details
// filled in. Empty until there's a date.
func (w Wedding) GoogleCalendarURL() string {
	if w.Date.IsZero() {
		return ""
	}
	start, end, allDay := w.span()
	f := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
	if allDay {
		f = func(t time.Time) string { return t.Format("20060102") }
	}
	q := url.Values{
		"action":  {"TEMPLATE"},
		"text":    {w.calendarTitle()},
		"dates":   {f(start) + "/" + f(end)},
		"details": {w.calendarDetails()},
	}
	if loc := w.calendarLocation(); loc != "" {
		q.Set("location", loc)
	}
	return "https://calendar.google.com/calendar/render?" + q.Encode()
}

// OutlookCalendarURL opens Outlook on the web's new-event page, filled in.
// Desktop Outlook takes the .ics instead. Empty until there's a date.
func (w Wedding) OutlookCalendarURL() string {
	if w.Date.IsZero() {
		return ""
	}
	start, end, allDay := w.span()
	q := url.Values{
		"path":    {"/calendar/action/compose"},
		"rru":     {"addevent"},
		"subject": {w.calendarTitle()},
		"body":    {w.calendarDetails()},
	}
	if allDay {
		q.Set("allday", "true")
		q.Set("startdt", start.Format("2006-01-02"))
		q.Set("enddt", end.Format("2006-01-02"))
	} else {
		q.Set("startdt", start.UTC().Format(time.RFC3339))
		q.Set("enddt", end.UTC().Format(time.RFC3339))
	}
	if loc := w.calendarLocation(); loc != "" {
		q.Set("location", loc)
	}
	return "https://outlook.live.com/calendar/0/deeplink/compose?" + q.Encode()
}

// ICS is the event as an iCalendar file (RFC 5545). Times are in UTC, so no
// time zone block is needed.
func (w Wedding) ICS(now time.Time) []byte {
	start, end, allDay := w.span()
	var b strings.Builder
	line := func(s string) { b.WriteString(fold(s)) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//canter.wedding//nuptials//EN")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("BEGIN:VEVENT")
	line("UID:" + calendarUID)
	line("DTSTAMP:" + now.UTC().Format("20060102T150405Z"))
	if allDay {
		line("DTSTART;VALUE=DATE:" + start.Format("20060102"))
		line("DTEND;VALUE=DATE:" + end.Format("20060102"))
	} else {
		line("DTSTART:" + start.UTC().Format("20060102T150405Z"))
		line("DTEND:" + end.UTC().Format("20060102T150405Z"))
	}
	line("SUMMARY:" + icsText(w.calendarTitle()))
	line("DESCRIPTION:" + icsText(w.calendarDetails()))
	if loc := w.calendarLocation(); loc != "" {
		line("LOCATION:" + icsText(loc))
	}
	line("URL:" + w.URL)
	line("TRANSP:OPAQUE")
	line("END:VEVENT")
	line("END:VCALENDAR")
	return []byte(b.String())
}

// icsText escapes a TEXT value.
func icsText(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`).Replace(s)
}

// fold ends a content line with CRLF, wrapping it at 75 octets with a
// leading space on each continuation, without splitting a UTF-8 character.
func fold(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		size := len(string(r))
		if n+size > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += size
	}
	b.WriteString("\r\n")
	return b.String()
}

func (s *Site) calendar(w http.ResponseWriter, r *http.Request) {
	if Details.Date.IsZero() {
		s.page("notfound", http.StatusNotFound)(w, r)
		return
	}
	name := strings.ToLower(Details.Couple[0] + "-" + Details.Couple[1] + "-wedding.ics")
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Cache-Control", "no-cache") // pick up a changed time or venue
	w.Write(Details.ICS(time.Now()))
}
