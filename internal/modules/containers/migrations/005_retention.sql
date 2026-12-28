CREATE TABLE containers_retention (
 space_id TEXT NOT NULL,
 engine TEXT NOT NULL,
 resource TEXT NOT NULL,
 revision INTEGER NOT NULL,
 protected INTEGER NOT NULL,
 PRIMARY KEY(space_id, engine, resource)
);
