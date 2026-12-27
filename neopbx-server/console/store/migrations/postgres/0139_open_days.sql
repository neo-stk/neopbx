-- Single open days of office hours with their own hours (#3189): a JSON
-- list (schedules.OpenDay).
ALTER TABLE schedules ADD COLUMN open_days TEXT NOT NULL DEFAULT '[]';
