CREATE TABLE delivery_version_reports (
  space_id TEXT NOT NULL, id TEXT NOT NULL, project_id TEXT NOT NULL,
  service TEXT NOT NULL, environment TEXT NOT NULL,
  started_at INTEGER NOT NULL, finished_at INTEGER NOT NULL,
  removed_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (space_id,id)
);
CREATE INDEX delivery_version_history ON delivery_version_reports
  (space_id,project_id,service,environment,removed_at,finished_at);

CREATE TABLE delivery_version_evidence (
  space_id TEXT NOT NULL, report_id TEXT NOT NULL, target_id TEXT NOT NULL,
  revision INTEGER NOT NULL, checked_at INTEGER NOT NULL,
  observed INTEGER NOT NULL CHECK(observed IN (0,1)), snapshot BLOB NOT NULL,
  PRIMARY KEY (space_id,report_id,target_id),
  FOREIGN KEY (space_id,report_id) REFERENCES delivery_version_reports(space_id,id)
);
CREATE INDEX delivery_version_observations ON delivery_version_evidence
  (space_id,target_id,revision,checked_at);
