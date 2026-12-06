package httpapi

import (
	"net/http"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

func (h *handlers) getProfile(w http.ResponseWriter, r *http.Request, subject domain.Subject) {
	profile, err := h.cases.GetProfile.Execute(r.Context(), subject.ID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeProfile(w, profile)
}

func (h *handlers) completeProfile(w http.ResponseWriter, r *http.Request, subject domain.Subject) {
	profile, err := h.cases.CompleteProfile.Execute(r.Context(), subject)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeProfile(w, profile)
}

func writeProfile(w http.ResponseWriter, profile domain.Profile) {
	writeJSON(w, http.StatusOK, struct {
		UserID    string      `json:"user_id"`
		Role      domain.Role `json:"role"`
		TeacherID string      `json:"teacher_id,omitempty"`
		contactJSON
	}{
		UserID: profile.ID, Role: profile.Role, TeacherID: profile.TeacherID,
		contactJSON: contactJSON{Email: profile.Contact.Email, FirstName: profile.Contact.FirstName, LastName: profile.Contact.LastName},
	})
}
