package main

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/mail"
	"github.com/nazimdjebloun/go-auth/port"
)

type config struct {
	databaseURL string
	httpAddr    string
	auth        auth.Settings
	mailer      port.Mailer
}

func loadConfig(command string) (config, error) {
	cfg := config{
		databaseURL: os.Getenv("DATABASE_URL"),
		httpAddr:    os.Getenv("HTTP_ADDR"),
		auth: auth.Settings{
			Origin: os.Getenv("APP_ORIGIN"), Secret: os.Getenv("GOAUTH_SECRET"),
			Role: auth.DefaultRole, InviteTTL: 24 * time.Hour, VerifyTTL: 15 * time.Minute,
			SessionTTL: 30 * 24 * time.Hour, IdleTTL: 7 * 24 * time.Hour,
		},
	}
	if cfg.databaseURL == "" {
		return config{}, errors.New("DATABASE_URL is required")
	}
	if command == "migrate" {
		return cfg, nil
	}
	if cfg.httpAddr == "" {
		cfg.httpAddr = "127.0.0.1:8080"
	}
	origin, err := url.Parse(cfg.auth.Origin)
	if err != nil || origin.Hostname() == "" || (origin.Scheme != "https" && origin.Scheme != "http") ||
		origin.Path != "" || origin.User != nil || origin.ForceQuery || origin.RawQuery != "" ||
		strings.Contains(cfg.auth.Origin, "#") {
		return config{}, errors.New("APP_ORIGIN must be an HTTP(S) origin without a path, query or fragment")
	}
	if origin.Scheme == "http" {
		switch origin.Hostname() {
		case "localhost", "127.0.0.1", "::1":
			cfg.auth.Local = true
		default:
			return config{}, errors.New("APP_ORIGIN must use HTTPS outside localhost")
		}
	}
	if len(cfg.auth.Secret) < 32 {
		return config{}, errors.New("GOAUTH_SECRET must contain at least 32 bytes")
	}
	if cfg.auth.Local {
		cfg.mailer = mail.NewLogMailer(os.Stdout)
		return cfg, nil
	}
	username, err := readSecret("SMTP_USERNAME_FILE")
	if err != nil {
		return config{}, err
	}
	password, err := readSecret("SMTP_PASSWORD_FILE")
	if err != nil {
		return config{}, err
	}
	cfg.mailer, err = mail.NewSMTPMailer(os.Getenv("SMTP_HOST"), os.Getenv("MAIL_FROM"), username, password)
	if err != nil {
		return config{}, err
	}
	return cfg, nil
}

func readSecret(name string) (string, error) {
	data, err := os.ReadFile(os.Getenv(name))
	value := strings.TrimSpace(string(data))
	if err != nil || value == "" || strings.ContainsAny(value, "\r\n\x00") {
		return "", errors.New(name + " must point to a readable, non-empty single-line secret")
	}
	return value, nil
}
