package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/repository/postgres"
)

type profileFailures struct {
	failSave atomic.Bool
	failLink atomic.Bool
}

type testOnboarding struct {
	*postgres.Onboardings
	failures *profileFailures
}

func (s *testOnboarding) SaveSubject(ctx context.Context, id, email, subject string) error {
	if s.failures != nil && s.failures.failSave.Swap(false) {
		return errors.New("injected failure before storing the subject")
	}
	return s.Onboardings.SaveSubject(ctx, id, email, subject)
}

type testProfiles struct {
	*postgres.Profiles
	failures *profileFailures
}

func (s *testProfiles) Link(ctx context.Context, id, subject string) (domain.Profile, error) {
	if s.failures != nil && s.failures.failLink.Swap(false) {
		return domain.Profile{}, errors.New("injected failure after storing the subject")
	}
	return s.Profiles.Link(ctx, id, subject)
}

func TestProfileRecoveryAndAccess(t *testing.T) {
	failure := &profileFailures{}
	f := newFixture(t, nil, failure)
	b := newBrowser(f.handler)
	wantStatus(t, b.post(t, "/auth/invite/register", map[string]string{}), http.StatusNotFound)
	wantStatus(t, b.post(t, "/auth/admin/login", credentials("admin@example.test")), http.StatusNotFound)
	wantStatus(t, b.send("GET", "/admin/users", "", "", nil), http.StatusNotFound)
	wantStatus(t, b.post(t, "/me/complete-profile", nil), http.StatusUnauthorized)

	teacherEmail := "teacher@example.test"
	failure.failSave.Store(true)
	wantStatus(t, b.post(t, "/auth/register", registration(teacherEmail)), http.StatusServiceUnavailable)
	f.verifyAndLogin(t, b, teacherEmail)
	wantStatus(t, b.send("GET", "/me", "", "", nil), http.StatusConflict)
	wantStatus(t, b.post(t, "/student-invitations", contact("student@example.test")), http.StatusConflict)
	csrf := b.bootstrap(t)
	for _, path := range []string{"/me/complete-profile", "/student-invitations"} {
		wantStatus(t, b.send("POST", path, "https://other.example.test", csrf, contact("student@example.test")), http.StatusForbidden)
		wantStatus(t, b.send("POST", path, origin, "invalid", contact("student@example.test")), http.StatusForbidden)
	}
	teacher := b.post(t, "/me/complete-profile", nil)
	wantStatus(t, teacher, http.StatusOK)
	teacherID := value(t, teacher, "user_id")

	email := "student@example.test"
	wantStatus(t, b.post(t, "/student-invitations", contact(email)), http.StatusCreated)
	token := f.mailer.match(t, email, emailToken)
	student := newBrowser(f.handler)
	failure.failLink.Store(true)
	wantStatus(t, student.post(t, "/student-invitations/accept", map[string]string{"token": token, "password": password}), http.StatusServiceUnavailable)
	wantStatus(t, student.post(t, "/auth/login", credentials(email)), http.StatusOK)
	wantStatus(t, student.send("GET", "/me", "", "", nil), http.StatusConflict)
	left, right := racePosts(t, student, "/me/complete-profile", nil)
	wantStatus(t, left, http.StatusOK)
	wantStatus(t, right, http.StatusOK)
	if value(t, left, "user_id") != value(t, right, "user_id") || value(t, left, "teacher_id") != teacherID {
		t.Fatal("profile recovery did not link the same student to the original teacher")
	}
	wantStatus(t, student.post(t, "/student-invitations", contact("denied@example.test")), http.StatusForbidden)
	var count int
	check(t, f.pool.QueryRow(t.Context(), "SELECT count(*) FROM app_users WHERE teacher_id=$1", teacherID).Scan(&count))
	if count != 1 {
		t.Fatalf("wanted one relationship, got %d", count)
	}
}
