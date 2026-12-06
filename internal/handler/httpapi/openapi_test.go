package httpapi

import (
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.yaml.in/yaml/v3"
)

func TestOpenAPIRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Servers []struct {
			URL string `yaml:"url"`
		} `yaml:"servers"`
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Servers) == 0 {
		t.Fatal("OpenAPI must declare the public API base URL")
	}
	for _, server := range spec.Servers {
		if server.URL != apiV1Path {
			t.Errorf("OpenAPI server %q must use the relative base path %q", server.URL, apiV1Path)
		}
	}

	documented := make(map[string]bool)
	operationIDs := make(map[string]string)
	for path, methods := range spec.Paths {
		for method, node := range methods {
			switch method {
			case "get", "put", "post", "delete", "options", "head", "patch", "trace":
			default:
				continue
			}
			pattern := strings.ToUpper(method) + " " + path
			documented[pattern] = true
			var operation struct {
				ID        string               `yaml:"operationId"`
				Responses map[string]yaml.Node `yaml:"responses"`
			}
			if err := node.Decode(&operation); err != nil {
				t.Fatalf("OpenAPI operation %s: %v", pattern, err)
			}
			if operation.ID == "" || len(operation.Responses) == 0 {
				t.Errorf("OpenAPI operation %s needs an operationId and responses", pattern)
			}
			if prior, exists := operationIDs[operation.ID]; exists {
				t.Errorf("OpenAPI operationId %q is shared by %s and %s", operation.ID, prior, pattern)
			}
			operationIDs[operation.ID] = pattern
		}
	}

	router, err := newV1Router("http://localhost:8080", testBrowserAuth{}, UseCases{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	err = chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		pattern := method + " " + path
		if !documented[pattern] {
			t.Errorf("HTTP route %s is missing from OpenAPI", pattern)
		}
		delete(documented, pattern)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range slices.Sorted(maps.Keys(documented)) {
		t.Errorf("OpenAPI route %s is missing from the HTTP router", pattern)
	}
}

func TestPublicAPIVersion(t *testing.T) {
	router, err := NewRouter("http://localhost:8080", testBrowserAuth{}, UseCases{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path string
		want int
	}{
		{"/api/1/auth/csrf-token", http.StatusNoContent},
		{"/auth/csrf-token", http.StatusNotFound},
		{"/api/10/auth/csrf-token", http.StatusNotFound},
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
		if recorder.Code != test.want {
			t.Errorf("GET %s returned %d, want %d", test.path, recorder.Code, test.want)
		}
	}
}

type testBrowserAuth struct{}

func (testBrowserAuth) Handler(string) (http.Handler, bool) {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), true
}

func (p testBrowserAuth) RateLimitWithPattern(string) func(http.Handler) http.Handler {
	return p.CORS
}

func (testBrowserAuth) ProtectRoute(_ string, handler http.Handler) http.Handler {
	return handler
}

func (testBrowserAuth) CORS(handler http.Handler) http.Handler {
	return handler
}
