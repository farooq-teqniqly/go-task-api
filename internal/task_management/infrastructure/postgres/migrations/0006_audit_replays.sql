-- A replayed creation is audited as such.
ALTER TABLE audit_entries
    DROP CONSTRAINT audit_entries_outcome_check,
    ADD CONSTRAINT audit_entries_outcome_check
        CHECK (outcome IN ('success', 'refused', 'not_found', 'replayed'));
