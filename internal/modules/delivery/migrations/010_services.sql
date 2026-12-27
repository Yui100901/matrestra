CREATE TABLE delivery_services (
 space_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 service TEXT NOT NULL,
 name TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0),
 PRIMARY KEY(space_id, project_id, service)
);
