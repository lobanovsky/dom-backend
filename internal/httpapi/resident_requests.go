package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"dom-backend/internal/model"
)

type ResidentRequestStore interface {
	CreateRequest(context.Context, int64, model.ResidentRequestInput) (int64, error)
	RequestList(context.Context, model.ResidentRequestFilter) ([]json.RawMessage, error)
	ChangeRequestStatus(context.Context, int64, int64, string, string, string) (bool, error)
	DeleteRequest(context.Context, int64) error
}

var residentRequestPhone = regexp.MustCompile(`^[0-9]{7,15}$`)
var requestStatuses = map[string]bool{"new": true, "in_progress": true, "done": true, "rejected": true}

func registerResidentRequests(private, admin *http.ServeMux, s ResidentRequestStore) {
	const residentPath = "/api/v1/resident/requests"
	const adminPath = "/api/v1/resident-requests"
	list := func(resident, detail bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			pageSize := 50
			f := model.ResidentRequestFilter{Limit: 1}
			if resident {
				f.PersonID = residentAccount(r).PersonID
			}
			if detail {
				id, ok := pathID(w, r)
				if !ok {
					return
				}
				f.ID = id
			} else {
				q := r.URL.Query()
				if v := q.Get("offset"); v != "" {
					n, err := strconv.Atoi(v)
					if err != nil || n < 0 {
						writeError(w, 400, "Некорректная страница")
						return
					}
					f.Offset = n
				}
				if !resident {
					switch q.Get("limit") {
					case "", "50":
					case "10":
						pageSize = 10
					case "20":
						pageSize = 20
					case "100":
						pageSize = 100
					default:
						writeError(w, 400, "Некорректный размер страницы")
						return
					}
					f.Status = q.Get("status")
					f.Urgent = q.Get("urgent")
					f.Query = strings.TrimSpace(q.Get("q"))
					if v := q.Get("building_id"); v != "" {
						id, err := strconv.ParseInt(v, 10, 64)
						if err != nil || id < 1 {
							writeError(w, 400, "Некорректный дом")
							return
						}
						f.BuildingID = id
					}
					if (f.Status != "" && f.Status != "open" && !requestStatuses[f.Status]) ||
						(f.Urgent != "" && f.Urgent != "true" && f.Urgent != "false") || utf8.RuneCountInString(f.Query) > 120 {
						writeError(w, 400, "Некорректные фильтры")
						return
					}
				}
			}
			if !detail {
				f.Limit = pageSize + 1
			}
			items, err := s.RequestList(r.Context(), f)
			if err != nil {
				writeErr(w, err)
				return
			}
			if detail {
				if len(items) == 0 {
					writeError(w, 404, "Заявка не найдена")
					return
				}
				writeJSON(w, 200, items[0])
				return
			}
			more := len(items) > pageSize
			if more {
				items = items[:pageSize]
			}
			writeJSON(w, 200, map[string]any{"items": items, "has_more": more})
		}
	}
	private.HandleFunc("GET "+residentPath, list(true, false))
	private.HandleFunc("GET "+residentPath+"/{id}", list(true, true))
	admin.HandleFunc("GET "+adminPath, list(false, false))
	if counter, ok := s.(interface {
		OpenRequestCount(context.Context) (int, error)
	}); ok {
		admin.HandleFunc("GET "+adminPath+"/open-count", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			count, err := counter.OpenRequestCount(r.Context())
			if err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]int{"count": count})
		})
	}
	admin.HandleFunc("GET "+adminPath+"/{id}", list(false, true))
	admin.HandleFunc("DELETE "+adminPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := s.DeleteRequest(r.Context(), id); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	private.HandleFunc("POST "+residentPath, func(w http.ResponseWriter, r *http.Request) {
		var in model.ResidentRequestInput
		if !decodeJSON(w, r, &in) {
			return
		}
		in.Description = strings.TrimSpace(in.Description)
		in.Handle = strings.TrimSpace(in.Handle)
		in.Phone = model.NormalizePhone(in.Phone)
		if in.Channel == "" {
			in.Channel = "phone"
		}
		switch in.Channel {
		case "phone", "any":
			in.Handle = ""
		case "whatsapp", "telegram", "max":
		default:
			writeError(w, 422, "Выберите способ связи")
			return
		}
		if len(in.PremisesIDs) == 0 && in.PremisesID > 0 {
			in.PremisesIDs = []int64{in.PremisesID}
		}
		seen := make(map[int64]bool)
		for _, id := range in.PremisesIDs {
			if id < 1 || seen[id] {
				writeError(w, 422, "Выберите разные помещения из списка")
				return
			}
			seen[id] = true
		}
		if len(in.PremisesIDs) == 0 || in.Description == "" || utf8.RuneCountInString(in.Description) > 4000 {
			writeError(w, 422, "Выберите помещение и укажите описание до 4000 символов")
			return
		}
		if !residentRequestPhone.MatchString(in.Phone) || utf8.RuneCountInString(in.Handle) > 120 {
			writeError(w, 422, "Проверьте телефон и имя пользователя в мессенджере")
			return
		}
		if in.AvailableFrom != "" || in.AvailableTo != "" {
			from, e1 := time.Parse("15:04", in.AvailableFrom)
			to, e2 := time.Parse("15:04", in.AvailableTo)
			if e1 != nil || e2 != nil || !from.Before(to) {
				writeError(w, 422, "Укажите начало и конец интервала в пределах одного дня")
				return
			}
		}
		id, err := s.CreateRequest(r.Context(), residentAccount(r).PersonID, in)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 201, map[string]int64{"id": id})
	})
	admin.HandleFunc("POST "+adminPath+"/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var in struct {
			Previous string `json:"previous_status"`
			Status   string `json:"status"`
			Comment  string `json:"comment"`
		}
		if !decodeJSON(w, r, &in) {
			return
		}
		in.Comment = strings.TrimSpace(in.Comment)
		if !((in.Previous == "new" && (in.Status == "in_progress" || in.Status == "rejected")) ||
			(in.Previous == "in_progress" && (in.Status == "done" || in.Status == "rejected"))) ||
			utf8.RuneCountInString(in.Comment) > 2000 || (in.Status != "rejected" && in.Comment != "") {
			writeError(w, 422, "Недопустимый переход статуса или комментарий")
			return
		}
		changed, err := s.ChangeRequestStatus(r.Context(), id, currentUser(r).ID, in.Previous, in.Status, in.Comment)
		if err != nil {
			writeErr(w, err)
			return
		}
		if !changed {
			writeError(w, 409, "Статус заявки уже изменился")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
