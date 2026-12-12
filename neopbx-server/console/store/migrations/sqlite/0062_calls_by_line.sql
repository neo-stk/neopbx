-- The last inbound calls of a line, newest first (#1347): the fax page
-- reads them for every number and line with fax detection.
CREATE INDEX calls_trunk ON calls (trunk_id, started_at, id);
