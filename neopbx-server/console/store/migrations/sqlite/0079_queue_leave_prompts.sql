-- Whether a queue tells a caller why it sends them on (#310): 1 plays
-- queue.full when the queue is full, queue.no_agents when no agent is
-- logged in or the longest wait has passed, then sends the caller on.
ALTER TABLE queues ADD COLUMN leave_prompts INTEGER NOT NULL DEFAULT 1;
