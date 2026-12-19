package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"dom-backend/internal/store"
	"github.com/xuri/excelize/v2"
)

type BillingStore interface {
	QueueBilling(context.Context, store.BillingRequest, int64) ([]int64, error)
	BillingPeriods(context.Context) ([]json.RawMessage, error)
	BillingDetail(context.Context, int64) (store.BillingDetail, error)
	BillingHistory(context.Context, int64, time.Time) ([]json.RawMessage, error)
}

func registerBilling(m *http.ServeMux, s BillingStore) {
	const base = "/api/v1/billing"
	m.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.BillingPeriods(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, rows)
	})
	m.HandleFunc("POST "+base+"/runs", func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsAdmin() {
			writeError(w, 403, "forbidden")
			return
		}
		var v store.BillingRequest
		if !decodeJSON(w, r, &v) {
			return
		}
		ids, err := s.QueueBilling(r.Context(), v, currentUser(r).ID)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 202, ids)
	})
	m.HandleFunc("GET /api/v1/accounts/{id}/billing", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		month, err := time.Parse("2006-01", r.URL.Query().Get("month"))
		if err != nil {
			writeError(w, 422, "Выберите месяц")
			return
		}
		rows, err := s.BillingHistory(r.Context(), id, month)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, rows)
	})
	for _, suffix := range []string{"", "/export"} {
		m.HandleFunc("GET "+base+"/{id}"+suffix, func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r)
			if !ok {
				return
			}
			result, err := s.BillingDetail(r.Context(), id)
			if err != nil {
				writeErr(w, err)
				return
			}
			if suffix == "" {
				writeJSON(w, 200, result)
				return
			}
			if err = billingExcel(w, result); err != nil {
				writeErr(w, err)
			}
		})
	}
}

func billingNumber(n *float64) any {
	if n == nil {
		return nil
	}
	return *n
}

func billingExcel(w http.ResponseWriter, d store.BillingDetail) error {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	statuses := map[string]string{"ready": "Рассчитан", "error": "Ошибка", "empty": "Нет услуг", "stale": "Устарел", "new": "Не рассчитан"}
	rows := [][]any{{"Месяц", "Адрес", "Помещение", "ЛС", "Собственники", "Плательщики", "Площадь", "Версия", "Статус", "Начислено, ₽"}}
	lines := [][]any{{"ЛС", "Услуга", "Объём", "Тариф", "Сумма, ₽", "Статус строки"}}
	for _, a := range d.Rows {
		var total any
		if a.Status == "ready" {
			total = float64(a.Cents) / 100
		}
		rows = append(rows, []any{d.Month, a.Info.Address, a.Info.Premises, a.Info.Number, a.Info.Owners, a.Info.Holders, billingNumber(a.Info.Area), a.Version, statuses[a.Status], total})
		for _, l := range a.Lines {
			lines = append(lines, []any{a.Info.Number, l.Name, billingNumber(l.Quantity), billingNumber(l.Price), billingNumber(l.Amount), l.Status})
		}
	}
	if _, err := f.NewSheet("Услуги"); err != nil {
		return err
	}
	for name, data := range map[string][][]any{sheet: rows, "Услуги": lines} {
		for i, row := range data {
			cell, _ := excelize.CoordinatesToCellName(1, i+1)
			if err := f.SetSheetRow(name, cell, &row); err != nil {
				return err
			}
		}
		if err := f.SetColWidth(name, "A", "J", 22); err != nil {
			return err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename=billing-"+d.Month+"-"+d.Purpose+".xlsx")
	_, err = w.Write(buf.Bytes())
	return err
}
