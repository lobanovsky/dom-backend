package store

import (
	"context"
	"errors"
	"testing"

	"dom-backend/internal/model"
)

func TestMailing(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	org, err := NewOrganizations(pool).Create(ctx, model.Organization{Kind: "tsn", Name: "mailing-test"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "organizations", org.ID)
	b, err := NewBuildings(pool).Create(ctx, model.Building{OrganizationID: org.ID, Kind: "apartment_building", Address: "mailing-test"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "buildings", b.ID)
	p, err := NewPremisesStore(pool).Create(ctx, model.Premises{BuildingID: b.ID, Kind: "apartment", Number: "39"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "premises", p.ID)
	person, err := NewPersons(pool).Create(ctx, model.Person{FirstName: "Тест", LastName: "Житель", Phones: []string{}, Emails: []string{"test@example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "persons", person.ID)
	own, err := NewOwnerships(pool).Create(ctx, model.Ownership{PremisesID: p.ID, PersonID: &person.ID, ShareNum: 1, ShareDen: 1, ValidFrom: date(2020, 1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "ownerships", own.ID)
	for i := 0; i < 2; i++ {
		unit, err := NewPremisesStore(pool).Create(ctx, model.Premises{BuildingID: b.ID, Kind: "commercial", Number: []string{"41", "42"}[i]})
		if err != nil {
			t.Fatal(err)
		}
		cleanup(t, pool, "premises", unit.ID)
		owner := person
		if i == 1 {
			owner, err = NewPersons(pool).Create(ctx, model.Person{FirstName: "Тест", LastName: "Житель", Phones: []string{}, Emails: []string{}})
			if err != nil {
				t.Fatal(err)
			}
			cleanup(t, pool, "persons", owner.ID)
		}
		link, err := NewOwnerships(pool).Create(ctx, model.Ownership{PremisesID: unit.ID, PersonID: &owner.ID, ShareNum: 1, ShareDen: 1, ValidFrom: date(2020, 1, 1)})
		if err != nil {
			t.Fatal(err)
		}
		cleanup(t, pool, "ownerships", link.ID)
	}
	admin, err := NewUsers(pool).Create(ctx, "mailing-test", "unused", model.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "users", admin.ID)
	s := NewResidents(pool)
	m := Mailing{Building: b.ID, Kinds: []string{"parking_space"}, Subject: "Тема", Body: "Текст", Request: "11111111-1111-4111-8111-111111111111"}
	r, e := s.Mailing(ctx, admin.ID, m, false)
	if e != nil || r.Count != 0 {
		t.Fatal(r, e)
	}
	m.Kinds = []string{"apartment", "parking_space"}
	r, e = s.Mailing(ctx, admin.ID, m, false)
	if e != nil || r.Count != 1 {
		t.Fatal(r, e)
	}
	m.Kinds = append(m.Kinds, "commercial")
	r, e = s.Mailing(ctx, admin.ID, m, false)
	if e != nil || r.Count != 1 || r.Missing != 1 || r.Duplicates != 1 {
		t.Fatal(r, e)
	}
	m.Preview = r.Preview
	m.Body = "Другое"
	if _, e = s.Mailing(ctx, admin.ID, m, true); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	m.Body = "Текст"
	r, e = s.Mailing(ctx, admin.ID, m, true)
	if e != nil {
		t.Fatal(e)
	}
	cleanup(t, pool, "resident_mailings", r.ID)
	if _, e = s.Mailing(ctx, admin.ID, m, true); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	called := 0
	for i := 0; i < 2; i++ {
		e = s.FlushMailing(ctx, func(_ context.Context, to, subject, body string) error {
			called++
			if to != "test@example.org" || subject != m.Subject || body != m.Body {
				t.Fatal("Неверное письмо")
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	if called != 1 {
		t.Fatal(called)
	}
	detail, err := s.MailingDetails(ctx, r.ID)
	if err != nil || detail.Body != m.Body || len(detail.Recipients) != 1 || detail.Recipients[0] != "test@example.org" {
		t.Fatalf("Неверные данные рассылки: %v", err)
	}
	if _, err = s.MailingDetails(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, e = s.Mailings(ctx); e != nil {
		t.Fatal(e)
	}
}
