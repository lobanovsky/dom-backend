package store

import (
	"context"

	"dom-backend/internal/model"
)

type ResidentReceiptSource struct {
	ID                       int64
	Kind                     string
	Since                    model.Date
	Utilities, Capital, Seen []string
}

// Один запрос для всех помещений, в том числе при нескольких долях в одном объекте.
func (s *Residents) ReceiptSources(ctx context.Context, person int64) ([]ResidentReceiptSource, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.id,p.kind,min(o.valid_from),
 ARRAY(SELECT number FROM personal_accounts WHERE premises_id=p.id AND purpose='utilities' AND deleted_at IS NULL),
 ARRAY(SELECT number FROM personal_accounts WHERE premises_id=p.id AND purpose='capital_repair' AND deleted_at IS NULL),
 ARRAY(SELECT to_char(period,'YYYY-MM') FROM resident_receipt_reads WHERE premises_id=p.id AND person_id=$1)
 FROM premises p JOIN ownerships o ON o.premises_id=p.id
 WHERE `+residentOwns+` AND o.person_id=$1 AND o.deleted_at IS NULL
 AND (now() AT TIME ZONE 'Europe/Moscow')::date BETWEEN o.valid_from AND coalesce(o.valid_to,'infinity'::date)
 GROUP BY p.id ORDER BY p.id`, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []ResidentReceiptSource
	for rows.Next() {
		var item ResidentReceiptSource
		if err := rows.Scan(&item.ID, &item.Kind, &item.Since, &item.Utilities, &item.Capital, &item.Seen); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Residents) MarkReceiptSeen(ctx context.Context, person, premises int64, period string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO resident_receipt_reads(person_id,premises_id,period)
 SELECT $1,p.id,($3::text||'-01')::date FROM premises p WHERE p.id=$2 AND `+residentOwns+`
 ON CONFLICT DO NOTHING`, person, premises, period)
	return err
}
