package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	"github.com/nazimdjebloun/go-auth/ratelimit"
)

func TestTeacherRegistration(t *testing.T) {
	f := newFixture(t, nil, nil)
	b := newBrowser(f.handler)
	email := "teacher@example.test"
	wantStatus(t, b.send("POST", "/auth/register", "", "", registration(email)), http.StatusForbidden)
	wantStatus(t, b.send("POST", "/auth/register", origin, "", registration(" Teacher@Example.Test ")), http.StatusCreated)
	wantStatus(t, b.post(t, "/auth/register", registration(email)), http.StatusConflict)
	wantStatus(t, b.send("POST", "/auth/login", origin, "", credentials(email)), http.StatusForbidden)
	login := b.post(t, "/auth/login", credentials(email))
	wantStatus(t, login, http.StatusOK)
	if value(t, login, "step") != "verify_email" {
		t.Fatal("expected verification before login")
	}
	wantStatus(t, b.send("GET", "/me", "", "", nil), http.StatusUnauthorized)
	code := f.mailer.match(t, email, emailCode)
	verify := b.post(t, "/auth/verify-email", map[string]string{"code": code})
	wantStatus(t, verify, http.StatusOK)
	if value(t, verify, "step") != "sign_in" {
		t.Fatal("expected password login after verification")
	}
	wantStatus(t, b.post(t, "/auth/verify-email", map[string]string{"code": code}), http.StatusGone)
	known := b.post(t, "/auth/login", map[string]string{"email": email, "password": "Wrong password 42"})
	unknown := b.post(t, "/auth/login", map[string]string{"email": "unknown@example.test", "password": "Wrong password 42"})
	wantStatus(t, known, http.StatusUnauthorized)
	wantStatus(t, unknown, http.StatusUnauthorized)
	if known.Body.String() != unknown.Body.String() {
		t.Fatal("wrong password and unknown address returned different bodies")
	}
	login = b.post(t, "/auth/login", credentials(" TEACHER@example.TEST "))
	wantStatus(t, login, http.StatusOK)
	sessionCookies := 0
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == "goauth_session" || cookie.Name == "goauth_refresh" {
			sessionCookies++
			if !cookie.HttpOnly || !cookie.Secure || cookie.Path != "/" || cookie.SameSite != http.SameSiteLaxMode ||
				strings.Contains(login.Body.String(), cookie.Value) {
				t.Fatal("session cookie had unexpected attributes or was exposed in JSON")
			}
		}
	}
	if sessionCookies != 2 {
		t.Fatalf("expected 2 authentication cookies, got %d", sessionCookies)
	}
	me := b.send("GET", "/me", "", "", nil)
	wantStatus(t, me, http.StatusOK)
	if value(t, me, "role") != "teacher" || value(t, me, "first_name") != "Анна" || value(t, me, "email") != email {
		t.Fatal("teacher profile did not preserve the registration fields")
	}
	_, err := f.pool.Exec(t.Context(), "UPDATE app_users SET first_name=NULL,last_name=NULL WHERE email_normalized=$1", email)
	check(t, err)
	me = b.send("GET", "/me", "", "", nil)
	wantStatus(t, me, http.StatusOK)
	var profile map[string]any
	check(t, json.Unmarshal(me.Body.Bytes(), &profile))
	if profile["first_name"] != "" || profile["last_name"] != "" {
		t.Fatal("nullable names did not preserve the profile response shape")
	}
}

func TestNativeRateLimits(t *testing.T) {
	f := newFixture(t, func(settings *auth.Settings) {
		settings.RouteLimits = map[string]ratelimit.Rate{
			"POST /auth/login":               {Requests: 1, Window: time.Minute},
			"POST /auth/verify-email":        {Requests: 1, Window: time.Minute},
			"POST /auth/verify-email/resend": {Requests: 1, Window: time.Minute},
		}
	}, nil)
	b := newBrowser(f.handler)
	for _, item := range []struct {
		path   string
		body   map[string]string
		status int
	}{
		{"/auth/login", credentials("missing@example.test"), http.StatusUnauthorized},
		{"/auth/verify-email", map[string]string{"code": "invalid"}, http.StatusBadRequest},
		{"/auth/verify-email/resend", map[string]string{"email": "missing@example.test"}, http.StatusOK},
	} {
		wantStatus(t, b.post(t, item.path, item.body), item.status)
		wantStatus(t, b.post(t, item.path, item.body), http.StatusTooManyRequests)
	}
}

func TestVerificationResendAfterDeliveryFailure(t *testing.T) {
	f := newFixture(t, nil, nil)
	email := "teacher@example.test"
	f.failDelivery(email, true)
	b := newBrowser(f.handler)
	response := b.post(t, "/auth/register", registration(email))
	wantStatus(t, response, http.StatusCreated)
	if value(t, response, "delivery_status") != "failed" {
		t.Fatal("registration did not report the delivery failure")
	}
	f.failDelivery(email, false)
	wantStatus(t, b.post(t, "/auth/verify-email/resend", map[string]string{"email": email}), http.StatusOK)
	for deadline := time.Now().Add(4 * time.Second); f.mailer.count(email) == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	code := f.mailer.match(t, email, emailCode)
	_, err := f.pool.Exec(t.Context(), "UPDATE verification_tokens SET expires_at=now()-interval '1 second' WHERE email=$1", email)
	check(t, err)
	wantStatus(t, b.post(t, "/auth/verify-email", map[string]string{"code": code}), http.StatusGone)
}
