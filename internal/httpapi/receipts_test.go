package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dom-backend/internal/model"
	"dom-backend/internal/receipts"
	"dom-backend/internal/store"
)

type receiptResidentFake struct {
	residentFake
	month time.Time
	seen  []string
}

func (f *receiptResidentFake) Properties(_ context.Context, personID int64) ([]model.ResidentProperty, error) {
	if personID != 7 {
		panic("wrong person")
	}
	return []model.ResidentProperty{
		{Premises: model.Premises{ID: 1, Kind: "commercial"}, OwnedSince: model.NewDate(f.month.Year(), f.month.Month(), 1)},
		{Premises: model.Premises{ID: 2, Kind: "commercial"}, OwnedSince: model.NewDate(f.month.Year(), f.month.Month(), 15)},
	}, nil
}

type receiptAccountsFake struct{ calls int }

func (f *receiptAccountsFake) ListByPremises(_ context.Context, id int64, _ bool) ([]model.AccountView, error) {
	if id != 1 {
		panic("accounts queried without permission")
	}
	f.calls++
	return []model.AccountView{
		{Account: model.Account{Purpose: "utilities", Number: "0000000001"}},
		{Account: model.Account{Purpose: "capital_repair", Number: "0000000002"}},
	}, nil
}

func TestResidentReceiptChecksOwnershipAndLatestMonth(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	latest := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	previous := latest.AddDate(0, -1, 0).Format("2006-01")
	for _, month := range []string{previous, latest.Format("2006-01")} {
		monthDir := filepath.Join(dir, month)
		if err := os.Mkdir(monthDir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"-кв.pdf", "-кап-ремонт-кв.pdf"} {
			if err := os.WriteFile(filepath.Join(monthDir, month+suffix), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	accounts := &receiptAccountsFake{}
	handler := NewRouter(Deps{Residents: &receiptResidentFake{month: latest}, Receipts: receipts.New(dir), PremisesAccounts: accounts})
	for _, tc := range []struct {
		path    string
		session bool
		want    int
	}{
		{"1/receipt", false, http.StatusUnauthorized},
		{"3/receipt", true, http.StatusNotFound},
		{"2/receipt?period=" + latest.Format("2006-01"), true, http.StatusNotFound},
		{"1/receipt?period=" + previous, true, http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/resident/properties/"+tc.path, nil)
		if tc.session {
			req.AddCookie(&http.Cookie{Name: residentCookie, Value: "resident-valid"})
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.path, response.Code, tc.want)
		}
	}
	if accounts.calls != 0 {
		t.Fatalf("got %d account lookups, want 1", accounts.calls)
	}
}

func TestReceiptWindow(t *testing.T) {
	now := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	for period, want := range map[string]bool{"2026-01": false, "2026-02": true, "2027-01": true, "2027-02": false, "2026-13": false} {
		if receiptAllowed(period, model.NewDate(2025, 1, 1), now) != want {
			t.Error(period)
		}
	}
	if receiptAllowed("2027-01", model.NewDate(2027, 1, 2), now) {
		t.Fatal("Нет права на начало месяца")
	}
}

func (f *receiptResidentFake) ReceiptSources(context.Context, int64) ([]store.ResidentReceiptSource, error) {
	return []store.ResidentReceiptSource{
		{ID: 1, Kind: "commercial", Since: model.Date{Time: f.month}, Utilities: []string{"0000000001"}, Capital: []string{"0000000002"}, Seen: f.seen},
		{ID: 2, Kind: "commercial", Since: model.Date{Time: f.month}, Utilities: []string{"0000000001"}, Capital: []string{"0000000003"}},
	}, nil
}
func (f *receiptResidentFake) MarkReceiptSeen(_ context.Context, person, id int64, period string) error {
	if person != 7 || id != 1 {
		panic("Неверный получатель")
	}
	f.seen = append(f.seen, period)
	return nil
}

func TestResidentReceiptArchive(t *testing.T) {
	dir := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("pdftotext", "#!/bin/sh\ncat \"$3\"\n")
	write("qpdf", "#!/bin/sh\necho '%PDF-test'\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	now := time.Now().UTC()
	latest := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	current := latest.Format("2006-01")
	old := latest.AddDate(0, -2, 0).Format("2006-01")
	for _, m := range []string{old, current} {
		if err := os.Mkdir(filepath.Join(dir, m), 0700); err != nil {
			t.Fatal(err)
		}
		write(m+"/"+m+"-кв.pdf", "Лицевой счет: 0000000001")
		write(m+"/"+m+"-кап-ремонт-кв.pdf", "Лицевой счет: 0000000002")
	}
	f := &receiptResidentFake{month: latest.AddDate(0, -2, 0)}
	h := NewRouter(Deps{Residents: f, Receipts: receipts.New(dir), PremisesAccounts: &receiptAccountsFake{}})
	call := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/resident/"+path, nil)
		r.AddCookie(&http.Cookie{Name: residentCookie, Value: "resident-valid"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	check := func(unread bool) {
		t.Helper()
		w := call("GET", "receipts")
		var data struct{ Items []receiptHistory }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data.Items) != 1 || data.Items[0].ID != 1 || data.Items[0].Unread != unread || len(data.Items[0].Periods) != 2 || data.Items[0].Periods[0] != current || data.Items[0].Periods[1] != old {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check(true)
	if w := call("POST", "properties/3/receipt?period="+current); w.Code != 404 || len(f.seen) != 0 {
		t.Fatal(w.Code)
	}
	for _, m := range []string{old, current} {
		w := call("POST", "properties/1/receipt?period="+m)
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" {
			t.Fatal(w.Code, w.Body.String())
		}
		check(m == old)
	}
}
