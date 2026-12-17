-- A queue may ring its agents' mobile numbers with their devices, while
-- an agent's status rings their mobile (#313). Off by default.
ALTER TABLE queues ADD COLUMN ring_mobiles INTEGER NOT NULL DEFAULT 0;
