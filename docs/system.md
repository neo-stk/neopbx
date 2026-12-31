# System administration

This page is for people who run or work on the server. It describes the console's System page
(`/admin/settings/backup#system-updates`) and its routes: storage and retention, system notifications, the texts of the mails,
and the advanced settings. Updates and the standby server, the page's other two tabs, have their
own pages: [updates.md](updates.md) and [failover.md](failover.md).

The routes are in `console/routes/sysadmin`; the parts in the packages `storage`, `alerts`,
`mailtemplates` and `console/config` (`parameters.go`). Every route needs `server.config`; every
change needs a step-up in a browser and none with an API token (decisions P26 and P43), and goes
into the audit log.

## Storage and retention

`GET /api/system/storage` answers two things.

**The disks.** Each disk the server writes to (the data folder's, and the media folder's and the
backup folder's when they are on other disks) with its size, its free space and a state: `ok`,
`low` below `low_free_percent` free (default 15), `full` below `full_free_percent` (default 5).
`PUT /api/settings/storage` changes the two thresholds. A watcher looks at the disks every minute
and writes each change of state to the event log (`storage.low`, `storage.full`, `storage.ok`);
the system notifications mail the first two. The public test instance's disk once filled up in
17 hours (#576); this is the warning that comes first. `NEOPBX_DISK_EVENTS=off` keeps the
watcher from writing these entries (and so from mailing them) while the page still shows each
disk's state; the test stack sets it because its servers share a disk whose fill level is not
theirs.

**The areas.** Each kind of data with what it takes, its rows and its retention:

| Area | Where it is | Retention, set on |
|---|---|---|
| `database` | The SQLite file with its journal, or PostgreSQL's database size | None |
| `recordings` | `MEDIA_DIR/recordings`, table `recordings` | Settings, Recordings |
| `voicemail` | `MEDIA_DIR/voicemail`, table `voicemail_messages` | Voicemail, the server's settings |
| `fax` | `MEDIA_DIR/fax`, table `faxes` | Settings, Fax |
| `chat_files` | `MEDIA_DIR/chat`, table `chat_files` | Messaging, General: how long messages are kept |
| `backups` | `BACKUP_DIR` | Settings, Backups: the schedule's count and days |
| `prompts` | `MEDIA_DIR/custom` | None |
| `call_journal` | Table `calls` | Settings, Calling |
| `event_log` | Table `event_log` | Logs, Retention |

Each area's retention is the setting of the part that owns it; this page reads it and links to
the page that changes it (`settings_path`). The folders are measured every 30 minutes, or now with
`POST /api/system/storage/measure`.

The recording part stops new recordings when its disk has less free space than its
`min_free_bytes` (500 MB by default) and mails the admins; that is 3CX's disk protect mode.

## The clock

Call records, certificates, sign-in codes and signed requests between servers need the right time.
The server asks the servers of `NEOPBX_NTP_SERVERS` every hour, and every five minutes while the
clock is wrong: further off than `NEOPBX_NTP_MAX_SKEW_MS` (2000). Each question carries a number by
chance that the answer has to send back. All servers are asked at the same time, and the answer nearest
to the server's own clock counts: a time server that is wrong itself raises no alarm. When none
answers, the operating system's word that it keeps its clock right counts as `ok`, with `os` as the
time server and no offset. After a SIGHUP with other servers or another largest offset the clock is
checked at once. `NEOPBX_TIMESYNC=off` ends the check. The result is

- on Admin home while the clock is wrong, and under More system settings;
- `GET /api/system/clock` (`neopbx server clock`): `ok`, `wrong`, `unknown` (no time server
  answered) or `off`, the offset and the time server;
- `clock` in `GET /api/health`, without changing its `status`;
- `clock.wrong` and `clock.ok` in the event log, the first of them mailed;
- the metrics `neopbx_clock_offset_milliseconds` (positive when this server is behind), NaN while no
  time server answered, and `neopbx_clock_ok`, NaN while the operating system does not say that its
  clock is right either.

## System notifications

The server mails its admins about events of the event log. Each topic is a set of event codes:

| Topic | Event codes | On by default |
|---|---|---|
| `trunk_down` | `trunk.down` | yes |
| `asterisk` | `asterisk.lost` | yes |
| `disk` | `storage.low`, `storage.full` | yes |
| `recording_storage` | `recording.storage_full` | no: the recordings mail their own notice |
| `call_records` | `call_records.failing`, `call_records.dropped` ([call-records.md](call-records.md)) | yes |
| `clock` | `clock.wrong` | yes |
| `certificate` | `certificate.order_failed`, `certificate.warning`, `certificate.expiring`, `certificate.authority_expiring` | yes |
| `backup_failed` | `backup.failed` | no: the backup part mails failures itself |
| `attack` | `security.address_blocked` | no: the attack protection mails its own notice |
| `updates` | `update.available`, `update.rolled_back`, `update.failed` | yes |
| `failover` | `failover.sync_failed`, `failover.active_down`, `failover.took_over`, `failover.takeover_failed` | yes |
| `accounts` | `accounts.directory_disabled`, `accounts.directory_check_held`, `accounts.directory_unchecked`, `accounts.linked_phones_kept` | yes |

The settings (`GET` and `PUT /api/settings/alerts`, server_config `alerts.settings`): which
topics are on, whether the active owners and system admins with a mail address get them, up to
ten more addresses, and `interval_minutes` (5 to 1440, default 60), the least time between two
mails about the same event code. Events that come within the interval stay in the event log only.

The notifier (package `alerts`) follows the event log by its ids every 30 seconds, so it mails
what the parts already write there and needs no hook in them. Its first run only notes where the
log is, so a new server does not mail old events. Each mail goes through the mail queue in the
recipient's language (an extra address gets the server's default language), with the event's
sentence, its time and a link to the event log. `POST /api/settings/alerts/test` queues a test
mail to every recipient. Nothing goes out while the server has no mail settings.

## The texts of the mails

Every mail is written from the keys `server.mail.*` of the language files and laid out by
`console/brandmail`, one layout for all ([mail.md](mail.md)). An admin can change those texts per
mail and language:

- A template is a group of keys: `server.mail.<name>.*` for one mail (`welcome`, `voicemail`,
  `system_alert` and the others), and `common` for the keys every mail shares (the greeting, the
  footers, the labels of facts). The list names a template by its mail's subject in the chosen
  language; `common`, `live_chat` (two mails: the visitor's message to the company and the
  transcript to the visitor) and `fax_forwarded` (whose subject is a received fax's) have a title
  of their own.
- A changed text may use only the `{variables}` its default text uses (in that language or in
  English), so a mail never shows a placeholder nothing fills. An empty text goes back to the
  default.
- The changed texts are a row of server_config per language (`mailtemplates.<lang>`). At the
  start and after each change they go to the language bundle (`i18n.Bundle.SetOverrides`), which
  uses them before the file's text of that language. Other languages keep their own texts.
- `POST /api/mail-templates/{name}/preview` lays the mail out with the texts given and sample
  values (the invented company Fernhill IT, numbers from +49 30 23125xxx), without saving or
  sending.
- The mails of signing in are every template but `voicemail`, `voicemail_quota`, the `fax_*`
  mails, `live_chat`, `chat_waiting`, `backup_failed`, the `queue_*` mails to queue supervisors, `recording_storage`,
  `system_alert` and `test`, so a mail
  added later counts as one; `common` does too, as every mail uses it. Their texts carry no link of
  their own (decision P148a): a text with a web or mail address, a host name, an IP address or a
  link is refused with 400 `mail_template_link`, whoever saves it. The server puts in the one link
  such a mail has, to its console address. A text with a link saved before this rule is not used:
  the mail uses its default, the template shows no change, and the next save drops it.
- An API token changes the texts of sign-in mails only while **API tokens may change sign-in and
  mail server settings** is on, and else gets 403 `token_sign_in_settings_off`; each change by a
  token is mailed to every active owner ([identity.md](identity.md#routes)). The other mails' texts
  a token with `server.config` changes as before.

| Route | What it does |
|---|---|
| `GET /api/mail-templates?lang=` | The mails, with how many texts are changed in the language |
| `GET /api/mail-templates/{name}?lang=` | Each text with its default, its change and its variables |
| `PUT /api/mail-templates/{name}` | Change texts of one language (`lang`, `texts`) |
| `DELETE /api/mail-templates/{name}?lang=` | Take back every change of the mail in the language |
| `POST /api/mail-templates/{name}/preview` | The mail with sample values |

The sender's name and address are the mail settings' (Settings, Mail).

## Advanced settings

`GET /api/system/parameters` lists every documented setting (`config.Settings`, the table of
[server.md](server.md) "How to add an environment variable") with:

- its value now, and where it comes from: `saved` (a console page saved it, and it wins),
  `environment` (the variable or the env file), or `default`;
- `restart`: true for every setting only the environment sets, because the server reads them at
  its start; a saved setting applies as its page says;
- `saved_key`, the server_config key of a saved setting;
- `secret`: the secret, tokens and the database address show only whether they are set.

`?q=` searches the name, the saved key and the text; `?source=` keeps one source. The list is
read only: environment settings are changed in the env file (`NEOPBX_ENV_FILE`) and take a
restart, saved settings on their pages. The texts (`about`) are the English lines of the settings
table, as the env file template has them; they are not translated yet
(#606).

This is NeoPBX's form of 3CX's parameters table. NeoDesk's `advancedconfig` edits configuration
files on disk; NeoPBX does not copy it, because the native install's unit cannot write its env
file and every setting a console page can change is already saved in the store.

## Tests

- `storage/storage_test.go`: the areas, their sizes, rows and retentions; the disk states under
  the thresholds; the watcher writes each change once.
- `console/sysadmin_alerts_routes_test.go`: a topic mails once per interval, a topic that is off
  and an event of no topic mail nothing, the first run mails no old events, the settings refuse
  what does not check, the test mail, the storage routes, the advanced settings and the standby
  routes.
- `mailtemplates/mailtemplates_test.go` and `console/sysadmin_mailtemplates_routes_test.go`: the
  templates, the variables rule, a changed German text goes out in German mails only and back to
  the default after a reset.
- `console/config/parameters_test.go`: sources and secrets.
- `web-ui/tests/unit/system`: the page's logic and each tab against answers recorded from a
  seeded server; `web-ui/e2e/system/system.spec.ts`: every tab in a browser against the test
  stack.

The test stack's seed (`cmd/devseed`, step `system`) saves the notifications with every topic off
and the extra address `it-alerts@fernhill.example`, so a server of the stack mails nothing by
itself, changes the German heading of the system alert mail, and writes two disk events.
