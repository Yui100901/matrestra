CREATE TABLE action_gateway_trusts (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL,
 fingerprint TEXT NOT NULL, client_until INTEGER NOT NULL, ca_until INTEGER NOT NULL,
 sealed BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE TABLE action_gateways (
 space_id TEXT NOT NULL, address TEXT NOT NULL, revision INTEGER NOT NULL,
 source TEXT NOT NULL, trust_id TEXT NOT NULL, updated_at INTEGER NOT NULL,
 PRIMARY KEY(space_id,address)
);
