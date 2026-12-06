package userauth

import (
	"context"
	"errors"
	"time"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type onboardingWriter interface {
	SaveSubject(ctx context.Context, attemptID, email, subjectID string) error
	End(ctx context.Context, attemptID string, state domain.OnboardingState) error
}

type profileLinker interface {
	Link(ctx context.Context, attemptID, subjectID string) (domain.Profile, error)
}

func finishOnboarding(ctx context.Context, onboarding onboardingWriter, profiles profileLinker,
	attempt domain.Onboarding, subjectID string, providerErr error) (domain.Profile, error) {
	ctx, cancel := settle(ctx)
	defer cancel()
	if providerErr == nil && subjectID == "" {
		providerErr = domain.ErrReconcile
	}
	if providerErr != nil {
		state := domain.OnboardingFailed
		if errors.Is(providerErr, domain.ErrReconcile) {
			state = domain.OnboardingReconcile
		}
		if err := onboarding.End(ctx, attempt.ID, state); err != nil {
			return domain.Profile{}, errors.Join(domain.ErrReconcile, err)
		}
		return domain.Profile{}, providerErr
	}
	if err := onboarding.SaveSubject(ctx, attempt.ID, attempt.Contact.Email, subjectID); err != nil {
		return domain.Profile{}, errors.Join(domain.ErrReconcile, err)
	}
	profile, err := profiles.Link(ctx, attempt.ID, subjectID)
	if err != nil {
		return domain.Profile{}, errors.Join(domain.ErrReconcile, err)
	}
	return profile, nil
}

func settle(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}
