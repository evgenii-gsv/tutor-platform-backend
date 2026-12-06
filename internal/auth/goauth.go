package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goauth "github.com/nazimdjebloun/go-auth"
	"github.com/nazimdjebloun/go-auth/domain"
	"github.com/nazimdjebloun/go-auth/hasher/argon2id"
	"github.com/nazimdjebloun/go-auth/port"
	"github.com/nazimdjebloun/go-auth/ratelimit"
)

const (
	DefaultRole      = "tutor-account"
	InvitePermission = "goauth.app.invites.create"
	enrollmentPrefix = "Tutor enrollment "
)

type Settings struct {
	Origin       string
	Secret       string
	Local        bool
	Role         string
	InviteTTL    time.Duration
	VerifyTTL    time.Duration
	SessionTTL   time.Duration
	IdleTTL      time.Duration
	RefreshGrace *time.Duration
	VerifyResend time.Duration
	RouteLimits  map[string]ratelimit.Rate
}

type Provider struct {
	*goauth.Auth
}

func New(ctx context.Context, pool *pgxpool.Pool, settings Settings, mailer port.Mailer, logger *slog.Logger) (*Provider, error) {
	environment := goauth.EnvironmentProd
	if settings.Local {
		environment = goauth.EnvironmentDev
	}
	options := []goauth.Option{
		goauth.WithApp(goauth.AppConfig{
			Name: "Tutor Platform", BaseURL: settings.Origin, Environment: environment,
			Database: goauth.DatabaseConfig{Pool: pool, Driver: goauth.DriverPostgres},
		}),
		goauth.WithTransport(goauth.TransportBrowser),
		goauth.WithBrowser(goauth.BrowserConfig{AllowedOrigins: []string{settings.Origin}}),
		goauth.WithSecret(settings.Secret),
		goauth.WithLogger(logger),
		goauth.WithMailer(invitationMailer{next: mailer, linkPrefix: settings.Origin + "/invite?token="}),
		goauth.WithRegistration(goauth.RegistrationConfig{
			EmailPassword: true, AllowPublic: true, InviteSignup: true, RequireEmailVerification: true,
			InviteTTL: settings.InviteTTL, VerificationCodeTTL: settings.VerifyTTL, VerificationResendInterval: settings.VerifyResend,
		}),
		goauth.WithSession(goauth.SessionConfig{
			TTL: settings.SessionTTL, RefreshTokenTTL: settings.SessionTTL, MaxLifetime: settings.SessionTTL,
			IdleTTL: settings.IdleTTL, GraceWindow: settings.RefreshGrace,
		}),
		goauth.WithSecurity(goauth.SecurityConfig{
			PasswordPolicy: domain.PasswordPolicy{MinLength: 12, MaxLength: 128, RequireLetter: true, RequireDigit: true},
		}),
		goauth.WithPasswordHashing(goauth.PasswordHashingConfig{Hasher: argon2id.New(argon2id.DefaultOptions()), Concurrency: 2}),
		goauth.WithAppPermissions(goauth.AppPermissionsConfig{Enable: true, DefaultRoleSlug: settings.Role}),
		goauth.WithRateLimitRoute("POST /student-invitations", ratelimit.Rate{Requests: 10, Window: time.Minute}),
		goauth.WithRateLimitRoute("POST /student-invitations/accept", ratelimit.Rate{Requests: 10, Window: time.Minute}),
	}
	for pattern, limit := range settings.RouteLimits {
		options = append(options, goauth.WithRateLimitRoute(pattern, limit))
	}
	config, err := goauth.NewConfig(options...)
	if err != nil {
		return nil, err
	}
	instance, err := goauth.New(ctx, config)
	if err != nil {
		return nil, err
	}
	return &Provider{Auth: instance}, nil
}
