CREATE TABLE project_settings (
 space_id TEXT NOT NULL,id TEXT NOT NULL,project_id TEXT NOT NULL,environment TEXT NOT NULL,
 name TEXT NOT NULL,kind TEXT NOT NULL CHECK(kind IN ('text','number','boolean')),
 version INTEGER NOT NULL CHECK(version>0),
 PRIMARY KEY(space_id,id), UNIQUE(space_id,project_id,environment,name)
);
CREATE TABLE project_setting_versions (
 space_id TEXT NOT NULL,id TEXT NOT NULL,version INTEGER NOT NULL,
 value TEXT NOT NULL,source_id TEXT,source_version INTEGER,
 changes TEXT NOT NULL,member_id TEXT NOT NULL,at INTEGER NOT NULL,
 PRIMARY KEY(space_id,id,version),
 FOREIGN KEY(space_id,id) REFERENCES project_settings(space_id,id),
 FOREIGN KEY(space_id,source_id,source_version) REFERENCES project_setting_versions(space_id,id,version),
 CHECK((source_id IS NULL)=(source_version IS NULL))
);
CREATE INDEX project_setting_users ON project_setting_versions(space_id,source_id);
