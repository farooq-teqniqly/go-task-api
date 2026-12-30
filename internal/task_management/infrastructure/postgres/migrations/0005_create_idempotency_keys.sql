-- What a creation under an Idempotency-Key answered (ADR 0006). The task columns are the task
-- as it was created, not a reference: a replay outlives changes to the task and its deletion.
-- created_at is also when the key's lifetime starts.
CREATE TABLE idempotency_keys (
    caller_id       text        NOT NULL CHECK (caller_id ~ '^USER-[0-9A-HJKMNP-TV-Z]{10}$'),
    key             text        NOT NULL CHECK (key ~ '^[ -~]{1,255}$'),
    request_hash    bytea       NOT NULL CHECK (octet_length(request_hash) = 32),
    task_id         text        NOT NULL CHECK (task_id ~ '^TASK-[0-9A-HJKMNP-TV-Z]{10}$'),
    title           text        NOT NULL,
    status          text        NOT NULL,
    owner_id        text        NOT NULL,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    PRIMARY KEY (caller_id, key)
);

-- The sweep deletes by age.
CREATE INDEX idempotency_keys_created_at_idx ON idempotency_keys (created_at);
