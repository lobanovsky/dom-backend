package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"dom-backend/internal/model"
)

type gatePassageNames interface {
	PassageNames(context.Context, []string) (map[string]string, error)
}

type gatePassageLogEntry struct {
	DateTime string `json:"dateTime"`
	DeviceID string `json:"deviceId"`
	Label    string `json:"label"`
	Phone    string `json:"phone"`
	Name     string `json:"name"`
}

type gatePassageDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Direction string `json:"direction"`
}

type gatePassageLogResult struct {
	Items   []gatePassageLogEntry `json:"items"`
	Devices []gatePassageDevice   `json:"devices"`
	HasMore bool                  `json:"hasMore"`
}

var passageDeviceIDs = regexp.MustCompile(`^[0-9]{1,20}(,[0-9]{1,20}){0,19}$`)

func gatePassageLog(baseURL, token string, names gatePassageNames) http.HandlerFunc {
	fetch := eldesHistory(baseURL, token, http.MethodGet, 5*time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		role := currentUser(r).Role
		if role != model.RoleAdmin && role != model.RoleGuard {
			writeError(w, 403, "forbidden")
			return
		}
		input := r.URL.Query()
		date, device := input.Get("date"), input.Get("device")
		if _, err := time.Parse("2006-01-02", date); err != nil {
			writeError(w, 400, "Укажите дату в формате ГГГГ-ММ-ДД")
			return
		}
		limit, limitErr := strconv.Atoi(input.Get("limit"))
		offset, offsetErr := strconv.Atoi(input.Get("offset"))
		if limitErr != nil || limit < 1 || limit > 100 || offsetErr != nil || offset < 0 || offset > 100_000 {
			writeError(w, 400, "Некорректные параметры страницы")
			return
		}
		query := url.Values{"date": {date}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
		if device != "" {
			if !passageDeviceIDs.MatchString(device) {
				writeError(w, 400, "Некорректный список устройств")
				return
			}
			query.Set("device", device)
		}
		var result gatePassageLogResult
		if !fetch(w, r, "passages", query, &result) {
			return
		}
		if result.Items == nil || result.Devices == nil || len(result.Items) > limit {
			writeError(w, 502, "Журнал ELDES недоступен")
			return
		}
		phones := make([]string, 0, len(result.Items))
		seen := make(map[string]bool)
		for _, item := range result.Items {
			phone := model.NormalizePhone(item.Phone)
			if eldesPhonePattern.MatchString(phone) && !seen[phone] {
				phones = append(phones, phone)
				seen[phone] = true
			}
		}
		if len(phones) > 0 {
			byPhone, err := names.PassageNames(r.Context(), phones)
			if err != nil {
				writeErr(w, err)
				return
			}
			for i := range result.Items {
				result.Items[i].Name = byPhone[model.NormalizePhone(result.Items[i].Phone)]
			}
		}
		writeJSON(w, 200, result)
	}
}

func syncGatePassageLog(baseURL, token string) http.HandlerFunc {
	fetch := eldesHistory(baseURL, token, http.MethodPost, 55*time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		role := currentUser(r).Role
		if role != model.RoleAdmin && role != model.RoleGuard {
			writeError(w, 403, "forbidden")
			return
		}
		var input struct {
			Date   string `json:"date"`
			Device string `json:"device"`
		}
		if !decodeJSON(w, r, &input) {
			return
		}
		if _, err := time.Parse("2006-01-02", input.Date); err != nil {
			writeError(w, 400, "Укажите дату в формате ГГГГ-ММ-ДД")
			return
		}
		query := url.Values{"date": {input.Date}}
		if input.Device != "" {
			if !passageDeviceIDs.MatchString(input.Device) {
				writeError(w, 400, "Некорректный список устройств")
				return
			}
			query.Set("device", input.Device)
		}
		var result struct {
			FailedDevices []string `json:"failedDevices"`
		}
		if !fetch(w, r, "passages/sync", query, &result) {
			return
		}
		if result.FailedDevices == nil {
			writeError(w, 502, "Не удалось синхронизировать журнал ELDES")
			return
		}
		writeJSON(w, 200, result)
	}
}
