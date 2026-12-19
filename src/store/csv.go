package store

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The guest list CSV has one row per party, with a header row:
//
//	party,guests,max,email
//	The Smith family,Jane Smith; John Smith; Max Smith,3,jane@example.com
//	Alex Doe,Alex Doe,2,
//
// Guests are separated by semicolons. max is the seats on the invitation; a
// max above the named guests leaves room for plus-ones. It defaults to the
// number of named guests. email is optional. Rows whose first cell starts
// with # are skipped, so the sheet can keep example rows.

// ImportResult says what an import did.
type ImportResult struct {
	Added   int
	Skipped []string // parties already on the list, left untouched
}

// ImportCSV adds the parties in r that aren't on the list yet. Existing
// parties, and any replies they've sent, are never changed. A malformed row
// stops the import before anything is added.
func (s *Store) ImportCSV(ctx context.Context, r io.Reader) (ImportResult, error) {
	type row struct {
		name, email string
		guests      []string
		max         int
	}
	cr := csv.NewReader(r)
	cr.TrimLeadingSpace = true
	cr.FieldsPerRecord = -1
	records, err := cr.ReadAll()
	if err != nil {
		return ImportResult{}, fmt.Errorf("reading CSV: %w", err)
	}
	if len(records) == 0 {
		return ImportResult{}, errors.New("the file is empty")
	}

	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, need := range []string{"party", "guests"} {
		if _, ok := col[need]; !ok {
			return ImportResult{}, fmt.Errorf("the header row needs a %q column (have %s)", need, strings.Join(records[0], ", "))
		}
	}
	field := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	var rows []row
	for n, rec := range records[1:] {
		line := n + 2
		if len(rec) > 0 && strings.HasPrefix(strings.TrimSpace(rec[0]), "#") {
			continue // an example or note row, e.g. "# Smith family (example)"
		}
		rw := row{name: field(rec, "party"), email: field(rec, "email")}
		if rw.name == "" && field(rec, "guests") == "" {
			continue // blank line
		}
		if rw.name == "" {
			return ImportResult{}, fmt.Errorf("line %d: no party name", line)
		}
		for g := range strings.SplitSeq(field(rec, "guests"), ";") {
			if g = strings.TrimSpace(g); g != "" {
				rw.guests = append(rw.guests, g)
			}
		}
		if m := field(rec, "max"); m != "" {
			v, err := strconv.Atoi(m)
			if err != nil || v < 1 {
				return ImportResult{}, fmt.Errorf("line %d: max should be a whole number, got %q", line, m)
			}
			if v < len(rw.guests) {
				return ImportResult{}, fmt.Errorf("line %d: max is %d but %d guests are named", line, v, len(rw.guests))
			}
			rw.max = v
		}
		if rw.max == 0 && len(rw.guests) == 0 {
			return ImportResult{}, fmt.Errorf("line %d: %s has no guests and no max", line, rw.name)
		}
		rows = append(rows, rw)
	}

	var res ImportResult
	for _, rw := range rows {
		switch err := s.AddParty(ctx, rw.name, rw.guests, rw.max, rw.email); {
		case errors.Is(err, ErrExists):
			res.Skipped = append(res.Skipped, rw.name)
		case err != nil:
			return res, fmt.Errorf("%s: %w", rw.name, err)
		default:
			res.Added++
		}
	}
	return res, nil
}

// ExportCSV writes one row per guest, with their party's details, for a
// spreadsheet: seating, catering counts, and so on.
func ExportCSV(w io.Writer, parties []Party) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{"party", "guest", "attending", "meal", "dietary", "child", "email", "seats", "note", "responded"})
	for _, p := range parties {
		responded := ""
		if !p.RespondedAt.IsZero() {
			responded = p.RespondedAt.Format("2006-01-02")
		}
		for _, g := range p.Guests {
			cw.Write([]string{p.Name, g.Name, g.Status(), g.Meal, g.Dietary, yesNo(g.Child), p.Email, strconv.Itoa(p.MaxGuests), p.Note, responded})
		}
	}
	cw.Flush()
	return cw.Error()
}

// Status is "yes", "no" or "" (no reply yet).
func (g Guest) Status() string {
	switch {
	case g.Attending == nil:
		return ""
	case *g.Attending:
		return "yes"
	default:
		return "no"
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return ""
}
