# Reports and logs

This page describes the reports, the scheduled reports by mail, the event log and how long the
logs are kept: what each report counts, how the engine reads the call journal, who sees what, the
routes, the commands, the console pages and the tests. The docs pages for people who run NeoPBX are
written from it. The call journal itself is in [calling.md](calling.md), the call log page in
[calls.md](calls.md).

| Package | What it is |
|---|---|
| `neopbx-server/reports` | The report engine: every report as a definition, its SQL for SQLite and PostgreSQL, the CSV and PDF writers, the scheduled reports and the agent state tracker |
| `neopbx-server/eventlog` | The event log: its table, the watcher that writes the server's own events, the retention settings |
| `neopbx-server/pdfdoc` | PDF documents with tables in every script of the console's languages (copied from NeoDesk, [UPSTREAM.md](../neopbx-server/pdfdoc/UPSTREAM.md)) |
| `neopbx-server/console/routes/reports`, `console/routes/logs` | The API |
| `web-ui/src/routes/(console)/reports`, `logs` | The console pages |

## How a report reads the journal

- A report covers the calls that **started** in its period. The period is whole days (`from` and
  `to`, both included) in a time zone: the request's `time_zone`, else the account's, else the
  server's. A report covers at most 400 days; without a period it covers the last seven days with
  today.
- Calls still up (no outcome yet) and the journal entries of dial codes and pickup codes (outcomes
  `feature`, `nothing_to_pick_up`, `pickup_refused`) are left out of every report.
- Hours, weekdays and days follow the time zone exactly, summer time included: the database groups
  the calls by quarter hour in UTC, and the server turns each quarter hour into the reader's hour,
  day or weekday. Every time zone is a whole number of quarter hours off UTC.
- A call that became a fax (it has a journal segment of the kind `fax`: received into a box,
  detected, taken as a fax, or sent from a box, [fax.md](fax.md#a-fax-call-in-the-call-data)) is a
  **fax** and nothing else: the call reports count it in their column `faxes` and leave it out of
  `calls`, the classes, the directions, ring and talk times, a person's calls (calls by extension,
  user activity), queue visits and ring group calls. The line reports (calls by line, outbound by
  rule, costs and line usage) count it like any call, since it used the line and costs money.
- A call that fax detection took from ringing phones and that brought no page (`missed_as_fax` in
  the call log, [fax.md](fax.md#fax-detection)) is no fax: it is a **missed** voice call, whatever
  its outcome, and the time the fax machine was on it is no talk time. Queue visits and ring group
  calls leave it out like every call a fax machine took.
- Every other call has one of four **classes** by its outcome: answered; missed (`no_answer`,
  `busy`, `unavailable`); abandoned (`cancelled`: the caller hung up first); failed (everything
  else, such as `no_route`, `trunks_failed`, `blocked`, and `interrupted`: the server stopped
  while the call ran, so how it ended is not known).
- A call belongs to its department (the caller's extension's, or the DID's for a call from outside).
  Reports by extension, queue, ring group and IVR menu belong to the department of that extension,
  queue, group or menu.

### Queue visits

A queue visit is one call's stay in one queue, read from the segments `queue` and `queue_offer` of
that queue ([queues.md](queues.md)):

- it began when its first stretch began; the wait is the sum of its stretches, the agents' ringing
  included;
- it was answered when an offer ended `answered`; the agent is the extension of the `talk` segment
  that follows, its talk time the call's;
- otherwise it ended as its stretches say: `abandoned` (the caller hung up, also while agents rang),
  `timeout`, `full`, `no_agents` or `callback` (a callback was booked);
- the agents rung are the call's callee legs that started during the visit;
- a callback call is the call that carries a segment `queue_callback`: the agent took it when the
  call has a device on the calling side, and the caller answered when the call was answered.

The SLA time is the report's `sla_seconds`, else the queue's own, else 20 seconds. A visit is
answered within the SLA when its wait is shorter than the SLA time (the queue flags a caller who
waits that long). `short_abandon_seconds` leaves callers who hung up within that time out of the
SLA percentage.

### Queue chats

A queue's chats count in a report of their own, `queue_chats`, beside the calls' and never in
them (#523). A chat waits for a queue while its conversation does: waiting, nobody's, the queue as
destination ([queues.md](queues.md#chat-numbers)). The system line that ends the wait stores the
queue and the wait in milliseconds in the vars `_queue_id` and `_waited_ms`, which the API leaves
out: a take (`taken`: Take, or an agent's first answer), a close (`closed`, the idle close
`closed_idle`, a web chat's end) and a hand on to a person or a destination. The report reads these
lines (`chat_messages`), one per wait:

- **Chats** (`chats`): the waits for the queue that began in the period. A wait began at its line's
  time less the wait: when the conversation started, or its latest hand on to a destination or
  reopening. A chat that still waits is left out until its wait ends, like a call still up. A chat
  that waits twice (handed back, reopened) counts twice, once per wait.
- **Taken** (`chats_taken`): those that ended with a take. **Not taken** (`chats_not_taken`): those
  closed or handed on while they waited. A chat handed on to another queue counts as not taken in
  the first and, when taken there, as taken in the second, with the wait from the hand on.
- **Taken within SLA** (`chats_taken_in_sla`): taken chats that waited at most the SLA time (the
  report's `sla_seconds`, else the queue's, else 20 seconds, as for the calls; exactly the SLA time
  is within it, as on the live board). **SLA %** (`sla_percent`) is that over the chats taken:
  as on the live board, a chat not taken is in neither part. The call report `queue_sla` counts
  unanswered calls in its share instead.
- **Average wait** (`wait_ms_avg`): the waits of the taken chats over the chats taken. **Longest
  wait** (`wait_ms_max`): the longest of all the waits, taken or not.

A queue without chats shows zeros, and no SLA % or average wait. Closes and hand ons written
before this report carry no queue, so older periods count only their takes, and takes from before
the queues counted chats (#523) count nowhere. The report forgets the chats chat retention deletes
([chat.md](chat.md)).

### Ring group calls

A ring group writes one segment `ring_group_member` per member with the group as its target
([ring-groups.md](ring-groups.md)). A call to a group was answered when a member answered; abandoned
when nobody answered and the members' segments say `cancelled` (the caller hung up); not answered
otherwise. The wait of an answered call runs from the first member's ring to the answer.

### Agent states

The queues publish each agent's state with every change they make (an offer, an answer, the end of
a wrap-up, a login, a break, the end of a call), and whenever a call of the agent's own starts or
ends (the engine's `OnBusyChange`). The state tracker writes a row of
`queue_agent_states` for each stretch an agent of a queue spends in one state: `available`,
`ringing`, `busy`, `wrap_up`, `on_break`. A logged-out agent has no row; logged in is the sum of the
other states. A call of an agent that does not come from the queue (a direct call, one they make,
one on their mobile) counts as `busy` from its start, ringing included, to its end. When the server starts, it ends the stretches a previous run left open at its
start, since nothing is known of the time it was down.

## The reports

Each report is a definition in `reports/defs_*.go`: its parameters, its query, its columns with
their type and unit, and how each column adds up in the totals. Durations are milliseconds,
percents 0 to 100 with one decimal, times RFC 3339 UTC. Every report takes `from`, `to` and
`time_zone`; the table names the other parameters it takes. List reports answer one row per record
and page in the database; the others answer one row per group with the totals over all rows.

| Report | Group | Parameters | Rows | 3CX |
|---|---|---|---|---|
| `calls_by_direction` | calls | department, extension, trunk | internal, inbound, outbound, emergency: calls by class, answered %, ring and talk times | REP-02, REP-03 |
| `calls_by_department` | calls | department, direction, trunk | each department: calls by direction and class | REP-23 (minutes) |
| `calls_by_extension` | calls | department, extension, direction | each extension: received, answered, missed, made, talk time | REP-18 |
| `calls_by_hour` | calls | department, extension, direction, trunk | the 24 hours of the day | REP-22 |
| `calls_by_weekday` | calls | same | Monday to Sunday | REP-22 |
| `calls_by_period` | calls | same, group by day, week, month or hour | each period of the range, empty ones too | REP-22 |
| `ring_and_talk_times` | calls | department, extension, trunk | per direction: average and longest ring and talk time | |
| `abandoned_calls` (list) | calls | department, extension, direction, trunk | each call the caller gave up, with the wait | |
| `user_activity` | calls | department, extension, direction, group by day, week, month | each extension per period: received, answered, not answered, made | REP-21 |
| `call_minutes_by_destination` | calls | department, extension, trunk, group by class, extension, department | outbound minutes by national, mobile, international, special, emergency | REP-23 (minutes only) |
| `calls_by_trunk` | trunks | department, trunk | each trunk: inbound and outbound, answered, talk time, started minutes | REP-03 |
| `calls_by_did` | trunks | department, trunk, inbound rule, group by number or rule | each number called, or each number and the inbound rule its calls took: calls by class, ring and talk times | REP-02 |
| `call_quality` | calls | department, extension, direction, group by day, extension, device, network or reason | the calls web and app devices measured: good, fair and poor, poor %, average score | REP-01 |
| `call_quality_worst` (list) | calls | department, extension, direction | each measured call that was not good, the worst first, with device, network and reason | REP-01 |
| `outbound_by_rule` | trunks | department, extension, trunk | each outbound rule and trunk: answered, not answered, failed | REP-03 |
| `trunk_usage` | trunks | department, trunk | each trunk: calls, minutes, the most calls at once against its limit | |
| `concurrent_calls` | trunks | department, trunk, direction, group by hour or day | each hour or day: calls that started, most calls at once | |
| `queue_performance` | queues | department, queue | each queue: received, handled, not handled, abandoned, timed out, full, no agents, callbacks | REP-13 |
| `queue_details` | queues | department, queue | each queue: serviced %, average and longest wait, talk time, callbacks | REP-14 |
| `queue_team` | queues | department, queue | each queue: agents, logged in now, agents who answered, answered per agent | REP-15 |
| `queue_answered_by_wait` | queues | department, queue | answered calls by wait: up to 10 s, 10 to 20 s, ... over 5 minutes | REP-08 |
| `queue_sla` | queues | department, queue, SLA time, short abandons | each queue: counted calls, answered within and after the SLA, SLA % | REP-11 |
| `queue_sla_breaches` (list) | queues | department, queue, SLA time | each visit that waited at least the SLA time, with how it ended | REP-12 |
| `queue_abandoned` (list) | queues | department, queue | each abandoned visit with the wait and the agents rung | REP-07 |
| `queue_callbacks` | queues | department, queue | each queue: callbacks booked, placed, answered, failed, not taken | REP-09 |
| `queue_callbacks_failed` (list) | queues | department, queue, extension | each callback the agent took and the caller did not answer | REP-10 |
| `queue_chats` | queues | department, queue, SLA time | each queue: chats, taken, not taken, taken within the SLA, SLA %, average and longest wait | REP-24 (queues) |
| `queue_sentiment` | queues | department, queue | each queue and day: calls with a sentiment score, and, once the day is over, their average from 5 such calls of at least two agents on; the days are the server's ([speech.md](speech.md#sentiment-score)) | AI-18 |
| `agent_performance` | agents | department, queue, extension | each agent of each queue: offered, answered, missed, talk time | REP-16 |
| `agent_states` | agents | department, queue, extension | each agent of each queue: time logged in, available, ringing, on a call, in wrap-up, on a break | |
| `agent_logins` (list) | agents | department, queue, extension | each login, logout and break from the audit log, with why and by whom | REP-17 |
| `ring_groups` | groups | department, ring group | each group: answered, abandoned, not answered, wait and talk times | REP-20 |
| `ring_group_members` | groups | department, ring group, extension | each member of each group: rung, answered, missed, left out | REP-19 |
| `ivr_paths` | groups | department, IVR menu | each menu and result with the keys pressed and how often | |
| `did_routing` | system | department, trunk | each number: its trunk, where it goes and its inbound rules | REP-06 |
| `audit` (list) | system | department, action | the audit log's entries; needs `audit.view` too | REP-05 |

The reports of the group calls, `calls_by_trunk` and `calls_by_did` also take `tag`, the calls a call
flow gave this tag, whatever its case.

**The inbound rule** of a call (`calls.inbound_rule_id`) is the rule that picked its destination, by
office hours too; it is empty when the number's own destination or the trunk's default did, and for
calls from before it was kept. A rule that was deleted, or that belongs to a department the reader
does not reach, shows as `#` and its id.

**Call quality** counts measured legs ([call-quality.md](call-quality.md)): a call between two web
callers was measured twice, desk phones and lines measure nothing. A leg belongs to the department of
its extension; a row of `call_quality_worst` also needs the call's department, since it names both
numbers. The calls of supervisors who listen in are left out.

**A call to a help line** has no number in any report. The columns for a called number say "Help line"
(`help_line` in the API, named in `words`), as the call log does (decision P86). A new report takes
such a column from `calledNumber` in `reports/query.go`, and
`TestNoReportNamesTheHelpLineSomebodyCalled` holds every report, its CSV and its PDF to it.

`call_minutes_by_destination` counts minutes, never money: NeoPBX has no call prices yet, and the
answer's `note` says so. A started minute counts as a minute. The destination class comes from the
server's number plan: the country's refused ranges are special numbers, its mobile prefixes mobile.

## Who sees what

- Reports need `report.view`. A report reads only the departments `report.view` reaches, its
  totals and its filter names too; a manager sees their own departments.
- The audit report needs `audit.view` as well and reads the departments that reaches (entries
  outside any department for a system role only).
- A report the account may not run answers 404 `report_not_found`.
- `GET /api/reports/filters` names the departments, extensions, queues, ring groups, IVR menus,
  inbound rules and tags of the departments `report.view` reaches, and the trunks those departments may use, as the trunk
  list shows them.

## Exports

`GET /api/reports/{id}/export?format=csv|pdf` writes the report's rows over the period, at most
100,000 in a CSV and 5,000 in a PDF, with the totals over all rows. Scheduled reports keep the same
limits:

- CSV: UTF-8 with a byte order mark, column names and words in the request language, durations in
  seconds (the column name says "(s)"), percents with one decimal, times in RFC 3339 with the
  reader's offset, cells guarded against spreadsheet formulas, the ids left out;
- PDF: the report's name, the period with the time zone, the filters by name, when it was made,
  the table with the totals (paper on its side for wide reports, A4 or Letter by the reader's
  formats, right to left for Arabic), and how many rows it shows of how many.

Every export is written to the audit log (`report.exported`, with the report, the format, the
rows and the parameters).

## Scheduled reports

A schedule mails a report with its parameters to accounts as a CSV or PDF file:

- every hour, daily at an hour, weekly on a weekday or monthly on a day (1 to 28), in the schedule's time zone
  (the server's when it names none);
- each run covers the day, the week (Monday to Sunday) or the month before it, in **each
  recipient's** time zone, and goes to each recipient in their language through the mail queue
  ([mail.md](mail.md)), with the console's link to the schedule when the console address is set;
- an **hourly** run covers the full hour before it by the clock of the schedule's time zone, the same
  hour for every recipient. An hour in which nothing happened sends no mail; its run has the status
  `empty` and no audit entry. It counts the calls that ended in its hour, whenever they started, so every
  call that ended is in exactly one hourly report; the other reports count a call on the day it
  started. The mail goes out half a minute after the full hour. After the server was away, for however
  long, one mail covers all the hours it missed. So does the next one after a run in which nobody could get a
  report, for seven days back at most. A call whose
  end the server learnt of late (a restart cut it off, or the database took no records) counts in the hour the
  server learnt of it, since the report of its own hour has gone out. So that nobody's
  mailbox floods, an hourly report has at most 10 recipients and a department at most 5 of them
  switched on;
- the report runs with what the schedule's **owner** (the account that made it or changed it
  last) may see when it runs, and in multi-company mode only over the schedule's company. When the
  owner's account is gone, disabled or lost `report.view` or `report.schedule`, the run sends
  nothing and says why;
- recipients are active accounts `report.schedule` reaches; in multi-company mode members of the
  schedule's department (or holders of a system role), so no report leaves its company. A report
  filtered by a department belongs to that department, unless the request names another. An
  account without a mail address gets nothing;
- a schedule belongs to a department, which decides who sees and changes it (`report.schedule`).

Each recipient's mail stands for itself. When one report cannot be made or its address is refused, the others get
theirs, and the run (`recipients_failed` with `failed_recipients`), an event and the audit entry name who got none.
They do not get that period again, also not with the next hourly report.

Each run is a row of the run history: `sent`, `failed`, `skipped` or `empty`, the period, the rows, the
mails queued and why it sent nothing (`owner_gone`, `owner_no_permission`, `mail_not_configured`,
`no_recipients`, `report_failed`, `recipients_failed`). A failed run also writes an event. The job "scheduled reports"
looks for due schedules every 30 seconds. A run sets the schedule's next time together with its mails, also
when it fails. When there is no run, because the database did not answer, the report comes five minutes later. `POST /api/report-schedules/{id}/send` runs a schedule now; a schedule is
sent by hand at most 3 times in 10 minutes, and one more answers 429 (`report_send_rate_limited`)
with `Retry-After`. Every change and
every run writes an audit entry (`report_schedule.created`, `.updated`, `.deleted`, `.sent`). A run
that was sent is also the webhook event `report.sent` ([webhooks.md](webhooks.md)).

## The event log

The event log holds what the server itself did and saw; changes people made are in the audit log.
Each event has a time, a level, a source, a stable code and the values its sentence names
(`server.eventlog.<code>` in the language files):

| Code | Level | Written when |
|---|---|---|
| `server.started`, `server.stopped` | info | the server starts (with its version) and stops |
| `asterisk.connected` | info | the link to Asterisk comes up |
| `asterisk.lost` | error | the link to Asterisk goes down |
| `trunk.down`, `trunk.up` | warning, info | a trunk's registration fails or holds again |
| `certificate.renewed` | info | the ACME certificate was renewed |
| `certificate.order_failed` | error | an ACME order failed |
| `certificate.warning` | warning | the certificate in use is self-signed, expiring, untrusted or a fallback |
| `backup.failed` | error | a backup or its upload failed |
| `security.address_blocked` | warning | the attack protection blocked an address ([security.md](security.md)) |
| `reports.schedule_failed` | warning | a scheduled report could not be sent |
| `reports.recipients_failed` | warning | a scheduled report went out, but not to everybody; it names them and the period |

The watcher (job "event log") writes the start, follows the event bus for the link, the trunks and
failed backups and blocked addresses, and looks at the certificate every minute. A part that has an event of its own
adds a code to `eventlog.Codes` and calls `eventlog.Write(ctx, db, code, details, at)`.

`GET /api/event-log` lists events with filters (level, source, search, time) and the sentence in the
request language; `GET /api/event-log/export` writes them as CSV. Both need `log.view` (a system
permission). `DELETE /api/event-log` purges the log: a signed-in person with `server.config` after a
step-up, never an API token (403 `retention_token`), and an audit entry with the number of events.

## Retention

| Log | Setting | Default |
|---|---|---|
| Event log | `logs.event_retention_days` | 90 days |
| Queue agents' states | `logs.agent_state_retention_days` | 365 days |
| Runs of scheduled reports | `logs.report_run_retention_days` | 400 days |
| Call journal | `calling.journal_retention_days` ([calling.md](calling.md)) | 365 days |
| Audit log | fixed | 365 days |

**Keeping less** deletes for good, so an API token cannot do it (403 `retention_token`), and a person
needs the step-up. That holds for every setting of how long the server keeps something: the ones above,
recordings, messages from call flows and the days of a recording rule, also every change of the rules after
which some call is kept for less ([recording.md](recording.md#retention-archive-encryption-backups)), voicemail, faxes, chats and website visitors, meeting
recordings, how many backups the schedule keeps, and the call record files
(`call_records_keep_token`). A number after 0, which keeps for ever, counts as less, and so does
`archive_keep` switched off, a `frequency` of the backup schedule with which the kept backups reach less far
back, and switching off or moving the archive of voicemail, faxes or chats, since what waited for its copy
is deleted without one. Keeping more and switching an archive on need neither. The audit entry has the new value and, as
`previous_<name>`, the one before. In the code each of them passes `Keeping.MayKeepLess`, one change at a
time, so each is held against what is saved at that moment; a test walks
`openapi.json` for such settings and fails for one that does not (`console/retention_settings_test.go`).

`GET /api/settings/logs` reads the first three (`log.view`), `PUT /api/settings/logs` changes them
(1 to 3650 days; `server.config` and a step-up from a browser session). Housekeeping deletes older
rows once an hour.

## Indexes and speed

Every report answers within a second over a month of a year of a million calls on both databases
(`TestEveryReportAnswersInASecondOverAMillionCalls`). The call reports read `calls` by the indexes
`calls_started` and `calls_department`; queue, ring group and IVR reports read their segments by
`call_segments_target` (`target_kind`, `started_at`), which the reports' migration adds, and join
the calls of those stays only. List reports count their rows with a window function in the same
query. Reports of calls at once read the calls of the period and count in the server.

## The API

| Route | Permission | What |
|---|---|---|
| `GET /api/reports` | report.view | the reports the account may run, with parameters and columns named in the request language |
| `GET /api/reports/filters` | report.view | the records the filters offer |
| `GET /api/reports/{id}` | report.view | one page of rows, the total, the totals, the words of word columns |
| `GET /api/reports/{id}/export` | report.view | CSV or PDF |
| `GET /api/report-schedules`, `POST` | report.schedule | the schedules of the departments it reaches; schedule a report |
| `GET`, `PATCH`, `DELETE /api/report-schedules/{id}` | report.schedule | read, change, delete |
| `POST /api/report-schedules/{id}/send` | report.schedule | run now |
| `GET /api/report-schedules/{id}/runs` | report.schedule | the run history |
| `GET /api/event-log`, `GET /api/event-log/export` | log.view | events, CSV |
| `DELETE /api/event-log` | server.config, step-up | purge |
| `GET /api/settings/logs`, `PUT` | log.view; server.config and step-up | retention |

The command line has the groups `reports` (`list`, `filters`, `run`, `export`), `report-schedules`
(`list`, `create`, `get`, `update`, `delete`, `send`, `runs`) and `event-log` (`list`, `export`,
`retention`, `set-retention`):

```sh
neopbx reports run queue_sla --from 2026-12-01 --to 2026-12-07 --sla-seconds 30
neopbx reports export calls_by_extension --format pdf -o extensions.pdf
neopbx report-schedules create --name 'Queues weekly' --report queue_performance --frequency weekly --weekday 1 --hour 7 --recipients 4,7
neopbx event-log list --level error
```

## The console

- **Reports** (`/supervisor/reports`, `report.view`): pick a report, the period (presets or days) and the
  filters the report takes; all of it lives in the address. The table shows 100 rows a page, the
  last row the totals. Export CSV is the page's primary action, Export PDF and Schedule sit next to
  it. The tab **Scheduled reports** (`report.schedule`) lists the schedules; a sheet makes or
  changes one, shows its runs, sends it now and deletes it after asking. The page shows no charts:
  charts of the reports wait for the owner's yes (web-ui/README.md).
- **Event log** (`/admin/settings/logs?log=events`, `log.view`): the events with level, source, search and days in the
  address, Export CSV, and Purge apart at the end after asking and a step-up. The tab **Retention**
  sets how long the logs are kept.

## Tests

```sh
cd neopbx-server
go test ./reports/ ./eventlog/ ./pdfdoc/ ./queues/ ./cmd/devseed
go test ./console/ -run 'TestReport|TestScheduledReports|TestAScheduledReport|TestTheEventLog'
NEOPBX_TEST_REPORT_ROWS=1000000 go test ./reports/ -run TestEveryReportAnswers -timeout 30m   # NEOPBX_TEST_POSTGRES_DSN adds PostgreSQL
cd ../web-ui
npx vitest run tests/unit/reports tests/unit/logs
npx playwright test e2e/reports --project chromium   # with the stacks of test-stack.md
```

- **Correctness** (`TestReportsMatchTheScriptedMorning`): a scripted morning of 13 calls through
  the call engine on the fake Asterisk with a manual clock (internal calls, calls from a trunk to an
  extension and to a queue, ring group calls, outbound and emergency calls), with the real queue
  Manager and ring group runtime. The journal goes into SQLite and PostgreSQL and every report's
  numbers are held against numbers worked out by hand from the script, the agents' time in each
  state included.
- **Scoping**: the route tests run reports as a manager of one department and check rows, totals
  and filter names; a schedule cannot reach recipients outside the department.
- **Speed**: `TestEveryReportAnswersInASecondOverAMillionCalls` writes a year of calls with queue, ring group and agent data, then runs every report over a month, for all
  departments and for one, and fails any that takes more than a second. CI runs it with 200,000 calls on PostgreSQL. `NEOPBX_TEST_REPORT_DB`
  keeps the SQLite file to try indexes without writing it again.
- **Queue chats** (`TestTheQueueChatsReportCountsEachQueuesChatWaits`): the lines that end chat
  waits beside the scripted morning: taken within, at and after the SLA time, closed and handed on,
  waits at both ends of the Berlin day, another queue's chats, a queue without chats, the report's
  SLA time, the CSV file, and the call reports unchanged. `chat/queuestats_test.go`
  (`TestTheEndOfAChatsWaitFeedsTheQueueChatsReport`) runs the chat service's take, close and hand
  on into the report.
- Unit tests for time zones and summer time, periods, the destination classes, calls at once,
  schedules' next run and period, the event log's watcher and the table writer of `pdfdoc`.
- Browser tests on the seeded server (cmd/devseed, step `reports`): a report with its totals, its
  period and filters, the CSV and PDF export, a schedule's runs, send now, a new schedule and its
  delete, the manager's view, a user without the permission, the event log's filters and the
  retention with its step-up.

## Not built yet

- Call prices and the rate table (REP-23 costs, REP-27): reports count minutes only.
- A call record output that waits for programs to connect (REP-28); files and a TCP address are built
  ([call-records.md](call-records.md)).
- The chat log and chat reports per agent (REP-04, REP-24): only the queues' chats have a report
  (`queue_chats`).
- The per-call activity log of the server (REP-30); the call log's timeline shows a call's steps.
- Charts of the reports, and the sentiment and summaries of 3CX's reports (they come with speech).
  Mail alerts for events are built ([system.md](system.md)).
