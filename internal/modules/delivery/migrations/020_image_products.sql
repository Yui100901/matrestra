-- Images have no path in a source workspace. Only definition metadata
-- lives here. Actual versions belong to verified graph operation receipts.
CREATE TABLE delivery_image_definitions (
 space_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 name TEXT NOT NULL,
 description TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0),
 removed INTEGER NOT NULL DEFAULT 0 CHECK(removed IN (0,1)),
 PRIMARY KEY(space_id,project_id,name)
);
