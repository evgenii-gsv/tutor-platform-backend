package userauth

import (
	"context"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type studentOnboarding interface {
	onboardingWriter
	ReserveStudent(context.Context, domain.InvitationProof) (domain.Onboarding, error)
}

type invitationAcceptor interface {
	FindInvitation(ctx context.Context, token string) (domain.InvitationProof, error)
	AcceptStudent(ctx context.Context, attemptID, token, password string) (string, error)
}

type AcceptInvitation struct {
	onboarding studentOnboarding
	profiles   profileLinker
	auth       invitationAcceptor
}

func NewAcceptInvitation(onboarding studentOnboarding, profiles profileLinker, auth invitationAcceptor) *AcceptInvitation {
	return &AcceptInvitation{onboarding: onboarding, profiles: profiles, auth: auth}
}

func (u *AcceptInvitation) Execute(ctx context.Context, token, password string) (domain.Profile, error) {
	if token == "" || len(token) > 256 {
		return domain.Profile{}, domain.ErrInvalid
	}
	invitation, err := u.auth.FindInvitation(ctx, token)
	if err != nil {
		return domain.Profile{}, err
	}
	attempt, err := u.onboarding.ReserveStudent(ctx, invitation)
	if err != nil {
		return domain.Profile{}, err
	}
	subjectID, err := u.auth.AcceptStudent(ctx, attempt.ID, token, password)
	return finishOnboarding(ctx, u.onboarding, u.profiles, attempt, subjectID, err)
}
