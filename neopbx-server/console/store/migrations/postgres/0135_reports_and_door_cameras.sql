-- The next hourly report covers the calls that ended from covered_until on
-- (docs/reports.md, Scheduled reports): it moves on in the transaction that
-- queues the mails, so an absence or a failed run leaves no call out. NULL is
-- the hour before next_run_at.
ALTER TABLE report_schedules ADD COLUMN covered_until TIMESTAMPTZ;

-- When the server learnt of a call's end, for one it learnt of late: a restart
-- cut the call off, or the database took no records for a while. The hourly
-- reports count such a call then, since the report of the hour it ended in has
-- gone out.
ALTER TABLE calls ADD COLUMN end_noted_at TIMESTAMPTZ;
