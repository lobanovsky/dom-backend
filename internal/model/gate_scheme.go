package model

type GateSchemeBuilding struct {
	ID      int64  `json:"id" db:"id"`
	Address string `json:"address" db:"address"`
}

type GateSchemePremises struct {
	ID     int64  `json:"id" db:"id"`
	Kind   string `json:"kind" db:"kind"`
	Number string `json:"number" db:"number"`
	Floor  *int   `json:"floor" db:"floor"`
}
