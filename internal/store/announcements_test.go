package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"dom-backend/internal/model"
)

func TestAnnouncements(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	org, err := NewOrganizations(pool).Create(ctx, model.Organization{Kind: "tsn", Name: "board-test"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "organizations", org.ID)
	b, err := NewBuildings(pool).Create(ctx, model.Building{OrganizationID: org.ID, Kind: "apartment_building", Address: "board-test"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "buildings", b.ID)
	p, err := NewPremisesStore(pool).Create(ctx, model.Premises{BuildingID: b.ID, Kind: "apartment", Number: "39"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "premises", p.ID)
	person, err := NewPersons(pool).Create(ctx, model.Person{FirstName: "Тест", LastName: "Житель", Phones: []string{}, Emails: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "persons", person.ID)
	own, err := NewOwnerships(pool).Create(ctx, model.Ownership{PremisesID: p.ID, PersonID: &person.ID, ShareNum: 1, ShareDen: 1, ValidFrom: date(2020, 1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "ownerships", own.ID)
	admin, err := NewUsers(pool).Create(ctx, "board-test", "unused", model.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "users", admin.ID)
	p2, e := NewPremisesStore(pool).Create(ctx, model.Premises{BuildingID: b.ID, Kind: "apartment", Number: "40"})
	if e != nil {
		t.Fatal(e)
	}
	cleanup(t, pool, "premises", p2.ID)
	neighbor, e := NewPersons(pool).Create(ctx, model.Person{FirstName: "Тест", LastName: "Сосед", Phones: []string{}, Emails: []string{}})
	if e != nil {
		t.Fatal(e)
	}
	cleanup(t, pool, "persons", neighbor.ID)
	share, e := NewOwnerships(pool).Create(ctx, model.Ownership{PremisesID: p2.ID, PersonID: &neighbor.ID, ShareNum: 1, ShareDen: 1, ValidFrom: date(2020, 1, 1)})
	if e != nil {
		t.Fatal(e)
	}
	cleanup(t, pool, "ownerships", share.ID)
	input := AdInput{Building: b.ID, Announcement: Announcement{Category: "flat", Kind: "give", Title: "Тест", Description: "Описание", Name: "Имя"}, AdContacts: AdContacts{Phone: "1234567"}}
	q := AdQuery{Person: person.ID, Action: "create"}
	res, e := NewResidents(pool).ChangeAd(ctx, q, input)
	if e != nil {
		t.Fatal(e)
	}
	q.ID = res.(map[string]int64)["id"]
	cleanup(t, pool, "announcements", q.ID)
	cleanEvent := func(id int64) {
		t.Cleanup(func() {
			pool.Exec(ctx, `DELETE FROM max_notification_outbox WHERE entity_id=$1 AND event_type='resident_announcement'`, id)
		})
	}
	cleanEvent(q.ID)
	s := NewResidents(pool)
	rows, e := s.Ads(ctx, q)
	if e != nil || len(rows) != 1 || !strings.Contains(string(rows[0]), "1234567") {
		t.Fatal(e)
	}
	checkUnread := func(personID int64, want int) {
		t.Helper()
		n, err := s.UnreadAds(ctx, personID)
		if err != nil || n != want {
			t.Fatalf("Новых объявлений %d, ожидалось %d, ошибка %v", n, want, err)
		}
	}
	checkUnread(person.ID, 1)
	checkUnread(neighbor.ID, 1)
	checkUnread(-1, 0)
	var first struct {
		Published time.Time `json:"published_at"`
	}
	if err := json.Unmarshal(rows[0], &first); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAdsSeen(ctx, neighbor.ID, first.Published); err != nil {
		t.Fatal(err)
	}
	checkUnread(neighbor.ID, 0)
	checkUnread(person.ID, 1)
	outsider := AdQuery{Person: -1, ID: q.ID, Action: "contacts"}
	if _, e = s.ChangeAd(ctx, outsider, input); !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
	change := func(action string, staff bool) {
		t.Helper()
		a := q
		a.Action = action
		if staff {
			a.Person = 0
			a.Admin = admin.ID
		}
		if _, err := s.ChangeAd(ctx, a, input); err != nil {
			t.Fatal(action, err)
		}
	}
	change("edit", false)
	change("withdraw", false)
	checkUnread(person.ID, 0)
	change("publish", false)
	checkUnread(neighbor.ID, 1)
	change("renew", false)
	input.Reason = "Спам"
	other := AdQuery{Person: neighbor.ID, ID: q.ID}
	for _, act := range []string{"view", "view", "contacts", "report"} {
		other.Action = act
		if _, e = s.ChangeAd(ctx, other, input); e != nil {
			t.Fatal(act, e)
		}
	}
	if _, e = s.ChangeAd(ctx, other, input); e == nil {
		t.Fatal("Повторная жалоба")
	}
	other.Action = "edit"
	if _, e = s.ChangeAd(ctx, other, input); e == nil {
		t.Fatal("Чужое объявление")
	}
	rows, e = s.Ads(ctx, AdQuery{Admin: admin.ID, Reports: true, ID: q.ID})
	if e != nil || len(rows) != 1 || !strings.Contains(string(rows[0]), `"views": 1`) {
		t.Fatal("Просмотры", e)
	}
	change("resolve", true)
	change("hide", true)
	q.Action = "publish"
	if _, e = s.ChangeAd(ctx, q, input); e == nil {
		t.Fatal("Обход блокировки")
	}
	change("restore", true)
	if _, e = pool.Exec(ctx, `UPDATE announcements SET expires_at=now() WHERE id=$1`, q.ID); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Ads(ctx, other)
	if e != nil || len(rows) != 0 {
		t.Fatal("Срок истёк", e)
	}
	change("publish", false)
	if _, e = pool.Exec(ctx, `UPDATE ownerships SET valid_to='2021-01-01' WHERE id=$1`, share.ID); e != nil {
		t.Fatal(e)
	}
	other.Action = "contacts"
	if _, e = s.ChangeAd(ctx, other, input); !errors.Is(e, ErrNotFound) {
		t.Fatal("Утрата права", e)
	}
	for i := 0; i < 9; i++ {
		another, err := s.ChangeAd(ctx, AdQuery{Action: "create", Person: person.ID}, input)
		if err != nil {
			t.Fatal(err)
		}
		cleanEvent(another.(map[string]int64)["id"])
		cleanup(t, pool, "announcements", another.(map[string]int64)["id"])
	}
	if _, err := s.ChangeAd(ctx, AdQuery{Action: "create", Person: person.ID}, input); !errors.Is(err, ErrInvalid) {
		t.Fatal("Лимит публикаций", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM max_notification_outbox WHERE entity_id=$1 AND event_type='resident_announcement' AND payload->>'title'=$2 AND NOT (payload ? 'phone')`, q.ID, input.Title).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	change("delete", false)
}
