package userauth

import (
	"errors"
	"time"
)

var (
	ErrInvalid   = errors.New("invalid_input")
	ErrConflict  = errors.New("conflict")
	ErrPending   = errors.New("profile_pending")
	ErrForbidden = errors.New("forbidden")
	ErrExpired   = errors.New("invite_expired_or_used")
	ErrReconcile = errors.New("reconciliation_required")
)

type Role string

const (
	Teacher Role = "teacher"
	Student Role = "student"
)

type Subject struct {
	ID           string
	SessionID    string
	Email        string
	EnrollmentID string
}

type Profile struct {
	ID        string
	Role      Role
	Contact   Contact
	TeacherID string
}

type OnboardingState string

const (
	OnboardingStarting        OnboardingState = "starting"
	OnboardingProviderCreated OnboardingState = "provider_created"
	OnboardingLinked          OnboardingState = "linked"
	OnboardingReconcile       OnboardingState = "reconcile"
	OnboardingFailed          OnboardingState = "failed"
)

type Onboarding struct {
	ID           string
	Role         Role
	Contact      Contact
	InvitationID string
	SubjectID    string
	State        OnboardingState
	StartedAt    time.Time
}

type InvitationState string

const (
	InvitationIssuing   InvitationState = "issuing"
	InvitationIssued    InvitationState = "issued"
	InvitationAccepted  InvitationState = "accepted"
	InvitationExpired   InvitationState = "expired"
	InvitationReconcile InvitationState = "reconcile"
	InvitationFailed    InvitationState = "failed"
)

type Delivery string

const (
	DeliveryUnknown Delivery = "unknown"
	DeliverySent    Delivery = "sent"
	DeliveryFailed  Delivery = "failed"
)

type Invitation struct {
	ID         string
	TeacherID  string
	Contact    Contact
	ProviderID string
	ExpiresAt  time.Time
	CreatedAt  time.Time
	State      InvitationState
	Delivery   Delivery
}

type InvitationProof struct {
	ID        string
	IssuerID  string
	Email     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type Signup struct {
	SubjectID string
	Delivery  Delivery
}
