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
