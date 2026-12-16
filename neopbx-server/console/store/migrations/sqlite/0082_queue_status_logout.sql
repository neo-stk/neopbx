-- An agent the status logged out of a queue (the status's queues mode is
-- log_out, #321): logged in again when a status that does not log out
-- follows, which a manual logout or login clears.
ALTER TABLE queue_agents ADD COLUMN status_out INTEGER NOT NULL DEFAULT 0;
