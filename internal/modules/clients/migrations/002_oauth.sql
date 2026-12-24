CREATE TABLE client_consents(
 digest BLOB PRIMARY KEY NOT NULL, space_id TEXT NOT NULL, app_id TEXT NOT NULL,
 revision INTEGER NOT NULL, grant_id TEXT NOT NULL REFERENCES client_grants(id),
 challenge TEXT NOT NULL, state TEXT NOT NULL, expires_at INTEGER NOT NULL, viewer BLOB,
 FOREIGN KEY(space_id,app_id) REFERENCES client_apps(space_id,id)
);
CREATE INDEX client_consent_expiry ON client_consents(expires_at);
CREATE INDEX client_consent_app ON client_consents(space_id,app_id,grant_id);
CREATE TABLE client_sessions(
 id TEXT PRIMARY KEY NOT NULL, digest BLOB NOT NULL UNIQUE, kind TEXT NOT NULL CHECK(kind IN ('code','access')),
 space_id TEXT NOT NULL, app_id TEXT NOT NULL, revision INTEGER NOT NULL,
 grant_id TEXT NOT NULL REFERENCES client_grants(id), member_id TEXT NOT NULL,
 issued_at INTEGER NOT NULL, expires_at INTEGER NOT NULL, challenge TEXT NOT NULL,
 FOREIGN KEY(space_id,app_id) REFERENCES client_apps(space_id,id),
 CHECK ((kind='code' AND length(challenge)=43) OR (kind='access' AND challenge=''))
);
CREATE INDEX client_session_expiry ON client_sessions(expires_at);
CREATE INDEX client_session_scope ON client_sessions(space_id,app_id,grant_id);
