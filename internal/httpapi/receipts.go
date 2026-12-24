package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"dom-backend/internal/model"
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
				writeError(w, 404, "Квитанции доступны для квартир, офисов и машиномест")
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
			serveReceipt(w, r, archive, accounts, p, period, "attachment")
		}
	}
	mux.HandleFunc("GET /api/v1/premises/{id}/receipt-periods", handler(false))
	mux.HandleFunc("GET /api/v1/premises/{id}/receipt", handler(true))
}

func serveReceipt(w http.ResponseWriter, r *http.Request, archive *receipts.Archive, accounts PremisesAccountsStore, p model.Premises, period, disposition string) bool {
	items, err := accounts.ListByPremises(r.Context(), p.ID, false)
	if err != nil {
		writeErr(w, err)
		return false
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
		return false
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
		w.Header().Set("Content-Disposition", disposition+"; filename*=UTF-8''"+url.PathEscape(name))
		n, err := w.Write(pdf)
		return err == nil && n == len(pdf)
	}
	return false
}

type residentReceiptHandlers struct {
	archive   *receipts.Archive
	accounts  PremisesAccountsStore
	residents ResidentStore
}

func (h residentReceiptHandlers) document(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	properties, err := h.residents.Properties(r.Context(), residentAccount(r).PersonID)
	if err != nil {
		writeErr(w, err)
		return
	}
	for _, p := range properties {
		if p.ID != id || !receipts.Supported(p.Kind) {
			continue
		}
		months, err := h.archive.Months(p.Kind)
		if err != nil {
			writeErr(w, err)
			return
		}
		if len(months) == 0 {
			break
		}
		period := r.URL.Query().Get("period")
		if period == "" {
			period = months[0]
		}
		if !slices.Contains(months, period) || !receiptAllowed(period, p.OwnedSince, time.Now()) {
			continue
		}
		disposition := "inline"
		if r.URL.Query().Get("download") == "1" {
			disposition = "attachment"
		}
		if serveReceipt(w, r, h.archive, h.accounts, p.Premises, period, disposition) && r.Method == http.MethodPost {
			h.mark(r, id, period)
		}
		return
	}
	writeError(w, 404, "Квитанция недоступна")
}
