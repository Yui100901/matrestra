CREATE TABLE scene_templates(
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, version INTEGER NOT NULL CHECK(version>0),
 body BLOB NOT NULL, PRIMARY KEY(space_id,id,version)
);
CREATE INDEX scene_template_project ON scene_templates(space_id,project_id,id,version);
CREATE TABLE scene_instances(
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, environment TEXT NOT NULL, id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), disabled INTEGER NOT NULL CHECK(disabled IN (0,1)),
 body BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE INDEX scene_instance_project ON scene_instances(space_id,project_id,id);
CREATE TABLE scene_references(
 space_id TEXT NOT NULL, instance_id TEXT NOT NULL, reference TEXT NOT NULL, target TEXT NOT NULL,
 PRIMARY KEY(space_id,instance_id,reference),
 FOREIGN KEY(space_id,instance_id) REFERENCES scene_instances(space_id,id)
);
CREATE INDEX scene_link ON scene_references(space_id,reference);
CREATE INDEX scene_resource ON scene_references(space_id,target);
CREATE TABLE scene_operations(
 space_id TEXT NOT NULL, instance_id TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL CHECK(version>0),
 source TEXT NOT NULL, disabled INTEGER NOT NULL CHECK(disabled IN (0,1)), body BLOB NOT NULL,
 PRIMARY KEY(space_id,instance_id,name,version),
 FOREIGN KEY(space_id,instance_id) REFERENCES scene_instances(space_id,id)
);
