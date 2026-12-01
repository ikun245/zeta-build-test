package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"zeta/server/builds"
	"zeta/server/internal/api"
	"zeta/server/internal/store"
)

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	username := os.Getenv("ADMIN_USERNAME")
	passwordHash := os.Getenv("ADMIN_PASSWORD_HASH")
	jwtSecret, jwtErr := base64.StdEncoding.DecodeString(os.Getenv("JWT_SECRET"))
	seed, seedErr := base64.StdEncoding.DecodeString(os.Getenv("CONFIG_SIGNING_SEED"))
	if dsn == "" || username == "" || passwordHash == "" || jwtErr != nil || len(jwtSecret) < 32 ||
		seedErr != nil || len(seed) != ed25519.SeedSize {
		return errors.New("DATABASE_URL, ADMIN_USERNAME, ADMIN_PASSWORD_HASH, JWT_SECRET and CONFIG_SIGNING_SEED must be configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		return fmt.Errorf("database setup failed: %w", err)
	}
	defer db.Close()
	settings := api.Settings{
		Username: username, PasswordHash: []byte(passwordHash),
		JWTSecret: jwtSecret, SigningKey: ed25519.NewKeyFromSeed(seed),
	}
	owner, repo, token, ref := os.Getenv("GITHUB_OWNER"), os.Getenv("GITHUB_REPO"), os.Getenv("GITHUB_TOKEN"), os.Getenv("GITHUB_REF")
	if owner != "" || repo != "" || token != "" || ref != "" {
		if ref == "" {
			return errors.New("GITHUB_REF is required when GitHub builds are configured")
		}
		client, err := builds.NewGitHub(owner, repo, token)
		if err != nil {
			return fmt.Errorf("GitHub configuration: %w", err)
		}
		settings.GitHub, settings.GitHubRef, settings.BuildStore = client, ref, db
		settings.DistributionURL = os.Getenv("DISTRIBUTION_URL")
		settings.DistributionKey = base64.StdEncoding.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey))
		if settings.DistributionURL == "" {
			return errors.New("DISTRIBUTION_URL is required when GitHub builds are configured")
		}
	}
	router, err := api.New(db, settings)
	if err != nil {
		return err
	}
	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{
		Addr: address, Handler: router, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve API: %w", err)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return fmt.Errorf("shutdown API: %w", err)
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
