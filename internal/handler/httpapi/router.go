package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/evgenii-gsv/tutor-platform-backend/internal/auth"
	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
	usecase "github.com/evgenii-gsv/tutor-platform-backend/internal/usecase/userauth"
	"github.com/go-chi/chi/v5"
)

const apiV1Path = "/api/1"

type browserAuth interface {
	Handler(pattern string) (http.Handler, bool)
	RateLimitWithPattern(pattern string) func(http.Handler) http.Handler
	ProtectRoute(pattern string, handler http.Handler) http.Handler
	CORS(handler http.Handler) http.Handler
}

type UseCases struct {
	Register         *usecase.Register
	GetProfile       *usecase.GetProfile
	CompleteProfile  *usecase.CompleteProfile
	IssueInvitation  *usecase.IssueInvitation
	AcceptInvitation *usecase.AcceptInvitation
}

type handlers struct {
	cases  UseCases
	logger *slog.Logger
}

func NewRouter(origin string, provider browserAuth, cases UseCases, logger *slog.Logger) (http.Handler, error) {
	v1, err := newV1Router(origin, provider, cases, logger)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	// go-auth checks its canonical paths. Strip the version at the mount.
	mux.Handle(apiV1Path+"/", http.StripPrefix(apiV1Path, provider.CORS(v1)))
	return mux, nil
}

func newV1Router(origin string, provider browserAuth, cases UseCases, logger *slog.Logger) (*chi.Mux, error) {
	h := handlers{cases: cases, logger: logger}
	router := chi.NewRouter()
	checkOrigin := requireOrigin(origin)
	handle := func(pattern string, handler http.Handler) {
		method, path, _ := strings.Cut(pattern, " ")
		router.Method(method, path, checkOrigin(handler))
	}
	open := func(pattern string, handler http.HandlerFunc) {
		handle(pattern, provider.RateLimitWithPattern(pattern)(handler))
	}
	protected := func(pattern string, handler func(http.ResponseWriter, *http.Request, domain.Subject)) {
		handle(pattern, provider.ProtectRoute(pattern, authenticated(handler)))
	}

	open("POST /auth/register", h.register)
	protected("GET /me", h.getProfile)
	protected("POST /me/complete-profile", h.completeProfile)
	protected("POST /student-invitations", h.issueInvitation)
	open("POST /student-invitations/accept", h.acceptInvitation)

	for _, pattern := range []string{
		"GET /auth/csrf-token",
		"POST /auth/verify-email",
		"POST /auth/verify-email/resend",
		"POST /auth/login",
		"POST /auth/refresh",
		"POST /auth/logout",
	} {
		handler, ok := provider.Handler(pattern)
		if !ok {
			return nil, fmt.Errorf("required go-auth route unavailable: %s", pattern)
		}
		handle(pattern, handler)
	}
	return router, nil
}

func authenticated(handler func(http.ResponseWriter, *http.Request, domain.Subject)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		subject, ok := auth.SubjectFrom(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorBody{Code: "unauthorized"})
			return
		}
		handler(w, r, subject)
	}
}
