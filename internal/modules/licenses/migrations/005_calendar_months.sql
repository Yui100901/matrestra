ALTER TABLE license_registry ADD COLUMN duration_months INTEGER NOT NULL DEFAULT 0
 CHECK(typeof(duration_months)='integer' AND duration_months BETWEEN 0 AND 1200
 AND (duration_months=0 OR (activated_at=0 AND duration_seconds=0)));
ALTER TABLE license_registry ADD COLUMN month_anchor_day INTEGER NOT NULL DEFAULT 0
 CHECK(typeof(month_anchor_day)='integer' AND month_anchor_day BETWEEN 0 AND 31
 AND (month_anchor_day=0 OR activated_at>0));
ALTER TABLE license_events ADD COLUMN duration_months INTEGER NOT NULL DEFAULT 0
 CHECK(typeof(duration_months)='integer' AND duration_months BETWEEN 0 AND 1200);
