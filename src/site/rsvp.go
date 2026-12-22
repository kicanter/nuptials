package site

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nuptials/src/gate"
	"nuptials/src/store"
)

// The RSVP flow. Three ways in, in order of preference:
//  1. The QR code on the invitation opens /rsvp/<code>: the code is the proof.
//  2. Search by party or guest name, pick the party, then type the
//     code from the card. Finding a party never lets anyone answer for it.
//  3. Type the code on /rsvp.
// Every reply goes to /rsvp/<code>, editable until the deadline.

// rsvpData is what the RSVP pages show.
type rsvpData struct {
	Query    string
	Matches  []store.Match
	Searched bool
	Find     store.Match // the party picked from search, asking for its code
	Error    string

	H        store.Party
	Named    []guestView // guests you named
	Extra    []guestView // plus-ones they've named, then blank rows for open seats
	Meals    []string
	Emails   []string // at least one, so there is always a field
	Message  string
	Problems []string
	Closed   bool // past the deadline: answers show, but can't change

	Attending, Declined int // thanks
}

type guestView struct {
	ID      int64
	Name    string
	Child   bool
	Answer  string // "yes", "no", or "" (not answered)
	Meal    string
	Dietary string
}

const (
	searchMin = 3 // letters before suggestions start
	searchMax = 5 // suggestions shown
)

// closed says whether replies have closed: the end of the RSVP-by day,
// wedding time.
func closed(now time.Time) bool {
	by := Details.RSVPBy
	return !by.IsZero() && now.After(time.Date(by.Year(), by.Month(), by.Day()+1, 0, 0, 0, 0, tz))
}

func (s *Site) rsvpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /rsvp", s.rsvpLookup)
	mux.HandleFunc("GET /rsvp/search", s.rsvpSearch)
	mux.HandleFunc("GET /rsvp/go", s.rsvpGo)
	mux.HandleFunc("GET /rsvp/find", s.rsvpFind)
	mux.HandleFunc("POST /rsvp/find", s.rsvpFindCode)
	mux.HandleFunc("GET /rsvp/{code}", s.rsvpForm)
	mux.HandleFunc("POST /rsvp/{code}", s.rsvpSave)
	mux.HandleFunc("GET /rsvp/{code}/thanks", s.rsvpThanks)
}

func (s *Site) rsvpPage(w http.ResponseWriter, r *http.Request, status int, name string, d rsvpData) {
	pd := s.data(r)
	pd.RSVP = d
	s.render(w, status, name, "layout", pd)
}

// rsvpLookup is /rsvp: search by name (?q= without JavaScript; rsvp.js
// suggests as you type), or type a code.
func (s *Site) rsvpLookup(w http.ResponseWriter, r *http.Request) {
	var d rsvpData
	d.Query = strings.TrimSpace(r.URL.Query().Get("q"))
	d.Error = r.URL.Query().Get("error")
	if d.Query != "" {
		if !s.searches.Allow(gate.ClientIP(r)) {
			s.slowDown(w, r)
			return
		}
		m, err := s.store.Search(r.Context(), d.Query, searchMax)
		if err != nil {
			s.fail(w, err)
			return
		}
		d.Matches, d.Searched = m, true
	}
	s.rsvpPage(w, r, http.StatusOK, "rsvp", d)
}

// rsvpSearch suggests parties as the guest types.
func (s *Site) rsvpSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	w.Header().Set("Content-Type", "application/json")
	if len([]rune(q)) < searchMin {
		w.Write([]byte("[]"))
		return
	}
	if !s.searches.Allow(gate.ClientIP(r)) {
		http.Error(w, `{"error":"slow down"}`, http.StatusTooManyRequests)
		return
	}
	m, err := s.store.Search(r.Context(), q, searchMax)
	if err != nil {
		s.fail(w, err)
		return
	}
	type result struct {
		Name  string `json:"name"`
		Place string `json:"place,omitempty"`
		URL   string `json:"url"`
	}
	out := []result{}
	for _, x := range m {
		out = append(out, result{x.Name, x.Place, fmt.Sprintf("/rsvp/find?id=%d", x.ID)})
	}
	json.NewEncoder(w).Encode(out)
}

// rsvpGo takes a typed code to its form.
func (s *Site) rsvpGo(w http.ResponseWriter, r *http.Request) {
	code := cleanCode(r.URL.Query().Get("code"))
	if !codeRe.MatchString(code) {
		http.Redirect(w, r, "/rsvp?"+url.Values{"error": {"That code doesn't look right. It's the six letters and numbers on your invitation."}}.Encode(), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/rsvp/"+code, http.StatusSeeOther)
}

// cleanCode tidies a code as typed: case, spaces and dashes don't matter.
func cleanCode(s string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, strings.TrimSpace(s)))
}

func (s *Site) match(w http.ResponseWriter, r *http.Request) (store.Party, bool) {
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return store.Party{}, false
	}
	h, err := s.store.Party(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return h, false
	}
	if err != nil {
		s.fail(w, err)
		return h, false
	}
	return h, true
}

// rsvpFind asks for the code of the party picked from search.
func (s *Site) rsvpFind(w http.ResponseWriter, r *http.Request) {
	h, ok := s.match(w, r)
	if ok {
		s.rsvpPage(w, r, http.StatusOK, "rsvp_find", rsvpData{Find: store.Match{ID: h.ID, Name: h.Name}})
	}
}

func (s *Site) rsvpFindCode(w http.ResponseWriter, r *http.Request) {
	h, ok := s.match(w, r)
	if !ok {
		return
	}
	if !s.codes.Allow(gate.ClientIP(r)) {
		s.slowDown(w, r)
		return
	}
	code := cleanCode(r.FormValue("code"))
	if subtle.ConstantTimeCompare([]byte(code), []byte(h.Code)) != 1 {
		s.rsvpPage(w, r, http.StatusUnauthorized, "rsvp_find", rsvpData{Find: store.Match{ID: h.ID, Name: h.Name},
			Error: "That isn't the code on this invitation. Check the card, or write to us."})
		return
	}
	http.Redirect(w, r, "/rsvp/"+h.Code, http.StatusSeeOther)
}

// party loads the party for the code in the path. Unknown codes
// count against the caller, so codes can't be guessed by trying them all.
func (s *Site) party(w http.ResponseWriter, r *http.Request) (store.Party, bool) {
	code := strings.ToUpper(r.PathValue("code"))
	if !codeRe.MatchString(code) {
		s.notFound(w, r)
		return store.Party{}, false
	}
	h, err := s.store.ByCode(r.Context(), code)
	if errors.Is(err, store.ErrNotFound) {
		if !s.codes.Allow(gate.ClientIP(r)) {
			s.slowDown(w, r)
			return h, false
		}
		s.rsvpPage(w, r, http.StatusNotFound, "rsvp", rsvpData{Error: "We couldn't find an invitation with the code " + code + ". Check the card, or search by name."})
		return h, false
	}
	if err != nil {
		s.fail(w, err)
		return h, false
	}
	return h, true
}

func (s *Site) rsvpForm(w http.ResponseWriter, r *http.Request) {
	h, ok := s.party(w, r)
	if !ok {
		return
	}
	d := formData(h)
	for _, g := range h.Guests {
		v := guestView{ID: g.ID, Name: g.Name, Child: g.Child, Answer: g.Status(), Meal: g.Meal, Dietary: g.Dietary}
		if g.PlusOne {
			d.Extra = append(d.Extra, v)
		} else {
			d.Named = append(d.Named, v)
		}
	}
	d.Emails, d.Message = h.Emails, h.Message
	s.addBlanks(&d)
	s.rsvpPage(w, r, http.StatusOK, "rsvp_form", d)
}

func formData(h store.Party) rsvpData {
	return rsvpData{H: h, Meals: Details.Meals, Closed: closed(time.Now())}
}

// addBlanks adds rows for the open seats: the seats left on the invitation,
// or a few at a time for an open party.
func (s *Site) addBlanks(d *rsvpData) {
	limit := store.MaxOpenSeats
	if d.H.Seats != nil {
		limit = *d.H.Seats
	}
	open := limit - len(d.Named) - len(d.Extra)
	if d.H.Seats == nil {
		open = min(open, 6) // more than that: save, and the form offers more
	}
	for range max(open, 0) {
		d.Extra = append(d.Extra, guestView{})
	}
	if len(d.Emails) == 0 {
		d.Emails = []string{""}
	}
}

// maxEmails caps the email fields a reply can add.
const maxEmails = 5

// emailList reads the email fields (a comma list in one still works).
func emailList(fields []string) []string {
	var out []string
	for _, v := range fields {
		out = append(out, store.SplitList(v)...)
	}
	return out[:min(len(out), maxEmails)]
}

func (s *Site) rsvpSave(w http.ResponseWriter, r *http.Request) {
	h, ok := s.party(w, r)
	if !ok {
		return
	}
	if closed(time.Now()) {
		http.Redirect(w, r, "/rsvp/"+h.Code, http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	f := r.PostForm.Get
	reply := store.Reply{Guests: map[int64]store.GuestReply{}, Emails: emailList(r.PostForm["email"]), Message: f("message"), Meals: Details.Meals}
	d := formData(h)
	for _, g := range h.Guests {
		if g.PlusOne {
			continue
		}
		p := fmt.Sprintf("g%d.", g.ID)
		v := guestView{ID: g.ID, Name: g.Name, Child: g.Child, Answer: f(p + "attending"), Meal: f(p + "meal"), Dietary: f(p + "dietary")}
		d.Named = append(d.Named, v)
		if v.Answer == "yes" || v.Answer == "no" {
			reply.Guests[g.ID] = store.GuestReply{Attending: v.Answer == "yes", Meal: v.Meal, Dietary: v.Dietary}
		}
	}
	rows, _ := strconv.Atoi(f("extra_rows"))
	for i := range min(rows, store.MaxOpenSeats) {
		p := fmt.Sprintf("x%d.", i)
		id, _ := strconv.ParseInt(f(p+"id"), 10, 64)
		e := store.GuestReply{ID: id, Name: f(p + "name"), Meal: f(p + "meal"), Dietary: f(p + "dietary"), Attending: true}
		reply.Extra = append(reply.Extra, e)
		if id != 0 || strings.TrimSpace(e.Name) != "" {
			d.Extra = append(d.Extra, guestView{ID: id, Name: e.Name, Meal: e.Meal, Dietary: e.Dietary, Answer: "yes"})
		}
	}
	saved, err := s.store.SaveReply(r.Context(), h.Code, reply)
	if e, bad := store.IsReply(err); bad {
		d.Problems, d.Emails, d.Message = e.Problems, reply.Emails, f("message")
		s.addBlanks(&d)
		s.rsvpPage(w, r, http.StatusUnprocessableEntity, "rsvp_form", d)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("rsvp", "code", saved.Code)
	http.Redirect(w, r, "/rsvp/"+saved.Code+"/thanks", http.StatusSeeOther)
}

func (s *Site) rsvpThanks(w http.ResponseWriter, r *http.Request) {
	h, ok := s.party(w, r)
	if !ok {
		return
	}
	d := rsvpData{H: h}
	for _, g := range h.Guests {
		switch g.Status() {
		case "yes":
			d.Attending++
		case "no":
			d.Declined++
		}
	}
	s.rsvpPage(w, r, http.StatusOK, "thanks", d)
}

func (s *Site) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusNotFound, "notfound", "layout", s.data(r))
}

func (s *Site) slowDown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "600")
	s.rsvpPage(w, r, http.StatusTooManyRequests, "rsvp", rsvpData{Error: "That's a lot of tries. Please wait a few minutes, or write to us."})
}
