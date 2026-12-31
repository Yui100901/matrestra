-- Existing bindings remain usable. Pin earlier activation receipts to the
-- generation they actually issued, including after previous transfers.
ALTER TABLE license_bindings ADD COLUMN reactivation_required INTEGER NOT NULL DEFAULT 0 CHECK(reactivation_required IN (0,1));
ALTER TABLE license_activations ADD COLUMN binding_generation INTEGER NOT NULL DEFAULT 0;
UPDATE license_activations SET binding_generation=(
 SELECT b.generation FROM license_bindings b
 WHERE b.space_id=license_activations.space_id AND b.id=license_activations.binding_id
);
