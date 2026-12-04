package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dom-backend/internal/model"
)

type eldesTestStore struct{ phone string }

func (s *eldesTestStore) EldesAccess(_ context.Context, phone string) (model.EldesAccess, error) {
	s.phone = phone
	return model.EldesAccess{Zones: []string{"parking"}, Labels: []string{}}, nil
}

func TestEldesIntegrationRequiresReadToken(t *testing.T) {
	mux := http.NewServeMux()
	store := &eldesTestStore{}
	token := strings.Repeat("x", 32)
	registerEldesAccess(mux, store, token)
	for _, tc := range []struct {
		bearer string
		status int
	}{{"", 401}, {"Bearer " + token, 200}} {
		r := httptest.NewRequest("GET", "/api/v1/integration/eldes/access?phone=%2B79990000001", nil)
		r.Header.Set("Authorization", tc.bearer)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status: %d != %d", w.Code, tc.status)
		}
		if tc.status == 401 && store.phone != "" {
			t.Fatal("lookup without authorization")
		}
	}
	if store.phone != "79990000001" {
		t.Fatal("phone was not normalized")
	}
}
