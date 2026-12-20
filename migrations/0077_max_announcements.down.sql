DELETE FROM max_notification_outbox WHERE event_type='resident_announcement';
ALTER TABLE max_notification_outbox
 DROP CONSTRAINT max_notification_outbox_event_type_check,
 ADD CONSTRAINT max_notification_outbox_event_type_check
 CHECK (event_type IN ('resident_request','gate_request'));
