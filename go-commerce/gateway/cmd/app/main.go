package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/adapter"
	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/authn"
	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/config"
	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/httpapi"
)

func main() {
	cfg, err := config.New()

	if err != nil {
		log.Fatalf("read gateway config: %v", err)
	}

	verifier, err := authn.FromEnv()

	if err != nil {
		log.Fatal(err)
	}

	security, err := httpapi.SecurityFromEnv()

	if err != nil {
		log.Fatal(err)
	}

	backend, closeBackend, err := adapter.New(
		cfg.Clients.CartGRPCAddr,
		cfg.Clients.LOMSGRPCAddr,
		cfg.Clients.NotifierGRPCAddr,
	)

	if err != nil {
		log.Fatal(err)
	}

	defer closeBackend()

	const headerTimeout = 5 * time.Second

	const readTimeout = 10 * time.Second

	const writeTimeout = 15 * time.Second

	srv := &http.Server{
		Addr:              ":" + cfg.HTTP.Port,
		Handler:           httpapi.Handler(backend, verifier, security),
		ReadHeaderTimeout: headerTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	defer stop()

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), headerTimeout)

		defer cancel()

		_ = srv.Shutdown(shutdown)
	}()

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
	}
}
