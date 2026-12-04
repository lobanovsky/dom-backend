package httpapi

import (
	"context"
	"net/http"

	"dom-backend/internal/model"
)

type gateCatalogStore interface {
	CatalogVehicles(context.Context, string, bool, bool, int, int) ([]model.GateCatalogVehicle, error)
	UpdateCatalogVehicle(context.Context, int64, model.GateVehicleRecordInput) (model.GateCatalogVehicle, error)
}

func (h gateHandlers) registerCatalog(mux *http.ServeMux, adminOnly func(http.HandlerFunc) http.HandlerFunc) {
	s, ok := h.s.(gateCatalogStore)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/v1/gate-vehicle-catalog", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseListSpec(w, r, listSpec{Texts: []string{"q"}, Bools: []string{"exact", "review"}})
		if !ok {
			return
		}
		exact, review := p.Bool("exact"), p.Bool("review")
		items, err := s.CatalogVehicles(r.Context(), p.texts["q"], exact != nil && *exact, review != nil && *review, p.Limit, p.Offset)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeList(w, items, p)
	}))
	mux.HandleFunc("PUT /api/v1/gate-vehicle-catalog/{id}", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var in model.GateVehicleRecordInput
		if !decodeJSON(w, r, &in) {
			return
		}
		in.Normalize()
		if err := in.Validate(); err != nil {
			writeErr(w, err)
			return
		}
		row, err := s.UpdateCatalogVehicle(r.Context(), id, in)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, row)
	}))
}
