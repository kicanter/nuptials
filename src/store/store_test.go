package store

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

const sheet = `party,addressed_to,adults,children,seats,emails,phones,address1,address2,city,state,zip,country,side,group,notes,code
# Example family,The Examples,Ann Example,,,,,,,,,,United States,,,,
Smith family,Mr. and Mrs. John Smith,Jane Smith; John Smith,Max Smith,4,jane@example.com; john@example.com,,1 Main St,,Austin,tx,78701,USA,Kieran,"college, family",,
Schmidt,Familie Schmidt,Anna Schmidt,,,,,Hauptstr. 1,,Berlin,,10115,Germany,Larissa,,,
`

func yes() *bool { b := true; return &b }

func TestImportPlanApply(t *testing.T) {
	s, ctx := open(t), context.Background()
	p, err := s.PlanImport(ctx, strings.NewReader(sheet))
	if err != nil || len(p.Errors) > 0 || len(p.New) != 2 || len(p.Missing) != 0 {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	res, err := s.ApplyImport(ctx, strings.NewReader(sheet), ImportChoices{})
	if err != nil || res.Added != 2 {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	hs, _ := s.Parties(ctx)
	if len(hs) != 2 || hs[0].Name != "Schmidt" || hs[0].Seats != nil || hs[1].Country != "United States" || hs[1].State != "TX" ||
		len(hs[1].Emails) != 2 || len(hs[1].Groups) != 2 || len(hs[1].Guests) != 3 || !hs[1].Guests[2].Child {
		t.Fatalf("parties: %+v", hs)
	}
	if !regexp.MustCompile(`^[`+CodeAlphabet+`]{6}$`).MatchString(hs[0].Code) || hs[0].Code == hs[1].Code {
		t.Errorf("codes: %q %q", hs[0].Code, hs[1].Code)
	}
	if tot := Tally(hs); tot.Seats != 4 || tot.Open != 1 || tot.Awaiting != 4 {
		t.Errorf("totals: %+v", tot)
	}

	// The same sheet again, without codes: both rows look like duplicates and
	// are left out unless ticked.
	p, _ = s.PlanImport(ctx, strings.NewReader(sheet))
	if len(p.New) != 2 || len(p.New[0].LooksLike) == 0 || len(p.Missing) != 2 {
		t.Fatalf("re-plan without codes: %+v", p)
	}
	if res, err := s.ApplyImport(ctx, strings.NewReader(sheet), ImportChoices{}); err != nil || res.Added != 0 || res.Skipped != 2 {
		t.Fatalf("re-apply: %+v, %v", res, err)
	}

	// Export, record a reply, edit the sheet, import again: details change,
	// the reply and the replied guest stay.
	var buf bytes.Buffer
	ExportSheet(&buf, hs, func(c string) string { return "https://x/rsvp/" + c })
	smith := hs[1]
	smith.Guests[0].Attending, smith.Guests[0].Meal = yes(), "Fish"
	if err := s.Save(ctx, smith); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(buf.String(), "1 Main St", "2 Oak Ave", 1)
	edited = strings.Replace(edited, "Jane Smith; John Smith", "John Smith", 1) // Jane replied, so she stays
	edited = strings.Replace(edited, "Max Smith", "Max Smith; Lily Smith", 1)
	p, _ = s.PlanImport(ctx, strings.NewReader(edited))
	if p.Unchanged != 1 || len(p.Changed) != 1 || len(p.Changed[0].Kept) != 1 || len(p.Changed[0].Add) != 1 {
		t.Fatalf("plan edit: %+v", p)
	}
	if _, err := s.ApplyImport(ctx, strings.NewReader(edited), ImportChoices{}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Party(ctx, smith.ID)
	if got.Address1 != "2 Oak Ave" || len(got.Guests) != 4 || got.Guests[0].Meal != "Fish" || got.RespondedAt.IsZero() {
		t.Fatalf("after edit: %+v", got)
	}

	// Drop Smith from the sheet: it's missing, and removing it needs both ticks.
	only := strings.Join(without(strings.Split(edited, "\n"), "Smith family"), "\n")
	if _, err := s.ApplyImport(ctx, strings.NewReader(only), ImportChoices{Remove: map[string]bool{smith.Code: true}}); err == nil {
		t.Error("removed a party that replied without the second confirmation")
	}
	if res, err := s.ApplyImport(ctx, strings.NewReader(only), ImportChoices{Remove: map[string]bool{smith.Code: true}, RemoveReplied: true}); err != nil || res.Removed != 1 {
		t.Errorf("remove: %+v, %v", res, err)
	}
}

func without(lines []string, sub string) []string {
	var out []string
	for _, l := range lines {
		if !strings.Contains(l, sub) {
			out = append(out, l)
		}
	}
	return out
}

func TestImportRejectsBadRows(t *testing.T) {
	s, ctx := open(t), context.Background()
	h := "party,adults,seats,emails,country,code\n"
	for _, bad := range []string{
		"name,people\nA,B\n",          // wrong header
		h + "A,B; C,1,,US,\n",         // seats below named guests
		h + "A,B,two,,US,\n",          // seats not a number
		h + ",Somebody,,,US,\n",       // no party name
		h + "A,B,,,,\n",               // no country
		h + "A,B,,not-an-email,US,\n", // bad email
		h + "A,B,,,US,ZZZZZZ\n",       // a code the site never made
		h + "Ok,X,,,US,\nA,B,,,,\n",   // a bad row stops everything
	} {
		p, err := s.PlanImport(ctx, strings.NewReader(bad))
		if err == nil && len(p.Errors) == 0 {
			t.Errorf("accepted %q", bad)
		}
		if _, err := s.ApplyImport(ctx, strings.NewReader(bad), ImportChoices{}); err == nil {
			t.Errorf("applied %q", bad)
		}
	}
	if hs, _ := s.Parties(ctx); len(hs) != 0 {
		t.Errorf("a failed import left %d parties behind", len(hs))
	}
}

func TestSaveAndDelete(t *testing.T) {
	s, ctx := open(t), context.Background()
	h := Party{Name: "Doe", Country: "US", Guests: []Guest{{Name: "Alex Doe"}, {Name: "Sam Doe"}}}
	if p, _ := h.Clean(); len(p) > 0 {
		t.Fatal(p)
	}
	if err := s.Add(ctx, &h); err != nil || h.Code == "" {
		t.Fatal(err, h.Code)
	}
	got, _ := s.Party(ctx, h.ID)
	got.Guests = got.Guests[1:] // remove Alex
	got.Guests = append(got.Guests, Guest{Name: "Plus One"})
	got.Guests[0].Attending = yes()
	if err := s.Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Party(ctx, h.ID)
	if len(got.Guests) != 2 || got.Guests[0].Name != "Sam Doe" || got.Guests[0].Attending == nil || got.RespondedAt.IsZero() || got.Code != h.Code {
		t.Fatalf("after save: %+v", got)
	}
	if err := s.Delete(ctx, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Party(ctx, h.ID); err != ErrNotFound {
		t.Errorf("after delete: %v", err)
	}
}

func TestMigrateFromParties(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE party (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, max_guests INTEGER NOT NULL, email TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', responded_at TEXT, updated_at TEXT)`,
		`CREATE TABLE guest (id INTEGER PRIMARY KEY, party_id INTEGER NOT NULL REFERENCES party(id) ON DELETE CASCADE, name TEXT NOT NULL, child INTEGER NOT NULL DEFAULT 0, attending INTEGER, meal TEXT NOT NULL DEFAULT '', dietary TEXT NOT NULL DEFAULT '')`,
		`CREATE INDEX guest_party ON guest(party_id)`,
		`CREATE TABLE email_log (id INTEGER PRIMARY KEY, party_id INTEGER NOT NULL REFERENCES party(id) ON DELETE CASCADE, kind TEXT NOT NULL, sent_at TEXT NOT NULL, message_id TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO party VALUES (7, 'The Smiths', 3, 'jane@example.com', 'See you!', '2027-01-02T00:00:00Z', NULL)`,
		`INSERT INTO guest VALUES (1, 7, 'Jane Smith', 0, 1, 'Fish', '')`,
		`INSERT INTO email_log VALUES (1, 7, 'confirmation', '2027-01-02T00:00:00Z', 'x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	hs, err := s.Parties(context.Background())
	if err != nil || len(hs) != 1 {
		t.Fatal(hs, err)
	}
	h := hs[0]
	if h.ID != 7 || h.Code == "" || *h.Seats != 3 || h.Emails[0] != "jane@example.com" || h.Message != "See you!" || h.RespondedAt.IsZero() ||
		len(h.Guests) != 1 || h.Guests[0].Meal != "Fish" {
		t.Errorf("migrated: %+v", h)
	}
	var logs int
	s.db.QueryRow(`SELECT count(*) FROM email_log WHERE party_id = 7`).Scan(&logs)
	if logs != 1 {
		t.Errorf("email log rows: %d", logs)
	}
}

func TestMigrateFromHouseholds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE household (id INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL, addressed_to TEXT NOT NULL DEFAULT '', seats INTEGER,
			emails TEXT NOT NULL DEFAULT '', phones TEXT NOT NULL DEFAULT '', address1 TEXT NOT NULL DEFAULT '', address2 TEXT NOT NULL DEFAULT '',
			city TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '', zip TEXT NOT NULL DEFAULT '', country TEXT NOT NULL DEFAULT '',
			side TEXT NOT NULL DEFAULT '', groups TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '', save_the_date_sent TEXT, invitation_sent TEXT,
			address_confirmed INTEGER NOT NULL DEFAULT 0, message TEXT NOT NULL DEFAULT '', responded_at TEXT, created_at TEXT, updated_at TEXT)`,
		`CREATE TABLE guest (id INTEGER PRIMARY KEY, household_id INTEGER NOT NULL REFERENCES household(id) ON DELETE CASCADE, name TEXT NOT NULL,
			child INTEGER NOT NULL DEFAULT 0, attending INTEGER, meal TEXT NOT NULL DEFAULT '', dietary TEXT NOT NULL DEFAULT '')`,
		`CREATE INDEX guest_household ON guest(household_id)`,
		`CREATE TABLE email_log (id INTEGER PRIMARY KEY, household_id INTEGER NOT NULL REFERENCES household(id) ON DELETE CASCADE, kind TEXT NOT NULL, sent_at TEXT NOT NULL, message_id TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO household (id, code, name, country) VALUES (3, 'K7M2QX', 'Doe', 'United States')`,
		`INSERT INTO guest (household_id, name) VALUES (3, 'Alex Doe')`,
		`PRAGMA user_version = 1`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.ByCode(context.Background(), "k7m2qx")
	if err != nil || p.ID != 3 || len(p.Guests) != 1 || p.Guests[0].PlusOne {
		t.Fatalf("migrated: %+v %v", p, err)
	}
}
