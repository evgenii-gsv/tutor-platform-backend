package userauth

import (
	"context"
	"errors"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type recoveryOnboarding interface {
	FindIDBySubject(ctx context.Context, subjectID string) (string, error)
	SaveSubject(ctx context.Context, attemptID, email, subjectID string) error
}

type recoveryProfiles interface {
	profileReader
	profileLinker
}

type CompleteProfile struct {
	onboarding recoveryOnboarding
	profiles   recoveryProfiles
}

func NewCompleteProfile(onboarding recoveryOnboarding, profiles recoveryProfiles) *CompleteProfile {
	return &CompleteProfile{onboarding: onboarding, profiles: profiles}
}

func (u *CompleteProfile) Execute(ctx context.Context, subject domain.Subject) (domain.Profile, error) {
	profile, err := u.profiles.FindBySubject(ctx, subject.ID)
	if !errors.Is(err, domain.ErrPending) {
		return profile, err
	}
	id, err := u.onboarding.FindIDBySubject(ctx, subject.ID)
	if err != nil {
		return domain.Profile{}, err
	}
	if id == "" {
		if subject.EnrollmentID == "" {
			return domain.Profile{}, domain.ErrPending
		}
		id = subject.EnrollmentID
		if err := u.onboarding.SaveSubject(ctx, id, subject.Email, subject.ID); err != nil {
			return domain.Profile{}, err
		}
	}
	return u.profiles.Link(ctx, id, subject.ID)
}
