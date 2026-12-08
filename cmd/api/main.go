package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/genuinovictor/go-wallet-api/internal/httpapi"
	"github.com/genuinovictor/go-wallet-api/internal/journal"
	"github.com/genuinovictor/go-wallet-api/internal/wallet"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("falha ao iniciar", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := env("ADDR", ":8080")
	path := env("JOURNAL_PATH", "wallet.journal")

	j, err := journal.Open(path, env("JOURNAL_FSYNC", "true") == "true")
	if err != nil {
		return err
	}
	defer j.Close()

	events, err := j.ReadAll()
	if err != nil {
		return err
	}
	svc := wallet.NewService(j)
	if err := svc.Restore(events); err != nil {
		return err
	}
	log.Info("estado restaurado", "eventos", len(events), "journal", path)

	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(svc, log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Info("API no ar", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("desligando com segurança...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
