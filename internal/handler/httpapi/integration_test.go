package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/handler/httpapi"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/repository/postgres"
	"github.com/evgenii-gsv/tutor-platform-backend/internal/usecase/userauth"
	"github.com/evgenii-gsv/tutor-platform-backend/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	goauth "github.com/nazimdjebloun/go-auth"
)

const origin = "https://tutor.example.test"
const apiBase = origin + "/api/1"
const password = "Local tutor test passphrase 42"

type testMailer struct {
	mu       sync.Mutex
	messages map[string][]string
	failed   map[string]bool
}

func (m *testMailer) Send(_ context.Context, address, _, _, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failed[address] {
		return errors.New("test delivery failed")
	}
	m.messages[address] = append(m.messages[address], body)
	return nil
}

var emailCode = regexp.MustCompile(`Your code: ([[:alnum:]]+)`)
var emailToken = regexp.MustCompile(`[?]token=([[:alnum:]_-]+)`)

func (m *testMailer) match(t *testing.T, address string, pattern *regexp.Regexp) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.messages[address]
	if len(list) == 0 {
		t.Fatal("expected a message for", address)
	}
	match := pattern.FindStringSubmatch(list[len(list)-1])
	if len(match) != 2 {
		t.Fatal("test message did not contain the expected value")
	}
	return match[1]
}

func (m *testMailer) count(address string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.messages[address])
}

type fixture struct {
	pool     *pgxpool.Pool
	provider *auth.Provider
	mailer   *testMailer
	handler  http.Handler
}

func newFixture(t *testing.T, setup func(*auth.Settings), failures *profileFailures) *fixture {
	t.Helper()
	dsn := os.Getenv("TUTOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TUTOR_TEST_DATABASE_URL to run tests on an isolated PostgreSQL server")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	check(t, err)
	control, err := pgxpool.NewWithConfig(ctx, cfg)
	check(t, err)
	t.Cleanup(control.Close)
	name := pgx.Identifier{"tutor_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")}
	_, err = control.Exec(ctx, "CREATE DATABASE "+name.Sanitize())
	check(t, err)
	t.Cleanup(func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := control.Exec(shutdown, "DROP DATABASE "+name.Sanitize()); err != nil {
			t.Error(err)
		}
	})
	dbConfig := cfg.Copy()
	dbConfig.ConnConfig.Database = name[0]
	pool, err := pgxpool.NewWithConfig(ctx, dbConfig)
	check(t, err)
	t.Cleanup(pool.Close)
	db := stdlib.OpenDBFromPool(pool)
	_, err = goauth.Migrate(ctx, db, goauth.MigrationOptions{Driver: "postgres"})
	check(t, db.Close())
	check(t, err)
	check(t, migrations.Apply(ctx, pool))
	check(t, migrations.Apply(ctx, pool))

	mailer := &testMailer{messages: make(map[string][]string), failed: make(map[string]bool)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	settings := auth.Settings{Origin: origin, Secret: strings.Repeat("x", 64), Role: auth.DefaultRole, VerifyResend: -1}
	if setup != nil {
		setup(&settings)
	}
	provider, err := auth.New(ctx, pool, settings, mailer, logger)
	check(t, err)
	t.Cleanup(func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		check(t, provider.Shutdown(shutdown))
	})
	// Match the role created by setup-role. The bootstrap command and MFA
	// are exercised separately in quickstart.
	_, err = pool.Exec(ctx, `INSERT INTO app_authorization_state(id, created_at) VALUES (1, now());
		INSERT INTO app_roles(id,slug,name,description,created_at,updated_at)
			VALUES (gen_random_uuid(),'tutor-account','Tutor account','',now(),now());
		INSERT INTO app_role_permissions(role_id,permission_id,created_at)
			SELECT r.id,p.id,now() FROM app_roles r CROSS JOIN app_permissions p
			WHERE r.slug='tutor-account' AND p.permission_key='goauth.app.invites.create'`)
	check(t, err)
	onboarding := &testOnboarding{Onboardings: postgres.NewOnboardings(pool), failures: failures}
	profiles := &testProfiles{Profiles: postgres.NewProfiles(pool), failures: failures}
	handler, err := httpapi.NewRouter(origin, provider, httpapi.UseCases{
		Register:         userauth.NewRegister(onboarding, profiles, provider),
		GetProfile:       userauth.NewGetProfile(profiles),
		CompleteProfile:  userauth.NewCompleteProfile(onboarding, profiles),
		IssueInvitation:  userauth.NewIssueInvitation(profiles, postgres.NewInvitations(pool), provider),
		AcceptInvitation: userauth.NewAcceptInvitation(onboarding, profiles, provider),
	}, logger)
	check(t, err)
	return &fixture{pool: pool, provider: provider, mailer: mailer, handler: handler}
}

type browser struct {
	handler http.Handler
	jar     *cookiejar.Jar
}

func newBrowser(handler http.Handler) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{handler: handler, jar: jar}
}

func (b *browser) clone() *browser {
	cloned := newBrowser(b.handler)
	u, _ := url.Parse(origin)
	cloned.jar.SetCookies(u, b.jar.Cookies(u))
	return cloned
}

func (b *browser) send(method, path, source, csrf string, body any) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(body)
	request := httptest.NewRequest(method, apiBase+path, bytes.NewReader(payload))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if source != "" {
		request.Header.Set("Origin", source)
	}
	if csrf != "" {
		request.Header.Set("X-CSRF-Token", csrf)
	}
	for _, cookie := range b.jar.Cookies(request.URL) {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	b.handler.ServeHTTP(recorder, request)
	b.jar.SetCookies(request.URL, recorder.Result().Cookies())
	return recorder
}

func (b *browser) bootstrap(t *testing.T) string {
	t.Helper()
	response := b.send("GET", "/auth/csrf-token", "", "", nil)
	wantStatus(t, response, http.StatusOK)
	return value(t, response, "token")
}

func (b *browser) post(t *testing.T, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return b.send("POST", path, origin, b.bootstrap(t), body)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("wanted status %d, got %d: %s", status, response.Code, response.Body.String())
	}
}

func value(t *testing.T, response *httptest.ResponseRecorder, field string) string {
	t.Helper()
	data := make(map[string]any)
	check(t, json.Unmarshal(response.Body.Bytes(), &data))
	value, _ := data[field].(string)
	if value == "" {
		t.Fatalf("wanted a string for %s", field)
	}
	return value
}

func contact(email string) map[string]string {
	return map[string]string{"email": email, "first_name": "Анна", "last_name": "Иванова"}
}

func registration(email string) map[string]string {
	body := contact(email)
	body["password"] = password
	return body
}

func credentials(email string) map[string]string {
	return map[string]string{"email": email, "password": password}
}

func (f *fixture) teacher(t *testing.T, address string) *browser {
	t.Helper()
	b := newBrowser(f.handler)
	wantStatus(t, b.post(t, "/auth/register", registration(address)), http.StatusCreated)
	f.verifyAndLogin(t, b, address)
	return b
}

func (f *fixture) verifyAndLogin(t *testing.T, b *browser, address string) {
	t.Helper()
	wantStatus(t, b.post(t, "/auth/verify-email", map[string]string{"code": f.mailer.match(t, address, emailCode)}), http.StatusOK)
	wantStatus(t, b.post(t, "/auth/login", credentials(address)), http.StatusOK)
}
