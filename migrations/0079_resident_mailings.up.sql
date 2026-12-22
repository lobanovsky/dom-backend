CREATE TABLE resident_mailings (
 id bigserial PRIMARY KEY, request_id uuid NOT NULL UNIQUE,
 author_id bigint NOT NULL REFERENCES users, building_id bigint NOT NULL REFERENCES buildings,
 kinds text[] NOT NULL, subject text NOT NULL, body text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE resident_mailing_queue (
 mailing_id bigint REFERENCES resident_mailings ON DELETE CASCADE, email text NOT NULL,
 attempts int NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL DEFAULT now(), sent_at timestamptz,
 PRIMARY KEY(mailing_id,email)
);
CREATE INDEX mailing_pending ON resident_mailing_queue(next_attempt_at) WHERE sent_at IS NULL AND attempts<3;
