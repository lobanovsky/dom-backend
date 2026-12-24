CREATE TABLE resident_receipt_reads (
    person_id bigint REFERENCES persons ON DELETE CASCADE,
    premises_id bigint REFERENCES premises ON DELETE CASCADE,
    period date NOT NULL,
    PRIMARY KEY (person_id, premises_id, period)
);
