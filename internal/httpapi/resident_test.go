package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dom-backend/internal/auth"
	"dom-backend/internal/model"
	"dom-backend/internal/store"
)

type residentFake struct {
	ResidentStore
	requests       int
	hash           string
	passwordPerson int64
	passwordEmail  string
	passwordHash   string
}

func (f *residentFake) SetPassword(_ context.Context, person, _ int64, email, hash string) error {
	f.passwordPerson, f.passwordEmail, f.passwordHash = person, email, hash
	return nil
}

func (f *residentFake) Session(_ context.Context, token string) (model.ResidentAccount, error) {
	if token != "resident-valid" {
		return model.ResidentAccount{}, store.ErrNotFound
	}
	return model.ResidentAccount{ID: 42, PersonID: 7, Email: "a@example.test"}, nil
}

func TestAdminCanSetResidentPassword(t *testing.T) {
	hash, err := auth.HashPassword("admin-password")
	if err != nil {
		t.Fatal(err)
	}
	fake := &residentFake{}
	h := NewRouter(Deps{Auth: testAuth(hash), Residents: fake})
	admin := loginAs(t, h, "admin", "admin-password")
	request := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/resident-access/7/password", strings.NewReader(body))
		r.AddCookie(admin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if got := request(`{"email":"a@example.test","password":"short"}`).Code; got != http.StatusUnprocessableEntity {
		t.Fatalf("short password status = %d", got)
	}
	w := request(`{"email":"a@example.test","password":"resident-pass-1"}`)
	if w.Code != http.StatusOK || fake.passwordPerson != 7 || fake.passwordEmail != "a@example.test" || fake.passwordHash == "resident-pass-1" || fake.passwordHash == "" {
		t.Fatalf("set password result status=%d body=%s fake=%+v", w.Code, w.Body.String(), fake)
	}
	if strings.Contains(w.Body.String(), fake.passwordHash) || strings.Contains(w.Body.String(), "resident-pass-1") {
		t.Fatal("response must not contain password or hash")
	}
}
func (f *residentFake) Profile(_ context.Context, id int64) (model.Person, error) {
	return model.Person{FirstName: "Житель", LastName: "Тест"}, nil
}
func (f *residentFake) RequestToken(context.Context, string, string, string) error {
	f.requests++
	return nil
}
func (f *residentFake) Properties(_ context.Context, id int64) ([]model.ResidentProperty, error) {
	if id != 7 {
		panic("wrong person")
	}
	return []model.ResidentProperty{}, nil
}
func (f *residentFake) UnreadAds(_ context.Context, person int64) (int, error) {
	if person != 7 {
		return 0, store.ErrNotFound
	}
	return 2, nil
}

func TestResidentHTTPIsolation(t *testing.T) {
	fake := &residentFake{}
	handler := NewRouter(Deps{Residents: fake, ResidentOptions: ResidentOptions{MailEnabled: true, BaseURL: "https://lk.example.test"}})
	cases := []struct {
		method, path, body, cookie, origin string
		want                               int
	}{
		{"GET", "/api/v1/resident/healthz", "", "", "", 200},
		{"GET", "/api/v1/resident/me", "", "", "", 401},
		{"GET", "/api/v1/resident/me", "", "dom_session=resident-valid", "", 401},
		{"GET", "/api/v1/resident/me", "", "dom_resident_session=resident-valid", "", 200},
		{"GET", "/api/v1/resident/properties", "", "dom_resident_session=resident-valid", "", 200},
		{"GET", "/api/v1/persons", "", "dom_resident_session=resident-valid", "", 401},
		{"GET", "/api/v1/users", "", "dom_resident_session=resident-valid", "", 401},
		{"PUT", "/api/v1/resident-access/7", `{"email":"a@example.test","enabled":true}`, "dom_resident_session=resident-valid", "", 401},
		{"POST", "/api/v1/resident/auth/register", `{"email":"a@example.test"}`, "", "https://evil.test", 403},
		{"POST", "/api/v1/resident/auth/register", `{"email":"a@example.test"}`, "", "", 200},
		{"POST", "/api/v1/resident/auth/register", `{"email":"unknown@example.test"}`, "", "", 200},
		{"POST", "/api/v1/resident/auth/register", `{"email":"bad"}`, "", "", 422},
		{"POST", "/api/v1/resident/meters/1/readings", `{"period":"2026-11-01","t1":0,"person_id":999}`, "dom_resident_session=resident-valid", "", 400},
		{"POST", "/api/v1/resident/meters/1/readings", `{"period":"2026-11-01"}`, "dom_resident_session=resident-valid", "", 422},
	}
	for _, c := range cases {
		t.Run(c.method+c.path+c.cookie+c.origin+c.body, func(t *testing.T) {
			r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			if c.cookie != "" {
				r.Header.Set("Cookie", c.cookie)
			}
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if c.path == "/api/v1/resident/me" && c.want == 200 && !strings.Contains(w.Body.String(), `"unread_announcements":2`) {
				t.Fatal("Нет счётчика объявлений в профиле")
			}
			if w.Code != c.want {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
	if fake.requests != 2 {
		t.Fatalf("token requests: %d", fake.requests)
	}
}
func TestUnknownRoleDenied(t *testing.T) {
	if allowed(model.User{Role: "resident"}, http.MethodGet, "/api/v1/persons") {
		t.Fatal("unknown role can read administrative data")
	}
}
func TestResidentEmailAndLimiter(t *testing.T) {
	if email, ok := residentEmail(" A@Example.Test "); !ok || email != "a@example.test" {
		t.Fatal(email, ok)
	}
	for _, input := range []string{"Name <a@example.test>", "a@example.test\r\nBcc: b@example.test", ""} {
		if _, ok := residentEmail(input); ok {
			t.Fatal("invalid address accepted")
		}
	}
	h := &residentHandlers{limits: map[string]residentLimit{}}
	for i := 0; i < 3; i++ {
		if h.limited("x", 3) {
			t.Fatal("early limit")
		}
	}
	if !h.limited("x", 3) {
		t.Fatal("missing limit")
	}
}

func (f *residentFake) ByEmail(_ context.Context, email string) (model.ResidentAccount, error) {
	if email != "a@example.test" {
		return model.ResidentAccount{}, store.ErrNotFound
	}
	return model.ResidentAccount{ID: 42, PersonID: 7, Email: email, PasswordHash: f.hash}, nil
}
func (f *residentFake) NewSession(_ context.Context, id int64, hash string) (string, error) {
	if id != 42 || hash != f.hash {
		return "", store.ErrNotFound
	}
	return "resident-valid", nil
}
func TestResidentLoginCookie(t *testing.T) {
	hash, e := auth.HashPassword("valid-password")
	if e != nil {
		t.Fatal(e)
	}
	handler := NewRouter(Deps{Residents: &residentFake{hash: hash}})
	for _, input := range []struct {
		email, password string
		want            int
	}{{"a@example.test", "valid-password", 200}, {"a@example.test", "wrong", 401}, {"unknown@example.test", "valid-password", 401}} {
		body := `{"email":"` + input.email + `","password":"` + input.password + `"}`
		r := httptest.NewRequest("POST", "https://lk.example.test/api/v1/resident/auth/login", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != input.want {
			t.Fatalf("login %d %s", w.Code, w.Body.String())
		}
		if input.want == 200 {
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatal("missing cookie")
			}
			c := cookies[0]
			if c.Name != residentCookie || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/v1/resident" {
				t.Fatalf("cookie attributes: %+v", c)
			}
		}
	}
}

func TestResidentStatusBatchValidation(t *testing.T) {
	h := &residentHandlers{}
	for _, q := range []string{"", "?person_ids=", "?person_ids=-1", "?person_ids=abc", "?person_ids=1&other=2", "?person_ids=1&person_ids=2", "?person_ids=" + strings.Repeat("1,", 200) + "1"} {
		r := httptest.NewRequest("GET", "/api/v1/resident-access"+q, nil)
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey{}, model.User{ID: 1, Role: model.RoleAdmin}))
		w := httptest.NewRecorder()
		h.listAccess(w, r)
		if w.Code != 400 {
			t.Fatalf("%s returned %d", q, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/api/v1/resident-access?person_ids=1", nil)
	r = r.WithContext(context.WithValue(r.Context(), userCtxKey{}, model.User{ID: 1, Role: model.RoleViewer}))
	w := httptest.NewRecorder()
	h.listAccess(w, r)
	if w.Code != 403 {
		t.Fatal("viewer can read resident statuses")
	}
}

func (f *residentFake) ListAccess(_ context.Context, ids []int64) ([]model.ResidentAccess, error) {
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
		panic("batch ids were not deduplicated")
	}
	return []model.ResidentAccess{{PersonID: 1, Configured: true, Enabled: true, Eligible: true}}, nil
}
func TestResidentStatusBatch(t *testing.T) {
	h := &residentHandlers{store: &residentFake{}}
	r := httptest.NewRequest("GET", "/api/v1/resident-access?person_ids=1,2,1", nil)
	r = r.WithContext(context.WithValue(r.Context(), userCtxKey{}, model.User{ID: 1, Role: model.RoleAdmin}))
	w := httptest.NewRecorder()
	h.listAccess(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"person_id":1`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestResidentBatchRejectsEmptyAndIncompleteInput(t *testing.T) {
	handler := NewRouter(Deps{Residents: &residentFake{}})
	for _, body := range []string{`{"readings":[]}`, `{"readings":[{"meter_id":1,"period":"2026-11-01"}]}`, `{"readings":[{"meter_id":1,"period":"2026-11-01","t1":1,"person_id":99}]}`} {
		r := httptest.NewRequest("POST", "/api/v1/resident/properties/1/readings", strings.NewReader(body))
		r.Header.Set("Cookie", "dom_resident_session=resident-valid")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 422 && w.Code != 400 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}

func (f *residentFake) Usage(context.Context) (model.ResidentUsage, error) {
	return model.ResidentUsage{Owners: 3, Entered: 1, Never: 2, MissingEmail: 1}, nil
}

func TestResidentUsage(t *testing.T) {
	h := &residentHandlers{store: &residentFake{}}
	for role, code := range map[string]int{"admin": 200, "viewer": 403, "guard": 403} {
		r := httptest.NewRequest("GET", "/api/v1/resident-access/usage", nil)
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey{}, model.User{ID: 1, Role: role}))
		w := httptest.NewRecorder()
		h.usage(w, r)
		if w.Code != code || (code == 200 && !strings.Contains(w.Body.String(), `"missing_email":1`)) {
			t.Fatalf("%s: %d %s", role, w.Code, w.Body.String())
		}
	}
}
