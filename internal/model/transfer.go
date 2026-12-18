package model

import "time"

type TransferInput struct {
	PaymentID int64     `json:"payment_id"`
	SourceID  int64     `json:"source_id"`
	TargetID  int64     `json:"target_id"`
	UpdatedAt time.Time `json:"updated_at"`
	Amount    float64   `json:"amount"`
	Reason    string    `json:"reason"`
	Comment   string    `json:"comment"`
}
