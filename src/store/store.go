// Package store keeps the guest list and RSVPs in SQLite.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the binary still builds with CGO off
)

// Party is one invitation: one envelope, the people invited together, who
// reply together. Its code is its key; the name is only a label, and two
// parties can share one.
type Party struct {
	ID          int64
	Code        string // six characters from CodeAlphabet, assigned once, never changed
	Name        string // a label for you, e.g. "Smith family (Jane & John)"
	AddressedTo string // the envelope line, e.g. "Mr. and Mrs. John Smith"
	Seats       *int   // seats on the invitation; nil means open: they say who's coming

	Emails, Phones []string
	Address1       string
	Address2       string
	City, State    string
	Zip, Country   string

	Side   string   // whose side: one of the couple, or both
	Groups []string // tags, e.g. "college", "family"
	Notes  string   // private, yours

	SaveTheDateSent  string // "2006-01-02" or ""
	InvitationSent   string
	AddressConfirmed bool

	Message     string // left by the party when they reply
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
	PlusOne   bool // named by the party at RSVP, not by you; they can remove them
}

// OpenSeats is the seats beyond the named guests, or -1 for an open party.
func (h Party) OpenSeats() int {
	if h.Seats == nil {
		return -1
	}
	return *h.Seats - len(h.Guests)
}

// Replied says whether anyone in the party has answered.
func (h Party) Replied() bool {
	for _, g := range h.Guests {
		if g.Attending != nil {
			return true
		}
	}
	return false
}

// MaxOpenSeats caps an open party at RSVP, so a typo can't claim fifty seats.
const MaxOpenSeats = 15

// CodeAlphabet leaves out 0/O, 1/I/L, so a code read off a card can't be mistyped.
const CodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

type Store struct{ db *sql.DB }

// Bump the version and add a step to migrate when the schema changes.
const schemaVersion = 3

const schema = `
CREATE TABLE party (
	id                 INTEGER PRIMARY KEY,
	code               TEXT NOT NULL UNIQUE,
	name               TEXT NOT NULL,
	addressed_to       TEXT NOT NULL DEFAULT '',
	seats              INTEGER CHECK (seats IS NULL OR seats BETWEEN 1 AND 15), -- NULL: open
	emails             TEXT NOT NULL DEFAULT '', -- one per line
	phones             TEXT NOT NULL DEFAULT '',
	address1           TEXT NOT NULL DEFAULT '',
	address2           TEXT NOT NULL DEFAULT '',
	city               TEXT NOT NULL DEFAULT '',
	state              TEXT NOT NULL DEFAULT '',
	zip                TEXT NOT NULL DEFAULT '',
	country            TEXT NOT NULL DEFAULT '',
	side               TEXT NOT NULL DEFAULT '',
	groups             TEXT NOT NULL DEFAULT '',
	notes              TEXT NOT NULL DEFAULT '',
	save_the_date_sent TEXT,
	invitation_sent    TEXT,
	address_confirmed  INTEGER NOT NULL DEFAULT 0,
	message            TEXT NOT NULL DEFAULT '',
	responded_at       TEXT,
	created_at         TEXT,
	updated_at         TEXT
);
CREATE TABLE guest (
	id           INTEGER PRIMARY KEY,
	party_id INTEGER NOT NULL REFERENCES party(id) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	child        INTEGER NOT NULL DEFAULT 0,
	attending    INTEGER, -- NULL until they reply, then 0 or 1
	meal         TEXT NOT NULL DEFAULT '',
	dietary      TEXT NOT NULL DEFAULT '',
	plus_one     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX guest_party ON guest(party_id);
CREATE TABLE email_log (
	id           INTEGER PRIMARY KEY,
	party_id INTEGER NOT NULL REFERENCES party(id) ON DELETE CASCADE,
	kind         TEXT NOT NULL, -- confirmation, reminder, update
	sent_at      TEXT NOT NULL,
	message_id   TEXT NOT NULL DEFAULT ''
);
`

// Open opens (creating if needed) the database at path and brings its schema
// up to date.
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
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db}, nil
}

// migrate creates the schema, or upgrades the first one (party, guest,
// email_log), copying everything across and giving each party a code.
func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version >= schemaVersion {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 1 → 2 added plus_one; 2 → 3 renamed household back to party.
	if version == 1 || version == 2 {
		steps := []string{
			`ALTER TABLE household RENAME TO party`,
			`ALTER TABLE guest RENAME COLUMN household_id TO party_id`,
			`ALTER TABLE email_log RENAME COLUMN household_id TO party_id`,
			`DROP INDEX guest_household`,
			`CREATE INDEX guest_party ON guest(party_id)`,
		}
		if version == 1 {
			steps = append([]string{`ALTER TABLE guest ADD COLUMN plus_one INTEGER NOT NULL DEFAULT 0`}, steps...)
		}
		for _, q := range steps {
			if _, err := tx.Exec(q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return setVersion(tx)
	}

	var old bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'party')`).Scan(&old); err != nil {
		return err
	}
	if old {
		for _, q := range []string{
			`ALTER TABLE email_log RENAME TO old_email_log`,
			`ALTER TABLE guest RENAME TO old_guest`,
			`ALTER TABLE party RENAME TO old_party`,
			`DROP INDEX IF EXISTS guest_party`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
	}
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	if old {
		rows, err := tx.Query(`SELECT id FROM old_party`)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		used := map[string]bool{}
		for _, id := range ids {
			code := newCode()
			for used[code] {
				code = newCode()
			}
			used[code] = true
			// Keep the ids, so guests and the email log still point at the right party.
			if _, err := tx.Exec(`INSERT INTO party (id, code, name, seats, emails, message, responded_at, updated_at)
				SELECT id, ?, name, CASE WHEN max_guests > 15 THEN NULL ELSE max_guests END, email, note, responded_at, updated_at
				FROM old_party WHERE id = ?`, code, id); err != nil {
				return err
			}
		}
		for _, q := range []string{
			`INSERT INTO guest (id, party_id, name, child, attending, meal, dietary)
				SELECT id, party_id, name, child, attending, meal, dietary FROM old_guest`,
			`INSERT INTO email_log (id, party_id, kind, sent_at, message_id)
				SELECT id, party_id, kind, sent_at, message_id FROM old_email_log`,
			`DROP TABLE old_email_log`,
			`DROP TABLE old_guest`,
			`DROP TABLE old_party`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
	}
	return setVersion(tx)
}

func setVersion(tx *sql.Tx) error {
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

// ErrNotFound means no party has that id.
var ErrNotFound = errors.New("party not found")

const partyColumns = `id, code, name, addressed_to, seats, emails, phones, address1, address2, city, state, zip, country,
	side, groups, notes, save_the_date_sent, invitation_sent, address_confirmed, message, responded_at, updated_at`

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Parties returns every party with its guests, in name order.
func (s *Store) Parties(ctx context.Context) ([]Party, error) {
	return parties(ctx, s.db, "")
}

// ByCode returns the party with that code, in any case.
func (s *Store) ByCode(ctx context.Context, code string) (Party, error) {
	hs, err := parties(ctx, s.db, "WHERE code = ?", strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return Party{}, err
	}
	if len(hs) == 0 {
		return Party{}, ErrNotFound
	}
	return hs[0], nil
}

// Party returns one party with its guests.
func (s *Store) Party(ctx context.Context, id int64) (Party, error) {
	hs, err := parties(ctx, s.db, "WHERE id = ?", id)
	if err != nil {
		return Party{}, err
	}
	if len(hs) == 0 {
		return Party{}, ErrNotFound
	}
	return hs[0], nil
}

func parties(ctx context.Context, q querier, where string, args ...any) ([]Party, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+partyColumns+` FROM party `+where+` ORDER BY name COLLATE NOCASE, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hs []Party
	index := map[int64]int{}
	for rows.Next() {
		var h Party
		var seats sql.NullInt64
		var emails, phones, groups string
		var std, inv, responded, updated sql.NullString
		if err := rows.Scan(&h.ID, &h.Code, &h.Name, &h.AddressedTo, &seats, &emails, &phones,
			&h.Address1, &h.Address2, &h.City, &h.State, &h.Zip, &h.Country,
			&h.Side, &groups, &h.Notes, &std, &inv, &h.AddressConfirmed, &h.Message, &responded, &updated); err != nil {
			return nil, err
		}
		if seats.Valid {
			n := int(seats.Int64)
			h.Seats = &n
		}
		h.Emails, h.Phones, h.Groups = lines(emails), lines(phones), lines(groups)
		h.SaveTheDateSent, h.InvitationSent = std.String, inv.String
		h.RespondedAt, h.UpdatedAt = parseTime(responded), parseTime(updated)
		index[h.ID] = len(hs)
		hs = append(hs, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	grows, err := q.QueryContext(ctx, `SELECT id, party_id, name, child, attending, meal, dietary, plus_one FROM guest ORDER BY party_id, id`)
	if err != nil {
		return nil, err
	}
	defer grows.Close()
	for grows.Next() {
		var g Guest
		var attending sql.NullBool
		if err := grows.Scan(&g.ID, &g.PartyID, &g.Name, &g.Child, &attending, &g.Meal, &g.Dietary, &g.PlusOne); err != nil {
			return nil, err
		}
		if attending.Valid {
			g.Attending = &attending.Bool
		}
		if i, ok := index[g.PartyID]; ok {
			hs[i].Guests = append(hs[i].Guests, g)
		}
	}
	return hs, grows.Err()
}

// Add adds a party and its guests, giving it a code. It fills in h.ID and h.Code.
func (s *Store) Add(ctx context.Context, h *Party) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := add(ctx, tx, h); err != nil {
		return err
	}
	return tx.Commit()
}

func add(ctx context.Context, q querier, h *Party) error {
	for range 10 {
		h.Code = newCode()
		var taken bool
		if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM party WHERE code = ?)`, h.Code).Scan(&taken); err != nil {
			return err
		}
		if !taken {
			break
		}
	}
	now := stamp(time.Now())
	res, err := q.ExecContext(ctx, `INSERT INTO party (code, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, h.Code, h.Name, now, now)
	if err != nil {
		return err
	}
	h.ID, _ = res.LastInsertId()
	return save(ctx, q, *h)
}

// Save writes a party's details, guests and replies. Guests with an ID are
// updated, guests without one are added, and guests no longer listed are removed.
func (s *Store) Save(ctx context.Context, h Party) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := save(ctx, tx, h); err != nil {
		return err
	}
	return tx.Commit()
}

func save(ctx context.Context, q querier, h Party) error {
	var seats any
	if h.Seats != nil {
		seats = *h.Seats
	}
	// RespondedAt is when the first reply came in; it clears if every reply is cleared.
	var responded any
	if h.Replied() {
		t := h.RespondedAt
		if t.IsZero() {
			t = time.Now()
		}
		responded = stamp(t)
	}
	res, err := q.ExecContext(ctx, `UPDATE party SET name = ?, addressed_to = ?, seats = ?, emails = ?, phones = ?,
		address1 = ?, address2 = ?, city = ?, state = ?, zip = ?, country = ?, side = ?, groups = ?, notes = ?,
		save_the_date_sent = ?, invitation_sent = ?, address_confirmed = ?, message = ?, responded_at = ?, updated_at = ?
		WHERE id = ?`,
		h.Name, h.AddressedTo, seats, strings.Join(h.Emails, "\n"), strings.Join(h.Phones, "\n"),
		h.Address1, h.Address2, h.City, h.State, h.Zip, h.Country, h.Side, strings.Join(h.Groups, "\n"), h.Notes,
		nullable(h.SaveTheDateSent), nullable(h.InvitationSent), h.AddressConfirmed, h.Message, responded, stamp(time.Now()),
		h.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	keep := []any{h.ID}
	for _, g := range h.Guests {
		var attending any
		if g.Attending != nil {
			attending = *g.Attending
		}
		if g.ID == 0 {
			res, err := q.ExecContext(ctx, `INSERT INTO guest (party_id, name, child, attending, meal, dietary, plus_one) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				h.ID, g.Name, g.Child, attending, g.Meal, g.Dietary, g.PlusOne)
			if err != nil {
				return err
			}
			g.ID, _ = res.LastInsertId()
		} else if _, err := q.ExecContext(ctx, `UPDATE guest SET name = ?, child = ?, attending = ?, meal = ?, dietary = ? WHERE id = ? AND party_id = ?`,
			g.Name, g.Child, attending, g.Meal, g.Dietary, g.ID, h.ID); err != nil {
			return err
		}
		keep = append(keep, g.ID)
	}
	_, err = q.ExecContext(ctx, `DELETE FROM guest WHERE party_id = ? AND id NOT IN (`+strings.Repeat("?,", len(keep)-1)+`0)`, keep...)
	return err
}

// Delete removes a party, its guests and their replies.
func (s *Store) Delete(ctx context.Context, id int64) error {
	return del(ctx, s.db, id)
}

func del(ctx context.Context, q querier, id int64) error {
	res, err := q.ExecContext(ctx, `DELETE FROM party WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func newCode() string {
	b := make([]byte, 6)
	n := big.NewInt(int64(len(CodeAlphabet)))
	for i := range b {
		v, err := rand.Int(rand.Reader, n)
		if err != nil {
			panic(err) // crypto/rand doesn't fail on supported platforms
		}
		b[i] = CodeAlphabet[v.Int64()]
	}
	return string(b)
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseTime(s sql.NullString) time.Time {
	if !s.Valid {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, s.String)
	return t
}
