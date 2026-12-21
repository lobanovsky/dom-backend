package store

import (
	"context"
	"dom-backend/internal/model"
)

// Порядок в списке и в PDF совпадает. Лицевые счета читаем одним снимком с отметками.
func (s *Residents) PaperProperties(ctx context.Context, building int64, selected bool) ([]model.PaperProperty, error) {
	return collect[model.PaperProperty](s.pool.Query(ctx, `SELECT p.id,p.kind,p.number,p.paper_receipt,
 ARRAY(SELECT a.number FROM personal_accounts a WHERE a.premises_id=p.id AND a.deleted_at IS NULL AND a.purpose='utilities') AS utilities,
 ARRAY(SELECT a.number FROM personal_accounts a WHERE a.premises_id=p.id AND a.deleted_at IS NULL AND a.purpose='capital_repair') AS capital
 FROM premises p JOIN buildings b ON b.id=p.building_id
 WHERE p.building_id=$1 AND p.deleted_at IS NULL AND b.deleted_at IS NULL
 AND p.kind IN ('apartment','parking_space','commercial') AND (NOT $2 OR p.paper_receipt)
 ORDER BY CASE p.kind WHEN 'apartment' THEN 1 WHEN 'parking_space' THEN 2 ELSE 3 END,
 substring(p.number from '[0-9]+')::numeric NULLS LAST,p.number,p.id`, building, selected))
}

func (s *Residents) SetPaperReceipt(ctx context.Context, person, id int64, enabled bool) error {
	// Нулевой person используется только административным обработчиком.
	tag, err := s.pool.Exec(ctx, `UPDATE premises p SET paper_receipt=$3,updated_at=now()
 WHERE p.id=$2 AND p.deleted_at IS NULL AND p.kind IN ('apartment','parking_space','commercial')
 AND EXISTS(SELECT FROM buildings b WHERE b.id=p.building_id AND b.deleted_at IS NULL)
 AND ($1::bigint=0 OR `+residentOwns+`)`, person, id, enabled)
	return checkDeleted(tag, err)
}
