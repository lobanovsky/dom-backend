package store

import (
	"context"

	"dom-backend/internal/model"
	"github.com/jackc/pgx/v5"
)

func resolveCatalogVehicle(ctx context.Context, tx pgx.Tx, plate, brand string, selected int64) (int64, error) {
	var id int64
	if selected != 0 {
		err := tx.QueryRow(ctx, `SELECT id FROM gate_vehicle_catalog WHERE id=$1 FOR UPDATE`, selected).Scan(&id)
		return id, mapErr(err)
	}
	err := tx.QueryRow(ctx, `INSERT INTO gate_vehicle_catalog(plate_number,brand) VALUES($1,$2)
 ON CONFLICT(plate_key) WHERE plate_key<>'' DO UPDATE SET plate_number=gate_vehicle_catalog.plate_number
 RETURNING id`, plate, brand).Scan(&id)
	return id, mapErr(err)
}

func linkCatalogPerson(ctx context.Context, tx pgx.Tx, person, catalog int64, plate, brand string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `WITH existing AS (
  SELECT id FROM gate_vehicles WHERE person_id=$1 AND catalog_id=$2 ORDER BY id LIMIT 1
 ), created AS (
  INSERT INTO gate_vehicles(person_id,catalog_id,plate_number,plate_key,brand)
  SELECT $1,$2,$3,gate_plate_key($3),$4 WHERE NOT EXISTS(SELECT 1 FROM existing) RETURNING id
 )
 SELECT id FROM existing UNION ALL SELECT id FROM created`, person, catalog, plate, brand).Scan(&id)
	return id, mapErr(err)
}

func (s *Gate) CatalogVehicles(ctx context.Context, query string, exact, review bool, limit, offset int) ([]model.GateCatalogVehicle, error) {
	return collect[model.GateCatalogVehicle](s.pool.Query(ctx, `SELECT id,plate_number,brand,brand_candidates,needs_review
 FROM gate_vehicle_catalog WHERE (NOT $3 OR needs_review)
 AND (CASE WHEN $2 THEN plate_key<>'' AND plate_key=gate_plate_key($1) ELSE strpos(plate_key,gate_plate_key($1))>0 OR $1='' END)
 ORDER BY needs_review DESC,plate_number,id LIMIT $4 OFFSET $5`, query, exact, review, limit, offset))
}

func (s *Gate) UpdateCatalogVehicle(ctx context.Context, id int64, in model.GateVehicleRecordInput) (model.GateCatalogVehicle, error) {
	return one[model.GateCatalogVehicle](s.pool.Query(ctx, `UPDATE gate_vehicle_catalog SET plate_number=$2,brand=$3,needs_review=false
 WHERE id=$1 AND (NOT needs_review OR btrim($3)<>'') RETURNING id,plate_number,brand,brand_candidates,needs_review`, id, in.PlateNumber, in.Brand))
}
