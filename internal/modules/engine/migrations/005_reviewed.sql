-- One undo point, only for the current unpublished replacement. The next
-- manual save or publication clears it in the same transaction.
ALTER TABLE engine_graphs ADD COLUMN before_review BLOB;
ALTER TABLE engine_graphs ADD COLUMN review_operation TEXT NOT NULL DEFAULT '';
