package postgres

import (
	"context"
	"errors"
	"time"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Invitations struct {
	pool *pgxpool.Pool
}

func NewInvitations(pool *pgxpool.Pool) *Invitations {
	return &Invitations{pool: pool}
}

const invitationColumns = `id, teacher_id, email_normalized, first_name, last_name,
	provider_invitation_id, expires_at, state, delivery_status, created_at`

func activeInvitationForUpdate(ctx context.Context, tx pgx.Tx, email string) (domain.Invitation, error) {
	return scanInvitation(tx.QueryRow(ctx, "SELECT "+invitationColumns+` FROM app_student_invitations
		WHERE email_normalized=$1 AND state IN ('issuing','issued','reconcile') FOR UPDATE`, email))
}

func invitationForUpdate(ctx context.Context, tx pgx.Tx, id string) (domain.Invitation, error) {
	return scanInvitation(tx.QueryRow(ctx, "SELECT "+invitationColumns+` FROM app_student_invitations WHERE id=$1 FOR UPDATE`, id))
}

func scanInvitation(row pgx.Row) (domain.Invitation, error) {
	var inv domain.Invitation
	var firstName, lastName pgtype.Text
	var providerID *string
	var expiry *time.Time
	err := row.Scan(&inv.ID, &inv.TeacherID, &inv.Contact.Email, &firstName, &lastName,
		&providerID, &expiry, &inv.State, &inv.Delivery, &inv.CreatedAt)
	inv.Contact.FirstName, inv.Contact.LastName = firstName.String, lastName.String
	if providerID != nil {
		inv.ProviderID = *providerID
	}
	if expiry != nil {
		inv.ExpiresAt = *expiry
	}
	return inv, err
}

func (r *Invitations) Reserve(ctx context.Context, teacherID string, contact domain.Contact) (domain.Invitation, bool, error) {
	var invitation domain.Invitation
	var created bool
	var decision error
	err := withEmailLock(ctx, r.pool, contact.Email, func(tx pgx.Tx) error {
		current, err := activeInvitationForUpdate(ctx, tx, contact.Email)
		now := time.Now()
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		case current.State == domain.InvitationIssued && !current.ExpiresAt.IsZero() && !current.ExpiresAt.After(now):
			if err := updateInvitationState(ctx, tx, current.ID, domain.InvitationExpired); err != nil {
				return err
			}
		case current.TeacherID != teacherID:
			return domain.ErrConflict
		case current.State == domain.InvitationIssued && !current.ExpiresAt.IsZero():
			invitation = current
			return nil
		default:
			decision = domain.ErrReconcile
			if current.State == domain.InvitationIssuing && now.Sub(current.CreatedAt) > pendingTimeout {
				return updateInvitationState(ctx, tx, current.ID, domain.InvitationReconcile)
			}
			return nil
		}
		invitation = domain.Invitation{
			ID: uuid.NewString(), TeacherID: teacherID, Contact: contact,
			State: domain.InvitationIssuing, Delivery: domain.DeliveryUnknown, CreatedAt: now,
		}
		_, err = tx.Exec(ctx, `INSERT INTO app_student_invitations
			(id,teacher_id,email_normalized,first_name,last_name,state,delivery_status,created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, invitation.ID, teacherID, contact.Email,
			contact.FirstName, contact.LastName, invitation.State, invitation.Delivery, invitation.CreatedAt)
		created = err == nil
		return err
	})
	if err != nil {
		return domain.Invitation{}, false, err
	}
	return invitation, created, decision
}

func (r *Invitations) RecordDelivery(ctx context.Context, id string, proof domain.InvitationProof, delivery domain.Delivery) (domain.Invitation, error) {
	var saved domain.Invitation
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		invitation, err := invitationForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := verifyInvitationProof(ctx, tx, invitation, proof); err != nil {
			return err
		}
		switch invitation.State {
		case domain.InvitationIssuing, domain.InvitationReconcile, domain.InvitationIssued:
			invitation.State = domain.InvitationIssued
		case domain.InvitationAccepted, domain.InvitationExpired:
		default:
			return domain.ErrReconcile
		}
		invitation.ProviderID = proof.ID
		invitation.ExpiresAt = proof.ExpiresAt
		invitation.Delivery = delivery
		saved, err = updateInvitationProof(ctx, tx, invitation)
		return err
	})
	return saved, err
}

func (r *Invitations) EndIssuance(ctx context.Context, id string, state domain.InvitationState) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		invitation, err := invitationForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if invitation.ProviderID != "" || (invitation.State != domain.InvitationIssuing && invitation.State != domain.InvitationReconcile) {
			return nil
		}
		return updateInvitationState(ctx, tx, id, state)
	})
}

func verifyInvitationProof(ctx context.Context, tx pgx.Tx, invitation domain.Invitation, proof domain.InvitationProof) error {
	if proof.ID == "" || !proof.ExpiresAt.After(proof.CreatedAt) ||
		invitation.Contact.Email != proof.Email ||
		(invitation.ProviderID != "" && invitation.ProviderID != proof.ID) ||
		(invitation.ProviderID == "" && proof.CreatedAt.Before(invitation.CreatedAt)) {
		return domain.ErrInvalid
	}
	var issuerID string
	err := tx.QueryRow(ctx, "SELECT user_id FROM app_auth_identities WHERE provider=$1 AND subject=$2",
		providerName, proof.IssuerID).Scan(&issuerID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && issuerID != invitation.TeacherID) {
		return domain.ErrInvalid
	}
	return err
}

func updateInvitationProof(ctx context.Context, tx pgx.Tx, invitation domain.Invitation) (domain.Invitation, error) {
	return scanInvitation(tx.QueryRow(ctx, `UPDATE app_student_invitations
		SET provider_invitation_id=$2, expires_at=$3, state=$4, delivery_status=$5 WHERE id=$1 RETURNING `+invitationColumns,
		invitation.ID, invitation.ProviderID, invitation.ExpiresAt, invitation.State, invitation.Delivery))
}

func updateInvitationState(ctx context.Context, tx pgx.Tx, id string, state domain.InvitationState) error {
	_, err := tx.Exec(ctx, "UPDATE app_student_invitations SET state=$2 WHERE id=$1", id, state)
	return err
}
