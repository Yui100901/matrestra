-- The first space is created by setup, before any user-created space.
-- Persist its identity once, independently of subsequent display names.
ALTER TABLE iam_setup ADD COLUMN primary_space TEXT REFERENCES spaces(id);
UPDATE iam_setup SET primary_space=(SELECT id FROM spaces ORDER BY rowid LIMIT 1) WHERE singleton=1;
