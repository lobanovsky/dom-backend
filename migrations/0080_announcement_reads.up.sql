CREATE TABLE announcement_reads (
    person_id bigint PRIMARY KEY REFERENCES persons ON DELETE CASCADE,
    seen_through timestamptz NOT NULL
);
