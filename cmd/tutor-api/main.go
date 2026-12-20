package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/repository/postgres"
	"github.com/nazimdjebloun/go-auth/api"
)

func main() {
	logger := newLogger(os.Stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], logger); err != nil {
		logger.Error("tutor-api stopped", "error", err)
		os.Exit(1)
	}
}

func newLogger(output io.Writer) *slog.Logger {
	// go-auth includes the account email in registration and invitation events.
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if attr.Key == "email" {
				return slog.Attr{}
			}
			return attr
		},
	}))
}

func run(ctx context.Context, args []string, logger *slog.Logger) error {
	if len(args) != 1 || !slices.Contains([]string{"serve", "migrate", "setup-role", "check-config"}, args[0]) {
		return errors.New("usage: tutor-api {serve|migrate|setup-role|check-config}")
	}
	command := args[0]
	cfg, err := loadConfig(command)
	if err != nil || command == "check-config" {
		return err
	}
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	pool, err := postgres.Open(connectCtx, cfg.databaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()
	if command == "migrate" {
		return migrate(ctx, pool)
	}

	provider, err := auth.New(ctx, pool, cfg.auth, cfg.mailer, logger)
	if err != nil {
		return err
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := provider.Shutdown(shutdown); err != nil {
			logger.Error("go-auth shutdown failed")
		}
	}()
	if command == "setup-role" {
		return setupRole(ctx, provider)
	}

	handler, err := newRouter(cfg.auth.Origin, pool, provider, logger)
	if err != nil {
		return err
	}
	return serve(ctx, cfg.httpAddr, handler, logger)
}

func serve(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	server := &http.Server{
		Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 25 * time.Second, IdleTimeout: 60 * time.Second,
	}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	logger.Info("HTTP server starting", "address", addr)
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		return nil
	}
}

func setupRole(ctx context.Context, provider *auth.Provider) error {
	email, password := os.Getenv("ADMIN_EMAIL"), os.Getenv("ADMIN_PASSWORD")
	if email == "" || password == "" {
		return errors.New("ADMIN_EMAIL and ADMIN_PASSWORD are required for setup-role")
	}
	services := provider.Services()
	login, err := services.Auth.AdminLogin(ctx, api.LoginInput{Email: email, Password: password})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Enter the code from the administrator's email.")
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		return errors.New("administrator email code is required")
	}
	verified, err := services.TwoFactor.Verify(ctx, api.VerifyTwoFactorInput{
		ChallengeID: login.TwoFactorChallenge, BindingToken: login.BindingToken(), Code: strings.TrimSpace(scanner.Text()),
	})
	if err != nil {
		return err
	}
	actor := api.Actor{UserID: verified.User.ID, SessionID: verified.Session.ID}
	defer provider.Trusted().Session.RevokeByID(ctx, actor.SessionID)
	existing, err := services.AppPermissions.ListRoles(ctx, api.ListAppRolesInput{Actor: actor})
	if err != nil {
		return err
	}
	permission := []string{auth.InvitePermission}
	for _, role := range existing {
		if role.Slug == auth.DefaultRole {
			if !role.IsEnabled || role.SystemKey != nil || !slices.Equal(role.PermissionKeys, permission) {
				return errors.New("existing tutor-account role has unexpected state or privileges")
			}
			return nil
		}
	}
	_, err = services.AppPermissions.CreateRole(ctx, api.CreateAppRoleInput{
		Actor: actor, Slug: auth.DefaultRole, Name: "Tutor account", PermissionKeys: permission,
	})
	return err
}
