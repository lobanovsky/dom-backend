CREATE TABLE max_notification_outbox (
    id BIGSERIAL PRIMARY KEY,
    event_type TEXT NOT NULL CHECK (event_type IN ('resident_request', 'gate_request')),
    entity_id BIGINT NOT NULL,
    payload JSONB NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (event_type, entity_id)
);

CREATE INDEX max_notification_outbox_pending_idx
    ON max_notification_outbox (next_attempt_at, id)
    WHERE sent_at IS NULL;
