CREATE TABLE license_registry (
 space_id TEXT NOT NULL, id TEXT NOT NULL, product_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), generation INTEGER NOT NULL CHECK(generation>0),
 status TEXT NOT NULL CHECK(status IN ('open','revoked','banned','cleaned')),
 key_version INTEGER NOT NULL CHECK(key_version>0), digest BLOB, hint TEXT NOT NULL,
 issued_at INTEGER NOT NULL, changed_at INTEGER NOT NULL,
 activated_at INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL DEFAULT 0,
 archived_at INTEGER NOT NULL DEFAULT 0,
 duration_seconds INTEGER NOT NULL CHECK(duration_seconds>=0),
 binding_limit INTEGER NOT NULL CHECK(binding_limit>=0), seat_limit INTEGER NOT NULL CHECK(seat_limit>=0),
 entitlements BLOB NOT NULL,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,product_id,id), UNIQUE(key_version,digest),
 CHECK((status='cleaned' AND digest IS NULL AND hint='') OR (status!='cleaned' AND digest IS NOT NULL AND length(digest)=32)),
 CHECK((activated_at=0 AND expires_at=0) OR (activated_at>0 AND expires_at>=activated_at))
);
CREATE INDEX licenses_by_product ON license_registry(space_id,product_id,issued_at DESC,id);
CREATE TABLE license_operations (
 space_id TEXT NOT NULL, principal TEXT NOT NULL, request_hash BLOB NOT NULL CHECK(length(request_hash)=32),
 command_hash BLOB NOT NULL CHECK(length(command_hash)=32), receipt BLOB NOT NULL, at INTEGER NOT NULL,
 PRIMARY KEY(space_id,principal,request_hash)
);
CREATE TABLE license_events (
 space_id TEXT NOT NULL, license_id TEXT NOT NULL, revision INTEGER NOT NULL,
 action TEXT NOT NULL, subject TEXT NOT NULL, at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL, duration_seconds INTEGER NOT NULL,
 PRIMARY KEY(space_id,license_id,revision),
 FOREIGN KEY(space_id,license_id) REFERENCES license_registry(space_id,id)
);
