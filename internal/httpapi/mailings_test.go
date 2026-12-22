package httpapi

import (
	"dom-backend/internal/model"
	"testing"
)

func TestMailingRoles(t *testing.T) {
	for _, role := range []string{"guard", "viewer", "admin"} {
		for _, path := range []string{"/api/v1/resident-mailings", "/api/v1/resident-mailings/1", "/api/v1/resident-mailings/send"} {
			if allowed(model.User{Role: role}, "GET", path) != (role == "admin") {
				t.Error(role, path)
			}
		}
	}
}
