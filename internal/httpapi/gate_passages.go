package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"dom-backend/internal/model"
)

type gatePassage struct {
	DateTime string `json:"dateTime"`
	Device   string `json:"device"`
}

type gatePassageOverview struct {
	Recent []gatePassage `json:"recent"`
	First  *gatePassage  `json:"first"`
	Total  int64         `json:"total"`
}

type gatePassagePhones interface {
	HasPassagePhone(context.Context, string) (bool, error)
}

func gatePassages(baseURL, token string, phones gatePassagePhones) http.HandlerFunc {
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint, err := url.Parse(baseURL)
	configured := err == nil && endpoint.Host != "" && (endpoint.Scheme == "http" || endpoint.Scheme == "https") && len(token) >= 32
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		role := currentUser(r).Role
		if role != model.RoleAdmin && role != model.RoleGuard {
			writeError(w, 403, "forbidden")
			return
		}
		phone := model.NormalizePhone(r.URL.Query().Get("phone"))
		if !eldesPhonePattern.MatchString(phone) {
			writeError(w, 400, "Укажите полный номер телефона")
			return
		}
		if role == model.RoleGuard {
			if phones == nil {
				writeError(w, 403, "forbidden")
				return
			}
			known, err := phones.HasPassagePhone(r.Context(), phone)
			if err != nil {
				writeErr(w, err)
				return
			}
			if !known {
				writeError(w, 404, "Номер не найден в доступах Dom")
				return
			}
		}
		if !configured {
			writeError(w, 503, "Журнал ELDES не настроен")
			return
		}
		u := endpoint.JoinPath("/api/integration/event-log/overview")
		u.RawQuery = url.Values{"phone": {phone}}.Encode()
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
		if err != nil {
			writeError(w, 502, "Журнал ELDES недоступен")
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(req)
		if err != nil {
			writeError(w, 502, "Журнал ELDES недоступен")
			return
		}
		defer response.Body.Close()
		var result gatePassageOverview
		if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 65536)).Decode(&result) != nil || result.Recent == nil {
			writeError(w, 502, "Журнал ELDES недоступен")
			return
		}
		writeJSON(w, 200, result)
	}
}
