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

type Onboardings struct {
	pool *pgxpool.Pool
}

func NewOnboardings(pool *pgxpool.Pool) *Onboardings {
	return &Onboardings{pool: pool}
}

func (r *Onboardings) ReserveRegistration(ctx context.Context, contact domain.Contact, role domain.Role) (domain.Onboarding, error) {
	return r.reserve(ctx, contact.Email, func(tx pgx.Tx) (domain.Onboarding, error) {
		return reserveOnboarding(ctx, tx, contact, role, nil)
	})
}

func (r *Onboardings) ReserveStudent(ctx context.Context, proof domain.InvitationProof) (domain.Onboarding, error) {
	return r.reserve(ctx, proof.Email, func(tx pgx.Tx) (domain.Onboarding, error) {
		invitation, err := activeInvitationForUpdate(ctx, tx, proof.Email)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Onboarding{}, domain.ErrInvalid
		}
		if err != nil {
			return domain.Onboarding{}, err
		}
		if err := verifyInvitationProof(ctx, tx, invitation, proof); err != nil {
			return domain.Onboarding{}, err
		}
		if invitation.ProviderID == "" {
			invitation.ProviderID = proof.ID
			invitation.ExpiresAt = proof.ExpiresAt
			invitation.State = domain.InvitationIssued
			invitation, err = updateInvitationProof(ctx, tx, invitation)
			if err != nil {
				return domain.Onboarding{}, err
			}
		}
		return reserveOnboarding(ctx, tx, domain.Contact{Email: proof.Email}, domain.Student, &invitation.ID)
	})
}

func (r *Onboardings) reserve(ctx context.Context, email string, fn func(pgx.Tx) (domain.Onboarding, error)) (domain.Onboarding, error) {
	var attempt domain.Onboarding
	var disposition error
	err := withEmailLock(ctx, r.pool, email, func(tx pgx.Tx) error {
		attempt, disposition = fn(tx)
		if errors.Is(disposition, domain.ErrReconcile) {
			// Commit the transition of an expired reservation to reconciliation.
			return nil
		}
		return disposition
	})
	if err != nil {
		return domain.Onboarding{}, err
	}
	return attempt, disposition
}

func reserveOnboarding(ctx context.Context, tx pgx.Tx, contact domain.Contact, role domain.Role, invitationID *string) (domain.Onboarding, error) {
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM app_users WHERE email_normalized=$1)", contact.Email).Scan(&exists); err != nil {
		return domain.Onboarding{}, err
	}
	if exists {
		return domain.Onboarding{}, domain.ErrConflict
	}
	current, err := scanOnboarding(tx.QueryRow(ctx, "SELECT "+onboardingColumns+` FROM app_onboarding
		WHERE email_normalized=$1 AND state IN ('starting','provider_created','reconcile') FOR UPDATE`, contact.Email))
	if err == nil {
		if current.State == domain.OnboardingStarting && time.Since(current.StartedAt) > pendingTimeout {
			if err := updateOnboardingState(ctx, tx, current.ID, domain.OnboardingReconcile); err != nil {
				return domain.Onboarding{}, err
			}
			return domain.Onboarding{}, domain.ErrReconcile
		}
		if current.State == domain.OnboardingReconcile {
			return domain.Onboarding{}, domain.ErrReconcile
		}
		return domain.Onboarding{}, domain.ErrConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Onboarding{}, err
	}

	attempt := domain.Onboarding{
		ID: uuid.NewString(), Role: role, Contact: contact, State: domain.OnboardingStarting,
	}
	if invitationID != nil {
		attempt.InvitationID = *invitationID
	}
	_, err = tx.Exec(ctx, `INSERT INTO app_onboarding
		(id,email_normalized,role,first_name,last_name,invitation_id,state)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		attempt.ID, contact.Email, role, nullableText(contact.FirstName), nullableText(contact.LastName), invitationID, attempt.State)
	return attempt, err
}

const onboardingColumns = `id, email_normalized, role, first_name, last_name,
	invitation_id, auth_subject, state, started_at`

func onboardingForUpdate(ctx context.Context, tx pgx.Tx, id string) (domain.Onboarding, error) {
	return scanOnboarding(tx.QueryRow(ctx, "SELECT "+onboardingColumns+` FROM app_onboarding WHERE id=$1 FOR UPDATE`, id))
}

func scanOnboarding(row pgx.Row) (domain.Onboarding, error) {
	var attempt domain.Onboarding
	var inviteID, subjectID *string
	var firstName, lastName pgtype.Text
	err := row.Scan(&attempt.ID, &attempt.Contact.Email, &attempt.Role, &firstName,
		&lastName, &inviteID, &subjectID, &attempt.State, &attempt.StartedAt)
	attempt.Contact.FirstName, attempt.Contact.LastName = firstName.String, lastName.String
	if inviteID != nil {
		attempt.InvitationID = *inviteID
	}
	if subjectID != nil {
		attempt.SubjectID = *subjectID
	}
	return attempt, err
}

func (r *Onboardings) End(ctx context.Context, id string, state domain.OnboardingState) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		attempt, err := onboardingForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if attempt.SubjectID != "" || (attempt.State != domain.OnboardingStarting && attempt.State != domain.OnboardingReconcile) {
			return nil
		}
		return updateOnboardingState(ctx, tx, id, state)
	})
}

func (r *Onboardings) SaveSubject(ctx context.Context, id, email, subjectID string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		attempt, err := onboardingForUpdate(ctx, tx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPending
		}
		if err != nil {
			return err
		}
		if attempt.Contact.Email != email || subjectID == "" ||
			(attempt.SubjectID != "" && attempt.SubjectID != subjectID) {
			return domain.ErrPending
		}
		switch attempt.State {
		case domain.OnboardingLinked:
			if attempt.SubjectID == subjectID {
				return nil
			}
			return domain.ErrPending
		case domain.OnboardingStarting, domain.OnboardingReconcile, domain.OnboardingProviderCreated:
			_, err := tx.Exec(ctx, "UPDATE app_onboarding SET auth_subject=$2,state=$3 WHERE id=$1",
				id, subjectID, domain.OnboardingProviderCreated)
			return err
		default:
			return domain.ErrPending
		}
	})
}

func (r *Onboardings) FindIDBySubject(ctx context.Context, subjectID string) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, "SELECT id FROM app_onboarding WHERE auth_subject=$1", subjectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func updateOnboardingState(ctx context.Context, tx pgx.Tx, id string, state domain.OnboardingState) error {
	_, err := tx.Exec(ctx, "UPDATE app_onboarding SET state=$2 WHERE id=$1", id, state)
	return err
}
