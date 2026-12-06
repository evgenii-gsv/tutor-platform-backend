package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	"github.com/nazimdjebloun/go-auth/ratelimit"
)

func TestInvitationAndAcceptance(t *testing.T) {
	f := newFixture(t, nil, nil)
	teacher := f.teacher(t, "teacher@example.test")
	teacherID := value(t, teacher.send("GET", "/me", "", "", nil), "user_id")
	other := f.teacher(t, "other@example.test")
	email := "student@example.test"
	left, right := racePosts(t, teacher, "/student-invitations", contact(email))
	if left.Code != http.StatusCreated {
		left, right = right, left
	}
	wantStatus(t, left, http.StatusCreated)
	if right.Code != http.StatusOK && right.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected parallel invitation status %d", right.Code)
	}
	repeat := teacher.post(t, "/student-invitations", contact(email))
	wantStatus(t, repeat, http.StatusOK)
	if repeat.Body.String() != left.Body.String() || f.mailer.count(email) != 1 {
		t.Fatal("repeated issuance changed the invitation or sent another letter")
	}
	wantStatus(t, other.post(t, "/student-invitations", contact(email)), http.StatusConflict)

	token := f.mailer.match(t, email, emailToken)
	student := newBrowser(f.handler)
	wantStatus(t, student.send("POST", "/student-invitations/accept", origin, "", map[string]string{
		"token": token, "password": "short",
	}), http.StatusBadRequest)
	left, right = racePosts(t, student, "/student-invitations/accept", map[string]string{"token": token, "password": password})
	if left.Code != http.StatusCreated {
		left, right = right, left
	}
	wantStatus(t, left, http.StatusCreated)
	if right.Code != http.StatusConflict && right.Code != http.StatusGone {
		t.Fatalf("unexpected parallel acceptance status %d", right.Code)
	}
	for _, cookie := range left.Result().Cookies() {
		if cookie.Name == "goauth_session" || cookie.Name == "goauth_refresh" {
			t.Fatal("acceptance issued authentication cookies")
		}
	}
	wantStatus(t, student.send("GET", "/me", "", "", nil), http.StatusUnauthorized)
	wantStatus(t, student.post(t, "/auth/login", credentials(email)), http.StatusOK)
	me := student.send("GET", "/me", "", "", nil)
	wantStatus(t, me, http.StatusOK)
	if value(t, me, "role") != "student" || value(t, me, "teacher_id") != teacherID ||
		value(t, me, "user_id") != value(t, left, "user_id") || value(t, me, "last_name") != "Иванова" ||
		f.mailer.count(email) != 1 {
		t.Fatal("student profile or invitation delivery was inconsistent")
	}
	var namesCopied bool
	check(t, f.pool.QueryRow(t.Context(), `SELECT first_name IS NOT NULL OR last_name IS NOT NULL
		FROM app_onboarding WHERE email_normalized=$1 AND state='linked'`, email).Scan(&namesCopied))
	if namesCopied {
		t.Fatal("student onboarding duplicated names from the invitation")
	}
	wantStatus(t, student.post(t, "/student-invitations/accept", map[string]string{"token": token, "password": password}), http.StatusGone)
}

func TestInvitationFailureConflictAndExpiry(t *testing.T) {
	f := newFixture(t, nil, nil)
	teacher := f.teacher(t, "teacher@example.test")
	f.failDelivery("failed@example.test", true)
	failed := teacher.post(t, "/student-invitations", contact("failed@example.test"))
	wantStatus(t, failed, http.StatusCreated)
	repeat := teacher.post(t, "/student-invitations", contact("failed@example.test"))
	wantStatus(t, repeat, http.StatusOK)
	if value(t, failed, "delivery_status") != "failed" || value(t, repeat, "invitation_id") != value(t, failed, "invitation_id") {
		t.Fatal("delivery failure was not preserved")
	}
	_, err := f.pool.Exec(t.Context(), "UPDATE invites SET expires_at=now()-interval '1 second' WHERE email=$1", "failed@example.test")
	check(t, err)
	_, err = f.pool.Exec(t.Context(), "UPDATE app_student_invitations SET expires_at=now()-interval '1 second' WHERE email_normalized=$1", "failed@example.test")
	check(t, err)
	reissued := teacher.post(t, "/student-invitations", contact("failed@example.test"))
	wantStatus(t, reissued, http.StatusCreated)
	if value(t, reissued, "invitation_id") == value(t, failed, "invitation_id") {
		t.Fatal("expired invitation was returned again")
	}

	email := "taken@example.test"
	wantStatus(t, teacher.post(t, "/student-invitations", contact(email)), http.StatusCreated)
	token := f.mailer.match(t, email, emailToken)
	newUser := newBrowser(f.handler)
	wantStatus(t, newUser.post(t, "/auth/register", registration(email)), http.StatusCreated)
	wantStatus(t, newUser.post(t, "/student-invitations/accept", map[string]string{"token": token, "password": password}), http.StatusConflict)
	_, err = f.pool.Exec(t.Context(), "UPDATE invites SET expires_at=now()-interval '1 second' WHERE email=$1", email)
	check(t, err)
	wantStatus(t, newUser.post(t, "/student-invitations/accept", map[string]string{"token": token, "password": password}), http.StatusGone)
}

func TestInvitationRateLimit(t *testing.T) {
	f := newFixture(t, func(settings *auth.Settings) {
		settings.RouteLimits = map[string]ratelimit.Rate{"POST /student-invitations": {Requests: 1, Window: time.Minute}}
	}, nil)
	teacher := f.teacher(t, "teacher@example.test")
	wantStatus(t, teacher.post(t, "/student-invitations", contact("first@example.test")), http.StatusCreated)
	wantStatus(t, teacher.post(t, "/student-invitations", contact("second@example.test")), http.StatusTooManyRequests)
	if f.mailer.count("second@example.test") != 0 {
		t.Fatal("rate-limited operation sent a letter")
	}
}

func TestInvitationCannotLinkMissingTeacher(t *testing.T) {
	f := newFixture(t, nil, nil)
	teacher := f.teacher(t, "teacher@example.test")
	teacherID := value(t, teacher.send("GET", "/me", "", "", nil), "user_id")
	email := "student@example.test"
	wantStatus(t, teacher.post(t, "/student-invitations", contact(email)), http.StatusCreated)
	token := f.mailer.match(t, email, emailToken)

	// Simulate a missing parent row and exercise validation in the locked
	// profile transaction.
	_, err := f.pool.Exec(t.Context(), "DELETE FROM app_users WHERE id=$1", teacherID)
	check(t, err)
	student := newBrowser(f.handler)
	wantStatus(t, student.post(t, "/student-invitations/accept", map[string]string{
		"token": token, "password": password,
	}), http.StatusServiceUnavailable)
	wantStatus(t, student.post(t, "/auth/login", credentials(email)), http.StatusOK)
	wantStatus(t, student.post(t, "/me/complete-profile", nil), http.StatusConflict)

	var profileExists, linkExists bool
	check(t, f.pool.QueryRow(t.Context(), `SELECT
		EXISTS (SELECT 1 FROM app_users WHERE email_normalized=$1),
		EXISTS (SELECT 1 FROM app_users WHERE teacher_id IS NOT NULL)`, email).Scan(&profileExists, &linkExists))
	if profileExists || linkExists {
		t.Fatal("profile transaction committed without a teacher")
	}
}

func (f *fixture) failDelivery(email string, fail bool) {
	f.mailer.mu.Lock()
	defer f.mailer.mu.Unlock()
	f.mailer.failed[email] = fail
}

func racePosts(t *testing.T, b *browser, path string, body any) (*httptest.ResponseRecorder, *httptest.ResponseRecorder) {
	t.Helper()
	csrf := b.bootstrap(t)
	results := make(chan *httptest.ResponseRecorder, 2)
	start := make(chan struct{})
	for _, client := range []*browser{b.clone(), b.clone()} {
		go func() {
			<-start
			results <- client.send("POST", path, origin, csrf, body)
		}()
	}
	close(start)
	return <-results, <-results
}
