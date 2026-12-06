package postgres

import (
	"context"
	"errors"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Profiles struct {
	pool *pgxpool.Pool
}

func NewProfiles(pool *pgxpool.Pool) *Profiles {
	return &Profiles{pool: pool}
}

const providerName = "go-auth"

const profileBySubject = `SELECT u.id, u.role, u.email_normalized, u.first_name, u.last_name, u.teacher_id
	FROM app_auth_identities AS identity
	JOIN app_users AS u ON u.id=identity.user_id
	WHERE identity.provider=$1 AND identity.subject=$2`

func scanProfile(row pgx.Row) (domain.Profile, error) {
	var profile domain.Profile
	var teacherID *string
	var firstName, lastName pgtype.Text
	err := row.Scan(&profile.ID, &profile.Role, &profile.Contact.Email, &firstName, &lastName, &teacherID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Profile{}, domain.ErrPending
	}
	if teacherID != nil {
		profile.TeacherID = *teacherID
	}
	profile.Contact.FirstName, profile.Contact.LastName = firstName.String, lastName.String
	return profile, err
}

func (r *Profiles) FindBySubject(ctx context.Context, subjectID string) (domain.Profile, error) {
	return scanProfile(r.pool.QueryRow(ctx, profileBySubject, providerName, subjectID))
}

func (r *Profiles) Link(ctx context.Context, attemptID, subjectID string) (domain.Profile, error) {
	var email string
	err := r.pool.QueryRow(ctx, "SELECT email_normalized FROM app_onboarding WHERE id=$1", attemptID).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Profile{}, domain.ErrPending
	}
	if err != nil {
		return domain.Profile{}, err
	}
	var profile domain.Profile
	err = withEmailLock(ctx, r.pool, email, func(tx pgx.Tx) error {
		attempt, err := onboardingForUpdate(ctx, tx, attemptID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPending
		}
		if err != nil {
			return err
		}
		if subjectID == "" || attempt.SubjectID != subjectID {
			return domain.ErrPending
		}
		switch attempt.State {
		case domain.OnboardingLinked:
			profile, err = scanProfile(tx.QueryRow(ctx, profileBySubject, providerName, subjectID))
			return err
		case domain.OnboardingProviderCreated:
			profile, err = insertProfile(ctx, tx, attempt)
			return err
		default:
			return domain.ErrPending
		}
	})
	return profile, err
}

func insertProfile(ctx context.Context, tx pgx.Tx, attempt domain.Onboarding) (domain.Profile, error) {
	profile := domain.Profile{ID: uuid.NewString(), Role: attempt.Role, Contact: attempt.Contact}
	switch attempt.Role {
	case domain.Teacher:
		if attempt.InvitationID != "" {
			return domain.Profile{}, domain.ErrPending
		}
	case domain.Student:
		invitation, err := invitationForStudent(ctx, tx, attempt)
		if err != nil {
			return domain.Profile{}, err
		}
		profile.TeacherID = invitation.TeacherID
		profile.Contact = invitation.Contact
	default:
		return domain.Profile{}, domain.ErrPending
	}
	_, err := tx.Exec(ctx, `INSERT INTO app_users (id,email_normalized,first_name,last_name,role,teacher_id)
		VALUES ($1,$2,$3,$4,$5,$6)`, profile.ID, profile.Contact.Email, nullableText(profile.Contact.FirstName),
		nullableText(profile.Contact.LastName), profile.Role, nullableText(profile.TeacherID))
	if err != nil {
		return domain.Profile{}, err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO app_auth_identities(provider,subject,user_id) VALUES ($1,$2,$3)",
		providerName, attempt.SubjectID, profile.ID); err != nil {
		return domain.Profile{}, err
	}
	if profile.Role == domain.Student {
		if err := updateInvitationState(ctx, tx, attempt.InvitationID, domain.InvitationAccepted); err != nil {
			return domain.Profile{}, err
		}
	}
	return profile, updateOnboardingState(ctx, tx, attempt.ID, domain.OnboardingLinked)
}

func invitationForStudent(ctx context.Context, tx pgx.Tx, attempt domain.Onboarding) (domain.Invitation, error) {
	if attempt.InvitationID == "" {
		return domain.Invitation{}, domain.ErrPending
	}
	invitation, err := invitationForUpdate(ctx, tx, attempt.InvitationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Invitation{}, domain.ErrPending
	}
	if err != nil {
		return domain.Invitation{}, err
	}
	// go-auth may consume an invite before the local profile can be saved.
	// Recovery still links that account if the invitation has since expired.
	if (invitation.State != domain.InvitationIssued && invitation.State != domain.InvitationExpired) ||
		invitation.ProviderID == "" || invitation.Contact.Email != attempt.Contact.Email {
		return domain.Invitation{}, domain.ErrPending
	}
	var role domain.Role
	err = tx.QueryRow(ctx, "SELECT role FROM app_users WHERE id=$1 FOR SHARE", invitation.TeacherID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Invitation{}, domain.ErrPending
	}
	if err != nil {
		return domain.Invitation{}, err
	}
	if role != domain.Teacher {
		return domain.Invitation{}, domain.ErrPending
	}
	return invitation, nil
}
