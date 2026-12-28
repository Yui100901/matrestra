-- Skipped occurrences have no run snapshot. Retain a reference to the
-- immutable plan version so that a later edit cannot broaden visibility.
ALTER TABLE ops_ticks ADD COLUMN plan_revision INTEGER NOT NULL DEFAULT 0;
