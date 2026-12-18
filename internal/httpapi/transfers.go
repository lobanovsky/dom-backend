package httpapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"dom-backend/internal/model"
)

type TransferStore interface {
	Transfers(context.Context, *int64, int, int) ([]json.RawMessage, error)
	Transfer(context.Context, model.TransferInput, int64) error
	CancelTransfer(context.Context, int64, int64) error
}

func validTransfer(v model.TransferInput) bool {
	return v.PaymentID > 0 && v.SourceID > 0 && v.TargetID > 0 && v.SourceID != v.TargetID && !v.UpdatedAt.IsZero() && v.Amount > 0 && math.Round(v.Amount*100)/100 == v.Amount && strings.TrimSpace(v.Reason) != ""
}

func registerTransfers(m *http.ServeMux, s TransferStore) {
	const base = "/api/v1/payment-transfers"
	admin := func(path string, fn http.HandlerFunc) {
		m.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if !currentUser(r).IsAdmin() {
				writeError(w, 403, "forbidden")
				return
			}
			fn(w, r)
		})
	}
	admin("GET "+base, func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseList(w, r, []string{"payment_id"}, nil)
		if !ok {
			return
		}
		rows, err := s.Transfers(r.Context(), p.Int("payment_id"), p.Limit, p.Offset)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeList(w, rows, p)
	})
	admin("POST "+base, func(w http.ResponseWriter, r *http.Request) {
		var v model.TransferInput
		if !decodeJSON(w, r, &v) {
			return
		}
		v.Reason = strings.TrimSpace(v.Reason)
		if !validTransfer(v) {
			writeError(w, 422, "invalid transfer")
			return
		}
		if err := s.Transfer(r.Context(), v, currentUser(r).ID); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(204)
	})
	admin("POST "+base+"/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := s.CancelTransfer(r.Context(), id, currentUser(r).ID); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(204)
	})
}
