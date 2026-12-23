CREATE TABLE license_leases (
 space_id TEXT NOT NULL, binding_id TEXT NOT NULL, license_id TEXT NOT NULL,
 device_id TEXT NOT NULL, installation_id TEXT NOT NULL, release_id TEXT NOT NULL,
 installation_revision INTEGER NOT NULL CHECK(installation_revision>0),
 key_version INTEGER NOT NULL CHECK(key_version>0),
 session_generation INTEGER NOT NULL CHECK(session_generation>0),
 binding_generation INTEGER NOT NULL CHECK(binding_generation>0),
 license_generation INTEGER NOT NULL CHECK(license_generation>0),
 started_at INTEGER NOT NULL CHECK(started_at>0),
 refreshed_at INTEGER NOT NULL CHECK(refreshed_at>=started_at),
 expires_at INTEGER NOT NULL CHECK(expires_at>refreshed_at),
 grace_until INTEGER NOT NULL CHECK(grace_until>=0 AND grace_until<=expires_at),
 PRIMARY KEY(space_id,binding_id),
 FOREIGN KEY(space_id,binding_id) REFERENCES license_bindings(space_id,id),
 FOREIGN KEY(space_id,license_id) REFERENCES license_registry(space_id,id)
);
CREATE INDEX lease_capacity ON license_leases(space_id,license_id,expires_at);
CREATE INDEX lease_holders ON license_leases(space_id,license_id,started_at,binding_id);
CREATE INDEX lease_device ON license_leases(space_id,device_id,session_generation);
CREATE INDEX lease_installation ON license_leases(space_id,installation_id);
