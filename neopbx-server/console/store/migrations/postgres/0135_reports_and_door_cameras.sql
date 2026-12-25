-- The next hourly report covers the calls that ended from covered_until on
-- (docs/reports.md, Scheduled reports): it moves on in the transaction that
-- queues the mails, so an absence or a failed run leaves no call out. NULL is
-- the hour before next_run_at.
ALTER TABLE report_schedules ADD COLUMN covered_until TIMESTAMPTZ;

-- The names of those who did not get a report the others got, a JSON array.
ALTER TABLE report_runs ADD COLUMN failed_recipients TEXT NOT NULL DEFAULT '[]';

-- When the server learnt of a call's end, for one it learnt of late: a restart
-- cut the call off, or the database took no records for a while. The hourly
-- reports count such a call then, since the report of the hour it ended in has
-- gone out.
ALTER TABLE calls ADD COLUMN end_noted_at TIMESTAMPTZ;

-- The certificate a door's camera has to show, as its SHA-256 in lowercase hex,
-- '' for any (docs/doors.md, The camera), and since when it shows another one.
ALTER TABLE doors ADD COLUMN camera_certificate TEXT NOT NULL DEFAULT '';
ALTER TABLE doors ADD COLUMN camera_changed_at TIMESTAMPTZ;
