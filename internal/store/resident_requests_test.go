package store

import (
	"context"
	"errors"
	"testing"

	"dom-backend/internal/model"
)

func TestResidentRequestLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	org, err := NewOrganizations(pool).Create(ctx, model.Organization{Kind: "tsn", Name: "resident-request-test"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "organizations", org.ID)
	b, err := NewBuildings(pool).Create(ctx, model.Building{OrganizationID: org.ID, Kind: "apartment_building", Address: "resident-request-test"})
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
	admin, err := NewUsers(pool).Create(ctx, "resident-request-test", "unused", model.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "users", admin.ID)
	s := NewResidents(pool)
	in := model.ResidentRequestInput{PremisesID: p.ID, Description: "Протечка", Phone: "79990000001", Channel: "telegram", Handle: "test", AvailableFrom: "09:00", AvailableTo: "10:00", Urgent: true}
	if _, err = s.CreateRequest(ctx, person.ID+100000, in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("чужое помещение: %v", err)
	}
	id, err := s.CreateRequest(ctx, person.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, pool, "resident_requests", id)
	items, err := s.RequestList(ctx, model.ResidentRequestFilter{ID: id, PersonID: person.ID + 100000, Limit: 50})
	if err != nil || len(items) != 0 {
		t.Fatalf("чужая заявка: %s, %v", items, err)
	}
	items, err = s.RequestList(ctx, model.ResidentRequestFilter{BuildingID: b.ID, Status: "open", Urgent: "true", Query: "Житель Тест", Limit: 50})
	if err != nil || len(items) != 1 {
		t.Fatalf("очередь: %s, %v", items, err)
	}
	for _, step := range []struct {
		previous, next, comment string
		changed                 bool
	}{
		{"new", "in_progress", "", true},
		{"new", "rejected", "", false},
		{"in_progress", "rejected", "Уже устранено", true},
	} {
		changed, err := s.ChangeRequestStatus(ctx, id, admin.ID, step.previous, step.next, step.comment)
		if err != nil || changed != step.changed {
			t.Fatalf("смена статуса: %v, %v", changed, err)
		}
	}
	items, err = s.RequestList(ctx, model.ResidentRequestFilter{ID: id, Limit: 1})
	if err != nil || len(items) != 1 {
		t.Fatalf("карточка: %s, %v", items, err)
	}
}
