package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"authzservice/internal/authz"
	"authzservice/internal/httpapi"
	"authzservice/internal/leastprivilege"
)

func main() {
	if err := run(); err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "directory for JSON authorization state")
	adminToken := flag.String("admin-token", os.Getenv("AUTHZ_ADMIN_TOKEN"), "bearer token for admin endpoints (empty disables them)")
	seed := flag.Bool("seed", true, "seed the local demo grant")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	store, err := authz.NewStore(*dataDir)
	if err != nil {
		return err
	}
	vault := authz.NewVault()
	policies, err := leastprivilege.New()
	if err != nil {
		return err
	}
	service := authz.NewService(store, vault, policies, authz.MockExecutor{}, logger)

	if *seed {
		grantID, err := seedDemo(store, vault)
		if err != nil {
			return fmt.Errorf("seed demo: %w", err)
		}
		logger.Info("demo authorization ready",
			"grant_id", grantID,
			"authorization_page", "/auth/authorize?grant_id="+grantID,
			"state_file", store.StatePath())
	}
	if *adminToken == "" {
		logger.Warn("admin API disabled: set -admin-token or AUTHZ_ADMIN_TOKEN")
	}
	handler, err := httpapi.New(service, *adminToken, logger)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	logger.Info("listening", "addr", *addr)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func seedDemo(store *authz.Store, vault *authz.Vault) (string, error) {
	const (
		oauthID  = "oauth_mail_u1_t1"
		grantID  = "grant_mail_send_u1_t1"
		credRef  = "cred_mail_send_u1_t1"
		userID   = "u1"
		tenantID = "t1"
	)
	if _, err := store.GetOAuthGrant(oauthID); errors.Is(err, authz.ErrNotFound) {
		_, err := store.AddOAuthGrant(authz.OAuthGrant{
			ID:        oauthID,
			UserID:    userID,
			TenantID:  tenantID,
			Provider:  "mail",
			Scopes:    []string{"mail.send", "mail.draft"},
			ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
		})
		if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	if _, err := store.GetUserGrant(grantID); errors.Is(err, authz.ErrNotFound) {
		_, err := store.AddUserGrant(authz.UserGrant{
			ID:            grantID,
			UserID:        userID,
			TenantID:      tenantID,
			Action:        "email.send",
			Provider:      "mail",
			OAuthGrantID:  oauthID,
			Scopes:        []string{"mail.send"},
			CredentialRef: credRef,
		})
		if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	secret, err := randomSecret()
	if err != nil {
		return "", err
	}
	err = vault.Put(credRef, userID, tenantID, "email.send", "mail", []string{"mail.send"}, secret)
	if err != nil && !errors.Is(err, authz.ErrConflict) {
		return "", err
	}
	return grantID, nil
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate demo credential: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
