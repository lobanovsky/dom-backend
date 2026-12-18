ALTER TABLE adjustment_registries
 ADD COLUMN transfer_id bigint UNIQUE REFERENCES payment_transfers(id),
 ADD COLUMN uploaded_at timestamptz,
 ADD CONSTRAINT adjustment_status_kind CHECK (
   (transfer_id IS NULL AND uploaded_at IS NULL) OR
   (transfer_id IS NOT NULL AND resolved_at IS NULL AND deleted_at IS NULL)
 );
