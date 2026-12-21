package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"dom-backend/internal/model"
	"dom-backend/internal/receipts"
)

type paperStore interface {
	PaperProperties(context.Context, int64, bool) ([]model.PaperProperty, error)
	SetPaperReceipt(context.Context, int64, int64, bool) error
}

func registerPaper(private, admin *http.ServeMux, s paperStore, archive *receipts.Archive) {
	set := func(resident bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var person int64
			if resident {
				person = residentAccount(r).PersonID
				if person <= 0 {
					writeError(w, 403, "forbidden")
					return
				}
			} else if !currentUser(r).IsAdmin() {
				writeError(w, 403, "forbidden")
				return
			}
			id, ok := pathID(w, r)
			if !ok {
				return
			}
			var body struct {
				Enabled *bool `json:"enabled"`
			}
			if !decodeJSON(w, r, &body) {
				return
			}
			if body.Enabled == nil {
				writeError(w, 422, "Укажите необходимость печати")
				return
			}
			if err := s.SetPaperReceipt(r.Context(), person, id, *body.Enabled); err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, 200, body)
		}
	}
	private.HandleFunc("PUT /api/v1/resident/properties/{id}/paper-receipt", set(true))
	admin.HandleFunc("PUT /api/v1/premises/{id}/paper-receipt", set(false))
	const path = "GET /api/v1/buildings/{id}/paper-receipts"
	for _, suffix := range []string{"", "/pdf"} {
		admin.HandleFunc(path+suffix, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			if !currentUser(r).IsAdmin() {
				writeError(w, 403, "forbidden")
				return
			}
			id, ok := pathID(w, r)
			if !ok {
				return
			}
			items, err := s.PaperProperties(r.Context(), id, suffix != "")
			if err != nil {
				writeErr(w, err)
				return
			}
			if suffix == "" {
				months := map[string][]string{}
				seen := map[string]bool{}
				if archive != nil {
					for _, item := range items {
						if seen[item.Kind] {
							continue
						}
						seen[item.Kind] = true
						periods, e := archive.Months(item.Kind)
						if e != nil {
							writeErr(w, e)
							return
						}
						for _, period := range periods {
							months[period] = append(months[period], item.Kind)
						}
					}
				}
				periods := []string{}
				for month := range months {
					periods = append(periods, month)
				}
				sort.Sort(sort.Reverse(sort.StringSlice(periods)))
				writeJSON(w, 200, map[string]any{"items": items, "periods": periods, "available": months})
				return
			}
			period := r.URL.Query().Get("period")
			if archive == nil || !receipts.ValidPeriod(period) || len(items) == 0 {
				writeError(w, 422, "Проверьте месяц, доступность архива и список помещений")
				return
			}
			names := map[string]string{"apartment": "Квартира", "parking_space": "Машиноместо", "commercial": "Коммерческое помещение"}
			pairs := make([]receipts.Pair, 0, len(items))
			for _, item := range items {
				pair := receipts.Pair{Kind: item.Kind, Label: names[item.Kind] + " № " + item.Number, Accounts: [2]map[string]bool{{}, {}}}
				for i, numbers := range [][]string{item.Utilities, item.Capital} {
					if len(numbers) == 0 {
						writeError(w, 409, pair.Label+" — отсутствует лицевой счёт "+[2]string{"ЖКУ", "капремонта"}[i])
						return
					}
					for _, number := range numbers {
						pair.Accounts[i][number] = true
					}
				}
				pairs = append(pairs, pair)
			}
			data, err := archive.Batch(r.Context(), period, pairs)
			if err != nil {
				var page *receipts.PageError
				if errors.As(err, &page) {
					if errors.Is(err, receipts.ErrMissing) {
						writeError(w, 404, page.Label+" — квитанция не найдена")
						return
					}
					if errors.Is(err, receipts.ErrAmbiguous) {
						writeError(w, 409, page.Label+" — неоднозначное совпадение страниц")
						return
					}
				}
				writeErr(w, err)
				return
			}
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", "attachment; filename=receipts-"+period+".pdf")
			_, _ = w.Write(data)
		})
	}
}
