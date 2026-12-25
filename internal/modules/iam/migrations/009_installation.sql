-- The installation identity survives handle changes and is never inferred
-- from a member's name. Explicit bootstrap remains selected after expiry.
ALTER TABLE iam_setup ADD COLUMN root_principal TEXT REFERENCES principals(id);
ALTER TABLE iam_setup ADD COLUMN root_prompt INTEGER NOT NULL DEFAULT 0 CHECK (root_prompt IN (0,1));
ALTER TABLE iam_setup ADD COLUMN code_mode INTEGER NOT NULL DEFAULT 0 CHECK (code_mode IN (0,1));
UPDATE iam_setup SET code_mode=1 WHERE token_hash IS NOT NULL;
