# Call record output

The server can write a record of each call that ends to a file, to a file per call or to a TCP
address, for billing and other programs (often called CDR). It is off on a new server. Package
`neopbx-server/cdr` writes the records, `console/routes/callrecords` is its API, and the settings are
in the console under Settings, Logs, **Call record output**.

## What goes out

Every call that ends while the output is on, once, a few seconds after its end. Left out are dial
codes and pickup codes that found nothing, as in the reports, and the calls of supervisors who listen
in. With a department set, only that department's calls go out; in multi-company mode that is how an
output holds one company's calls.

A record is read back from the journal the way the call log reads it (`calling.CallsByID`), so it
holds nothing the call log does not. **A call to a help line reads `Help line` in place of the number**
(decision P86), with `help_line` true; the number itself is stored nowhere. Emergency numbers stay
readable. The number a caller hid is not among the fields.

The administrator picks the fields and their order. `available_fields` of
`GET /api/settings/call-records` lists them: `id`, `started_at`, `answered_at`, `ended_at`,
`direction`, `from_number`, `from_name`, `to_number`, `to_name`, `answered_extension`, `department`,
`trunk`, `did`, `caller_id_presented`, `ring_ms`, `talk_ms`, `outcome`, `ended_by`, `cause`, `kind`,
`anonymous`, `emergency`, `help_line` and the ids of the department, extensions, trunk and rules.
Times are RFC 3339 in UTC with milliseconds, durations whole milliseconds.

## Formats

There are two, and both are one record per line:

- **CSV** for billing programs and spreadsheets: the values in the order of the fields, UTF-8, quoted
  as RFC 4180 says. Each file begins with a line of field names; a socket sends none. Text that a
  spreadsheet would read as a formula gets a single quote in front, as in every export; a phone
  number stays as it is. A line break in a name becomes a space.
- **JSON** for programs of your own: an object per line (JSON Lines) with the names in it, times and
  empty values as `null`.

## Files

Files go into `call-records` in the server's data folder and nowhere else. The setting takes a file
name without a folder or an ending, and every access goes through an `os.Root`, so no name and no
link in the folder leads out of it.

- **One file** (`calls.csv`): at `max_file_mb` (10), or when a call comes that started more than a day
  before or after another in it, it is renamed to `calls-<time>.csv`, with the time its last call
  started, and a new one begins. So does the first record after a start of the server or a change of
  the settings. A program may move or delete the file at any time; the next record begins a new one.
- **A file for each call** (`<start>-<call id>.csv`): written as `.part` first and renamed when it is
  complete, so a program that fetches the files never sees half of one.

All files together take at most `max_total_mb` (1000) and number at most 100,000: the oldest are
deleted first.

**The files follow the call journal's retention** (Settings, Calling; 365 days by default), counted
from the call's start as there. `keep_days` sets a time of their own for a billing system that needs
the records longer (or shorter); 0, the default, follows the journal, and a journal that keeps every
call keeps every record. The server looks once an hour, and when the settings change, also while the
output is off or goes to a TCP address. While the journal's setting cannot be read, neither the files
nor the journal's calls are deleted.

A file goes as a whole, once every call in it is past its time. It is not rewritten to take out the
old ones: a program that fetches the files would take the changed file for a new one and bill its
calls again. Since a file holds the calls of at most a day, a record stays up to a day longer than the
journal keeps its call; a file for each call goes with its call.

## A TCP address

The server connects to the address and sends each record as a line over one connection that stays
open. It is encrypted with TLS (1.2 or newer), and the other side's certificate is checked against the
authorities the server trusts, or against the one given in the settings. Without TLS, records go only
to the server itself (a loopback address, checked again once the connection is up), unless **Send
unencrypted to another machine** is on.

The address may be public, in the office network or this server itself. No records go to a cloud's metadata service, to a link-local or
to a multicast address (package `ssrfguard`): with 400 `call_records_address_refused` when it is saved, and with each connection, so
also when a name leads there. A saved address of that kind stops the output, and Admin home says why. Changing it keeps the calls
that wait, switching the output off forgets them. `POST /api/settings/call-records/test` opens the connection and
closes it without sending a record.

The server does not listen for programs that want to connect to it: such a port would hand every call
to whoever reaches it.

## A target that does not answer

The journal puts each ended call into the table `cdr_queue` in the same transaction as the call, and a
job takes them from there. Calls and the journal never wait for the target. While it fails, the calls
wait in the table, also over a restart, and the server tries again after 2 seconds, then less often,
up to once a minute.

At most 100,000 calls wait. Beyond that the oldest are dropped and counted, also when the target works and takes records more slowly
than calls end. **Admin home** shows an
item as soon as one was dropped, or when the target has failed for five minutes, and at once for an address that is refused.
The event log says the same (`call_records.failing`, `call_records.dropped`, and `call_records.ok` when records go out again), and the
system notifications mail the first two, unless their topic **Call records are not written out** is off
([system.md](system.md)). Each comes once per outage and at most once an hour, also for a target that goes up and down
and over a restart of the server (`cdr/alarm.go`). They hold the reason and how many calls wait, never a record. **Send again** puts
the dropped ones back into the queue; they are in the journal as long as it keeps them. Switching the
output off forgets what waits.

A record is marked after it went out. A server that stops between the two sends that record once
more, with the same `id`. A connection that breaks can lose the records the other side had not read
yet: TCP does not say what arrived.

The server's log names the reason a target fails (`connect_failed`, `tls_failed`, `plain_refused`,
`address_refused`, `write_failed`, `folder_failed`) with the address, never a record.

## The API

All of it needs `server.config`, which only a role of the server has; changes, the test and sending
again need a step-up from a browser session. An API token has no step-up to give, so it cannot change
where the records go (to or from a TCP address, its host, port, TLS, certificate authority and the
switch for unencrypted records) and tests the saved target only: 403 `call_records_target_token`. Nor
can it make files go sooner, by fewer days (`keep_days`, with 0 counted as the journal's) or a smaller
`max_total_mb`: 403 `call_records_keep_token`, since a record is gone for good once the journal has
deleted its call too.
Changes are in the audit log: `call_records.target_changed` with the target before and after,
`call_records.settings_updated` for every other setting, `call_records.resent`.

| Route | Command |
|---|---|
| `GET /api/settings/call-records` | `neopbx call-records settings` |
| `PATCH /api/settings/call-records` | `neopbx call-records update-settings` |
| `POST /api/settings/call-records/test` | `neopbx call-records test` |
| `POST /api/settings/call-records/resend` | `neopbx call-records resend` |

```sh
neopbx call-records update-settings --mode file --format csv --enabled
neopbx call-records test
```

## Tests

`go test ./cdr` covers the help lines in every mode, format and field, the departments, the folder,
rotation, size and age, a dead target, TLS, the addresses no records go to, the events of an outage, and that a target
that hangs holds up no call; `go test ./console -run CallRecordOutput` the permission,
the checks, the audit log and Admin home.
