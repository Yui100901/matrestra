ALTER TABLE delivery_receipts ADD COLUMN tag_name TEXT NOT NULL DEFAULT '';
CREATE INDEX delivery_receipt_tag ON delivery_receipts(hook_id,revision,tag_name) WHERE tag_name<>'';
