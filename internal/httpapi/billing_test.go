package httpapi

import (
	"net/http/httptest"
	"testing"

	"dom-backend/internal/calc"
	"dom-backend/internal/store"
	"github.com/xuri/excelize/v2"
)

func TestBillingExcel(t *testing.T) {
	w := httptest.NewRecorder()
	area := 55.5
	row := store.BillingRow{Status: "ready", Cents: 12345, Lines: []calc.Line{{Name: "Содержание", Quantity: &area}}}
	row.Info.Number = "00090"
	row.Info.Area = &area
	partial := row
	partial.Status = "error"
	if err := billingExcel(w, store.BillingDetail{Month: "2026-10", Rows: []store.BillingRow{row, partial}}); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, want := range map[string]string{"D2": "00090", "G2": "55.5", "J2": "123.45", "J3": ""} {
		if got, e := f.GetCellValue(f.GetSheetName(0), cell); e != nil || got != want {
			t.Errorf("%s: %q, %v", cell, got, e)
		}
	}
	if got, e := f.GetCellValue("Услуги", "C2"); e != nil || got != "55.5" {
		t.Fatal(got, e)
	}
}
