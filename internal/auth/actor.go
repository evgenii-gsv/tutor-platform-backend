package auth

import (
	"context"
	"strings"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/google/uuid"
	"github.com/nazimdjebloun/go-auth/middleware"
)

func SubjectFrom(ctx context.Context) (userauth.Subject, bool) {
	actor, ok := middleware.Actor(ctx)
	user := middleware.User(ctx)
	if !ok || user == nil || !user.IsVerified {
		return userauth.Subject{}, false
	}
	var enrollmentID string
	if value, found := strings.CutPrefix(user.Name, enrollmentPrefix); found {
		if id, err := uuid.Parse(value); err == nil && id.String() == value {
			enrollmentID = value
		}
	}
	return userauth.Subject{ID: actor.UserID, SessionID: actor.SessionID, Email: user.Email, EnrollmentID: enrollmentID}, true
}
