-- A fresh request ID, issuer, product or archive cycle must not reset this guard.
CREATE TABLE license_cutovers (
 space_id TEXT NOT NULL, reference TEXT NOT NULL, license_id TEXT NOT NULL,
 stopped_at INTEGER NOT NULL CHECK(stopped_at>0),
 offline_until INTEGER NOT NULL CHECK(offline_until>0),
 expires_at INTEGER NOT NULL CHECK(expires_at>stopped_at AND expires_at>offline_until),
 PRIMARY KEY(space_id,reference), UNIQUE(space_id,license_id),
 FOREIGN KEY(space_id,license_id) REFERENCES license_registry(space_id,id)
);
