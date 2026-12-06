package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/nazimdjebloun/go-auth/api"
	"github.com/nazimdjebloun/go-auth/domain"
	"github.com/nazimdjebloun/go-auth/port"
)

func (p *Provider) RegisterAccount(ctx context.Context, attemptID, email, password string) (userauth.Signup, error) {
	result, err := p.Register(ctx, api.RegisterInput{Email: email, Name: enrollmentPrefix + attemptID, Password: password})
	if err != nil {
		return userauth.Signup{}, signupError(err)
	}
	if result == nil || result.User == nil {
		return userauth.Signup{}, userauth.ErrReconcile
	}
	delivery := userauth.DeliveryUnknown
	switch string(result.VerificationDelivery) {
	case "sent":
		delivery = userauth.DeliverySent
	case "failed":
		delivery = userauth.DeliveryFailed
	}
	return userauth.Signup{SubjectID: result.User.ID, Delivery: delivery}, nil
}

func (p *Provider) AcceptStudent(ctx context.Context, attemptID, token, password string) (string, error) {
	result, err := p.Services().Invite.CompleteInviteRegistration(ctx, api.CompleteInviteRegistrationInput{
		Code: token, Name: enrollmentPrefix + attemptID, Password: password, ConfirmPassword: password,
	})
	if err != nil {
		return "", signupError(err)
	}
	if result == nil || result.User == nil || !result.User.IsVerified {
		return "", userauth.ErrReconcile
	}
	return result.User.ID, nil
}

func (p *Provider) FindInvitation(ctx context.Context, token string) (userauth.InvitationProof, error) {
	invitation, err := p.Services().Invite.GetInviteByToken(ctx, token)
	if err != nil {
		return userauth.InvitationProof{}, signupError(err)
	}
	return toInvitationProof(invitation), nil
}

func (p *Provider) IssueInvitation(ctx context.Context, subject userauth.Subject, email string) (userauth.InvitationProof, userauth.Delivery, error) {
	delivery := &invitationDelivery{recipient: email}
	invitation, err := p.Services().AdminInvite.CreateInvite(
		context.WithValue(ctx, invitationDeliveryKey{}, delivery),
		api.CreateInviteInput{Email: email, AdminID: subject.ID, ActorSessionID: subject.SessionID},
	)
	if err == nil && invitation != nil {
		return toInvitationProof(invitation), userauth.DeliverySent, nil
	}
	if errors.Is(err, domain.ErrInviteEmailFailed) && delivery.token != "" {
		// Delivery runs after commit. Recover the ID and expiration while the
		// failing mail call still has the token in memory.
		lookup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		existing, lookupErr := p.FindInvitation(lookup, delivery.token)
		if lookupErr == nil && existing.Email == email && existing.IssuerID == subject.ID {
			return existing, userauth.DeliveryFailed, nil
		}
	}
	return userauth.InvitationProof{}, userauth.DeliveryUnknown, signupError(err)
}

func toInvitationProof(invitation *domain.Invite) userauth.InvitationProof {
	return userauth.InvitationProof{
		ID: invitation.ID, IssuerID: invitation.CreatedBy, Email: invitation.Email,
		CreatedAt: invitation.CreatedAt, ExpiresAt: invitation.ExpiresAt,
	}
}

func signupError(err error) error {
	switch {
	case errors.Is(err, domain.ErrEmailAlreadyExists), errors.Is(err, domain.ErrInviteAlreadyExists):
		return userauth.ErrConflict
	case errors.Is(err, domain.ErrInviteAlreadyUsed),
		errors.Is(err, domain.ErrInviteExpired), errors.Is(err, domain.ErrInviteRevoked):
		return userauth.ErrExpired
	case errors.Is(err, domain.ErrWeakPassword), errors.Is(err, domain.ErrInvalidEmail),
		errors.Is(err, domain.ErrNameRequired), errors.Is(err, domain.ErrInviteNotFound):
		return userauth.ErrInvalid
	case errors.Is(err, domain.ErrForbidden):
		return userauth.ErrForbidden
	default:
		return errors.Join(userauth.ErrReconcile, err)
	}
}

type invitationDeliveryKey struct{}

type invitationDelivery struct {
	recipient string
	token     string
}

type invitationMailer struct {
	next       port.Mailer
	linkPrefix string
}

func (m invitationMailer) Send(ctx context.Context, recipient, subject, html, body string) error {
	if delivery, ok := ctx.Value(invitationDeliveryKey{}).(*invitationDelivery); ok && delivery.recipient == recipient {
		for line := range strings.SplitSeq(body, "\n") {
			if token, found := strings.CutPrefix(strings.TrimSpace(line), m.linkPrefix); found {
				delivery.token = token
				break
			}
		}
	}
	return m.next.Send(ctx, recipient, subject, html, body)
}
