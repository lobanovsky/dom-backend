package store

import (
	"context"
	"encoding/json"

	"dom-backend/internal/model"

	"github.com/jackc/pgx/v5"
)

func (s *IncomingPayments) Transfers(ctx context.Context, id *int64, limit, offset int) ([]json.RawMessage, error) {
	rows, err := s.pool.Query(ctx, `SELECT to_jsonb(t)||jsonb_build_object('author',u.username,'cancelled_user',c.username,'payment_date',p.payment_date,'external_id',p.external_id,'export_file_name',e.file_name,'adjustment_id',a.id,'uploaded_at',a.uploaded_at)
 FROM payment_transfers t JOIN users u ON u.id=t.author_id LEFT JOIN users c ON c.id=t.cancelled_by
 JOIN incoming_payments p ON p.id=t.payment_id LEFT JOIN adjustment_registries a ON a.transfer_id=t.id LEFT JOIN payment_exports e ON e.id=p.export_id WHERE ($1::bigint IS NULL OR t.payment_id=$1)
 ORDER BY t.id DESC LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

// Блокировка платежа сериализует перенос с редактированием и отменой.
func (s *IncomingPayments) Transfer(ctx context.Context, in model.TransferInput, user int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(ctx, tx)
	if err := checkPaymentPurpose(ctx, tx, in.PaymentID, in.TargetID); err != nil {
		return err
	}
	var id int64
	err = tx.QueryRow(ctx, `WITH locked AS (
 SELECT p.* FROM incoming_payments p WHERE p.id=$1 AND p.updated_at=$2 AND p.deleted_at IS NULL
 AND p.personal_account_id=$3 AND p.transfer_id IS NULL
 AND p.amount >= $5::numeric FOR UPDATE
 )
 INSERT INTO payment_transfers(payment_id,source_id,target_id,source_number,target_number,original_amount,amount,original_assignment,reason,comment,author_id)
 SELECT p.id,a.id,b.id,a.number,b.number,p.amount,$5,p.assigned_by,$6,$7,$8
 FROM locked p JOIN personal_accounts a ON a.id=p.personal_account_id
 JOIN personal_accounts b ON b.id=$4 AND b.id<>a.id AND b.status='active' AND b.deleted_at IS NULL
 JOIN premises src ON src.id=a.premises_id
 JOIN buildings sb ON sb.id=src.building_id
 JOIN premises dst ON dst.id=b.premises_id AND dst.deleted_at IS NULL
 JOIN buildings db ON db.id=dst.building_id AND db.deleted_at IS NULL AND db.organization_id=sb.organization_id
 WHERE a.purpose=b.purpose
 RETURNING id`, in.PaymentID, in.UpdatedAt, in.SourceID, in.TargetID, in.Amount, in.Reason, in.Comment, user).Scan(&id)
	if err == pgx.ErrNoRows {
		return invalid("transfer unavailable")
	}
	if err != nil {
		return mapErr(err)
	}
	_, err = tx.Exec(ctx, `UPDATE incoming_payments p SET transfer_id=t.id,updated_at=now(),
 personal_account_id=CASE WHEN t.amount=t.original_amount THEN t.target_id ELSE t.source_id END,
 assigned_by='manual' FROM payment_transfers t WHERE t.id=$1 AND p.id=t.payment_id`, id)
	if err != nil {
		return mapErr(err)
	}
	return tx.Commit(ctx)
}

func (s *IncomingPayments) CancelTransfer(ctx context.Context, id, user int64) error {
	tag, err := s.pool.Exec(ctx, `WITH restored AS (
 UPDATE incoming_payments p SET personal_account_id=t.source_id,assigned_by=t.original_assignment,transfer_id=NULL,updated_at=now()
 FROM payment_transfers t WHERE t.id=$1 AND t.cancelled_at IS NULL AND p.id=t.payment_id AND p.transfer_id=t.id
 RETURNING t.id)
 UPDATE payment_transfers SET cancelled_at=now(),cancelled_by=$2 WHERE id IN (SELECT id FROM restored)`, id, user)
	return checkDeleted(tag, err)
}
