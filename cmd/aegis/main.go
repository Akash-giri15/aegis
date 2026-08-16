// Command aegis is the entrypoint for the gateway.
//
// Phase 3 scope: bare reverse proxy + health endpoint, to validate the local
// dev environment end-to-end. No rate limiting yet — that's Phase 4.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/YOUR_USERNAME/aegis/internal/config"
	"github.com/YOUR_USERNAME/aegis/internal/proxy"
)

func main() {
	cfg := config.Load()

	backend, err := proxy.NewSingleBackend(cfg.BackendURL)
	if err != nil {
		log.Fatalf("invalid backend url %q: %v", cfg.BackendURL, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("/", backend)

	srv := &http.Server{
		Addr:         cfg.ListenAddr,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("aegis listening on %s, proxying to %s", cfg.ListenAddr, cfg.BackendURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
