-- The runner creates the task_management schema and sets search_path to it.
CREATE TABLE tasks (
    id         text        PRIMARY KEY CHECK (id ~ '^TASK-[0-9A-HJKMNP-TV-Z]{10}$'),
    title      text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 150),
    status     text        NOT NULL CHECK (status IN ('open', 'done')),
    owner_id   text        NOT NULL CHECK (owner_id ~ '^USER-[0-9A-HJKMNP-TV-Z]{10}$'),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL CHECK (updated_at >= created_at),
    -- Insertion order only: List sorts by it. It is not an identifier and never leaves the repository.
    seq        bigint      GENERATED ALWAYS AS IDENTITY NOT NULL
);

CREATE INDEX tasks_owner_id_seq_idx ON tasks (owner_id, seq);
