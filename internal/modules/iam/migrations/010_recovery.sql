-- Administrator-issued credentials admit one restricted session. Ordinary
-- passwords and initial enrolment keep their existing semantics.
ALTER TABLE principals ADD COLUMN temporary_until INTEGER NOT NULL DEFAULT 0;
ALTER TABLE principals ADD COLUMN temporary_used INTEGER NOT NULL DEFAULT 0 CHECK(temporary_used IN (0,1));
