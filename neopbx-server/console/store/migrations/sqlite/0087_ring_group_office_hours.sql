-- Office hours of a ring group (#316): outside them its calls go to the
-- destination of the state (closed, break, holiday) without ringing a
-- member, as an IVR menu's do. A destination of a break or a holiday
-- falls back to the closed one; none leaves the group ringing.
ALTER TABLE ring_groups ADD COLUMN schedule_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ring_groups ADD COLUMN closed_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE ring_groups ADD COLUMN closed_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ring_groups ADD COLUMN break_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE ring_groups ADD COLUMN break_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ring_groups ADD COLUMN holiday_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE ring_groups ADD COLUMN holiday_id TEXT NOT NULL DEFAULT '';
