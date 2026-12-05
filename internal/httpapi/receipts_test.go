package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dom-backend/internal/model"
	"dom-backend/internal/receipts"
)

type receiptResidentFake struct{ residentFake }

func (*receiptResidentFake) Properties(_ context.Context, personID int64) ([]model.ResidentProperty, error) {
	if personID != 7 {
		panic("wrong person")
	}
	return []model.ResidentProperty{
		{Premises: model.Premises{ID: 1, Kind: "commercial"}, OwnedSince: model.NewDate(2026, time.November, 1)},
		{Premises: model.Premises{ID: 2, Kind: "commercial"}, OwnedSince: model.NewDate(2026, time.November, 15)},
	}, nil
}

type receiptAccountsFake struct{ calls int }

func (f *receiptAccountsFake) ListByPremises(_ context.Context, id int64, _ bool) ([]model.AccountView, error) {
	if id != 1 {
		panic("accounts queried without permission")
	}
	f.calls++
	return nil, nil
}

func TestResidentReceiptChecksOwnershipAndLatestMonth(t *testing.T) {
	dir := t.TempDir()
	for _, month := range []string{"2026-10", "2026-11"} {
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
	handler := NewRouter(Deps{Residents: &receiptResidentFake{}, Receipts: receipts.New(dir), PremisesAccounts: accounts})
	for _, tc := range []struct {
		path    string
		session bool
		want    int
	}{
		{"1/receipt", false, http.StatusUnauthorized},
		{"3/receipt", true, http.StatusNotFound},
		{"2/receipt?period=2026-12", true, http.StatusNotFound},
		{"1/receipt?period=2026-10", true, http.StatusNotFound},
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
	if accounts.calls != 1 {
		t.Fatalf("got %d account lookups, want 1", accounts.calls)
	}
}
