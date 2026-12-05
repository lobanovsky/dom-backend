package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"dom-backend/internal/receipts"
)

func registerReceipts(mux *http.ServeMux, archive *receipts.Archive, premises PremisesStore, accounts PremisesAccountsStore) {
	handler := func(download bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			id, ok := pathID(w, r)
			if !ok {
				return
			}
			p, err := premises.Get(r.Context(), id)
			if err != nil {
				writeErr(w, err)
				return
			}
			if p.DeletedAt != nil || !receipts.Supported(p.Kind) {
				writeError(w, 404, "Квитанции доступны для квартир и машиномест")
				return
			}
			if !download {
				months, err := archive.Months(p.Kind)
				if err != nil {
					writeErr(w, err)
					return
				}
				writeJSON(w, 200, map[string]any{"items": months})
				return
			}
			period := r.URL.Query().Get("period")
			if !receipts.ValidPeriod(period) {
				writeError(w, 400, "Укажите месяц в формате ГГГГ-ММ")
				return
			}
			items, err := accounts.ListByPremises(r.Context(), id, false)
			if err != nil {
				writeErr(w, err)
				return
			}
			numbers := [2]map[string]bool{{}, {}}
			for _, a := range items {
				switch a.Purpose {
				case "utilities":
					numbers[0][a.Number] = true
				case "capital_repair":
					numbers[1][a.Number] = true
				}
			}
			if len(numbers[0]) == 0 || len(numbers[1]) == 0 {
				writeError(w, 404, "У помещения должны быть лицевые счета ЖКУ и капремонта")
				return
			}
			pdf, err := archive.PDF(r.Context(), p.Kind, period, numbers)
			switch {
			case errors.Is(err, receipts.ErrMissing):
				writeError(w, 404, "За выбранный месяц не найдены обе квитанции по лицевым счетам помещения")
			case errors.Is(err, receipts.ErrAmbiguous):
				writeError(w, 409, "В архиве найдено несколько подходящих страниц. Проверьте исходные квитанции")
			case err != nil:
				writeErr(w, err)
			default:
				name := "Квитанция-" + period + "-" + p.Kind + "-" + p.Number + ".pdf"
				w.Header().Set("Content-Type", "application/pdf")
				w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
				_, _ = w.Write(pdf)
			}
		}
	}
	mux.HandleFunc("GET /api/v1/premises/{id}/receipt-periods", handler(false))
	mux.HandleFunc("GET /api/v1/premises/{id}/receipt", handler(true))
}
