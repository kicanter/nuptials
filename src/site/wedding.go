package site

import (
	"time"
	_ "time/tzdata" // the runtime image has no zoneinfo
)

type Wedding struct {
	Couple   [2]string
	Surname  string
	Date     time.Time // zero until it's set; the page says so
	Place    string    // city, ST
	RSVPBy   time.Time
	Venue    Venue
	Events   []Event // shown in this order
	Stay     []Note  // travel and hotel notes
	FAQ      []Note
	Registry []Link
	// Accent is "blue" (powder blue) or "pink" (blush).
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
	Venue: Venue{
		Name:    "Venue to be announced",
		Address: "",
	},
	Events: []Event{
		{Title: "Ceremony", Location: "Garden", Attire: "Garden formal"},
		{Title: "Cocktail hour", Location: "Terrace"},
		{Title: "Dinner & dancing", Location: "Hall", Notes: "Dinner, toasts, and dancing into the night."},
	},
	Stay: []Note{
		{Title: "Where to stay", Body: "We'll share a hotel room block here once it's set."},
		{Title: "Getting there", Body: "Nearest airport, parking, and shuttle details to come."},
	},
	FAQ: []Note{
		{Title: "Are kids welcome?", Body: "Answer to come."},
		{Title: "Can I bring a plus-one?", Body: "Your invitation lists everyone in your party. Your RSVP will show who's included."},
		{Title: "What should I wear?", Body: "Garden formal: think suits or dresses suited to grass and an evening outdoors."},
		{Title: "Is there parking?", Body: "Answer to come."},
	},
	Registry: []Link{
		{Name: "Registry link to come", URL: ""},
	},
	Accent: "blue",
}

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}
