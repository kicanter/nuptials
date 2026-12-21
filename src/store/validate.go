package store

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phoneRe = regexp.MustCompile(`^[0-9+()\-.\sx]+$`)
	codeRe  = regexp.MustCompile(`^[` + CodeAlphabet + `]{6}$`)
	usZipRe = regexp.MustCompile(`^\d{5}(-\d{4})?$`)
	deZipRe = regexp.MustCompile(`^\d{5}$`)
	stateRe = regexp.MustCompile(`^[A-Z]{2}$`)
)

// countries maps what people type to one spelling, so addresses format the
// same way. Anything else is kept as written.
var countries = map[string]string{
	"us": "United States", "usa": "United States", "u.s.": "United States", "u.s.a.": "United States",
	"united states": "United States", "united states of america": "United States", "america": "United States",
	"de": "Germany", "germany": "Germany", "deutschland": "Germany",
}

// Clean tidies a household (trims, normalizes the country, drops blank
// guests and duplicate list entries) and checks it. Problems must be fixed
// before it's saved; warnings are worth a look but don't stop anything.
func (h *Household) Clean() (problems, warnings []string) {
	for _, f := range []*string{&h.Name, &h.AddressedTo, &h.Address1, &h.Address2, &h.City, &h.State, &h.Zip, &h.Country, &h.Side, &h.Notes, &h.SaveTheDateSent, &h.InvitationSent} {
		*f = strings.TrimSpace(*f)
	}
	h.Emails, h.Phones, h.Groups = tidy(h.Emails), tidy(h.Phones), tidy(h.Groups)
	if c, ok := countries[strings.ToLower(h.Country)]; ok {
		h.Country = c
	}
	guests := h.Guests[:0]
	for _, g := range h.Guests {
		g.Name, g.Meal, g.Dietary = strings.TrimSpace(g.Name), strings.TrimSpace(g.Meal), strings.TrimSpace(g.Dietary)
		if g.Name != "" {
			guests = append(guests, g)
		}
	}
	h.Guests = guests

	if h.Name == "" {
		problems = append(problems, "it needs a name")
	}
	if h.Country == "" {
		problems = append(problems, "it needs a country (United States, Germany, ...)")
	}
	if h.Seats != nil {
		switch n := *h.Seats; {
		case n < 1 || n > MaxOpenSeats:
			problems = append(problems, fmt.Sprintf("seats should be 1 to %d, or blank for open", MaxOpenSeats))
		case n < len(h.Guests):
			problems = append(problems, fmt.Sprintf("seats is %d but %d guests are named", n, len(h.Guests)))
		}
	} else if len(h.Guests) > MaxOpenSeats {
		problems = append(problems, fmt.Sprintf("%d guests named; the most is %d", len(h.Guests), MaxOpenSeats))
	}
	for _, e := range h.Emails {
		if !emailRe.MatchString(e) {
			problems = append(problems, fmt.Sprintf("%q doesn't look like an email address", e))
		}
	}
	if h.Code != "" && !codeRe.MatchString(h.Code) {
		problems = append(problems, fmt.Sprintf("code %q isn't one the site made", h.Code))
	}
	for _, d := range []struct{ label, v string }{{"save the date sent", h.SaveTheDateSent}, {"invitation sent", h.InvitationSent}} {
		if _, err := time.Parse("2006-01-02", d.v); d.v != "" && err != nil {
			problems = append(problems, fmt.Sprintf("%s should be a date like 2027-06-01", d.label))
		}
	}

	if len(h.Guests) == 0 {
		warnings = append(warnings, "no guests are named")
	}
	for _, p := range h.Phones {
		if !phoneRe.MatchString(p) {
			warnings = append(warnings, fmt.Sprintf("%q doesn't look like a phone number", p))
		}
	}
	switch h.Country {
	case "United States":
		h.State = strings.ToUpper(h.State)
		if h.State != "" && !stateRe.MatchString(h.State) {
			warnings = append(warnings, fmt.Sprintf("state %q should be two letters, like TX", h.State))
		}
		if h.Zip != "" && !usZipRe.MatchString(h.Zip) {
			warnings = append(warnings, fmt.Sprintf("ZIP %q should be 5 digits, or ZIP+4", h.Zip))
		}
	case "Germany":
		if h.Zip != "" && !deZipRe.MatchString(h.Zip) {
			warnings = append(warnings, fmt.Sprintf("postcode %q should be 5 digits", h.Zip))
		}
		if h.State != "" {
			warnings = append(warnings, "German addresses don't use a state")
		}
	}
	if h.Address1 == "" {
		warnings = append(warnings, "no street address yet")
	}
	return problems, warnings
}

// tidy trims each entry and drops blanks and repeats.
func tidy(list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range list {
		s = strings.TrimSpace(s)
		if k := strings.ToLower(s); s != "" && !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

// SplitList splits a cell or form field on semicolons, commas or new lines.
func SplitList(s string) []string {
	return tidy(strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ',' || r == '\n' || r == '\r' }))
}
