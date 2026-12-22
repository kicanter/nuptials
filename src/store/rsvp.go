package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Match is a party found by name on the RSVP page. It carries no code:
// finding a party doesn't let anyone answer for it.
type Match struct {
	ID    int64
	Name  string
	Place string // "Austin, TX", only when another party has the same name
}

// Search finds parties whose name, or one of whose guests' names, has
// every word of q at the start of one of its words ("smi" finds "Smith
// family"; "jane sm" finds the party Jane Smith is in). Accents and case
// don't matter. Only party names are returned.
func (s *Store) Search(ctx context.Context, q string, limit int) ([]Match, error) {
	words := strings.Fields(fold(q))
	if len(words) == 0 {
		return nil, nil
	}
	hs, err := s.Parties(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]int{}
	for _, h := range hs {
		names[fold(h.Name)]++
	}
	type scored struct {
		m     Match
		score int // 0: the party's own name matched; 1: a guest's
	}
	var found []scored
	for _, h := range hs {
		score := -1
		if hasPrefixes(fold(h.Name), words) {
			score = 0
		} else {
			for _, g := range h.Guests {
				if hasPrefixes(fold(g.Name), words) {
					score = 1
					break
				}
			}
		}
		if score < 0 {
			continue
		}
		m := Match{ID: h.ID, Name: h.Name}
		if names[fold(h.Name)] > 1 {
			m.Place = strings.Trim(strings.Join([]string{h.City, h.State}, ", "), ", ")
			if m.Place == "" {
				m.Place = h.Country
			}
		}
		found = append(found, scored{m, score})
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score < found[j].score
		}
		return strings.ToLower(found[i].m.Name) < strings.ToLower(found[j].m.Name)
	})
	var out []Match
	for _, f := range found[:min(len(found), limit)] {
		out = append(out, f.m)
	}
	return out, nil
}

// hasPrefixes says whether every word in words starts some word of s.
func hasPrefixes(s string, words []string) bool {
	have := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range words {
		ok := false
		for _, h := range have {
			if strings.HasPrefix(h, w) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// fold lowercases and drops accents, so "Müller" matches "muller" (and
// "mueller" matches "Müller" too, as Germans often type it).
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if f, ok := accents[r]; ok {
			b.WriteString(f)
		} else {
			b.WriteRune(r)
		}
	}
	return strings.NewReplacer("ae", "a", "oe", "o", "ue", "u").Replace(b.String())
}

var accents = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'æ': "a",
	'ç': "c", 'è': "e", 'é': "e", 'ê': "e", 'ë': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ñ': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ý': "y", 'ÿ': "y", 'ß': "ss",
}

// Reply is a party's answer from the RSVP form.
type Reply struct {
	Guests  map[int64]GuestReply // every guest you named, by id
	Extra   []GuestReply         // people they're bringing (open seats), and edits to ones they named before
	Emails  []string
	Message string
	Meals   []string // the choices offered; empty means no meal question
}

type GuestReply struct {
	ID        int64 // for Extra: a plus-one named earlier, or 0 for a new one
	Name      string
	Attending bool
	Meal      string
	Dietary   string
}

// ErrReply is a reply the party needs to fix; its message says how.
type ErrReply struct{ Problems []string }

func (e ErrReply) Error() string { return strings.Join(e.Problems, "; ") }

// SaveReply records a party's answer. Every guest you named must say yes
// or no. Plus-ones fill open seats, up to the party's seats (or
// MaxOpenSeats for an open party); a plus-one left blank is removed.
func (s *Store) SaveReply(ctx context.Context, code string, r Reply) (Party, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Party{}, err
	}
	defer tx.Rollback()
	hs, err := parties(ctx, tx, "WHERE code = ?", strings.ToUpper(code))
	if err != nil {
		return Party{}, err
	}
	if len(hs) == 0 {
		return Party{}, ErrNotFound
	}
	h := hs[0]

	var problems []string
	meal := func(name, m string, attending bool) string {
		if !attending || len(r.Meals) == 0 {
			return ""
		}
		for _, c := range r.Meals {
			if c == m {
				return m
			}
		}
		problems = append(problems, fmt.Sprintf("choose a meal for %s", name))
		return ""
	}
	extra := map[int64]GuestReply{}
	var added []GuestReply
	for _, e := range r.Extra {
		e.Name = strings.TrimSpace(e.Name)
		if e.ID != 0 {
			extra[e.ID] = e
		} else if e.Name != "" {
			added = append(added, e)
		}
	}

	var guests []Guest
	for _, g := range h.Guests {
		if g.PlusOne {
			e, ok := extra[g.ID]
			if !ok || e.Name == "" {
				continue // removed
			}
			g.Name, g.Attending, g.Dietary = e.Name, ptrBool(true), strings.TrimSpace(e.Dietary)
			g.Meal = meal(g.Name, e.Meal, true)
			guests = append(guests, g)
			continue
		}
		a, ok := r.Guests[g.ID]
		if !ok {
			problems = append(problems, fmt.Sprintf("let us know whether %s can come", g.Name))
			guests = append(guests, g)
			continue
		}
		g.Attending, g.Dietary = ptrBool(a.Attending), strings.TrimSpace(a.Dietary)
		g.Meal = meal(g.Name, a.Meal, a.Attending)
		if !a.Attending {
			g.Dietary = ""
		}
		guests = append(guests, g)
	}
	for _, a := range added {
		guests = append(guests, Guest{Name: a.Name, PlusOne: true, Attending: ptrBool(true), Dietary: strings.TrimSpace(a.Dietary), Meal: meal(a.Name, a.Meal, true)})
	}
	limit := MaxOpenSeats
	if h.Seats != nil {
		limit = *h.Seats
	}
	if len(guests) > limit {
		problems = append(problems, fmt.Sprintf("your invitation has %d %s", limit, plural(limit, "seat", "seats")))
	}
	emails := tidy(r.Emails)
	for _, e := range emails {
		if !emailRe.MatchString(e) {
			problems = append(problems, fmt.Sprintf("%q doesn't look like an email address", e))
		}
	}
	if len(problems) > 0 {
		return h, ErrReply{problems}
	}

	h.Guests, h.Emails, h.Message = guests, emails, strings.TrimSpace(r.Message)
	if len(h.Message) > 2000 {
		h.Message = h.Message[:2000]
	}
	if err := save(ctx, tx, h); err != nil {
		return h, err
	}
	if err := tx.Commit(); err != nil {
		return h, err
	}
	return s.ByCode(ctx, h.Code)
}

func ptrBool(b bool) *bool { return &b }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// IsReply says whether err is a problem for the party to fix.
func IsReply(err error) (ErrReply, bool) {
	var e ErrReply
	ok := errors.As(err, &e)
	return e, ok
}
