-- An outside leg that counts by itself in the call limits, beside the
-- call's own outside_for: a number a party added or merged into the call
-- (#2669). outside_for is who it counts for, outside_number the number in
-- E.164 and outside_ms how long it was in the call, 0 until it left. Calls
-- from before hold one outside number each.
ALTER TABLE call_legs ADD COLUMN outside_for TEXT NOT NULL DEFAULT '';

ALTER TABLE call_legs ADD COLUMN outside_number TEXT NOT NULL DEFAULT '';

ALTER TABLE call_legs ADD COLUMN outside_ms INTEGER NOT NULL DEFAULT 0;

CREATE INDEX call_legs_outside ON call_legs (started_at) WHERE outside_for <> '';
