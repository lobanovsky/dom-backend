package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"dom-backend/internal/store"
)

type mailingStore interface {
	MailingDetails(context.Context, int64) (store.MailingDetails, error)
	Mailing(context.Context, int64, store.Mailing, bool) (store.MailingAudience, error)
	Mailings(context.Context) ([]json.RawMessage, error)
}

func registerMailings(mux *http.ServeMux, s mailingStore, enabled bool) {
	const path = "/api/v1/resident-mailings"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		if !residentAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		rows, err := s.Mailings(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": rows, "enabled": enabled})
	})
	mux.HandleFunc("GET "+path+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !residentAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		detail, err := s.MailingDetails(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, detail)
	})
	for _, action := range []string{"preview", "send"} {
		mux.HandleFunc("POST "+path+"/"+action, func(w http.ResponseWriter, r *http.Request) {
			if !residentAdmin(w, r) {
				return
			}
			if action == "send" && !enabled {
				writeError(w, 503, "email delivery is not configured; contact management")
				return
			}
			var input store.Mailing
			if !decodeJSON(w, r, &input) {
				return
			}
			result, err := s.Mailing(r.Context(), currentUser(r).ID, input, action == "send")
			if err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, 200, result)
		})
	}
}
