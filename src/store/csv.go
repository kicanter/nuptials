package store

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// The guest list sheet has one row per party, with this header (see
// PLAN.md for the sheet's own validation):
//
//	party,addressed_to,adults,children,seats,emails,phones,address1,address2,city,state,zip,country,side,group,notes,code
//
// adults and children are names separated by semicolons. seats is blank for
// an open party. emails, phones and group take several, separated by
// semicolons or commas. code is blank for a new party; the site makes
// one, and the parties export carries it back to the sheet. Rows whose
// first cell starts with # are examples and are skipped.
var SheetHeader = []string{"party", "addressed_to", "adults", "children", "seats", "emails", "phones",
	"address1", "address2", "city", "state", "zip", "country", "side", "group", "notes", "code"}

// A Row is one party as the sheet has it.
type Row struct {
	Line     int
	H        Party
	Warnings []string
}

// ImportPlan is what an import would do, for the preview.
type ImportPlan struct {
	Errors    []string // rows that can't be imported; nothing is until they're fixed
	New       []NewRow
	Changed   []Change
	Unchanged int
	Missing   []Party // on the list but not in the sheet
}

type NewRow struct {
	Row
	LooksLike []string // existing (or earlier new) parties it may duplicate
}

type Change struct {
	Row
	Fields  []string // what changes, e.g. "address", "seats"
	Add     []string // guests added
	Remove  []string // guests removed (none had replied)
	Kept    []string // guests not in the sheet but kept, because they've replied
	Current Party
}

// ImportChoices are the preview's ticks.
type ImportChoices struct {
	AddDuplicates map[int]bool    // new rows flagged as possible duplicates, by line, to add anyway
	Remove        map[string]bool // missing parties to remove, by code
	RemoveReplied bool            // and yes, even those that have replied
}

type ImportResult struct {
	Added, Updated, Removed int
	Skipped                 int // possible duplicates left out
}

// PlanImport reads the sheet and works out what importing it would change.
// An unreadable file or header is an error; bad rows are listed in Errors.
func (s *Store) PlanImport(ctx context.Context, r io.Reader) (ImportPlan, error) {
	return plan(ctx, s.db, r)
}

func plan(ctx context.Context, q querier, r io.Reader) (ImportPlan, error) {
	var p ImportPlan
	rows, errs, err := ReadSheet(r)
	if err != nil {
		return p, err
	}
	p.Errors = errs
	current, err := parties(ctx, q, "")
	if err != nil {
		return p, err
	}
	byCode := map[string]Party{}
	for _, h := range current {
		byCode[h.Code] = h
	}

	seen := map[string]int{} // code -> line
	var added []Party        // new rows so far, to catch duplicates within the sheet
	for _, row := range rows {
		if row.H.Code == "" {
			nr := NewRow{Row: row}
			for _, h := range append(slices.Clone(current), added...) {
				if why := looksLike(row.H, h); why != "" {
					nr.LooksLike = append(nr.LooksLike, h.Name+" ("+why+")")
				}
			}
			added = append(added, row.H)
			p.New = append(p.New, nr)
			continue
		}
		if line, dup := seen[row.H.Code]; dup {
			p.Errors = append(p.Errors, fmt.Sprintf("line %d: code %s is also on line %d", row.Line, row.H.Code, line))
			continue
		}
		seen[row.H.Code] = row.Line
		cur, ok := byCode[row.H.Code]
		if !ok {
			p.Errors = append(p.Errors, fmt.Sprintf("line %d: no party has code %s (deleted on the site? clear the code to add it again)", row.Line, row.H.Code))
			continue
		}
		c := diff(cur, row)
		if len(c.Fields)+len(c.Add)+len(c.Remove) == 0 {
			p.Unchanged++
		} else {
			p.Changed = append(p.Changed, c)
		}
	}
	for _, h := range current {
		if _, ok := seen[h.Code]; !ok {
			p.Missing = append(p.Missing, h)
		}
	}
	return p, nil
}

// ApplyImport works out the plan again from the same sheet and carries it
// out in one go, with the preview's choices. It never touches replies.
func (s *Store) ApplyImport(ctx context.Context, r io.Reader, choose ImportChoices) (ImportResult, error) {
	var res ImportResult
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	p, err := plan(ctx, tx, r)
	if err != nil {
		return res, err
	}
	if len(p.Errors) > 0 {
		return res, errors.New(p.Errors[0])
	}
	for _, m := range p.Missing {
		if !choose.Remove[m.Code] {
			continue
		}
		if m.Replied() && !choose.RemoveReplied {
			return res, fmt.Errorf("%s has replied; confirm removing parties that have replied", m.Name)
		}
		if err := del(ctx, tx, m.ID); err != nil {
			return res, err
		}
		res.Removed++
	}
	for _, c := range p.Changed {
		if err := save(ctx, tx, merge(c.Current, c.H)); err != nil {
			return res, fmt.Errorf("line %d: %w", c.Line, err)
		}
		res.Updated++
	}
	for _, n := range p.New {
		if len(n.LooksLike) > 0 && !choose.AddDuplicates[n.Line] {
			res.Skipped++
			continue
		}
		h := n.H
		if err := add(ctx, tx, &h); err != nil {
			return res, fmt.Errorf("line %d: %w", n.Line, err)
		}
		res.Added++
	}
	return res, tx.Commit()
}

// ReadSheet parses the sheet. Rows with problems are returned as errors
// ("line 4: it needs a country"), the rest as rows, cleaned.
func ReadSheet(r io.Reader) ([]Row, []string, error) {
	cr := csv.NewReader(r)
	cr.TrimLeadingSpace = true
	cr.FieldsPerRecord = -1
	records, err := cr.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("reading CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, nil, errors.New("the file is empty")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	if i, ok := col["household"]; ok { // the column's earlier name
		if _, ok := col["party"]; !ok {
			col["party"] = i
		}
	}
	for _, need := range []string{"party", "adults", "country"} {
		if _, ok := col[need]; !ok {
			return nil, nil, fmt.Errorf("the header row needs a %q column; it should be: %s", need, strings.Join(SheetHeader, ","))
		}
	}

	var rows []Row
	var errs []string
	for n, rec := range records[1:] {
		line := n + 2
		field := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		if len(rec) > 0 && strings.HasPrefix(strings.TrimSpace(rec[0]), "#") {
			continue // an example or note row
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue // blank line
		}
		h := Party{
			Code: strings.ToUpper(field("code")), Name: field("party"), AddressedTo: field("addressed_to"),
			Emails: SplitList(field("emails")), Phones: SplitList(field("phones")),
			Address1: field("address1"), Address2: field("address2"), City: field("city"),
			State: field("state"), Zip: field("zip"), Country: field("country"),
			Side: field("side"), Groups: SplitList(field("group")), Notes: field("notes"),
		}
		for _, name := range splitNames(field("adults")) {
			h.Guests = append(h.Guests, Guest{Name: name})
		}
		for _, name := range splitNames(field("children")) {
			h.Guests = append(h.Guests, Guest{Name: name, Child: true})
		}
		var problems []string
		if v := field("seats"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				problems = append(problems, fmt.Sprintf("seats should be a whole number or blank, got %q", v))
			} else {
				h.Seats = &n
			}
		}
		more, warnings := h.Clean()
		problems = append(problems, more...)
		for _, p := range problems {
			errs = append(errs, fmt.Sprintf("line %d (%s): %s", line, cmp(h.Name, "no name"), p))
		}
		if len(problems) == 0 {
			rows = append(rows, Row{Line: line, H: h, Warnings: warnings})
		}
	}
	return rows, errs, nil
}

func splitNames(s string) []string {
	return tidy(strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '\n' }))
}

// looksLike says why two parties might be the same one, or "".
func looksLike(a, b Party) string {
	eq := func(x, y string) bool { return x != "" && strings.EqualFold(x, y) }
	switch {
	case eq(a.Name, b.Name):
		return "same name"
	case eq(a.AddressedTo, b.AddressedTo):
		return "same envelope line"
	case eq(a.Address1, b.Address1) && eq(a.Zip, b.Zip):
		return "same address"
	}
	return ""
}

// diff compares a party with its row in the sheet.
func diff(cur Party, row Row) Change {
	c := Change{Row: row, Current: cur}
	in := row.H
	same := func(label string, a, b string) {
		if a != b {
			c.Fields = append(c.Fields, label)
		}
	}
	same("name", cur.Name, in.Name)
	same("envelope line", cur.AddressedTo, in.AddressedTo)
	same("seats", seatsText(cur.Seats), seatsText(in.Seats))
	same("emails", strings.Join(cur.Emails, ";"), strings.Join(in.Emails, ";"))
	same("phones", strings.Join(cur.Phones, ";"), strings.Join(in.Phones, ";"))
	same("address", strings.Join([]string{cur.Address1, cur.Address2, cur.City, cur.State, cur.Zip, cur.Country}, "|"),
		strings.Join([]string{in.Address1, in.Address2, in.City, in.State, in.Zip, in.Country}, "|"))
	same("side", cur.Side, in.Side)
	same("groups", strings.Join(cur.Groups, ";"), strings.Join(in.Groups, ";"))
	same("notes", cur.Notes, in.Notes)

	sheet := map[string]Guest{}
	for _, g := range in.Guests {
		sheet[strings.ToLower(g.Name)] = g
	}
	have := map[string]bool{}
	for _, g := range cur.Guests {
		k := strings.ToLower(g.Name)
		have[k] = true
		switch sg, ok := sheet[k]; {
		case !ok && g.Attending != nil:
			c.Kept = append(c.Kept, g.Name)
		case !ok:
			c.Remove = append(c.Remove, g.Name)
		case sg.Child != g.Child:
			c.Fields = append(c.Fields, g.Name+" as "+map[bool]string{true: "child", false: "adult"}[sg.Child])
		}
	}
	for _, g := range in.Guests {
		if !have[strings.ToLower(g.Name)] {
			c.Add = append(c.Add, g.Name)
		}
	}
	return c
}

// merge applies the sheet's details to a party, keeping its replies,
// tracking dates and the guests who've replied.
func merge(cur, in Party) Party {
	out := cur
	out.Name, out.AddressedTo, out.Seats = in.Name, in.AddressedTo, in.Seats
	out.Emails, out.Phones = in.Emails, in.Phones
	out.Address1, out.Address2, out.City, out.State, out.Zip, out.Country = in.Address1, in.Address2, in.City, in.State, in.Zip, in.Country
	out.Side, out.Groups, out.Notes = in.Side, in.Groups, in.Notes

	sheet := map[string]Guest{}
	for _, g := range in.Guests {
		sheet[strings.ToLower(g.Name)] = g
	}
	out.Guests = nil
	have := map[string]bool{}
	for _, g := range cur.Guests {
		k := strings.ToLower(g.Name)
		sg, ok := sheet[k]
		if !ok && g.Attending == nil {
			continue
		}
		if ok {
			g.Child = sg.Child
		}
		have[k] = true
		out.Guests = append(out.Guests, g)
	}
	for _, g := range in.Guests {
		if !have[strings.ToLower(g.Name)] {
			out.Guests = append(out.Guests, g)
		}
	}
	// Guests kept for their replies may now outnumber the seats.
	if out.Seats != nil && *out.Seats < len(out.Guests) {
		n := len(out.Guests)
		out.Seats = &n
	}
	return out
}

func seatsText(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

func cmp(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// ExportSheet writes the parties in the sheet's columns, codes filled in,
// to paste back into the sheet (or keep as a backup), plus each one's RSVP
// link from link, for mail merge or a print shop's QR tool. Importing ignores
// the extra column.
func ExportSheet(w io.Writer, hs []Party, link func(code string) string) error {
	cw := csv.NewWriter(w)
	cw.Write(append(slices.Clone(SheetHeader), "rsvp_url"))
	for _, h := range hs {
		var adults, children []string
		for _, g := range h.Guests {
			if g.Child {
				children = append(children, g.Name)
			} else {
				adults = append(adults, g.Name)
			}
		}
		cw.Write([]string{h.Name, h.AddressedTo, strings.Join(adults, "; "), strings.Join(children, "; "), seatsText(h.Seats),
			strings.Join(h.Emails, "; "), strings.Join(h.Phones, "; "), h.Address1, h.Address2, h.City, h.State, h.Zip, h.Country,
			h.Side, strings.Join(h.Groups, ", "), h.Notes, h.Code, link(h.Code)})
	}
	cw.Flush()
	return cw.Error()
}

// ExportGuests writes one row per guest, with their party's details and
// reply, for the caterer, seating and so on.
func ExportGuests(w io.Writer, hs []Party) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{"party", "guest", "child", "attending", "meal", "dietary", "side", "group", "code", "message", "responded"})
	for _, h := range hs {
		responded := ""
		if !h.RespondedAt.IsZero() {
			responded = h.RespondedAt.Format("2006-01-02")
		}
		for _, g := range h.Guests {
			cw.Write([]string{h.Name, g.Name, yesNo(g.Child), g.Status(), g.Meal, g.Dietary, h.Side, strings.Join(h.Groups, ", "), h.Code, h.Message, responded})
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
