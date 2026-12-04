package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/jonakote/genesis/genesis-ui/internal/server"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "UI listen address")
	engineURL := flag.String("engine-url", "http://127.0.0.1:8081", "engine API origin")
	flag.Parse()

	handler, err := server.NewHandler(server.Config{EngineURL: *engineURL})
	if err != nil {
		log.Fatalf("configure UI server: %v", err)
	}
	server := &http.Server{
		Addr:              *listen,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("Genesis UI listening on %s; engine API %s", *listen, *engineURL)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("UI server: %v", err)
	}
}
