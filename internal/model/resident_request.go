package model

type ResidentRequestInput struct {
	PremisesIDs   []int64 `json:"premises_ids"`
	PremisesID    int64   `json:"premises_id"`
	Description   string  `json:"description"`
	Phone         string  `json:"phone"`
	Channel       string  `json:"channel"`
	Handle        string  `json:"handle"`
	AvailableFrom string  `json:"available_from"`
	AvailableTo   string  `json:"available_to"`
	Urgent        bool    `json:"urgent"`
}

type ResidentRequestFilter struct {
	PersonID, ID, BuildingID int64
	Status, Query, Urgent    string
	Limit, Offset            int
}
