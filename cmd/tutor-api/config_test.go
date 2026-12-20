package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/mail"
)

func TestAuthEventOmitsEmail(t *testing.T) {
	var out bytes.Buffer
	newLogger(&out).Info("invite created", "email", "student@example.test", "invite_id", "invite-1")
	if strings.Contains(out.String(), "student@example.test") || !strings.Contains(out.String(), "invite-1") {
		t.Fatal("expected only the invitation identifier in the log")
	}
}

func TestMailConfig(t *testing.T) {
	t.Setenv("DATABASE_URL", "unused")
	t.Setenv("APP_ORIGIN", "http://localhost:8080")
	t.Setenv("GOAUTH_SECRET", strings.Repeat("x", 32))
	t.Setenv("SMTP_USERNAME_FILE", "")
	t.Setenv("SMTP_PASSWORD_FILE", "")
	t.Setenv("MAIL_FROM", "sender@example.test")
	t.Setenv("SMTP_HOST", "smtp.example.test")

	for _, command := range []string{"serve", "setup-role"} {
		cfg, err := loadConfig(command)
		if _, ok := cfg.mailer.(*mail.LogMailer); err != nil || !ok {
			t.Fatalf("local %s: %T, %v", command, cfg.mailer, err)
		}
	}
	t.Setenv("APP_ORIGIN", "https://staging.example.test")
	if cfg, err := loadConfig("migrate"); err != nil || cfg.mailer != nil {
		t.Fatalf("migration depends on email: %v", err)
	}

	for _, key := range []string{"SMTP_USERNAME_FILE", "SMTP_PASSWORD_FILE"} {
		if _, err := loadConfig("serve"); err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("expected missing %s, got %v", key, err)
		}
		path := filepath.Join(t.TempDir(), "secret")
		t.Setenv(key, path)
		for _, data := range []string{"", " \n", "sensitive\nsecond", "sensitive\n"} {
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if data != "sensitive\n" {
				if _, err := loadConfig("check-config"); err == nil || strings.Contains(err.Error(), "sensitive") {
					t.Fatalf("invalid secret handling for %s", key)
				}
			}
		}
	}
	for _, command := range []string{"serve", "setup-role", "check-config"} {
		cfg, err := loadConfig(command)
		if _, ok := cfg.mailer.(*mail.SMTPMailer); err != nil || !ok {
			t.Fatalf("staging %s: %T, %v", command, cfg.mailer, err)
		}
	}
	for _, key := range []string{"SMTP_HOST", "MAIL_FROM"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "invalid\r\nBcc: other@example.test")
			if _, err := loadConfig("check-config"); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}
