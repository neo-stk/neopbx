-- A queue offers its chats to one agent at a time by its strategy (#523):
-- how many open chats an agent may hold before the queue offers them no
-- other (0 is no limit), and whether an agent on a call or in wrap-up is
-- offered chats.
ALTER TABLE queues ADD COLUMN chat_limit INTEGER NOT NULL DEFAULT 3;
ALTER TABLE queues ADD COLUMN chat_during_calls INTEGER NOT NULL DEFAULT 0;

-- The agent a waiting chat of a queue is offered to now, and since when:
-- the offer moves on after the queue's ring time, also after a restart.
ALTER TABLE chat_conversations ADD COLUMN offered_to BIGINT REFERENCES accounts (id) ON DELETE SET NULL;
ALTER TABLE chat_conversations ADD COLUMN offered_at TIMESTAMPTZ;
