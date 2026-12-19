package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dom-backend/internal/calc"
	"dom-backend/internal/model"
)

// CalculationStore считает стоимость услуг лицевого счёта за месяц (ничего не записывает).
type CalculationStore interface {
	AccountCalculation(ctx context.Context, accountID int64, period model.Date) (calc.Result, error)
}

type calculationHandlers struct{ s CalculationStore }

func (h calculationHandlers) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/accounts/{id}/calculation", h.account)
	if s, ok := h.s.(BillingStore); ok {
		registerBilling(mux, s)
	}
	if store, ok := h.s.(accrualReportStore); ok {
		mux.HandleFunc("GET /api/v1/buildings/{id}/accrual-report", accrualReport(store))
	}
}

// account: GET /api/v1/accounts/{id}/calculation?period=YYYY-MM — расчёт за месяц; период обязателен.
func (h calculationHandlers) account(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v := strings.TrimSpace(r.URL.Query().Get("period"))
	if v == "" {
		writeError(w, http.StatusUnprocessableEntity, "period: is required")
		return
	}
	if len(v) == 7 { // YYYY-MM из поля выбора месяца
		v += "-01"
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "period: month must be YYYY-MM")
		return
	}
	res, err := h.s.AccountCalculation(r.Context(), id, model.Date{Time: t})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type accrualReportStore interface {
	AccrualReport(context.Context, int64, model.Date, model.Date, []int64) (model.AccrualReport, error)
}

func accrualReport(store accrualReportStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		from, fromErr := time.Parse(time.DateOnly, q.Get("date_from"))
		to, toErr := time.Parse(time.DateOnly, q.Get("date_to"))
		if fromErr != nil || toErr != nil || to.Before(from) || (to.Year()-from.Year())*12+int(to.Month()-from.Month()) >= 120 {
			writeError(w, 422, "Укажите корректный период до 120 месяцев")
			return
		}
		var ids []int64
		seen := map[int64]bool{}
		for _, part := range strings.Split(q.Get("service_ids"), ",") {
			serviceID, err := strconv.ParseInt(part, 10, 64)
			if err != nil || serviceID <= 0 {
				writeError(w, 422, "Выберите услуги для расчёта")
				return
			}
			if !seen[serviceID] {
				ids = append(ids, serviceID)
				seen[serviceID] = true
			}
		}
		result, err := store.AccrualReport(r.Context(), id, model.Date{Time: from}, model.Date{Time: to}, ids)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, result)
	}
}
