CREATE TABLE delivery_settings (
 space_id TEXT NOT NULL PRIMARY KEY,
 revision INTEGER NOT NULL CHECK(revision > 0)
);

-- A vault grant for git.<name> must never follow a recycled alias to another
-- repository. Keep the approved URL even after the alias has been retired.
CREATE TABLE delivery_origins (
 space_id TEXT NOT NULL,
 name TEXT NOT NULL,
 url TEXT NOT NULL,
 repository TEXT NOT NULL,
 username TEXT NOT NULL,
 repo_id INTEGER NOT NULL CHECK(repo_id >= 0),
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 PRIMARY KEY(space_id,name)
);
