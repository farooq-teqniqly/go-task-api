-- Reads are audited too. A list names no task, and neither does a refusal to create one for
-- another owner. A task that was not found has no owner, nor does a list of every task.
ALTER TABLE audit_entries
    ALTER COLUMN task_id DROP NOT NULL,
    ALTER COLUMN task_owner_id DROP NOT NULL,
    DROP CONSTRAINT audit_entries_action_check,
    ADD CONSTRAINT audit_entries_action_check
        CHECK (action IN ('create', 'complete', 'reopen', 'delete', 'get', 'list'));
