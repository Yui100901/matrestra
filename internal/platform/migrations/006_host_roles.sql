-- Production protection is shared by delivery and operations. It must
-- survive disabling the delivery module and apply to every physical alias.
CREATE TABLE platform_host_roles (
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 fingerprint TEXT NOT NULL,
 ssh_user TEXT NOT NULL,
 build INTEGER NOT NULL CHECK(build IN (0,1)),
 stage TEXT NOT NULL CHECK(stage IN ('','test','production')),
 root_path TEXT NOT NULL,
 probe TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0),
 CHECK(build=1 OR stage<>''),
 CHECK(stage<>'production' OR (build=0 AND probe<>'')),
 PRIMARY KEY(space_id,node_id)
);
CREATE INDEX platform_host_identity ON platform_host_roles(fingerprint,stage);
