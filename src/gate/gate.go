// Package gate hides the site behind a "coming soon" splash until launch.
// Visitors who know the shared password unlock the full site with a signed
// cookie. The password is stored only as a bcrypt hash.
package gate

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	cookieName = "nuptials_gate"
	cookieTTL  = 24 * time.Hour
	minKeyLen  = 32
)

// What the splash page itself needs; everything else is gated.
func public(path string) bool {
	switch path {
	case "/healthz", "/favicon.ico", "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png",
		"/robots.txt", "/site.webmanifest",
		"/static/favicon.svg", "/static/css/site.css", "/static/js/garden.js", "/static/og.png":
		return true
	}
	return strings.HasPrefix(path, "/static/fonts/") || strings.HasPrefix(path, "/static/icons/")
}

// SplashFunc renders the splash page with the given status, the path to
// return to after unlocking, and an error message (empty for none).
type SplashFunc func(w http.ResponseWriter, r *http.Request, status int, next, msg string)

type Gate struct {
	hash    []byte
	key     []byte
	limiter *Limiter
	log     *slog.Logger
	splash  SplashFunc
}

// New returns a gate checking passwords against bcrypt passwordHash and
// signing cookies with sessionKey. An empty sessionKey gets a random one,
// which logs everyone out on restart.
func New(passwordHash string, sessionKey []byte, log *slog.Logger, splash SplashFunc) (*Gate, error) {
	if passwordHash == "" {
		return nil, errors.New("gate is on but GATE_PASSWORD_HASH is not set (generate with scripts/hash-password.sh, or set GATE=off)")
	}
	if _, err := bcrypt.Cost([]byte(passwordHash)); err != nil {
		return nil, errors.New("GATE_PASSWORD_HASH is not a bcrypt hash")
	}
	switch {
	case len(sessionKey) == 0:
		sessionKey = make([]byte, minKeyLen)
		rand.Read(sessionKey)
		log.Warn("GATE_SESSION_KEY not set; using a random key, so unlocks reset on restart")
	case len(sessionKey) < minKeyLen:
		return nil, errors.New("GATE_SESSION_KEY must be at least 32 bytes (openssl rand -hex 32)")
	}
	return &Gate{
		hash:    []byte(passwordHash),
		key:     sessionKey,
		limiter: NewLimiter(10, 10*time.Minute),
		log:     log,
		splash:  splash,
	}, nil
}

// Wrap serves next to unlocked visitors and the splash page to everyone else.
func (g *Gate) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/unlock" && r.Method == http.MethodPost:
			g.unlock(w, r)
		case public(r.URL.Path) || g.unlocked(r):
			next.ServeHTTP(w, r)
		default:
			// 200, not 401: link previews (iMessage, Slack, ...) skip pages
			// that answer with an error, and the splash is all they'd see.
			g.splash(w, r, http.StatusOK, r.URL.RequestURI(), "")
		}
	})
}

func (g *Gate) unlock(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	next := safeNext(r.PostFormValue("next"))

	if !g.limiter.Allow(ClientIP(r)) {
		g.splash(w, r, http.StatusTooManyRequests, next, "Too many tries. Give it a few minutes.")
		return
	}
	if bcrypt.CompareHashAndPassword(g.hash, []byte(r.PostFormValue("password"))) != nil {
		g.splash(w, r, http.StatusUnauthorized, next, "That's not it. Try again?")
		return
	}

	expires := time.Now().Add(cookieTTL)
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    g.sign(expires),
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// Cookie value: <unix expiry>.<base64 HMAC-SHA256(key, expiry)>
func (g *Gate) sign(expires time.Time) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	return exp + "." + base64.RawURLEncoding.EncodeToString(g.mac(exp))
}

func (g *Gate) unlocked(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	exp, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, g.mac(exp)) {
		return false
	}
	unix, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && time.Now().Before(time.Unix(unix, 0))
}

func (g *Gate) mac(msg string) []byte {
	m := hmac.New(sha256.New, g.key)
	m.Write([]byte("gate:" + msg))
	return m.Sum(nil)
}

// safeNext keeps post-unlock redirects on this site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") || next == "/unlock" {
		return "/"
	}
	return next
}

// The server is only reachable through Caddy, which sets X-Forwarded-For and
// X-Forwarded-Proto itself; the rightmost XFF entry is the real client.
// ClientIP is the caller's address: the last X-Forwarded-For hop (Caddy
// appends the real one), or the connection's.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
