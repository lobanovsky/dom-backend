package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dom-backend/internal/model"
)

func TestTransferLimits(t *testing.T) {
	v := model.TransferInput{PaymentID: 1, SourceID: 1, TargetID: 2, Amount: 10.01, UpdatedAt: time.Now(), Reason: "По заявлению"}
	if !validTransfer(v) {
		t.Fatal("допустимая сумма")
	}
	for _, amount := range []float64{0, -1, 1.001} {
		v.Amount = amount
		if validTransfer(v) {
			t.Fatal(amount)
		}
	}
	v.Amount = 1
	v.TargetID = v.SourceID
	if validTransfer(v) {
		t.Fatal("совпадают счета")
	}
}

func TestTransferAdminOnly(t *testing.T) {
	m := http.NewServeMux()
	registerTransfers(m, nil)
	for _, path := range []string{"GET /api/v1/payment-transfers", "POST /api/v1/payment-transfers", "POST /api/v1/payment-transfers/1/cancel"} {
		method, url, _ := strings.Cut(path, " ")
		r := httptest.NewRequest(method, url, nil)
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey{}, model.User{ID: 1, Role: "viewer"}))
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%s %d", path, w.Code)
		}
	}
}
