package userauth

import (
	"context"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type profileReader interface {
	FindBySubject(ctx context.Context, subjectID string) (domain.Profile, error)
}

type GetProfile struct {
	profiles profileReader
}

func NewGetProfile(profiles profileReader) *GetProfile {
	return &GetProfile{profiles: profiles}
}

func (u *GetProfile) Execute(ctx context.Context, subjectID string) (domain.Profile, error) {
	return u.profiles.FindBySubject(ctx, subjectID)
}
