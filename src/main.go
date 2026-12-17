// nuptials serves the wedding site from a single binary: pages, static files,
// and the pre-launch splash gate.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"nuptials/src/gate"
	"nuptials/src/site"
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

	s := site.New(log, env("DEV", "") != "")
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

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", addr)
		errc <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
	return nil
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
