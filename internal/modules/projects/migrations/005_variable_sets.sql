CREATE TABLE project_variable_sets (
 space_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 id TEXT NOT NULL,
 name TEXT NOT NULL,
 description TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision>0),
 archived INTEGER NOT NULL CHECK (archived IN (0,1)),
 PRIMARY KEY(space_id,project_id,id)
) STRICT;
CREATE UNIQUE INDEX project_variable_sets_active ON project_variable_sets(space_id,project_id,name COLLATE NOCASE) WHERE archived=0;
