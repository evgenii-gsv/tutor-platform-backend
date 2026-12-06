package auth

import (
	"context"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/nazimdjebloun/go-auth/api"
	"github.com/nazimdjebloun/go-auth/domain"
)

func (p *Provider) RevokeAll(ctx context.Context, actor userauth.Subject) error {
	if actor.ID == "" || actor.SessionID == "" {
		return domain.ErrInvalidCredentials
	}
	return p.Account(api.Actor{UserID: actor.ID, SessionID: actor.SessionID}).Session.RevokeAll(ctx)
}
