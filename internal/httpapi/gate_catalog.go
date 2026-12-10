package httpapi

import (
	"context"
	"net/http"

	"dom-backend/internal/model"
)

type gateCatalogStore interface {
	CatalogVehicles(context.Context, string, bool, bool, int, int) ([]model.GateCatalogVehicle, error)
	UpdateCatalogVehicle(context.Context, int64, model.GateVehicleRecordInput) (model.GateCatalogVehicle, error)
	DeleteCatalogVehicle(context.Context, int64) error
}

func (h gateHandlers) registerCatalog(mux *http.ServeMux, read, adminOnly func(http.HandlerFunc) http.HandlerFunc) {
	s, ok := h.s.(gateCatalogStore)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/v1/gate-vehicle-catalog", read(func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseListSpec(w, r, listSpec{Texts: []string{"q"}, Bools: []string{"exact", "review"}})
		if !ok {
			return
		}
		exact, review := p.Bool("exact"), p.Bool("review")
		guard := currentUser(r).Role == model.RoleGuard
		if guard && review != nil && *review {
			writeError(w, 403, "forbidden")
			return
		}
		items, err := s.CatalogVehicles(r.Context(), p.texts["q"], exact != nil && *exact, review != nil && *review, p.Limit, p.Offset)
		if err != nil {
			writeErr(w, err)
			return
		}
		if guard {
			type vehicle struct {
				ID    int64  `json:"id"`
				Plate string `json:"plate_number"`
				Brand string `json:"brand"`
				Kind  string `json:"kind"`
			}
			rows := make([]vehicle, 0, len(items))
			for _, car := range items {
				rows = append(rows, vehicle{car.ID, car.PlateNumber, car.Brand, car.Kind})
			}
			writeList(w, rows, p)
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
	mux.HandleFunc("DELETE /api/v1/gate-vehicle-catalog/{id}", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := s.DeleteCatalogVehicle(r.Context(), id); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}
