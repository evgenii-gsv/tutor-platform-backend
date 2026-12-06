package httpapi_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	"github.com/nazimdjebloun/go-auth/ratelimit"
)

func TestSessionRotationAndRevocation(t *testing.T) {
	f := newFixture(t, func(settings *auth.Settings) {
		settings.SessionTTL = 30 * 24 * time.Hour
		settings.RouteLimits = map[string]ratelimit.Rate{"POST /auth/refresh": {Requests: 20, Window: time.Minute}}
	}, nil)
	email := "teacher@example.test"
	b := f.teacher(t, email)
	stale := b.clone()
	old := authCookie(t, b, "goauth_refresh")
	left, right := racePosts(t, b, "/auth/refresh", nil)
	wantStatus(t, left, http.StatusOK)
	wantStatus(t, right, http.StatusOK)
	var rotated []*http.Cookie
	for _, result := range []*http.Response{left.Result(), right.Result()} {
		for _, cookie := range result.Cookies() {
			if cookie.Name == "goauth_refresh" {
				if len(rotated) != 0 || cookie.Value == old {
					t.Fatal("parallel refresh produced more than one rotation or kept the old token")
				}
				rotated = result.Cookies()
			}
		}
	}
	if len(rotated) == 0 {
		t.Fatal("refresh did not rotate")
	}
	u, _ := url.Parse(origin)
	b.jar.SetCookies(u, rotated)
	_, err := f.pool.Exec(t.Context(), "UPDATE sessions SET refresh_rotated_at=now()-interval '1 minute'")
	check(t, err)
	wantStatus(t, stale.post(t, "/auth/refresh", nil), http.StatusUnauthorized)
	wantStatus(t, b.send("GET", "/me", "", "", nil), http.StatusUnauthorized)
	wantStatus(t, b.post(t, "/auth/refresh", nil), http.StatusUnauthorized)

	wantStatus(t, b.post(t, "/auth/login", credentials(email)), http.StatusOK)
	expired := b.clone()
	_, err = f.pool.Exec(t.Context(), "UPDATE sessions SET created_at=now()-interval '31 days' WHERE NOT is_revoked")
	check(t, err)
	wantStatus(t, expired.post(t, "/auth/refresh", nil), http.StatusUnauthorized)
	wantStatus(t, b.post(t, "/auth/login", credentials(email)), http.StatusOK)
	stale = b.clone()
	wantStatus(t, b.post(t, "/auth/logout", nil), http.StatusOK)
	wantStatus(t, stale.send("GET", "/me", "", "", nil), http.StatusUnauthorized)
	wantStatus(t, stale.post(t, "/auth/refresh", nil), http.StatusUnauthorized)

	wantStatus(t, b.post(t, "/auth/login", credentials(email)), http.StatusOK)
	other := newBrowser(f.handler)
	wantStatus(t, other.post(t, "/auth/login", credentials(email)), http.StatusOK)
	user, session, err := f.provider.Trusted().Auth.ValidateSession(t.Context(), authCookie(t, b, "goauth_session"))
	check(t, err)
	check(t, f.provider.RevokeAll(t.Context(), domain.Subject{ID: user.ID, SessionID: session.ID}))
	for _, client := range []*browser{b, other} {
		wantStatus(t, client.send("GET", "/me", "", "", nil), http.StatusUnauthorized)
		wantStatus(t, client.post(t, "/auth/refresh", nil), http.StatusUnauthorized)
	}
}

func authCookie(t *testing.T, b *browser, name string) string {
	t.Helper()
	u, _ := url.Parse(origin)
	for _, cookie := range b.jar.Cookies(u) {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	t.Fatal("missing authentication cookie", name)
	return ""
}
