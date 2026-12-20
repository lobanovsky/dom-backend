package model

import (
	"strings"
	"unicode/utf8"
)

var BuildingKinds = []string{"apartment_building", "parking", "common_premises", "other"}

// PremisesArea — сумма известных площадей и число помещений без указанной площади.
type PremisesArea struct {
	Area    float64 `json:"area"`
	Missing int     `json:"missing"`
}

// Building — дом, паркинг или помещения общего пользования.
type Building struct {
	PremisesAreas map[string]PremisesArea `json:"premises_areas,omitempty" db:"-"`
	Meta
	OrganizationID  int64    `json:"organization_id" db:"organization_id"`
	Kind            string   `json:"kind" db:"kind"`
	Name            *string  `json:"name" db:"name"` // короткое название, уникально среди действующих домов без учёта регистра
	Address         string   `json:"address" db:"address"`
	CadastralNumber *string  `json:"cadastral_number" db:"cadastral_number"`
	Floors          *int     `json:"floors" db:"floors"`
	Entrances       *int     `json:"entrances" db:"entrances"`
	TotalArea       *float64 `json:"total_area" db:"total_area"`
	YearBuilt       *int     `json:"year_built" db:"year_built"`
}

func (b Building) Validate() error {
	var year error
	if b.YearBuilt != nil && (*b.YearBuilt < 1700 || *b.YearBuilt > 2200) {
		year = invalid("year_built", "must be between 1700 and 2200")
	}
	var name error
	if b.Name != nil && (strings.TrimSpace(*b.Name) == "" || utf8.RuneCountInString(*b.Name) > 100) {
		name = invalid("name", "must be 1 to 100 characters")
	}
	return firstErr(
		name,
		positiveInt("organization_id", intPtr(b.OrganizationID)),
		oneOf("kind", b.Kind, BuildingKinds),
		required("address", b.Address),
		positiveInt("floors", b.Floors),
		positiveInt("entrances", b.Entrances),
		positive("total_area", b.TotalArea),
		year,
	)
}

func intPtr(v int64) *int { i := int(v); return &i }
