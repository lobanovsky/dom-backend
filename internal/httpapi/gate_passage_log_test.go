package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"dom-backend/internal/model"
)

type passageContactsFunc func(context.Context, []string, time.Time) (map[string]model.GatePassageContact, error)

func (f passageContactsFunc) PassageContacts(ctx context.Context, phones []string, day time.Time) (map[string]model.GatePassageContact, error) {
	return f(ctx, phones, day)
}

func TestGatePassageLog(t *testing.T) {
	token := strings.Repeat("x", 32)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/integration/event-log/passages" || r.Header.Get("Authorization") != "Bearer "+token ||
			q.Get("date") != "2026-12-06" || q.Get("device") != "38344,42668" || q.Get("limit") != "10" || q.Get("offset") != "20" {
			t.Error("unexpected ELDES request")
		}
		_, _ = w.Write([]byte(`{"items":[{"label":"Original label","phone":"8 (999) 000-00-01","deviceId":"38344","method":"PROGRESSIVE_WEB_APPS"},{"label":"Other label","phone":"79990000001","deviceId":"42668","method":"call"},{"label":null,"phone":null}],"devices":[{"id":"38344","zone":"courtyard"},{"id":"42668","zone":"parking"}],"hasMore":true}`))
	}))
	defer upstream.Close()

	lookups := 0
	handler := gatePassageLog(upstream.URL, token, passageContactsFunc(func(_ context.Context, phones []string, day time.Time) (map[string]model.GatePassageContact, error) {
		lookups++
		if !slices.Equal(phones, []string{"79990000001"}) {
			t.Errorf("wrong phones: %v", phones)
		}
		if day.Format("2006-01-02") != "2026-12-06" {
			t.Errorf("wrong day: %v", day)
		}
		return map[string]model.GatePassageContact{"79990000001": {Name: "Иван Петров", Courtyard: "кв.7", Parking: "мм.87"}}, nil
	}))
	const path = "/api/v1/gate-access/passage-log"
	const query = "?date=2026-12-06&device=38344,42668&limit=10&offset=20"
	for _, tc := range []struct {
		role, query string
		want        int
	}{
		{model.RoleViewer, query, 403},
		{model.RoleGuard, "?date=2026-12-06&device=38344&limit=101&offset=20", 400},
		{model.RoleGuard, "?date=2026-12-06&device=38344,,42668&limit=10&offset=20", 400},
		{model.RoleGuard, query, 200},
		{model.RoleAdmin, query, 200},
	} {
		req := httptest.NewRequest(http.MethodGet, path+tc.query, nil)
		req = req.WithContext(context.WithValue(req.Context(), userCtxKey{}, model.User{Role: tc.role}))
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: got %d, want %d", tc.role, w.Code, tc.want)
		}
		if tc.want != 200 {
			continue
		}
		var result gatePassageLogResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Items) != 3 || !result.HasMore || result.Items[0].Label != "Original label" ||
			result.Items[0].Name != "Иван Петров" || result.Items[1].Name != "Иван Петров" || result.Items[2].Name != "" ||
			result.Items[0].Method != "PROGRESSIVE_WEB_APPS" || result.Items[1].Method != "call" ||
			result.Items[0].Property != "кв.7" || result.Items[1].Property != "мм.87" || result.Items[2].Property != "" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("private results must not be cached")
		}
	}
	if lookups != 2 || !gateGuardAllowed(http.MethodGet, path) || gateGuardAllowed(http.MethodPost, path) {
		t.Fatal("unexpected lookups or guard route permissions")
	}
}

func TestSyncGatePassageLog(t *testing.T) {
	token := strings.Repeat("x", 32)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodPost || r.URL.Path != "/api/integration/event-log/passages/sync" ||
			r.Header.Get("Authorization") != "Bearer "+token || q.Get("date") != "2026-12-06" ||
			q.Get("device") != "38344,42668" {
			t.Error("unexpected ELDES sync request")
		}
		_, _ = w.Write([]byte(`{"failedDevices":["42668"]}`))
	}))
	defer upstream.Close()

	const path = "/api/v1/gate-access/passage-log/sync"
	if !gateGuardAllowed(http.MethodPost, path) || gateGuardAllowed(http.MethodDelete, path) {
		t.Fatal("unexpected guard sync permissions")
	}
	handler := syncGatePassageLog(upstream.URL, token)
	const body = `{"date":"2026-12-06","device":"38344,42668"}`
	for _, tc := range []struct {
		role, body string
		want       int
	}{
		{model.RoleViewer, body, 403},
		{model.RoleGuard, `{"date":"2026-02-31"}`, 400},
		{model.RoleGuard, body, 200},
		{model.RoleAdmin, body, 200},
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body))
		req = req.WithContext(context.WithValue(req.Context(), userCtxKey{}, model.User{Role: tc.role}))
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: got %d, want %d", tc.role, w.Code, tc.want)
		}
		if tc.want == 200 && !strings.Contains(w.Body.String(), `"failedDevices":["42668"]`) {
			t.Fatal("sync did not report the failed device")
		}
	}
}
