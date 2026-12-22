// nuptials serves the wedding site from a single binary: pages, static files,
// the pre-launch splash gate, and, on a separate private listener, the admin.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"nuptials/src/admin"
	"nuptials/src/gate"
	"nuptials/src/site"
	"nuptials/src/store"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	// Loopback by default; the container sets ADDR=0.0.0.0:4321 on the private Docker network only.
	addr := env("ADDR", "127.0.0.1:4321")

	dev := env("DEV", "") != ""
	st, err := store.Open(env("DB_PATH", "data/nuptials.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	s := site.New(log, st, dev)
	if err := s.Check(); err != nil {
		return err
	}

	// The splash gate is on unless explicitly disabled, so a misconfigured
	// deploy stays hidden rather than going public. Set GATE=off at launch.
	var wrap site.Wrapper
	if env("GATE", "on") != "off" {
		g, err := gate.New(secret("GATE_PASSWORD_HASH"), []byte(secret("GATE_SESSION_KEY")), log, s.Splash)
		if err != nil {
			return err
		}
		wrap = g
		log.Info("splash gate on")
	} else {
		log.Info("splash gate off; full site is public")
	}

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(wrap),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 2)
	go func() {
		log.Info("listening", "addr", addr)
		errc <- httpSrv.ListenAndServe()
	}()
	servers := []*http.Server{httpSrv}

	// The admin never shares the public listener. In production it's a Unix
	// socket reached over SSH (ADMIN_ADDR=unix:/path); in dev, loopback.
	// ADMIN_ADDR=off turns it off.
	//
	// ADMIN_PROXY_ADDR is a second admin listener for oauth2-proxy, which signs
	// people in at ADMIN_HOST (e.g. admin.canter.wedding). It only starts with
	// an allowlist (ADMIN_EMAILS or ADMIN_EMAILS_FILE, one per line or comma
	// separated); without one it stays off.
	adminAddr, proxyAddr := env("ADMIN_ADDR", "127.0.0.1:4322"), env("ADMIN_PROXY_ADDR", "off")
	if adminAddr != "off" || proxyAddr != "off" {
		a := admin.New(log, st, s.Static(), site.Details.Couple, site.Details.URL, dev)
		if err := a.Check(); err != nil {
			return err
		}
		if adminAddr != "off" {
			if srv := serveAdmin(log, a.Handler(), adminAddr, errc); srv != nil {
				servers = append(servers, srv)
			}
		}
		if proxyAddr != "off" {
			emails, host := store.SplitList(secret("ADMIN_EMAILS")), env("ADMIN_HOST", "")
			if len(emails) == 0 || host == "" {
				log.Error("admin proxy listener off: set ADMIN_HOST and ADMIN_EMAILS (or ADMIN_EMAILS_FILE)")
			} else if srv := serveAdmin(log, a.ProxyHandler(host, emails, env("ADMIN_SIGN_OUT_URL", "")), proxyAddr, errc); srv != nil {
				log.Info("admin proxy allowlist", "host", host, "emails", len(emails))
				servers = append(servers, srv)
			}
		}
	}

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, srv := range servers {
			srv.Shutdown(shutdownCtx)
		}
	}
	return nil
}

// serveAdmin starts the admin listener. If it can't listen it logs why and
// returns nil: the public site stays up and only the admin is missing.
func serveAdmin(log *slog.Logger, h http.Handler, addr string, errc chan<- error) *http.Server {
	ln, err := listen(addr)
	if err != nil {
		log.Error("admin unavailable", "addr", addr, "err", err)
		return nil
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second, // CSV uploads
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Info("admin listening", "addr", addr)
		errc <- srv.Serve(ln)
	}()
	return srv
}

// listen opens a TCP address, or a Unix socket for "unix:/path". The socket
// is group read/write only, so just the server's admins can connect.
func listen(addr string) (net.Listener, error) {
	path, ok := strings.CutPrefix(addr, "unix:")
	if !ok {
		return net.Listen("tcp", addr)
	}
	os.Remove(path) // a stale socket from the last run
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// secret reads KEY_FILE if set (e.g. a compose secret), else KEY.
func secret(key string) string {
	if path := os.Getenv(key + "_FILE"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	return os.Getenv(key)
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
