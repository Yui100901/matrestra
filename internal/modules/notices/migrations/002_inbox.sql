CREATE INDEX member_global_inbox ON member_notices(space_id,member_id,seq DESC);
CREATE INDEX member_unread_inbox ON member_notices(space_id,member_id,seq DESC) WHERE read_at=0;
