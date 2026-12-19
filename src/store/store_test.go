package store

import (
	"bytes"
	"context"
	"path/filepath"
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

const list = `party,guests,max,email
# Example family,Ann Example; Bob Example,2,
The Smith family,Jane Smith; John Smith,3,jane@example.com
Alex Doe,Alex Doe,,

`

func TestImport(t *testing.T) {
	s, ctx := open(t), context.Background()
	res, err := s.ImportCSV(ctx, strings.NewReader(list))
	if err != nil || res.Added != 2 || len(res.Skipped) != 0 {
		t.Fatalf("first import: %+v, %v", res, err)
	}
	// Importing again adds nothing and changes nothing.
	res, err = s.ImportCSV(ctx, strings.NewReader(list))
	if err != nil || res.Added != 0 || len(res.Skipped) != 2 {
		t.Fatalf("second import: %+v, %v", res, err)
	}

	parties, err := s.Parties(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(parties) != 2 || parties[0].Name != "Alex Doe" || parties[1].MaxGuests != 3 || len(parties[1].Guests) != 2 {
		t.Fatalf("parties: %+v", parties)
	}
	if tot := Tally(parties); tot.Seats != 4 || tot.Awaiting != 3 || tot.Attending != 0 {
		t.Errorf("totals: %+v", tot)
	}

	var buf bytes.Buffer
	if err := ExportCSV(&buf, parties); err != nil || strings.Count(buf.String(), "\n") != 4 {
		t.Errorf("export: %v\n%s", err, buf.String())
	}
}

func TestImportRejectsBadRows(t *testing.T) {
	s, ctx := open(t), context.Background()
	for _, bad := range []string{
		"name,people\nA,B\n",              // wrong header
		"party,guests,max\nA,B; C,1\n",    // max below named guests
		"party,guests,max\nA,B,two\n",     // max not a number
		"party,guests\n,Somebody\n",       // no party name
		"party,guests,max\nOk,X,1\nA,,\n", // a bad row stops everything
	} {
		if _, err := s.ImportCSV(ctx, strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if parties, _ := s.Parties(ctx); len(parties) != 0 {
		t.Errorf("a failed import left %d parties behind", len(parties))
	}
}
