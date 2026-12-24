package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"dom-backend/internal/model"
	"dom-backend/internal/receipts"
	"dom-backend/internal/store"
)

type receiptHistoryStore interface {
	ReceiptSources(context.Context, int64) ([]store.ResidentReceiptSource, error)
	MarkReceiptSeen(context.Context, int64, int64, string) error
}

type receiptHistory struct {
	ID      int64    `json:"premises_id"`
	Periods []string `json:"periods"`
	Unread  bool     `json:"unread"`
}

func receiptAllowed(period string, since model.Date, now time.Time) bool {
	start, err := time.Parse("2006-01", period)
	if err != nil || since.IsZero() || since.After(start) {
		return false
	}
	local := now.In(time.FixedZone("MSK", 3*3600))
	month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.UTC)
	return !start.After(month) && start.After(month.AddDate(-1, 0, 0))
}

func (h residentReceiptHandlers) history(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	s, ok := h.residents.(receiptHistoryStore)
	if !ok {
		writeError(w, 503, "Архив квитанций недоступен")
		return
	}
	ctx := r.Context()
	sources, err := s.ReceiptSources(ctx, residentAccount(r).PersonID)
	if err != nil {
		writeErr(w, err)
		return
	}
	now := time.Now()
	items := []receiptHistory{}
	months := map[string][]string{}
	for _, p := range sources {
		if !receipts.Supported(p.Kind) || len(p.Utilities) == 0 || len(p.Capital) == 0 {
			continue
		}
		if _, ok := months[p.Kind]; !ok {
			months[p.Kind], err = h.archive.Months(p.Kind)
			if err != nil {
				writeErr(w, err)
				return
			}
		}
		accounts := [2]map[string]bool{{}, {}}
		for i, numbers := range [][]string{p.Utilities, p.Capital} {
			for _, n := range numbers {
				accounts[i][n] = true
			}
		}
		item := receiptHistory{ID: p.ID}
		for _, period := range months[p.Kind] {
			if !receiptAllowed(period, p.Since, now) {
				continue
			}
			available, err := h.archive.Available(ctx, p.Kind, period, accounts)
			if err != nil {
				writeErr(w, err)
				return
			}
			if available {
				item.Periods = append(item.Periods, period)
			}
		}
		if len(item.Periods) > 0 {
			item.Unread = !slices.Contains(p.Seen, item.Periods[0])
			items = append(items, item)
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (h residentReceiptHandlers) mark(r *http.Request, id int64, period string) {
	if s, ok := h.residents.(receiptHistoryStore); ok {
		if err := s.MarkReceiptSeen(r.Context(), residentAccount(r).PersonID, id, period); err != nil {
			slog.Warn("Не удалось отметить просмотр квитанции", "error", err)
		}
	}
}
