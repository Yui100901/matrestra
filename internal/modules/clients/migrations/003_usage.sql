-- The cumulative counter lives on the immutable grant. Only recent
-- admissions are needed for its rolling one-minute window.
CREATE TABLE client_charges(
 grant_id TEXT NOT NULL REFERENCES client_grants(id),
 admitted_at INTEGER NOT NULL
);
CREATE INDEX client_charges_grant ON client_charges(grant_id,admitted_at);
CREATE INDEX client_charges_prune ON client_charges(admitted_at);
