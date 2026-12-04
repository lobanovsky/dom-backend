package httpapi

import (
	"net/http"
	"testing"

	"dom-backend/internal/model"
)

func TestResidentRequestAdminPermissions(t *testing.T) {
	for _, role := range []string{model.RoleAdmin, model.RoleViewer, model.RoleGuard} {
		for _, tc := range []struct{ method, path string }{
			{http.MethodGet, "/api/v1/resident-requests"},
			{http.MethodGet, "/api/v1/resident-requests/1"},
			{http.MethodGet, "/api/v1/resident-requests/open-count"},
			{http.MethodPost, "/api/v1/resident-requests/1/status"},
		} {
			want := role == model.RoleAdmin || role == model.RoleGuard
			if got := allowed(model.User{Role: role}, tc.method, tc.path); got != want {
				t.Errorf("%s %s %s: allowed = %v", role, tc.method, tc.path, got)
			}
		}
	}
	for _, path := range []string{"/api/v1/resident-requests", "/api/v1/resident-requests/1/status/extra", "/api/v1/gate-access/1/decision"} {
		if allowed(model.User{Role: model.RoleGuard}, http.MethodPost, path) {
			t.Errorf("guard can POST %s", path)
		}
	}
}
