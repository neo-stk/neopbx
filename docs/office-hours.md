# Office hours

Office hours say when calls are taken. A schedule has weekly hours, breaks, holidays of its own,
public holiday sets, open days with their own hours and a time zone, and someone can open or close it
by hand. DIDs, inbound rules and IVR menus follow a schedule and send calls elsewhere while it is not
open. A schedule has no number: things point at it by id. An emergency call never asks office hours.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/schedules` | The model, the state at a moment, the public holiday sets (`schedules/holidays/*.json`), the store and the feature codes |
| `neopbx-server/console/routes/officehours` | The API |
| `neopbx-server/engine` (`hours.go`) | `engine.Hours`, `engine.HoursSource` and `Call.Hours`, which every feature uses |
| `web-ui/src/routes/(console)/office-hours` | The console page |

## A schedule

| Member | What it holds |
|---|---|
| `name`, `department_id` | A schedule belongs to a department; the permissions reach it there |
| `time_zone` | An IANA zone; empty takes the department's zone, then the server's (`NEOPBX_TIMEZONE`) |
| `department_hours` | The department's own office hours. A department has at most one; marking a second takes the mark from the first |
| `code` | 1 to 4 digits for the feature codes, unique on the server; empty for none |
| `hours`, `breaks` | Ranges of a weekday, `{"day": "monday", "start": "08:00", "end": "17:00"}`. `24:00` ends a day; a range over midnight is two ranges. Ranges of one day do not overlap |
| `holidays` | Days of its own: `name`, `date`, `end_date` for a run of days, `yearly` for every year on the same month and day (a yearly run may cross New Year), `prompt` for what an IVR menu plays on it before the call goes on: an announcement's key or a prompt |
| `holiday_sets` | Ids of public holiday sets, at most 10 |
| `open_days` | Days with hours of their own, such as one Saturday before Christmas: `name`, `date`, `end_date` and `yearly` as for a holiday, and `hours`, one or more `{"start": "09:00", "end": "14:00"}` that hold on each of its days. At most 200, and no two on one date (`schedule_open_day_twice` names both) |
| `override` | The state set by hand, with `until` (null: until taken back), `set_at` and `set_by` |

## The state at a moment

`Schedule.StateAt` answers, in this order:

1. an override that has not ended: its state (`open`, `closed`, `break` or `holiday`);
2. an open day on the local date: `open` during its own hours and `closed` for the rest of the day.
   The weekly hours, the breaks and a holiday on that date do not count;
3. a holiday of its own or of a public set on the local date: `holiday`, with the holiday's name;
4. a break whose range holds: `break` (a break counts whenever its range holds, also outside the hours);
5. office hours whose range holds: `open`;
6. otherwise `closed`.

A date starts and ends at midnight in the schedule's zone, and times are read on the clock there, also
on the days it changes. A yearly day or run comes back on the same month and day, also over New Year.
In a year without 29 February, a day or run that starts on it starts on 1 March, and a run that ends on
it ends on 28 February.

The API adds when the state changes next (`until`) and to what (`next`), looking up to eight days
ahead, and the name of the open day that decides today (`open_day`). The engine asks
`schedules.Store.HoursState`, which answers from memory and reads the table again after a change
(`calling.Store.Changed`).

## Public holiday sets

Each set is a JSON file in `neopbx-server/schedules/holidays/`: an id (`de-by`), the country, a
region, names, the sets it includes, the sources (the law it follows) and its holidays. A
holiday's rule is a fixed date, days from Easter Sunday, the nth weekday of a month (`-1` for the
last; `first_if` for Ireland's February holiday, which is 1 February when that is a Friday), or the
weekday before a date (Buß- und Bettag). `from` and `until` limit the years, and
`observed` moves a day on a weekend (`nearest_weekday` for the United States, `next_weekday` for
the United Kingdom, `sunday_before` for King's Day in the Netherlands).

Every country a server can be in has a nationwide set, and new office hours start with it. Germany
has one more for each of the 16 states (`de-bw` to `de-th`, each including `de`). The United Kingdom
has one each for England and Wales, Scotland and Northern Ireland (`gb-eaw`, `gb-sct`, `gb-nir`,
each including `gb`, the days all of them keep). Switzerland's set holds the days most cantons keep,
and Spain's the days every autonomous community keeps, because the communities choose theirs anew
every year. Holidays that hold in some communities only
(Corpus Christi in Saxony and Thuringia, Augsburg's peace festival) are left out and named in the
set's source; add them to a schedule as its own holidays. `GET /api/holiday-sets` answers
the server's country as `country` so the console lists its sets first. Another country is a new file;
the loader checks every file, and `TestEveryCountryAServerCanBeInHasPublicHolidays` fails when a
country of the number plans has none.

## Following office hours

DIDs, inbound rules and IVR menus have the same four members (`calling.OfficeHours`):
`schedule_id`, `closed_destination`, and `break_destination` and `holiday_destination`, which take
the closed destination when they are null. A destination needs a schedule (`schedule_invalid`).

| Record | While open | Otherwise |
|---|---|---|
| DID | its destination (after its inbound rules) | the destination of the state, if it has one |
| Inbound rule | its destination | the destination of the state; without one the rule does not apply and the next rule or the DID decides |
| IVR menu | the menu plays | the call goes to the destination of the state without a greeting; without one the menu plays anyway. A holiday with a `prompt` plays it first. A holiday of a public set has none: add one of the schedule's own on the same day |
| Extension | its status and exceptions may follow the office hours marked as its department's own ([forwarding.md](forwarding.md#exceptions)) | |

Each check of office hours is a journal segment of the call: kind `hours`, target `schedule` and
its id, result the state. A schedule that cannot be read counts as open, and the engine logs a
warning.

## Open or close by hand

`PUT /api/schedules/{id}/override` with `{"state": "closed", "until": null}` holds a state until it
is taken back (`DELETE /api/schedules/{id}/override`) or until `until`. The console offers an hour,
four hours, until midnight in the schedule's zone, and until taken back.

A schedule with a code also takes dial codes, dialled from a phone of an extension whose account
holds `officehours.override` in the schedule's department. They are rows of the dial code table
([forwarding.md](forwarding.md#dial-codes)), changed or switched off on the Dial codes page:

| Code by default | Feature | What it does |
|---|---|---|
| `*51*<code>` | `officehours.open` | open until taken back |
| `*52*<code>` | `officehours.closed` | closed until taken back |
| `*53*<code>` | `officehours.resume` | follow the schedule again |

Before #395 they were fixed at `*31*`, `*32*` and `*33*`; an update moves them to these.

The codes act only for the extension whose own phone dials them, on a call that reaches them
directly: a call that was transferred, diverted, forwarded, picked up or parked on the way changes nothing,
and the caller hears "You are not allowed to use this feature". The call is answered and ends at
once; a caller who may not is refused with cause 21. The audit
entry names the account and the extension. The engine's directory knows the codes
(`schedules.CodeNumbers`); their destination kind is `schedule_override`.

## The API

| Route | Permission |
|---|---|
| `GET /api/schedules`, `GET /api/schedules/{id}`, `GET /api/schedules/{id}/holidays?year=` | officehours.view |
| `POST /api/schedules`, `PATCH /api/schedules/{id}`, `DELETE /api/schedules/{id}` | officehours.edit |
| `PUT /api/schedules/{id}/override`, `DELETE /api/schedules/{id}/override` | officehours.override |
| `GET /api/holiday-sets`, `GET /api/holiday-sets/{id}?year=` | officehours.view |

A schedule answers with its state now (`state`), and one schedule also with what follows it
(`used_by`: DIDs, inbound rules, IVR menus, live chat widgets, queues, ring groups and SMS numbers). Office hours something still
follows cannot be deleted (`schedule_in_use`), and in multi-company mode they do not move to a
department of another company while something of their company follows them
(`used_by_another_company`). `GET /api/schedules/{id}/holidays` leaves out a date with an open day. The audit
actions are `schedule.created`, `schedule.updated`, `schedule.deleted`, `schedule.override_set` and
`schedule.override_cleared`; `schedule.updated` names the members that changed. The command line has the
group `office-hours`, where `--open-days` and `--holidays` take JSON; DIDs and inbound rules
take `--schedule`, `--closed-destination`, `--break-destination` and `--holiday-destination`.

## The console

Office hours (`/admin/incoming-calls/office-hours`) lists the schedules with their state. A schedule's page has the
state with Open now and Close now, the settings, the week grid (two time fields per range, a bar
per day, a menu per day to copy it to the weekdays or the week, or to clear it), the holidays and open
days of its own in one list, the public holiday sets by country, the holidays of a year as they fall, and what follows the
schedule, where Send a number by these hours puts a DID or an inbound rule on the schedule. A new open
day starts with the next Saturday and the hours of the first weekday that has some.

## Tests

```sh
cd neopbx-server
go test ./schedules/ ./engine/ -run 'Hours|Holiday|OpenDay|NextChange|Override|Feature|Store'
go test ./console/ -run OfficeHoursRoutes
go test -tags calls -run TestClosedOfficeHoursSendAnOutsideCallerPastTheMenu ./calls/
cd ../web-ui && npx vitest run tests/unit/officehours && npx playwright test officehours --project chromium
```
