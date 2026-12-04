package store

import (
	"context"

	"dom-backend/internal/model"
	"github.com/jackc/pgx/v5"
)

const vehicleRecordSelect = `SELECT v.id,v.person_id,c.plate_number,c.brand,c.kind
 FROM gate_vehicles v JOIN gate_vehicle_catalog c ON c.id=v.catalog_id`

func (s *Gate) ListVehicles(ctx context.Context, person int64) ([]model.GateVehicleRecord, error) {
	return collect[model.GateVehicleRecord](s.pool.Query(ctx, vehicleRecordSelect+` WHERE v.person_id=$1
	 AND v.id=(SELECT min(x.id) FROM gate_vehicles x WHERE x.person_id=v.person_id AND x.catalog_id=v.catalog_id)
	 ORDER BY c.plate_number,v.id`, person))
}

func (s *Gate) SaveVehicle(ctx context.Context, person, id int64, in model.GateVehicleRecordInput) (model.GateVehicleRecord, error) {
	var zero model.GateVehicleRecord
	in.Normalize()
	if err := in.Validate(); err != nil {
		return zero, err
	}
	var property bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM premises p WHERE `+residentOwns+` AND p.kind IN('apartment','commercial','parking_space'))`, person).Scan(&property); err != nil {
		return zero, mapErr(err)
	}
	if !property {
		return zero, invalid("gate: property is not eligible")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return zero, mapErr(err)
	}
	defer rollback(ctx, tx)
	catalog, err := resolveCatalogVehicle(ctx, tx, in.PlateNumber, in.Brand, in.Kind, 0)
	if err != nil {
		return zero, err
	}
	if id != 0 {
		var previous int64
		if err = tx.QueryRow(ctx, `SELECT catalog_id FROM gate_vehicles WHERE id=$1 AND person_id=$2 FOR UPDATE`, id, person).Scan(&previous); err != nil {
			return zero, mapErr(err)
		}
		if previous != catalog {
			if err = deletePersonalVehicle(ctx, tx, id, person); err != nil {
				return zero, err
			}
		}
	}
	id, err = linkCatalogPerson(ctx, tx, person, catalog, in.PlateNumber, in.Brand)
	if err != nil {
		return zero, err
	}
	result, err := one[model.GateVehicleRecord](tx.Query(ctx, vehicleRecordSelect+` WHERE v.id=$1`, id))
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(ctx); err != nil {
		return zero, mapErr(err)
	}
	return result, nil
}

type vehicleDeleteDB interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func deletePersonalVehicle(ctx context.Context, db vehicleDeleteDB, id, person int64) error {
	var deleted int
	err := db.QueryRow(ctx, `WITH target AS (
		SELECT person_id,catalog_id FROM gate_vehicles WHERE id=$1 AND ($2::bigint=0 OR person_id=$2)
	), removed AS (
		DELETE FROM gate_vehicles v USING target t WHERE v.person_id=t.person_id AND v.catalog_id=t.catalog_id
		AND NOT EXISTS (SELECT 1 FROM gate_request_vehicles rv JOIN gate_vehicles x ON x.id=rv.vehicle_id
		 WHERE x.person_id=t.person_id AND x.catalog_id=t.catalog_id) RETURNING v.id
	) SELECT count(*) FROM removed`, id, person).Scan(&deleted)
	if err != nil {
		return mapErr(err)
	}
	if deleted == 0 {
		return &Error{ErrConflict, "gate: vehicle is linked to access or unavailable"}
	}
	return nil
}

func (s *Gate) DeleteVehicle(ctx context.Context, person, id int64) error {
	return deletePersonalVehicle(ctx, s.pool, id, person)
}

func linkGateVehicles(ctx context.Context, tx pgx.Tx, requestID, person int64, ids []int64, replace bool) error {
	if replace {
		if _, err := tx.Exec(ctx, `DELETE FROM gate_request_vehicles WHERE request_id=$1`, requestID); err != nil {
			return mapErr(err)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > 10 {
		return invalid("gate: at most 10 cars are allowed")
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return invalid("gate: vehicle IDs must be unique positive IDs")
		}
		seen[id] = true
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM gate_vehicles WHERE id=ANY($1::bigint[]) AND person_id=$2`, ids, person).Scan(&count); err != nil {
		return mapErr(err)
	}
	if count != len(ids) {
		return invalid("gate: car is not available")
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO gate_request_vehicles(request_id,vehicle_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, requestID, id); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

func (s *Gate) AdminVehicle(ctx context.Context, id int64, in model.GateVehicleRecordInput) (model.GateVehicleRecord, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return model.GateVehicleRecord{}, err
	}
	return one[model.GateVehicleRecord](s.pool.Query(ctx, `WITH updated AS (
	 UPDATE gate_vehicle_catalog c SET plate_number=$2,brand=$3,needs_review=false
	 FROM gate_vehicles v WHERE v.id=$1 AND c.id=v.catalog_id AND (NOT c.needs_review OR btrim($3)<>'') RETURNING v.id,v.person_id,c.plate_number,c.brand,c.kind
	) SELECT * FROM updated`, id, in.PlateNumber, in.Brand))
}

func (s *Gate) AdminDeleteVehicle(ctx context.Context, id int64) error {
	return deletePersonalVehicle(ctx, s.pool, id, 0)
}

func saveAndLinkAdminVehicles(ctx context.Context, tx pgx.Tx, requestIDs []int64, person int64, cars []model.GateVehicleInput) error {
	for _, car := range cars {
		catalog, err := resolveCatalogVehicle(ctx, tx, car.PlateNumber, car.Brand, car.Kind, car.CatalogID)
		if err != nil {
			return err
		}
		id, err := linkCatalogPerson(ctx, tx, person, catalog, car.PlateNumber, car.Brand)
		if err != nil {
			return err
		}
		for _, requestID := range requestIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO gate_request_vehicles(request_id,vehicle_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, requestID, id); err != nil {
				return mapErr(err)
			}
		}
	}
	return nil
}
