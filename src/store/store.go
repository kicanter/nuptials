// Package store keeps the guest list and RSVPs in SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the binary still builds with CGO off
)

// Party is one invitation: the people invited together, who reply together.
type Party struct {
	ID          int64
	Name        string // how the invitation is addressed, e.g. "The Smith family"
	MaxGuests   int    // seats on the invitation, named guests plus any plus-ones
	Email       string
	Note        string // left by the party when they reply
	RespondedAt time.Time
	UpdatedAt   time.Time
	Guests      []Guest
}

// Guest is one person on an invitation.
type Guest struct {
	ID        int64
	PartyID   int64
	Name      string
	Child     bool
	Attending *bool // nil until they reply
	Meal      string
	Dietary   string
}

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS party (
	id           INTEGER PRIMARY KEY,
	name         TEXT NOT NULL UNIQUE COLLATE NOCASE,
	max_guests   INTEGER NOT NULL CHECK (max_guests > 0),
	email        TEXT NOT NULL DEFAULT '',
	note         TEXT NOT NULL DEFAULT '',
	responded_at TEXT,
	updated_at   TEXT
);
CREATE TABLE IF NOT EXISTS guest (
	id        INTEGER PRIMARY KEY,
	party_id  INTEGER NOT NULL REFERENCES party(id) ON DELETE CASCADE,
	name      TEXT NOT NULL,
	child     INTEGER NOT NULL DEFAULT 0,
	attending INTEGER, -- NULL until they reply, then 0 or 1
	meal      TEXT NOT NULL DEFAULT '',
	dietary   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS guest_party ON guest(party_id);
CREATE TABLE IF NOT EXISTS email_log (
	id         INTEGER PRIMARY KEY,
	party_id   INTEGER NOT NULL REFERENCES party(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL, -- confirmation, reminder, update
	sent_at    TEXT NOT NULL,
	message_id TEXT NOT NULL DEFAULT ''
);
`

// Open opens (creating if needed) the database at path and applies the schema.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	// WAL lets the site read while the admin writes; foreign keys make
	// deleting a party take its guests with it.
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite has one writer; this keeps writes from tripping over each other
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Parties returns every party with its guests, in name order.
func (s *Store) Parties(ctx context.Context) ([]Party, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, max_guests, email, note, responded_at, updated_at FROM party ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var parties []Party
	index := map[int64]int{}
	for rows.Next() {
		var p Party
		var responded, updated sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &p.MaxGuests, &p.Email, &p.Note, &responded, &updated); err != nil {
			return nil, err
		}
		p.RespondedAt, p.UpdatedAt = parseTime(responded), parseTime(updated)
		index[p.ID] = len(parties)
		parties = append(parties, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	grows, err := s.db.QueryContext(ctx, `SELECT id, party_id, name, child, attending, meal, dietary FROM guest ORDER BY party_id, id`)
	if err != nil {
		return nil, err
	}
	defer grows.Close()
	for grows.Next() {
		var g Guest
		var attending sql.NullBool
		if err := grows.Scan(&g.ID, &g.PartyID, &g.Name, &g.Child, &attending, &g.Meal, &g.Dietary); err != nil {
			return nil, err
		}
		if attending.Valid {
			g.Attending = &attending.Bool
		}
		if i, ok := index[g.PartyID]; ok {
			parties[i].Guests = append(parties[i].Guests, g)
		}
	}
	return parties, grows.Err()
}

// ErrExists means a party by that name is already on the list.
var ErrExists = errors.New("party already exists")

// AddParty adds an invitation and its named guests. maxGuests below the number
// of named guests is raised to it.
func (s *Store) AddParty(ctx context.Context, name string, guests []string, maxGuests int, email string) error {
	maxGuests = max(maxGuests, len(guests))
	if maxGuests == 0 {
		return errors.New("a party needs at least one guest")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM party WHERE name = ?)`, name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrExists
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO party (name, max_guests, email) VALUES (?, ?, ?)`, name, maxGuests, email)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	for _, g := range guests {
		if _, err := tx.ExecContext(ctx, `INSERT INTO guest (party_id, name) VALUES (?, ?)`, id, g); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func parseTime(s sql.NullString) time.Time {
	if !s.Valid {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, s.String)
	return t
}
