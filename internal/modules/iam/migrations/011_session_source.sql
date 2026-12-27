-- Historical sessions have no source information. Give them permanent local
-- labels without deriving anything from the cookie or its digest.
ALTER TABLE sessions ADD COLUMN client_system TEXT NOT NULL DEFAULT ''
    CHECK (client_system IN ('','Windows','macOS','Linux','Android','iOS','ChromeOS'));
ALTER TABLE sessions ADD COLUMN client_browser TEXT NOT NULL DEFAULT ''
    CHECK (client_browser IN ('','Edge','Firefox','Chrome','Safari','Opera'));
ALTER TABLE sessions ADD COLUMN marker TEXT NOT NULL DEFAULT '';
UPDATE sessions SET marker = (
    SELECT printf('L-%06d',position) FROM (
        SELECT id, row_number() OVER (PARTITION BY member_id ORDER BY created_at,id) AS position
        FROM sessions
    ) AS existing WHERE existing.id=sessions.id
);
CREATE UNIQUE INDEX iam_session_marker ON sessions(member_id,marker);
