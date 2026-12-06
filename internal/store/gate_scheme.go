package store

import (
	"context"

	"dom-backend/internal/model"
)

func (s *Gate) SchemeBuildings(ctx context.Context) ([]model.GateSchemeBuilding, error) {
	return collect[model.GateSchemeBuilding](s.pool.Query(ctx, `SELECT b.id,b.address FROM buildings b JOIN organizations o ON o.id=b.organization_id
 WHERE b.deleted_at IS NULL AND o.deleted_at IS NULL ORDER BY b.address,b.id`))
}
func (s *Gate) SchemePremises(ctx context.Context, building int64, kind string) ([]model.GateSchemePremises, error) {
	return collect[model.GateSchemePremises](s.pool.Query(ctx, `SELECT p.id,p.kind,p.number,p.floor FROM premises p
 JOIN buildings b ON b.id=p.building_id JOIN organizations o ON o.id=b.organization_id
 WHERE p.deleted_at IS NULL AND b.deleted_at IS NULL AND o.deleted_at IS NULL AND b.id=$1
 AND p.kind IN ('apartment','parking_space','commercial') AND ($2='' OR p.kind=$2) ORDER BY p.id`, building, kind))
}
func (s *Gate) HasPassagePhone(ctx context.Context, phone string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM gate_requests WHERE phone=$1) OR EXISTS(SELECT 1 FROM gate_service_accesses WHERE phone=$1)`, phone).Scan(&exists)
	return exists, mapErr(err)
}

// SchemeOwnerNames раскрывает только имена действующих собственников объекта.
func (s *Gate) SchemeOwnerNames(ctx context.Context, premises int64) ([]string, error) {
	names := make([]string, 0)
	err := s.pool.QueryRow(ctx, `SELECT ARRAY(
		SELECT CASE WHEN pe.id IS NOT NULL THEN concat_ws(' ',pe.last_name,pe.first_name,pe.middle_name) ELSE le.name END
		FROM ownerships o
		JOIN premises p ON p.id=o.premises_id
		JOIN buildings b ON b.id=p.building_id
		JOIN organizations org ON org.id=b.organization_id
		LEFT JOIN persons pe ON pe.id=o.person_id AND pe.deleted_at IS NULL
		LEFT JOIN legal_entities le ON le.id=o.legal_entity_id AND le.deleted_at IS NULL
		WHERE p.id=$1 AND p.kind IN ('apartment','parking_space','commercial')
		AND p.deleted_at IS NULL AND b.deleted_at IS NULL AND org.deleted_at IS NULL AND o.deleted_at IS NULL
		AND (pe.id IS NOT NULL OR le.id IS NOT NULL)
		AND o.valid_from<=`+gateToday+` AND (o.valid_to IS NULL OR o.valid_to>=`+gateToday+`)
		ORDER BY o.valid_from,o.id
	)`, premises).Scan(&names)
	return names, mapErr(err)
}

// PassageNames ищет имена для страницы журнала, отдавая приоритет контактам физлиц.
func (s *Gate) PassageNames(ctx context.Context, phones []string) (map[string]string, error) {
	type passageName struct {
		Phone string `db:"phone"`
		Name  string `db:"name"`
	}
	rows, err := collect[passageName](s.pool.Query(ctx, `
 WITH candidates AS (
  SELECT phone, concat_ws(' ', last_name, first_name, middle_name) name, 1 priority
  FROM persons CROSS JOIN LATERAL unnest(phones) AS n(phone)
  WHERE deleted_at IS NULL AND phones && $1::text[] AND phone=ANY($1)
  UNION ALL
  SELECT phone, recipient_name, 2 FROM gate_requests WHERE phone=ANY($1) AND status IN ('approved','revoked')
  UNION ALL
  SELECT phone, name, 2 FROM gate_service_accesses WHERE phone=ANY($1)
 ),
 ranked AS (
  SELECT phone, btrim(name) name, min(priority) OVER (PARTITION BY phone) best, priority
  FROM candidates WHERE btrim(name)<>''
 )
 SELECT phone, string_agg(DISTINCT name, ' / ' ORDER BY name) name
 FROM ranked WHERE priority=best GROUP BY phone`, phones))
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		result[row.Phone] = row.Name
	}
	return result, nil
}
