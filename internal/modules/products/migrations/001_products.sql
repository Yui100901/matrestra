CREATE TABLE product_registry (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 state TEXT NOT NULL CHECK(state IN ('active','paused')), minimum TEXT NOT NULL DEFAULT '',
 grace INTEGER NOT NULL DEFAULT 0 CHECK(grace IN (0,1)), features BLOB NOT NULL,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,name)
);
CREATE TABLE product_releases (
 space_id TEXT NOT NULL, id TEXT NOT NULL, product_id TEXT NOT NULL, label TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('draft','scheduled','published','disabled','deprecated')),
 scheduled_at INTEGER NOT NULL DEFAULT 0, published_at INTEGER NOT NULL DEFAULT 0,
 release_order INTEGER NOT NULL DEFAULT 0, job TEXT, publisher BLOB,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,product_id,label), UNIQUE(space_id,product_id,id),
 FOREIGN KEY(space_id,product_id) REFERENCES product_registry(space_id,id)
);
CREATE UNIQUE INDEX product_release_order ON product_releases(space_id,product_id,release_order) WHERE release_order>0;
CREATE TABLE product_installations (
 space_id TEXT NOT NULL, id TEXT NOT NULL, product_id TEXT NOT NULL, release_id TEXT NOT NULL,
 device_id TEXT NOT NULL, node_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 state TEXT NOT NULL CHECK(state IN ('active','disabled')),
 PRIMARY KEY(space_id,id), UNIQUE(space_id,product_id,device_id),
 FOREIGN KEY(space_id,product_id,release_id) REFERENCES product_releases(space_id,product_id,id)
);
CREATE INDEX product_by_device ON product_installations(space_id,device_id,product_id);
