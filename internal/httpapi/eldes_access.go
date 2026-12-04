package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"regexp"
	"strings"

	"dom-backend/internal/model"
)

type eldesAccessStore interface {
	EldesAccess(context.Context, string) (model.EldesAccess, error)
}

var eldesPhonePattern = regexp.MustCompile(`^[0-9]{11,15}$`)

func registerEldesAccess(mux *http.ServeMux, s eldesAccessStore, token string) {
	mux.HandleFunc("GET /api/v1/integration/eldes/access", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		provided, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if len(token) < 32 || !ok || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			writeError(w, 401, "unauthorized")
			return
		}
		phone := model.NormalizePhone(r.URL.Query().Get("phone"))
		if !eldesPhonePattern.MatchString(phone) {
			writeError(w, 400, "invalid phone")
			return
		}
		access, err := s.EldesAccess(r.Context(), phone)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, access)
	})
}
