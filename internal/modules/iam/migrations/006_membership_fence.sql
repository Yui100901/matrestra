-- A disable/enable cycle must not revive instructions issued to a prior
-- membership revision. Old pending jobs without this evidence fail closed.
ALTER TABLE iam_operation_sources ADD COLUMN member_revision INTEGER NOT NULL DEFAULT 0;
