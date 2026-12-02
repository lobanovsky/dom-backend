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
			{http.MethodPost, "/api/v1/resident-requests/1/status"},
		} {
			if got := allowed(model.User{Role: role}, tc.method, tc.path); got != (role == model.RoleAdmin) {
				t.Errorf("%s %s %s: allowed = %v", role, tc.method, tc.path, got)
			}
		}
	}
}
