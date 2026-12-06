package main

import (
	"log/slog"
	"net/http"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/handler/httpapi"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/repository/postgres"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/usecase/userauth"
	"github.com/jackc/pgx/v5/pgxpool"
)

func newRouter(origin string, pool *pgxpool.Pool, provider *auth.Provider, logger *slog.Logger) (http.Handler, error) {
	profiles := postgres.NewProfiles(pool)
	onboarding := postgres.NewOnboardings(pool)
	invitations := postgres.NewInvitations(pool)
	return httpapi.NewRouter(origin, provider, httpapi.UseCases{
		Register:         userauth.NewRegister(onboarding, profiles, provider),
		GetProfile:       userauth.NewGetProfile(profiles),
		CompleteProfile:  userauth.NewCompleteProfile(onboarding, profiles),
		IssueInvitation:  userauth.NewIssueInvitation(profiles, invitations, provider),
		AcceptInvitation: userauth.NewAcceptInvitation(onboarding, profiles, provider),
	}, logger)
}
