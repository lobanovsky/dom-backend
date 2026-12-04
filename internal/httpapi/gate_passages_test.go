package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dom-backend/internal/model"
)

type testPassagePhones bool

func (p testPassagePhones) HasPassagePhone(context.Context, string) (bool, error) {
	return bool(p), nil
}

func TestGatePassagesProxy(t *testing.T) {
	token := strings.Repeat("x", 32)
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/integration/event-log/overview" || r.URL.Query().Get("phone") != "79990000001" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong upstream request")
		}
		w.Write([]byte(`{"recent":[],"first":null,"total":0}`))
	}))
	defer upstream.Close()
	for _, tc := range []struct {
		role   string
		status int
	}{{model.RoleViewer, 403}, {model.RoleGuard, 403}, {model.RoleAdmin, 200}} {
		r := httptest.NewRequest("GET", "/api/v1/gate-access/passage-overview?phone=89990000001", nil)
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey{}, model.User{Role: tc.role}))
		w := httptest.NewRecorder()
		gatePassages(upstream.URL, token, nil)(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: %d != %d", tc.role, w.Code, tc.status)
		}
	}
	guard := httptest.NewRequest("GET", "/api/v1/gate-access/passage-overview?phone=89990000001", nil)
	guard = guard.WithContext(context.WithValue(guard.Context(), userCtxKey{}, model.User{Role: model.RoleGuard}))
	for _, tc := range []struct {
		known  bool
		status int
	}{{false, 404}, {true, 200}} {
		w := httptest.NewRecorder()
		gatePassages(upstream.URL, token, testPassagePhones(tc.known))(w, guard)
		if w.Code != tc.status {
			t.Errorf("guard with known=%v: %d != %d", tc.known, w.Code, tc.status)
		}
	}
	if calls != 2 {
		t.Errorf("upstream calls = %d", calls)
	}
}
