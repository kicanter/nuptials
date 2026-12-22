package site

import (
	"time"
	_ "time/tzdata" // the runtime image has no zoneinfo
)

type Wedding struct {
	Couple   [2]string
	Surname  string
	URL      string    // canonical address, for link previews
	Date     time.Time // zero until it's set; the page says so
	Place    string    // city, ST
	RSVPBy   time.Time // the last day to reply; zero means no deadline yet
	Meals    []string  // the meal choices on the RSVP form; none means it doesn't ask
	Email    string    // where guests write to us
	Venue    Venue
	Events   []Event // shown in this order
	Stay     []Note  // travel and hotel notes
	FAQ      []Note
	Registry []Link
	// Accent is "pink" (blush, the default) or "blue" (powder blue).
	Accent string
}

type Venue struct {
	Name    string
	Address string
	MapURL  string
}

type Event struct {
	Title    string
	Start    time.Time // zero shows "Time to come"
	Location string
	Attire   string
	Notes    string
}

type Note struct {
	Title string
	Body  string
}

type Link struct {
	Name string
	URL  string
}

func (w Wedding) Names() string { return w.Couple[0] + " & " + w.Couple[1] }

var tz = mustLoadLocation("America/New_York")

func at(y int, m time.Month, d, hh, mm int) time.Time { return time.Date(y, m, d, hh, mm, 0, 0, tz) }

// Details is the single source of truth for the site's content. Edit here.
var Details = Wedding{
	Couple:  [2]string{"Kieran", "Larissa"},
	Surname: "Canter",
	URL:     "https://canter.wedding",
	Date:    at(2028, time.June, 3, 0, 0), // target; the time of day isn't set yet
	Venue: Venue{
		Name:    "Venue to be announced",
		Address: "",
	},
	Events: []Event{
		{Title: "Ceremony", Location: "Garden", Attire: "Formal"},
		{Title: "Cocktail hour", Location: "Garden"},
		{Title: "Dinner & dancing", Location: "Tent", Notes: "Dinner, toasts, and dancing."},
	},
	Stay: []Note{
		{Title: "Where to stay", Body: "Hotels or hotel room block blah blah blah."},
		{Title: "Getting there", Body: "Nearest airport, parking, and/or shuttle details."},
	},
	FAQ: []Note{
		{Title: "Are kids welcome?", Body: "yea i guess"},
		{Title: "Can I bring a plus-one?", Body: "Absolutely not"},
		{Title: "What should I wear?", Body: "wear a fucken suit"},
		{Title: "Is there parking?", Body: "no, walk"},
	},
	Registry: []Link{
		{Name: "Registry link to come", URL: "canter.wedding"},
	},
	Accent: "pink",
	Email:  "kl@canter.wedding",
	// RSVPBy: at(2028, time.April, 22, 0, 0), once the invitations are printed
	// Meals: []string{"Beef", "Fish", "Vegetarian"}, once the caterer's set
}

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}
