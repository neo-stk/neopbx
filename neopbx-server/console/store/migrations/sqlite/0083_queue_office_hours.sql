-- A queue that follows office hours (#308): outside the schedule's open
-- hours its agents are logged out, and those logged in at closing come
-- back in at opening. hours_closed is the state the queue last acted on,
-- so a restart in between still sees the change; hours_out marks the
-- agents the closing logged out.
ALTER TABLE queues ADD COLUMN schedule_id TEXT NOT NULL DEFAULT '';
ALTER TABLE queues ADD COLUMN hours_closed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE queue_agents ADD COLUMN hours_out INTEGER NOT NULL DEFAULT 0;
