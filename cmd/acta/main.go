// Command acta takes entries over HTTP and serves them as Atom feeds.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/sanchpet/acta/internal/server"
	"github.com/sanchpet/acta/internal/store"
)

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	token := os.Getenv("ACTA_TOKEN")
	keep, err := strconv.Atoi(env("ACTA_KEEP", "50"))
	dir := env("ACTA_DATA_DIR", "/data")
	switch {
	case token == "":
		err = errors.New("ACTA_TOKEN is not set")
	case err != nil || keep < 1:
		err = errors.New("ACTA_KEEP must be a positive number")
	default:
		// Fail at start, not at the first post, when the volume is missing or read-only.
		var probe *os.File
		if probe, err = os.CreateTemp(dir, ".probe"); err == nil {
			err = errors.Join(probe.Close(), os.Remove(probe.Name()))
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "acta:", err)
		os.Exit(2)
	}

	srv := &http.Server{
		Addr: env("ACTA_LISTEN", ":8080"),
		Handler: (&server.Server{
			Store:   store.New(dir, keep),
			Token:   token,
			BaseURL: os.Getenv("ACTA_BASE_URL"),
			Log:     log,
		}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Error("shutdown", "err", err)
		}
	}()

	log.Info("listening", "addr", srv.Addr, "data", dir, "keep", keep)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}
