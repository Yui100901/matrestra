CREATE TABLE engine_setting_uses (
 space_id TEXT NOT NULL, graph_id TEXT NOT NULL, version INTEGER NOT NULL,
 entry TEXT NOT NULL, parameter TEXT NOT NULL, setting_id TEXT NOT NULL,
 setting_version INTEGER NOT NULL CHECK(setting_version > 0),
 PRIMARY KEY(space_id,graph_id,version,entry,parameter),
 FOREIGN KEY(space_id,graph_id,version) REFERENCES engine_versions(space_id,graph_id,version)
);
CREATE INDEX engine_settings_target ON engine_setting_uses(space_id,setting_id,graph_id,version);
