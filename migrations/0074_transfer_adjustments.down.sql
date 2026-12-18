DELETE FROM adjustment_registries WHERE transfer_id IS NOT NULL;
ALTER TABLE adjustment_registries DROP CONSTRAINT adjustment_status_kind,
 DROP COLUMN uploaded_at, DROP COLUMN transfer_id;
