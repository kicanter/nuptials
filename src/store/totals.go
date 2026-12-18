package store

import "sort"

// Totals are the headline numbers for the admin page.
type Totals struct {
	Parties, Responded int // invitations, and how many have replied
	Seats              int // seats on all invitations, including plus-ones
	Attending          int
	Declined           int
	Awaiting           int // named guests with no reply yet
	Children           int // attending children
	Meals              []Count
}

type Count struct {
	Name string
	N    int
}

func Tally(parties []Party) Totals {
	var t Totals
	meals := map[string]int{}
	for _, p := range parties {
		t.Parties++
		t.Seats += p.MaxGuests
		if !p.RespondedAt.IsZero() {
			t.Responded++
		}
		for _, g := range p.Guests {
			switch g.Status() {
			case "yes":
				t.Attending++
				if g.Child {
					t.Children++
				}
				if g.Meal != "" {
					meals[g.Meal]++
				}
			case "no":
				t.Declined++
			default:
				t.Awaiting++
			}
		}
	}
	for name, n := range meals {
		t.Meals = append(t.Meals, Count{name, n})
	}
	sort.Slice(t.Meals, func(i, j int) bool {
		return t.Meals[i].N > t.Meals[j].N || t.Meals[i].N == t.Meals[j].N && t.Meals[i].Name < t.Meals[j].Name
	})
	return t
}
