package httpapi

import (
	"math"
	"net/http"
	"sort"

	"dom-backend/internal/model"
)

type outgoingReportCategory struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	Count  int     `json:"count"`
}

func outgoingReport(outgoing crudStore[model.OutgoingPayment, model.OutgoingPaymentFilter], categories crudStore[model.PaymentCategory, model.PaymentCategoryFilter]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filter, _, ok := outgoingPaymentFilter(w, r)
		if !ok {
			return
		}
		filter.Deleted = false
		payments, err := outgoing.List(r.Context(), filter, 20001, 0)
		if err != nil {
			writeErr(w, err)
			return
		}
		if len(payments) > 20000 {
			writeError(w, 422, "Слишком много платежей для отчёта. Уточните фильтры.")
			return
		}
		refs, err := categories.List(r.Context(), model.PaymentCategoryFilter{}, 1000, 0)
		if err != nil {
			writeErr(w, err)
			return
		}
		categoryNames := make(map[int64]string, len(refs))
		for _, category := range refs {
			categoryNames[category.ID] = category.Name
		}
		grouped := map[string]*outgoingReportCategory{}
		for _, payment := range payments {
			name := "Без категории"
			if payment.CategoryID != nil && categoryNames[*payment.CategoryID] != "" {
				name = categoryNames[*payment.CategoryID]
			}
			if grouped[name] == nil {
				grouped[name] = &outgoingReportCategory{Name: name}
			}
			grouped[name].Amount += payment.Amount
			grouped[name].Count++
		}
		rows := make([]outgoingReportCategory, 0, len(grouped))
		for _, row := range grouped {
			row.Amount = math.Round(row.Amount*100) / 100
			rows = append(rows, *row)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].Amount > rows[j].Amount })
		var total float64
		for _, row := range rows {
			total += row.Amount
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": rows, "total": math.Round(total*100) / 100, "payments": len(payments)})
	}
}
