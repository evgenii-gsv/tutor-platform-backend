package httpapi

import (
	"net/http"
	"time"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

func (h *handlers) issueInvitation(w http.ResponseWriter, r *http.Request, subject domain.Subject) {
	body, ok := readJSON[contactJSON](w, r)
	if !ok {
		return
	}
	invitation, created, err := h.cases.IssueInvitation.Execute(r.Context(), subject, body.contact())
	if err != nil {
		h.writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, struct {
		ID        string          `json:"invitation_id"`
		ExpiresAt time.Time       `json:"expires_at"`
		Delivery  domain.Delivery `json:"delivery_status"`
	}{ID: invitation.ID, ExpiresAt: invitation.ExpiresAt, Delivery: invitation.Delivery})
}

func (h *handlers) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	type acceptanceRequest struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	body, ok := readJSON[acceptanceRequest](w, r)
	if !ok {
		return
	}
	profile, err := h.cases.AcceptInvitation.Execute(r.Context(), body.Token, body.Password)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		UserID string `json:"user_id"`
	}{UserID: profile.ID})
}
