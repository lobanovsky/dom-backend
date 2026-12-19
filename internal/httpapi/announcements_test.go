package httpapi

import (
	"dom-backend/internal/model"
	"testing"
)

func TestBoardRoles(t *testing.T) {
	for _, role := range []string{"guard", "viewer", "admin"} {
		for _, path := range []string{"/api/v1/resident-announcements", "/api/v1/resident-announcements/1/contacts"} {
			if allowed(model.User{Role: role}, "GET", path) != (role == "admin") {
				t.Error(role, path)
			}
		}
	}
}
