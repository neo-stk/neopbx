-- Whether the department's people may make video calls with each other
-- in the web caller (#396): 1, the default, allows them. In multi-company
-- mode it is the company's switch "Video calls between colleagues".
ALTER TABLE departments ADD COLUMN video_calls INTEGER NOT NULL DEFAULT 1;
