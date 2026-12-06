package userauth

import (
	"context"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type registrationOnboarding interface {
	onboardingWriter
	ReserveRegistration(context.Context, domain.Contact, domain.Role) (domain.Onboarding, error)
}

type registrar interface {
	RegisterAccount(ctx context.Context, attemptID, email, password string) (domain.Signup, error)
}

type Register struct {
	onboarding registrationOnboarding
	profiles   profileLinker
	auth       registrar
}

func NewRegister(onboarding registrationOnboarding, profiles profileLinker, auth registrar) *Register {
	return &Register{onboarding: onboarding, profiles: profiles, auth: auth}
}

func (u *Register) Execute(ctx context.Context, contact domain.Contact, password string) (domain.Delivery, error) {
	contact, err := contact.Normalize()
	if err != nil {
		return "", err
	}
	attempt, err := u.onboarding.ReserveRegistration(ctx, contact, domain.Teacher)
	if err != nil {
		return "", err
	}
	signup, err := u.auth.RegisterAccount(ctx, attempt.ID, contact.Email, password)
	if _, err := finishOnboarding(ctx, u.onboarding, u.profiles, attempt, signup.SubjectID, err); err != nil {
		return "", err
	}
	return signup.Delivery, nil
}
