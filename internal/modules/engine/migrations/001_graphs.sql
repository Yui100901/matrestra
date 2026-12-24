CREATE TABLE engine_graphs (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0), latest INTEGER NOT NULL DEFAULT 0,
 draft BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE TABLE engine_versions (
 space_id TEXT NOT NULL, graph_id TEXT NOT NULL, version INTEGER NOT NULL CHECK(version > 0),
 name TEXT NOT NULL, revision INTEGER NOT NULL, digest TEXT NOT NULL, plan BLOB NOT NULL,
 author TEXT NOT NULL, published_at INTEGER NOT NULL,
 PRIMARY KEY(space_id,graph_id,version), UNIQUE(space_id,graph_id,revision),
 FOREIGN KEY(space_id,graph_id) REFERENCES engine_graphs(space_id,id)
);
