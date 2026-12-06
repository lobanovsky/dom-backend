package model

import (
	"strings"
	"time"
	"unicode"
)

// GateServiceAccess — служебный доступ, не привязанный к помещению.
type GateServiceAccess struct {
	ID           int64             `json:"id" db:"id"`
	Category     string            `json:"category" db:"category"`
	Name         string            `json:"name" db:"name"`
	Phone        string            `json:"phone" db:"phone"`
	VehiclePlate string            `json:"vehicle_plate" db:"vehicle_plate"`
	VehicleBrand string            `json:"vehicle_brand" db:"vehicle_brand"`
	ValidUntil   *Date             `json:"valid_until" db:"valid_until"`
	Comment      string            `json:"comment" db:"comment"`
	CreatedAt    time.Time         `json:"created_at" db:"created_at"`
	Zones        []GateServiceZone `json:"zones" db:"-"`
}
type GateServiceZone struct {
	Zone      string `json:"zone" db:"zone"`
	Status    string `json:"status" db:"status"`
	SyncError string `json:"sync_error" db:"sync_error"`
}

// GatePhoneLookupEntry describes one active or pending access basis for a phone.
type GatePhoneLookupEntry struct {
	Zone           string `json:"zone" db:"zone"`
	Source         string `json:"source" db:"source"`
	Name           string `json:"name" db:"name"`
	Location       string `json:"location" db:"location"`
	PremisesID     int64  `json:"premises_id" db:"premises_id"`
	BuildingID     int64  `json:"building_id" db:"building_id"`
	PremisesKind   string `json:"premises_kind" db:"premises_kind"`
	PremisesNumber string `json:"premises_number" db:"premises_number"`
	Status         string `json:"status" db:"status"`
	OnDevice       bool   `json:"on_device" db:"on_device"`
	SyncError      string `json:"sync_error" db:"sync_error"`
}

type GateServiceAccessInput struct {
	VehicleKind  string   `json:"vehicle_kind,omitempty"`
	CatalogID    int64    `json:"catalog_id,omitempty"`
	Category     string   `json:"category"`
	Name         string   `json:"name"`
	Phone        string   `json:"phone"`
	VehiclePlate string   `json:"vehicle_plate"`
	VehicleBrand string   `json:"vehicle_brand"`
	ValidUntil   *Date    `json:"valid_until"`
	Comment      string   `json:"comment"`
	Zones        []string `json:"zones"`
}

func (v *GateServiceAccessInput) Normalize() {
	v.Name = strings.TrimSpace(v.Name)
	v.Phone = NormalizePhone(v.Phone)
	v.VehiclePlate = strings.ToLower(strings.TrimSpace(v.VehiclePlate))
	v.VehicleBrand = strings.TrimSpace(v.VehicleBrand)
	v.Comment = strings.TrimSpace(v.Comment)
}
func ValidGateServiceAccessName(name string) bool {
	return name != "" && len([]rune(name)) <= 120 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (v GateServiceAccessInput) Validate() error {
	if v.Category != "staff" && v.Category != "contractor" && v.Category != "special_vehicle" {
		return invalid("category", "is invalid")
	}
	if !ValidGateServiceAccessName(v.Name) || len(v.Comment) > 1000 || strings.IndexFunc(v.Comment+v.VehicleBrand+v.VehiclePlate, unicode.IsControl) >= 0 {
		return invalid("name", "or comment is invalid")
	}
	if len(v.Phone) < 10 || len(v.Phone) > 15 {
		return invalid("phone", "is invalid")
	}
	for _, r := range v.Phone {
		if r < '0' || r > '9' {
			return invalid("phone", "must contain digits only")
		}
	}
	if len(v.VehiclePlate) > 24 || len(v.VehicleBrand) > 80 {
		return invalid("vehicle", "is invalid")
	}
	if len(v.Zones) == 0 || len(v.Zones) > 2 {
		return invalid("zones", "select courtyard, parking or both")
	}
	seen := map[string]bool{}
	for _, z := range v.Zones {
		if (z != "courtyard" && z != "parking") || seen[z] {
			return invalid("zone", "is invalid")
		}
		seen[z] = true
	}
	return nil
}

// GateVehicleInput — автомобиль в новой заявке.
type GateVehicleInput struct {
	Kind        string `json:"kind,omitempty"`
	CatalogID   int64  `json:"catalog_id,omitempty"`
	PlateNumber string `json:"plate_number"`
	Brand       string `json:"brand"`
}

// GateVehicle сохраняет также снятые с использования автомобили.
type GateVehicle struct {
	Kind        string `json:"kind,omitempty"`
	NeedsReview bool   `json:"needs_review,omitempty"`
	CatalogID   int64  `json:"catalog_id,omitempty"`
	ID          int64  `json:"id,omitempty"`
	PlateNumber string `json:"plate_number"`
	Brand       string `json:"brand"`
}

// GateVehicleRecord — автомобиль в общем реестре собственника.
type GateVehicleRecord struct {
	Kind        string `json:"kind" db:"kind"`
	ID          int64  `json:"id" db:"id"`
	PersonID    int64  `json:"-" db:"person_id"`
	PlateNumber string `json:"plate_number" db:"plate_number"`
	Brand       string `json:"brand" db:"brand"`
}

type GateVehicleRecordInput struct {
	Kind        string `json:"kind,omitempty"`
	PlateNumber string `json:"plate_number"`
	Brand       string `json:"brand"`
}

func (v *GateVehicleRecordInput) Normalize() {
	v.PlateNumber = strings.ToLower(strings.TrimSpace(v.PlateNumber))
	v.Brand = strings.TrimSpace(v.Brand)
}

func (v GateVehicleRecordInput) Validate() error {
	if v.PlateNumber == "" {
		return invalid("plate_number", "is required")
	}
	if len([]rune(v.PlateNumber)) > 24 || len([]rune(v.Brand)) > 80 || strings.IndexFunc(v.PlateNumber+v.Brand, unicode.IsControl) >= 0 {
		return invalid("vehicle", "invalid car number or brand")
	}
	return nil
}

// GateInput — неизменяемые после отправки сведения получателя доступа.
type GateInput struct {
	Vehicles          []GateVehicleInput `json:"vehicles"`
	VehicleIDs        []int64            `json:"vehicle_ids"`
	PremisesID        int64              `json:"premises_id"`
	Zone              string             `json:"zone"`
	Phone             string             `json:"phone"`
	RecipientName     string             `json:"recipient_name"`
	Relation          string             `json:"relation"`
	VehiclePlate      string             `json:"vehicle_plate"`
	VehicleBrand      string             `json:"vehicle_brand"`
	NoPersonalVehicle bool               `json:"no_personal_vehicle"`
	OccasionalVehicle bool               `json:"occasional_vehicle"`
	ValidUntil        *Date              `json:"valid_until"`
	Comment           string             `json:"comment"`
}

// GateEditInput — редактируемые сведения заявки; телефон и объект доступа неизменны.
type GateEditInput struct {
	Vehicles          []GateVehicleInput `json:"vehicles"`
	VehicleIDs        []int64            `json:"vehicle_ids"`
	RecipientName     string             `json:"recipient_name"`
	Relation          string             `json:"relation"`
	NoPersonalVehicle bool               `json:"no_personal_vehicle"`
}

func (v *GateEditInput) Normalize() {
	v.RecipientName = strings.TrimSpace(v.RecipientName)
	v.Vehicles = append([]GateVehicleInput{}, v.Vehicles...)
	for i := range v.Vehicles {
		v.Vehicles[i].PlateNumber = strings.ToLower(strings.TrimSpace(v.Vehicles[i].PlateNumber))
		v.Vehicles[i].Brand = strings.TrimSpace(v.Vehicles[i].Brand)
	}
}

func (v GateEditInput) Validate() error {
	if err := oneOf("relation", v.Relation, []string{"owner", "relative", "tenant", "guest"}); err != nil {
		return err
	}
	if v.RecipientName == "" {
		return invalid("recipient_name", "is required")
	}
	if len([]rune(v.RecipientName)) > 120 || strings.IndexFunc(v.RecipientName, unicode.IsControl) >= 0 {
		return invalid("recipient_name", "gate text is too long or contains control characters")
	}
	if len(v.Vehicles) > 10 {
		return invalid("vehicles", "at most 10 cars are allowed")
	}
	if v.NoPersonalVehicle && len(v.Vehicles) > 0 {
		return invalid("vehicle", "car must be empty without a personal vehicle")
	}
	if v.VehicleIDs != nil && len(v.Vehicles) > 0 {
		return invalid("vehicle_ids", "use either vehicle IDs or vehicle data")
	}
	if err := validateGateVehicleIDs(v.VehicleIDs, v.NoPersonalVehicle); err != nil {
		return err
	}
	seenCars := map[string]bool{}
	for _, car := range v.Vehicles {
		if car.PlateNumber == "" && car.Brand == "" {
			return invalid("vehicles", "car number or brand is required")
		}
		if len([]rune(car.PlateNumber)) > 24 || len([]rune(car.Brand)) > 80 || strings.IndexFunc(car.PlateNumber+car.Brand, unicode.IsControl) >= 0 {
			return invalid("vehicles", "invalid car number or brand")
		}
		key := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '-' {
				return -1
			}
			return unicode.ToUpper(r)
		}, car.PlateNumber)
		if key != "" && seenCars[key] {
			return invalid("vehicles", "duplicate car number")
		}
		if key != "" {
			seenCars[key] = true
		}
	}
	return nil
}

func (v GateEditInput) StoredVehicles() []GateVehicle {
	out := make([]GateVehicle, 0, len(v.Vehicles))
	for _, car := range v.Vehicles {
		out = append(out, GateVehicle{PlateNumber: car.PlateNumber, Brand: car.Brand})
	}
	return out
}

func (v *GateInput) Normalize() {
	v.Phone = NormalizePhone(v.Phone)
	v.RecipientName = strings.TrimSpace(v.RecipientName)
	v.VehiclePlate = strings.ToLower(strings.TrimSpace(v.VehiclePlate))
	v.VehicleBrand = strings.TrimSpace(v.VehicleBrand)
	v.Comment = strings.TrimSpace(v.Comment)
	if v.Vehicles == nil && (v.VehiclePlate != "" || v.VehicleBrand != "") {
		v.Vehicles = []GateVehicleInput{{PlateNumber: v.VehiclePlate, Brand: v.VehicleBrand}}
	}
	v.Vehicles = append([]GateVehicleInput{}, v.Vehicles...)
	for i := range v.Vehicles {
		v.Vehicles[i].PlateNumber = strings.ToLower(strings.TrimSpace(v.Vehicles[i].PlateNumber))
		v.Vehicles[i].Brand = strings.TrimSpace(v.Vehicles[i].Brand)
	}
	if len(v.Vehicles) > 0 {
		v.VehiclePlate = v.Vehicles[0].PlateNumber
		v.VehicleBrand = v.Vehicles[0].Brand
	} else {
		v.VehiclePlate = ""
		v.VehicleBrand = ""
	}
}
func (v GateInput) StoredVehicles() []GateVehicle {
	out := make([]GateVehicle, 0, len(v.Vehicles))
	for _, car := range v.Vehicles {
		out = append(out, GateVehicle{PlateNumber: car.PlateNumber, Brand: car.Brand})
	}
	return out
}
func (v GateInput) Validate() error {
	if v.VehicleIDs != nil && len(v.Vehicles) > 0 {
		return invalid("vehicle_ids", "use either vehicle IDs or vehicle data")
	}
	if len(v.Vehicles) > 10 {
		return invalid("vehicles", "at most 10 cars are allowed")
	}
	seenCars := map[string]bool{}
	for _, car := range v.Vehicles {
		if car.PlateNumber == "" && car.Brand == "" {
			return invalid("vehicles", "car number or brand is required")
		}
		if len([]rune(car.PlateNumber)) > 24 || len([]rune(car.Brand)) > 80 || strings.IndexFunc(car.PlateNumber+car.Brand, unicode.IsControl) >= 0 {
			return invalid("vehicles", "invalid car number or brand")
		}
		key := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '-' {
				return -1
			}
			return unicode.ToUpper(r)
		}, car.PlateNumber)
		if key != "" && seenCars[key] {
			return invalid("vehicles", "duplicate car number")
		}
		if key != "" {
			seenCars[key] = true
		}
	}
	if err := validateGateVehicleIDs(v.VehicleIDs, v.NoPersonalVehicle); err != nil {
		return err
	}
	if v.NoPersonalVehicle && (len(v.Vehicles) > 0 || v.VehiclePlate != "" || v.VehicleBrand != "") {
		return invalid("vehicle", "car must be empty without a personal vehicle")
	}
	if v.PremisesID <= 0 {
		return invalid("premises_id", "must be positive")
	}
	if err := oneOf("zone", v.Zone, []string{"courtyard", "parking"}); err != nil {
		return err
	}
	if len(v.Phone) < 11 || len(v.Phone) > 15 || strings.Trim(v.Phone, "0123456789") != "" || v.Phone[0] == '0' {
		return invalid("phone", "gate phone must contain 11 to 15 digits")
	}
	if err := oneOf("relation", v.Relation, []string{"owner", "relative", "tenant", "guest", "service"}); err != nil {
		return err
	}
	for _, f := range []struct {
		name, value string
		max         int
	}{{"recipient_name", v.RecipientName, 120}, {"vehicle_plate", v.VehiclePlate, 24}, {"vehicle_brand", v.VehicleBrand, 80}, {"comment", v.Comment, 500}} {
		if len([]rune(f.value)) > f.max || strings.IndexFunc(f.value, func(r rune) bool { return unicode.IsControl(r) && !(f.name == "comment" && (r == '\n' || r == '\t')) }) >= 0 {
			return invalid(f.name, "gate text is too long or contains control characters")
		}
	}
	if v.RecipientName == "" {
		return invalid("recipient_name", "is required")
	}
	return nil
}

func validateGateVehicleIDs(ids []int64, noVehicle bool) error {
	if len(ids) > 10 {
		return invalid("vehicle_ids", "at most 10 cars are allowed")
	}
	if noVehicle && len(ids) > 0 {
		return invalid("vehicle_ids", "car must be empty without a personal vehicle")
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return invalid("vehicle_ids", "must be unique positive IDs")
		}
		seen[id] = true
	}
	return nil
}

type GateRequest struct {
	Vehicles          []GateVehicle `json:"vehicles" db:"vehicles"`
	GroupID           int64         `json:"group_id" db:"group_id"`
	NoPersonalVehicle bool          `json:"no_personal_vehicle" db:"no_personal_vehicle"`
	ID                int64         `json:"id" db:"id"`
	PersonID          int64         `json:"person_id" db:"person_id"`
	PremisesID        int64         `json:"premises_id" db:"premises_id"`
	BuildingID        int64         `json:"building_id" db:"building_id"`
	ApplicantName     string        `json:"applicant_name" db:"applicant_name"`
	Address           string        `json:"address" db:"address"`
	PremisesNumber    string        `json:"premises_number" db:"premises_number"`
	PremisesKind      string        `json:"premises_kind" db:"premises_kind"`
	ELDESLabel        string        `json:"eldes_label,omitempty" db:"eldes_label"`
	Zone              string        `json:"zone" db:"zone"`
	Phone             string        `json:"phone" db:"phone"`
	RecipientName     string        `json:"recipient_name" db:"recipient_name"`
	Relation          string        `json:"relation" db:"relation"`
	OccasionalVehicle bool          `json:"occasional_vehicle" db:"occasional_vehicle"`
	ValidUntil        *Date         `json:"valid_until" db:"valid_until"`
	Comment           string        `json:"comment" db:"comment"`
	Status            string        `json:"status" db:"status"`
	EffectiveStatus   string        `json:"effective_status" db:"effective_status"`
	Eligible          bool          `json:"eligible" db:"eligible"`
	Active            bool          `json:"active" db:"active"`
	ReviewNote        string        `json:"review_note" db:"review_note"`
	CreatedAt         time.Time     `json:"created_at" db:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at" db:"updated_at"`
}
type GateProperty struct {
	ID         int64  `json:"id" db:"id"`
	BuildingID int64  `json:"building_id" db:"building_id"`
	Number     string `json:"number" db:"number"`
	Kind       string `json:"kind" db:"kind"`
	Address    string `json:"address" db:"address"`
	Zone       string `json:"zone" db:"zone"`
}
type GateEvent struct {
	ID        int64     `json:"id" db:"id"`
	Action    string    `json:"action" db:"action"`
	ActorRole string    `json:"actor_role" db:"actor_role"`
	Note      string    `json:"note" db:"note"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}
type GateFilter struct {
	Status, DisplayStatus, Zone, Q, Recipient, Phone, Vehicle, Premises string
	PremisesID                                                          int64
	IncludeRejected                                                     bool
}

// GateBatchInput — одна заявка на несколько собственных объектов. Зоны определяет сервер.
type GateBatchInput struct {
	Vehicles          []GateVehicleInput `json:"vehicles"`
	VehicleIDs        []int64            `json:"vehicle_ids"`
	PremisesIDs       []int64            `json:"premises_ids"`
	Phone             string             `json:"phone"`
	RecipientName     string             `json:"recipient_name"`
	Relation          string             `json:"relation"`
	VehiclePlate      string             `json:"vehicle_plate"`
	VehicleBrand      string             `json:"vehicle_brand"`
	NoPersonalVehicle bool               `json:"no_personal_vehicle"`
	Comment           string             `json:"comment"`
}

func (v GateBatchInput) Contact() GateInput {
	return GateInput{Vehicles: v.Vehicles, VehicleIDs: v.VehicleIDs, Phone: v.Phone, RecipientName: v.RecipientName, Relation: v.Relation, VehiclePlate: v.VehiclePlate, VehicleBrand: v.VehicleBrand, NoPersonalVehicle: v.NoPersonalVehicle, Comment: v.Comment}
}
func (v GateBatchInput) Validate() error {
	if len(v.PremisesIDs) == 0 || len(v.PremisesIDs) > 50 {
		return invalid("premises_ids", "select 1 to 50 properties")
	}
	seen := map[int64]bool{}
	for _, id := range v.PremisesIDs {
		if id <= 0 || seen[id] {
			return invalid("premises_ids", "must be unique positive IDs")
		}
		seen[id] = true
	}
	if v.Relation == "service" {
		return invalid("relation", "select owner, tenant, relative or guest")
	}
	contact := v.Contact()
	contact.PremisesID = v.PremisesIDs[0]
	contact.Zone = "courtyard"
	contact.Normalize()
	return contact.Validate()
}

type GateVehicleLookupEntry struct {
	GatePhoneLookupEntry
	PlateNumber string `json:"plate_number" db:"plate_number"`
	Brand       string `json:"brand" db:"brand"`
}

type GateCatalogVehicle struct {
	Kind            string   `json:"kind" db:"kind"`
	ID              int64    `json:"id" db:"id"`
	PlateNumber     string   `json:"plate_number" db:"plate_number"`
	Brand           string   `json:"brand" db:"brand"`
	BrandCandidates []string `json:"brand_candidates" db:"brand_candidates"`
	NeedsReview     bool     `json:"needs_review" db:"needs_review"`
}

// GatePassageContact — имя и объекты, сопоставленные с телефоном из журнала ELDES.
type GatePassageContact struct {
	Name      string `db:"name"`
	Courtyard string `db:"courtyard"`
	Parking   string `db:"parking"`
}
