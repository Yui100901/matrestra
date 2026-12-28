-- The latest immutable revision holds the current assignee. Observations
-- keep their original lifecycle, independently of operator acknowledgements.
CREATE TABLE service_case_history (
 space_id TEXT NOT NULL,
 incident_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 action TEXT NOT NULL CHECK(action IN ('claim','transfer','note','review')),
 actor TEXT NOT NULL,
 previous_owner TEXT NOT NULL,
 owner TEXT NOT NULL,
 note TEXT NOT NULL,
 task_source TEXT NOT NULL,
 task_id TEXT NOT NULL,
 at INTEGER NOT NULL,
 PRIMARY KEY(space_id,incident_id,revision),
 FOREIGN KEY(space_id,incident_id) REFERENCES service_incidents(space_id,id)
) STRICT;
