package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"dom-backend/internal/model"
)

type gateSchemeStore interface {
	SchemeOwnerNames(context.Context, int64) ([]string, error)
	SchemeBuildings(context.Context) ([]model.GateSchemeBuilding, error)
	SchemePremises(context.Context, int64, string) ([]model.GateSchemePremises, error)
}

func (h gateHandlers) registerScheme(mux *http.ServeMux, read func(http.HandlerFunc) http.HandlerFunc) {
	s, ok := h.s.(gateSchemeStore)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/v1/gate-access/scheme/buildings", read(func(w http.ResponseWriter, r *http.Request) {
		items, err := s.SchemeBuildings(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
	}))
	mux.HandleFunc("GET /api/v1/gate-access/scheme/premises", read(func(w http.ResponseWriter, r *http.Request) {
		building, err := strconv.ParseInt(r.URL.Query().Get("building_id"), 10, 64)
		kind := r.URL.Query().Get("kind")
		if err != nil || building < 1 || !slices.Contains([]string{"", "apartment", "parking_space", "commercial"}, kind) {
			writeError(w, 400, "gate: invalid filters")
			return
		}
		items, e := s.SchemePremises(r.Context(), building, kind)
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
	}))
	mux.HandleFunc("GET /api/v1/gate-access/scheme/premises/{id}/owners", read(func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		names, err := s.SchemeOwnerNames(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": names})
	}))
}
