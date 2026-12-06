package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type errorBody struct {
	Code string `json:"code"`
}

func requireOrigin(origin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				origins := r.Header.Values("Origin")
				if len(origins) != 1 || origins[0] != origin {
					writeJSON(w, http.StatusForbidden, errorBody{Code: "invalid_origin"})
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func readJSON[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var zero T
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody{Code: "json_required"})
		return zero, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	var body *T
	if err := dec.Decode(&body); err != nil || body == nil {
		writeJSONError(w, err)
		return zero, false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeJSONError(w, err)
		return zero, false
	}
	return *body, true
}

func writeJSONError(w http.ResponseWriter, err error) {
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Code: "body_too_large"})
		return
	}
	writeJSON(w, http.StatusBadRequest, errorBody{Code: "invalid_json"})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func (h *handlers) writeError(w http.ResponseWriter, err error) {
	for _, candidate := range []struct {
		reason error
		status int
	}{
		{domain.ErrReconcile, http.StatusServiceUnavailable},
		{domain.ErrInvalid, http.StatusBadRequest},
		{domain.ErrConflict, http.StatusConflict},
		{domain.ErrPending, http.StatusConflict},
		{domain.ErrForbidden, http.StatusForbidden},
		{domain.ErrExpired, http.StatusGone},
	} {
		if errors.Is(err, candidate.reason) {
			writeJSON(w, candidate.status, errorBody{Code: candidate.reason.Error()})
			return
		}
	}
	h.logger.Error("application request failed")
	writeJSON(w, http.StatusInternalServerError, errorBody{Code: "internal_error"})
}
