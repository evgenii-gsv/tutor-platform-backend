package httpapi

import (
	"net/http"

	domain "github.com/evgenii-gsv/tutor-platform-backend/internal/domain/userauth"
)

type contactJSON struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

func (c contactJSON) contact() domain.Contact {
	return domain.Contact{Email: c.Email, FirstName: c.FirstName, LastName: c.LastName}
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	type registrationRequest struct {
		contactJSON
		Password string `json:"password"`
	}
	body, ok := readJSON[registrationRequest](w, r)
	if !ok {
		return
	}
	delivery, err := h.cases.Register.Execute(r.Context(), body.contact(), body.Password)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		State    string          `json:"state"`
		Delivery domain.Delivery `json:"delivery_status"`
	}{State: "awaiting_verification", Delivery: delivery})
}
