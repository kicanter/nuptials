// Package content holds the wedding details and loads Markdown content.
package content

import (
	"time"
	_ "time/tzdata" // the runtime image has no zoneinfo
)

type Venue struct {
	Name    string
	Address string
	MapURL  string
}

type Link struct {
	Name string
	URL  string
}

type Event struct {
	Title    string
	Start    time.Time
	End      time.Time // optional
	Location string
	Attire   string // optional
	Notes    string // optional
}

type Wedding struct {
	Couple   [2]string
	Date     time.Time
	RSVPBy   time.Time
	Venue    Venue
	Registry []Link
	Events   []Event // shown in this order
}

func (w Wedding) Names() string { return w.Couple[0] + " & " + w.Couple[1] }

var tz = mustLoadLocation("America/New_York")

func at(y int, m time.Month, d, hh, mm int) time.Time { return time.Date(y, m, d, hh, mm, 0, 0, tz) }

// Details is the single source of truth for the basics. Edit here.
var Details = Wedding{
	Couple: [2]string{"Partner One", "Partner Two"},
	Date:   at(2027, time.September, 18, 16, 0),
	RSVPBy: at(2027, time.August, 1, 23, 59),
	Venue: Venue{
		Name:    "Venue Name",
		Address: "123 Example Rd, City, ST 00000",
		MapURL:  "https://maps.google.com/?q=Venue+Name",
	},
	Registry: []Link{
		{Name: "Example Registry", URL: "https://example.com"},
	},
	Events: []Event{
		{
			Title:    "Ceremony",
			Start:    at(2027, time.September, 18, 16, 0),
			End:      at(2027, time.September, 18, 16, 45),
			Location: "Venue Name — Garden",
			Attire:   "Cocktail",
			Notes:    "Please arrive 15 minutes early.",
		},
		{
			Title:    "Reception",
			Start:    at(2027, time.September, 18, 17, 30),
			End:      at(2027, time.September, 18, 23, 0),
			Location: "Venue Name — Ballroom",
			Notes:    "Dinner, drinks, and dancing.",
		},
	},
}

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}
