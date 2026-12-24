package store

import (
	"context"
	"testing"

	"dom-backend/internal/model"
)

func TestResidentReceiptSources(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	org, err := NewOrganizations(pool).Create(ctx, model.Organization{Kind: "tsn", Name: "receipt-test"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "organizations", org.ID)
	b, err := NewBuildings(pool).Create(ctx, model.Building{OrganizationID: org.ID, Kind: "apartment_building", Address: "receipt-test"})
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
	s := NewResidents(pool)
	for i := 0; i < 2; i++ {
		if err := s.MarkReceiptSeen(ctx, person.ID, p.ID, "2026-10"); err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.ReceiptSources(ctx, person.ID)
	if err != nil || len(items) != 1 || len(items[0].Seen) != 1 || items[0].Seen[0] != "2026-10" || items[0].ID != p.ID || items[0].Since.Year() != 2020 {
		t.Fatal(err, items)
	}
	other, err := s.ReceiptSources(ctx, -1)
	if err != nil || len(other) > 0 {
		t.Fatal(err)
	}
}
