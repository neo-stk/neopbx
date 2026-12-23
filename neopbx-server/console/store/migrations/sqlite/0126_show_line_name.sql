-- A queue's or a number's name with the caller on the devices that ring
-- for it (#2663): off, before or after the caller's name.
ALTER TABLE queues ADD COLUMN show_name TEXT NOT NULL DEFAULT 'off';
ALTER TABLE dids ADD COLUMN show_name TEXT NOT NULL DEFAULT 'off';
