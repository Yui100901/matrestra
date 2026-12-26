-- Keep the original event order even when the outbox delivers out of order.
ALTER TABLE event_deliveries ADD COLUMN event_seq INTEGER NOT NULL DEFAULT 0;
UPDATE event_deliveries
SET event_seq = (SELECT f.seq FROM event_feed f WHERE f.id=event_deliveries.event_id AND f.space_id=event_deliveries.space_id);
CREATE UNIQUE INDEX event_member_feed ON event_deliveries(space_id,member_id,event_seq DESC);
