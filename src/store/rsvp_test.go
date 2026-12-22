package store

import (
	"context"
	"testing"
)

func seed(t *testing.T, s *Store, hs ...Party) []Party {
	t.Helper()
	for i := range hs {
		if p, _ := hs[i].Clean(); len(p) > 0 {
			t.Fatal(p)
		}
		if err := s.Add(context.Background(), &hs[i]); err != nil {
			t.Fatal(err)
		}
	}
	return hs
}

func seats(n int) *int { return &n }

func TestSearch(t *testing.T) {
	s, ctx := open(t), context.Background()
	seed(t, s,
		Party{Name: "Smith family", City: "Austin", State: "TX", Country: "US", Guests: []Guest{{Name: "Jane Smith"}, {Name: "John Smith"}}},
		Party{Name: "Smith family", City: "Boston", State: "MA", Country: "US", Guests: []Guest{{Name: "Ann Smith"}}},
		Party{Name: "Familie Müller", Country: "Germany", Guests: []Guest{{Name: "Jürgen Müller"}}},
		Party{Name: "Alex Doe", Country: "US", Guests: []Guest{{Name: "Alex Doe"}}},
	)
	for q, want := range map[string]int{"smi": 2, "jane sm": 1, "mueller": 1, "muller": 1, "jurg": 1, "doe": 1, "x": 0, "": 0, "famil": 3} {
		got, err := s.Search(ctx, q, 5)
		if err != nil || len(got) != want {
			t.Errorf("%q: %d matches %+v, want %d (%v)", q, len(got), got, want, err)
		}
	}
	got, _ := s.Search(ctx, "smith", 5)
	if got[0].Place == "" || got[0].Place == got[1].Place {
		t.Errorf("same-name parties aren't told apart: %+v", got)
	}
	if got, _ := s.Search(ctx, "alex", 5); got[0].Place != "" {
		t.Errorf("a unique name shows its place: %+v", got)
	}
}

func TestSaveReply(t *testing.T) {
	s, ctx := open(t), context.Background()
	h := seed(t, s, Party{Name: "Doe", Country: "US", Seats: seats(3), Guests: []Guest{{Name: "Alex Doe"}, {Name: "Sam Doe"}}})[0]
	h, _ = s.Party(ctx, h.ID) // with the guests' ids
	alex, sam := h.Guests[0].ID, h.Guests[1].ID

	// Every named guest must answer.
	if _, err := s.SaveReply(ctx, h.Code, Reply{Guests: map[int64]GuestReply{alex: {Attending: true}}}); err == nil {
		t.Fatal("saved without Sam's answer")
	}
	// Two plus-ones don't fit one open seat.
	r := Reply{Guests: map[int64]GuestReply{alex: {Attending: true, Dietary: "vegetarian"}, sam: {Attending: false, Dietary: "ignored"}},
		Extra: []GuestReply{{Name: "Pat"}, {Name: "Chris"}}, Emails: []string{"alex@example.com"}, Message: "Can't wait!"}
	if _, err := s.SaveReply(ctx, h.Code, r); err == nil {
		t.Fatal("saved more guests than seats")
	}
	r.Extra = r.Extra[:1]
	got, err := s.SaveReply(ctx, h.Code, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Guests) != 3 || !*got.Guests[0].Attending || got.Guests[0].Dietary != "vegetarian" || *got.Guests[1].Attending || got.Guests[1].Dietary != "" ||
		!got.Guests[2].PlusOne || got.Guests[2].Name != "Pat" || got.Message != "Can't wait!" || got.RespondedAt.IsZero() || got.Emails[0] != "alex@example.com" {
		t.Fatalf("after reply: %+v", got)
	}
	// Changing the reply: rename the plus-one, then remove them by blanking.
	pat := got.Guests[2].ID
	r.Extra = []GuestReply{{ID: pat, Name: "Patricia"}}
	if got, _ = s.SaveReply(ctx, h.Code, r); got.Guests[2].Name != "Patricia" || got.Guests[2].ID != pat {
		t.Errorf("rename: %+v", got.Guests)
	}
	r.Extra = []GuestReply{{ID: pat, Name: ""}}
	if got, _ = s.SaveReply(ctx, h.Code, r); len(got.Guests) != 2 {
		t.Errorf("remove plus-one: %+v", got.Guests)
	}
	// With meals offered, attending guests must pick one; declined guests needn't.
	r.Meals, r.Extra = []string{"Fish", "Beef"}, nil
	if _, err := s.SaveReply(ctx, h.Code, r); err == nil {
		t.Error("saved without Alex's meal")
	}
	r.Guests[alex] = GuestReply{Attending: true, Meal: "Fish"}
	if got, err = s.SaveReply(ctx, h.Code, r); err != nil || got.Guests[0].Meal != "Fish" {
		t.Errorf("meal: %+v %v", got.Guests, err)
	}
	if _, err := s.SaveReply(ctx, "ZZZZZZ", r); err != ErrNotFound {
		t.Errorf("unknown code: %v", err)
	}
}
