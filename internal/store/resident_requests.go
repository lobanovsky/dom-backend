package store

import (
	"context"
	"encoding/json"

	"dom-backend/internal/model"
)

func (s *Residents) CreateRequest(ctx context.Context, person int64, in model.ResidentRequestInput) (int64, error) {
	ids := in.PremisesIDs
	if len(ids) == 0 && in.PremisesID > 0 {
		ids = []int64{in.PremisesID}
	}
	var id int64
	err := s.pool.QueryRow(ctx, `WITH owned AS (
		SELECT p.id FROM premises p WHERE p.id=ANY($2::bigint[]) AND `+residentOwns+`
	), created AS (
		INSERT INTO resident_requests
			(person_id,premises_id,description,phone,channel,handle,available_from,available_to,urgent)
		SELECT $1,($2::bigint[])[1],$3,$4,$5,$6,NULLIF($7,'')::time,NULLIF($8,'')::time,$9
		WHERE cardinality($2)>0 AND (SELECT count(*) FROM owned)=cardinality($2)
		RETURNING id
	), additional AS (
		INSERT INTO resident_request_additional_premises(request_id,premises_id)
		SELECT created.id,owned.id FROM created CROSS JOIN owned WHERE owned.id<>($2::bigint[])[1]
	), notification AS (
		INSERT INTO max_notification_outbox(event_type,entity_id,payload)
		SELECT 'resident_request',created.id,jsonb_build_object(
			'request_id',created.id,
			'resident_name',concat_ws(' ',person.last_name,person.first_name,person.middle_name),
			'premises',(
				SELECT jsonb_agg(concat_ws(' ',COALESCE(kind.name,room.kind),'№',room.number,'·',building.address) ORDER BY room.id)
				FROM premises room JOIN buildings building ON building.id=room.building_id
				LEFT JOIN premises_kinds kind ON kind.code=room.kind
				WHERE room.id=ANY($2::bigint[])
			),
			'description',$3,
			'urgent',$9
		)
		FROM created JOIN persons person ON person.id=$1
		ON CONFLICT(event_type,entity_id) DO NOTHING
	)
	SELECT id FROM created`,
		person, ids, in.Description, in.Phone, in.Channel, in.Handle, in.AvailableFrom, in.AvailableTo, in.Urgent).Scan(&id)
	return id, mapErr(err)
}

func (s *Residents) RequestList(ctx context.Context, f model.ResidentRequestFilter) ([]json.RawMessage, error) {
	const query = `SELECT (to_jsonb(r)-'person_id') || jsonb_build_object(
		'address',b.address,'premises_number',p.number,'premises_kind',COALESCE(k.name,p.kind),
		'properties',places.items,
		'author',CASE WHEN $1::bigint=0 THEN concat_ws(' ',pe.last_name,pe.first_name,pe.middle_name) END,
		'history',CASE WHEN $1=0 AND $2::bigint<>0 THEN (
			SELECT COALESCE(jsonb_agg(jsonb_build_object('previous_status',e.previous_status,'status',e.status,
				'comment',e.comment,'created_at',e.created_at,'admin',u.username) ORDER BY e.id),'[]'::jsonb)
			FROM resident_request_events e JOIN users u ON u.id=e.user_id WHERE e.request_id=r.id
		) END)
		FROM resident_requests r JOIN premises p ON p.id=r.premises_id JOIN buildings b ON b.id=p.building_id
		JOIN persons pe ON pe.id=r.person_id LEFT JOIN premises_kinds k ON k.code=p.kind
		CROSS JOIN LATERAL (
			SELECT jsonb_agg(jsonb_build_object('address',building.address,'premises_number',room.number,
				'premises_kind',COALESCE(kind.name,room.kind)) ORDER BY (room.id=r.premises_id) DESC,room.id) AS items,
				bool_or(room.building_id=$3::bigint) AS matches_building,
				bool_or(strpos(lower(room.number),lower($6))>0) AS matches_number
			FROM premises room JOIN buildings building ON building.id=room.building_id
			LEFT JOIN premises_kinds kind ON kind.code=room.kind
			WHERE room.id=r.premises_id OR room.id IN (
				SELECT premises_id FROM resident_request_additional_premises WHERE request_id=r.id
			)
		) places
		WHERE ($1=0 OR r.person_id=$1) AND ($2=0 OR r.id=$2)
		AND ($3::bigint=0 OR places.matches_building)
		AND ($4='' OR ($4='open' AND r.status IN ('new','in_progress')) OR r.status=$4)
		AND ($5='' OR r.urgent::text=$5)
		AND ($6='' OR places.matches_number OR strpos(lower(concat_ws(' ',r.id,p.number,pe.last_name,pe.first_name,pe.middle_name)),lower($6))>0)
		ORDER BY CASE WHEN $1=0 THEN r.urgent END DESC,r.id DESC LIMIT $7 OFFSET $8`
	rows, err := s.pool.Query(ctx, query, f.PersonID, f.ID, f.BuildingID, f.Status, f.Urgent, f.Query, f.Limit, f.Offset)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	items := make([]json.RawMessage, 0)
	for rows.Next() {
		var item json.RawMessage
		if err := rows.Scan(&item); err != nil {
			return nil, mapErr(err)
		}
		items = append(items, item)
	}
	return items, mapErr(rows.Err())
}

func (s *Residents) ChangeRequestStatus(ctx context.Context, id, user int64, previous, next, comment string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `WITH changed AS (
		UPDATE resident_requests SET status=$4,rejection_comment=$5,updated_at=now()
		WHERE id=$1 AND status=$3 RETURNING id
	) INSERT INTO resident_request_events(request_id,user_id,previous_status,status,comment)
	SELECT id,$2,$3,$4,$5 FROM changed`, id, user, previous, next, comment)
	return tag.RowsAffected() != 0, mapErr(err)
}

func (s *Residents) DeleteRequest(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer rollback(ctx, tx)
	tag, err := tx.Exec(ctx, `DELETE FROM resident_requests WHERE id=$1 AND status='rejected'`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM resident_requests WHERE id=$1`, id).Scan(&status); err != nil {
			return mapErr(err)
		}
		return &Error{ErrConflict, "resident request must be rejected before deletion"}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM max_notification_outbox
		WHERE event_type='resident_request' AND entity_id=$1 AND sent_at IS NULL`, id); err != nil {
		return mapErr(err)
	}
	return mapErr(tx.Commit(ctx))
}

func (s *Residents) OpenRequestCount(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM resident_requests WHERE status IN ('new','in_progress')`).Scan(&count)
	return count, mapErr(err)
}
