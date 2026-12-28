-- What was done to tasks, by whom (ADR 0005). Entries outlive their task, so task_id has no
-- foreign key.
CREATE TABLE audit_entries (
    id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id      text        NOT NULL CHECK (actor_id ~ '^USER-[0-9A-HJKMNP-TV-Z]{10}$'),
    actor_email   text        NOT NULL CHECK (actor_email <> ''),
    action        text        NOT NULL CHECK (action IN ('create', 'complete', 'reopen', 'delete')),
    task_id       text        NOT NULL CHECK (task_id ~ '^TASK-[0-9A-HJKMNP-TV-Z]{10}$'),
    task_owner_id text        NOT NULL CHECK (task_owner_id ~ '^USER-[0-9A-HJKMNP-TV-Z]{10}$'),
    occurred_at   timestamptz NOT NULL,
    outcome       text        NOT NULL CHECK (outcome IN ('success', 'refused', 'not_found'))
);
