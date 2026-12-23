CREATE TABLE license_bindings (
 space_id TEXT NOT NULL, id TEXT NOT NULL, product_id TEXT NOT NULL, license_id TEXT NOT NULL,
 installation_id TEXT NOT NULL, device_id TEXT NOT NULL, generation INTEGER NOT NULL CHECK(generation>0),
 bound_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(space_id,id), UNIQUE(space_id,installation_id,generation),
 FOREIGN KEY(space_id,product_id,license_id) REFERENCES license_registry(space_id,product_id,id)
);
CREATE UNIQUE INDEX license_primary_installation ON license_bindings(space_id,installation_id) WHERE ended_at=0;
CREATE INDEX license_live_bindings ON license_bindings(space_id,license_id,ended_at,bound_at,id);
CREATE INDEX license_device_bindings ON license_bindings(space_id,device_id,ended_at);
CREATE TABLE license_activations (
 space_id TEXT NOT NULL, device_id TEXT NOT NULL, request_hash BLOB NOT NULL CHECK(length(request_hash)=32),
 command_hash BLOB NOT NULL CHECK(length(command_hash)=32), binding_id TEXT NOT NULL, at INTEGER NOT NULL,
 PRIMARY KEY(space_id,device_id,request_hash),
 FOREIGN KEY(space_id,binding_id) REFERENCES license_bindings(space_id,id)
);
