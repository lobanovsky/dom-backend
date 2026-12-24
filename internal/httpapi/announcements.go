package httpapi

import (
	"context"
	"dom-backend/internal/store"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type adStore interface {
	UnreadAds(context.Context, int64) (int, error)
	MarkAdsSeen(context.Context, int64, time.Time) error
	Ads(context.Context, store.AdQuery) ([]json.RawMessage, error)
	ChangeAd(context.Context, store.AdQuery, store.AdInput) (any, error)
}

func registerAds(private, admin *http.ServeMux, s adStore) {
	register := func(m *http.ServeMux, base string, isAdmin bool, pattern, action string) {
		method, suffix, _ := strings.Cut(pattern, " ")
		m.HandleFunc(method+" "+base+suffix, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			v := r.URL.Query()
			q := store.AdQuery{Action: action, Category: v.Get("category"), Kind: v.Get("kind"), Search: v.Get("q")}
			if isAdmin {
				u := currentUser(r)
				if !u.IsAdmin() {
					writeError(w, 403, "forbidden")
					return
				}
				q.Admin = u.ID
				q.Status = v.Get("status")
				q.Reports = v.Get("reports") == "1"
			} else {
				q.Person = residentAccount(r).PersonID
				q.Mine = v.Get("mine") == "1"
			}
			if suffix != "" {
				id, ok := pathID(w, r)
				if !ok {
					return
				}
				q.ID = id
			}
			if action == "list" {
				if q.ID > 0 {
					q.Mine = false
					q.Search = ""
					q.Kind = ""
					q.Category = ""
					q.Status = ""
					q.Reports = false
				} else if raw := v.Get("offset"); raw != "" {
					n, e := strconv.Atoi(raw)
					if e != nil || n < 0 {
						writeError(w, 400, "Некорректная страница")
						return
					}
					q.Offset = n
				}
				rows, e := s.Ads(r.Context(), q)
				if e != nil {
					writeErr(w, e)
					return
				}
				if q.ID > 0 {
					if len(rows) == 0 {
						writeError(w, 404, "Объявление недоступно")
						return
					}
					writeJSON(w, 200, rows[0])
					return
				}
				writeJSON(w, 200, rows)
				return
			}
			var in store.AdInput
			switch action {
			case "create", "edit", "hide", "report":
				if !decodeJSON(w, r, &in) {
					return
				}
			}
			result, e := s.ChangeAd(r.Context(), q, in)
			if e != nil {
				writeErr(w, e)
				return
			}
			writeJSON(w, 200, result)
		})
	}
	const path = "/api/v1/resident/announcements"
	private.HandleFunc("GET "+path+"/unread", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		count, err := s.UnreadAds(r.Context(), residentAccount(r).PersonID)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]int{"count": count})
	})
	private.HandleFunc("POST "+path+"/seen", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Through time.Time `json:"through"`
		}
		if !decodeJSON(w, r, &input) {
			return
		}
		if input.Through.IsZero() {
			writeError(w, 400, "Укажите дату публикации")
			return
		}
		if err := s.MarkAdsSeen(r.Context(), residentAccount(r).PersonID, input.Through); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	const manage = "/api/v1/resident-announcements"
	for _, p := range []string{"GET", "GET /{id}", "GET /{id}/contacts"} {
		a := "list"
		if strings.HasSuffix(p, "contacts") {
			a = "contacts"
		}
		register(private, path, false, p, a)
		register(admin, manage, true, p, a)
	}
	register(private, path, false, "POST", "create")
	register(private, path, false, "PUT /{id}", "edit")
	register(private, path, false, "DELETE /{id}", "delete")
	for _, a := range []string{"publish", "withdraw", "renew", "view", "report"} {
		register(private, path, false, "POST /{id}/"+a, a)
	}
	for _, a := range []string{"hide", "restore", "resolve"} {
		register(admin, manage, true, "POST /{id}/"+a, a)
	}
}
