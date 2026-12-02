CREATE TABLE resident_requests (
    id BIGSERIAL PRIMARY KEY,
    person_id BIGINT NOT NULL REFERENCES persons(id),
    premises_id BIGINT NOT NULL REFERENCES premises(id),
    description TEXT NOT NULL CHECK (char_length(description) BETWEEN 1 AND 4000),
    phone TEXT NOT NULL CHECK (phone ~ '^[0-9]{7,15}$'),
    channel TEXT NOT NULL CHECK (channel IN ('phone','whatsapp','telegram','max')),
    handle TEXT NOT NULL DEFAULT '',
    available_from TIME,
    available_to TIME,
    urgent BOOLEAN NOT NULL DEFAULT false,
    status TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new','in_progress','done','rejected')),
    rejection_comment TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((available_from IS NULL AND available_to IS NULL) OR
           (available_from IS NOT NULL AND available_to IS NOT NULL AND available_from < available_to))
);
CREATE INDEX resident_requests_person_idx ON resident_requests(person_id, id DESC);
CREATE INDEX resident_requests_queue_idx ON resident_requests(status, urgent DESC, id DESC);

CREATE TABLE resident_request_events (
    id BIGSERIAL PRIMARY KEY,
    request_id BIGINT NOT NULL REFERENCES resident_requests(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    previous_status TEXT NOT NULL,
    status TEXT NOT NULL,
    comment TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX resident_request_events_request_idx ON resident_request_events(request_id, id);
