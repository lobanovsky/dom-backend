package model

type AccrualLine struct {
	ServiceID  int64  `json:"service_id" db:"service_id"`
	Name       string `json:"name" db:"name"`
	Cents      int64  `json:"cents" db:"-"`
	Incomplete int    `json:"incomplete" db:"-"`
}

type AccrualReport struct {
	Preliminary bool          `json:"preliminary"`
	Lines       []AccrualLine `json:"lines"`
	Cents       int64         `json:"cents"`
	Incomplete  int           `json:"incomplete"`
}
