DROP VIEW credited_payments;
UPDATE incoming_payments p SET personal_account_id=t.source_id, assigned_by=t.original_assignment
FROM payment_transfers t WHERE p.transfer_id=t.id;
ALTER TABLE incoming_payments DROP COLUMN transfer_id;
DROP TABLE payment_transfers;
