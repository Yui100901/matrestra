-- Capture the authorities present when deferred work was accepted.
-- A new grant must not retroactively authorize an old instruction.
CREATE TABLE iam_operation_sources (
    space_id TEXT NOT NULL REFERENCES spaces(id),
    operation_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    target_revision INTEGER NOT NULL,
    permission TEXT NOT NULL,
    capability_version INTEGER NOT NULL,
    binding_id TEXT NOT NULL REFERENCES role_bindings(id),
    binding_revision INTEGER NOT NULL,
    role_revision INTEGER NOT NULL,
    PRIMARY KEY (space_id,operation_id,permission,binding_id)
);
