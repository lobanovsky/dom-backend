CREATE TABLE resident_request_additional_premises (
    request_id BIGINT NOT NULL REFERENCES resident_requests(id) ON DELETE CASCADE,
    premises_id BIGINT NOT NULL REFERENCES premises(id),
    PRIMARY KEY (request_id, premises_id)
);
