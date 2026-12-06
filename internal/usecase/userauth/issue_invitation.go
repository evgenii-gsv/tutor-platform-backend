package userauth

import (
	"context"
	"errors"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type invitationRepository interface {
	Reserve(ctx context.Context, teacherID string, contact domain.Contact) (domain.Invitation, bool, error)
	RecordDelivery(ctx context.Context, id string, proof domain.InvitationProof, delivery domain.Delivery) (domain.Invitation, error)
	EndIssuance(ctx context.Context, id string, state domain.InvitationState) error
}

type invitationIssuer interface {
	IssueInvitation(ctx context.Context, subject domain.Subject, email string) (domain.InvitationProof, domain.Delivery, error)
}

type IssueInvitation struct {
	profiles    profileReader
	invitations invitationRepository
	auth        invitationIssuer
}

func NewIssueInvitation(profiles profileReader, invitations invitationRepository, auth invitationIssuer) *IssueInvitation {
	return &IssueInvitation{profiles: profiles, invitations: invitations, auth: auth}
}

func (u *IssueInvitation) Execute(ctx context.Context, subject domain.Subject, contact domain.Contact) (domain.Invitation, bool, error) {
	profile, err := u.profiles.FindBySubject(ctx, subject.ID)
	if err != nil {
		return domain.Invitation{}, false, err
	}
	if profile.Role != domain.Teacher {
		return domain.Invitation{}, false, domain.ErrForbidden
	}
	contact, err = contact.Normalize()
	if err != nil {
		return domain.Invitation{}, false, err
	}
	invitation, created, err := u.invitations.Reserve(ctx, profile.ID, contact)
	if err != nil || !created {
		return invitation, created, err
	}

	proof, delivery, err := u.auth.IssueInvitation(ctx, subject, contact.Email)
	ctx, cancel := settle(ctx)
	defer cancel()
	if err == nil {
		saved, err := u.invitations.RecordDelivery(ctx, invitation.ID, proof, delivery)
		if err != nil {
			return domain.Invitation{}, false, errors.Join(domain.ErrReconcile, err)
		}
		return saved, true, nil
	}
	state := domain.InvitationFailed
	if errors.Is(err, domain.ErrReconcile) {
		state = domain.InvitationReconcile
	}
	if endErr := u.invitations.EndIssuance(ctx, invitation.ID, state); endErr != nil {
		return domain.Invitation{}, false, errors.Join(domain.ErrReconcile, endErr)
	}
	return domain.Invitation{}, false, err
}
