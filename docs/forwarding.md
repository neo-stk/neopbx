# Statuses and forwarding

Every extension has a status, and each status says what happens to a call: whether the devices
ring and for how long, whether the mobile rings too, and where the call goes when nobody answers,
when the extension is busy and when no device is online. Exceptions come first and send some
callers somewhere else. This page describes the model, how the call engine applies it, the dial
codes, the API, the command line and the console pages.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/forwarding` | The model, the store, the engine side (the ring application, the destination kinds `external_number` and `my_mobile`), the status dial codes, the schedule job |
| `neopbx-server/console/routes/forwarding` | The API |
| `neopbx-server/engine` (`dialcodes.go`, `forward.go`) | Dial codes in the engine (`engine.DialCodes`), the forward count with loop protection, the busy check |
| `web-ui/src/lib/forwarding`, `web-ui/src/routes/(console)/status*` | The console pages |

## Statuses

There are five statuses: `available`, `away`, `dnd` (do not disturb) and two of one's own,
`custom_1` and `custom_2`. The console calls the last two Lunch and Business trip; the server
renames them for everyone (`/api/status-settings`) and each extension for itself (its forwarding
settings). Busy is no status: while an extension is on a call, the API answers `on_call: true` and
the console shows it as busy.

A status may carry a message (up to 120 characters) and an end. A status with an end is temporary:
`until` says when it ends and `revert_to` what follows (by default the status before). The engine
follows the end at once; the job of the store writes the new status within 20 seconds, with an
audit entry by the system and the bus event, unless someone set another status since: that one
stays. Until the job wrote it, `GET /api/statuses?status=` lists the extension under the status it
shows, the one that follows. A status set by a dial code holds in the engine from the moment it is
dialled, also when the engine reads the statuses again before its write commits.

A status changes in four ways, and each sends the bus event `extension_status_changed` with
`extension_id`, `department_id`, `status`, `message`, `until` and `by`:

| By | How |
|---|---|
| `api` | `PUT /api/extensions/{id}/status`, the console, `neopbx statuses set` |
| `dial_code` | A device dials a status code (below) |
| `schedule` | An entry of the extension's status schedule |
| `expiry` | A temporary status ended |

## What a status does

Each extension has a profile per status; a status without one has the defaults of
`forwarding.DefaultProfile`.

| Field | Meaning | Default |
|---|---|---|
| `no_answer_seconds` | How long the devices ring before the call counts as not answered; 0 takes the extension's ring time (`ring_seconds`), else 30 seconds | 0 |
| `ring_devices` | Ring the extension's devices; off sends every call to the no-answer rule at once. Do not disturb never rings them | on, off for `dnd` |
| `ring_mobile` | Ring the mobile number together with the devices; a queue that rings mobiles does too ([queues.md](queues.md)) | off |
| `accept_multiple_calls` | Ring while the extension is on a call (call waiting); off takes the busy rule | on, off for `dnd` |
| `push` | A call wakes the sleeping phone app and reaches browsers without an open tab (below) | on, off for `dnd` |
| `ignore_ring_group_calls` | Ring groups leave the extension out (do not disturb always does) | off |
| `queues` | What a change to this status does to queue logins: `keep`, `log_in`, `log_out` (see below) | `keep`, `log_out` for `away` and `dnd` |
| `forward` | The rules: `no_answer`, `busy`, `unregistered`, each with a target for `internal` and for `external` callers | none |

With `push` off a call leaves the person's sleeping phone app and closed browsers out, whether it
comes to the person, to a ring group or to a queue; devices that are connected ring as before. The
call engine asks `forwarding.PushOff` before it offers a device a wake (`engine.Config.PushOff`), and
the browser pushes ask the same (`webpush.Notifier.SetPushOff`). A call that may be the emergency
service calling back is never kept away (next section).

### A call-back after an emergency call

For 60 minutes after an emergency call, an outside call to its department may be the emergency
service calling back (`engine.Call.MayBeCallBack`, the rule of the longest incoming call, #2581).
When the emergency call showed the server's emergency number or a line's main number, every outside
call to anyone counts. The time runs from the end of the emergency call, and a call that came in
within it stays a call-back however long it waits or whoever it is handed to, also joined into
another call, until its outside caller leaves: what goes on without them is an ordinary call.

Such a call rings every device of the person, whatever they set: do not disturb, a status that rings
no device, push off, no second call and the exceptions do not hold it back, as an extension's call,
as a member of a ring group ([ring-groups.md](ring-groups.md)) and as a person someone adds to the
call ([transfers.md](transfers.md)). A ring group still passes a member who is in a call. The mobile
number follows the status as ever. After the ring time the no-answer rule takes the call as any other.

A person who is on an emergency call themselves is not rung: while it goes on, every call to them, from
outside or from a colleague, takes their busy rule, whatever their status says about a second call, and
nobody can add them to one.
Answering it would put the emergency call on hold. Everyone else rings.

The catch: nobody can tell the emergency service from any other caller, so for that hour every
outside call to the department, or to everyone, rings through do not disturb. Calls between
colleagues do not. Queues keep to their agents' log-ins: do not disturb logs an agent out by default,
and a logged-out agent is not rung for a call-back either ([queues.md](queues.md)).

The web caller and the phone app learn of such a call from `may_be_callback` of `GET /api/me/calls`:
**Transfer** and **Add person** then let people pick a colleague in do not disturb. Transfer now hands the call
over and Add to call goes through `POST /api/calls/{id}/add`, so the phone system rings the colleague for the
outside call. **Ask first** stays off for them: it is a call between colleagues, which do not disturb refuses.

A target is a destination `{kind, id}`. The kinds are those of `calling.Kinds` (now `extension`),
and three this part adds:

| Kind | Id | What happens |
|---|---|---|
| `external_number` | the number, E.164 | The call goes out through the trunks (below) |
| `my_mobile` | the extension | The mobile number of the extension rings |
| `busy` | none | The caller hears busy (cause 17); only in rules, not in exceptions |

A missing target forwards nowhere: the call ends with the condition (`no_answer`, `busy`,
`unavailable`). An external caller is a call that came in through a trunk; every other call is
internal.

### My mobile and rebound

`mobile_number` is stored in E.164 (people type it as they dial it). With `mobile_confirm` on,
the mobile hears a tone (2400 Hz) when it answers and takes the call with 1; any other key, or 15
seconds of nothing, counts as not answered. That keeps a mobile's own voicemail out of the call.
The tone becomes a spoken prompt once the prompt sets exist.

### Call forwards

A person has three call forwards that lie over the exceptions and the rules above and hold in every
status until they are switched off (table `call_forwards`, #3187):

| Case | Takes |
|---|---|
| `all` | every call, before the exceptions and the status |
| `no_answer` | the calls nobody answers, in place of the status's no-answer rule for every caller; also those that find no device online, unless the status has a rule for that |
| `busy` | the calls that find the extension busy or that it declines, in place of the busy rule |

Each is on or off and keeps its number while it is off. The target is another extension or an
outside number, typed as people dial it. `forwarding.ResolveForward` reads it as the extension would
dial it: a number its barring, the block lists or the outbound rules do not let it call is refused
(`forward_target_barred`), as are emergency numbers, also those of another country behind its code
(`+43133`), help lines, the own number and every other number
of the phone system (`forward_target_invalid`). The call then goes through the same checks again, as
any forward does.

A forward that cannot take a call (two people forward to each other, the caller may only call inside, a
call limit, no line, a target that is gone) leaves it as without the forward: all calls take the
exceptions and the status, unanswered and busy ones the status's rule. The log says why.

With `all` on, the one the calls go to still reaches the person, by calling them or by transferring a call
back: the devices ring. A call
that may be the emergency service calling back rings them too, and an emergency number a phone dials
is never read as a dial code, so a forward changes nothing about a 112 call. Ring groups and queues go
on ringing the person's devices, as they do past the status rules.

They are set by dial code (below), on the extension's forwarding page, with `PUT
/api/extensions/{id}/forwarding/calls/{case}` and with `neopbx forwarding calls`. The web caller and the
apps show each forward that is on with its number and switch it off with one tap. A change is
published as `extension_forward_changed` on the bus and as `extension.forwarding` on the live socket,
which names the extension and not the number.

### Exceptions

Exceptions come before the status rules, in their order. One takes a call when its caller pattern
matches the caller (the extension number for an internal caller, the E.164 number for an outside
one; `anonymous`, `*`, or digits with a `*` at the start or the end, in any form a block takes:
`040*` and `+4940*` are the same pattern), its `did` is the number the
call came in on (or empty), and the time lies in its `hours` (ISO weekdays, `from` and `to` as
`HH:MM`, in the zone of the extension's department; `to` before `from` runs past midnight).

Instead of days and times an exception can follow the office hours of the extension's department (the
schedule marked as the department's own): `hours.when` is `office_hours`, `out_of_office` (outside them
and on holidays), `break` or `holiday`. With `hours.skip_holidays` days and times leave the holidays of
those office hours out. Both need office hours of the department (`department_hours_missing`); when they
are gone later, an exception that follows them takes no call.

With `rebound` the extension rings when nobody answers where the exception sent the call: by its status
and rules of then, past the exceptions, and before voicemail. When the one it went to sent it on with a
rebound too, their extension rings first. A person who answers, a transfer and a parked call
end it; a server restart does not.

A destination is any place of the phone system: `GET /api/extensions/{id}/forwarding/targets` lists the
queues, ring groups, IVR menus, call flows, fax boxes and other numbers for whoever may change the
extension's rules. A rule that newly names one the list does not offer is refused
(`forward_target_invalid`); one the rules had already stays. The same holds for a person and a mailbox:
the account names people of the departments that list covers and its own extension, and besides the
mailboxes there those it reads (`voicemail.view`, `voicemail.edit`, its own, a shared one it is a member
of); the list has those too. `kind`, `q` and `ref` (`kind:id`, repeated for more) narrow it. Whoever may only read
the rules gets the places the rules name, asked for with `ref`, and no others.

### The status by office hours

`office_hours` of the forwarding settings changes the status with the department's office hours: `open`
when they begin, `break` for a break, `closed` when they end and on holidays (`enabled`; by default
available, away and do not disturb). The job sets a status only when the state of the hours changes, so
one set by hand holds until the next change. A temporary status holds until its end, and the status of
the hours follows. `NEOPBX_STATUS_SCHEDULE=off` stops this too.

### The status schedule

An entry changes the extension's status at a time of the week, in the zone of the department (the
server's when the department has none). An entry runs once per minute it names.
`NEOPBX_STATUS_SCHEDULE=off` stops the schedule: no entry changes a status, and temporary statuses
still end. The test stack sets it, so a run gives the same answers at every hour.

## How the engine rings an extension

`forwarding.Register` replaces the `extension` resolver of `engine.Destinations`, so every way a
call reaches an extension (a dialled number, a DID, an inbound rule, a trunk's default, another
forward) rings it by its status:

A call that may be the emergency service calling back skips steps 1 and 3 and rings the devices in step 4
whatever the status says, except for a person who is on the emergency call. When whoever has the
extension now is on an emergency call of their own, only the devices of the person who made the first
call ring (`engine.Call.CallBackDevices`); when none of them takes it, the busy rule follows.

1. The call forward for all calls, when it is on. Then the exceptions, in order. The first that matches forwards the call (segment `forward`, result
   `exception`); with `rebound` the call comes back when nobody answers there.
2. The status now (a temporary status that ended counts as its successor) and its profile.
3. Busy: with `accept_multiple_calls` off and the extension on another call, the busy rule. A
   call for a person on an emergency call always takes it.
4. The devices that are online ring for the status's time, and the mobile with them when
   `ring_mobile` is on. A segment `ring` opens for the extension.
5. The first device or the mobile to answer takes the call; the others stop.
6. Nobody answers in time: the no-answer rule. Every device busy or declining: the busy rule. No
   device online: the unregistered rule. Do not disturb, and a status with `ring_devices` off,
   take the no-answer rule at once.

Each forward adds a segment `forward` for the extension that forwarded, with the condition as its
result (`no_answer`, `busy`, `unregistered`, `exception`, `all`), and the target opens its own segments:
`ring` for another extension, the trunk's `ring` and `talk` for an outside number.

### Forwards to the outside world

A forward to `external_number` or `my_mobile` is placed as if the forwarding extension dialled the
number: `engine.Decide` with its barring (`outbound_calls`), the block lists, the refused ranges,
its department's outbound rules and the trunks its department may use, and the call limits. When
an extension called, that caller must be allowed to reach the number too, so a forward never opens
what barring or a block closes. A meeting's dial-out counts as a call of the extension it dials for
(`engine.Call.CallerExtensionID`). A forward never makes an emergency call, and the store refuses an
emergency number as target or mobile number with `forward_target_emergency`, and a help line with
`forward_target_help_line`. A forward that may not go out ends the call:
`barred`, `blocked` or `no_route`.

What the call shows, our number or the caller's, is in [calling.md](calling.md#what-a-forwarded-call-shows).

### Loops and depth

`Call.Forward` counts forwards per call. A forward to a destination the call was at before is
refused (segment result `loop`), and a call ends after `engine.MaxForwards` (5) forwards (`limit`).
The call then ends with the outcome of the condition that forwarded it.

## Dial codes

Dial codes are data: the table `feature_codes` holds a code and a feature per row, and does not
depend on the country. Each feature adds its codes in its own migration and registers a handler
with `engine.DialCodes.Handle`; a code may take an argument (the digits after it). An emergency
number and a number with the anonymous prefix are never dial codes.

| Code | Feature |
|---|---|
| `*30` | `status.available` |
| `*31` | `status.away` |
| `*32` | `status.dnd` |
| `*33` | `status.custom_1` |
| `*34` | `status.custom_2` |
| `*35` | `status.dnd_toggle`: do not disturb on, or back to available |
| `*21*`, `#21` | `forward.all`, `forward.all_off`: the call forward for all calls ([above](#call-forwards)) |
| `*61*`, `#61` | `forward.no_answer`, `forward.no_answer_off`: the one for unanswered calls |
| `*68*`, `#68` | `forward.busy`, `forward.busy_off`: the one for calls while busy |
| `*20*` | `pickup`: call pickup, followed by an extension's number or alone ([presence.md](presence.md)); the engine runs it itself |
| `*00*` | `park`: parks a call, followed by a slot's number or alone ([parking.md](parking.md)) |
| `*10*` | `park.retrieve`: takes a parked call ([parking.md](parking.md)) |
| `*77*` | `hotdesk`: logs in at a shared phone or out ([hot-desking.md](hot-desking.md)) |
| `*97` | `voicemail.menu`: the dial-in menu of voicemail ([voicemail.md](voicemail.md)) |
| `*88` | `call.take`: brings the person's own call from another of their devices to the phone that dials it ([own-devices.md](own-devices.md#from-a-desk-phone)); the engine runs it itself |
| `*80`, `*81`, `*82` | `monitor.listen`, `monitor.whisper`, `monitor.barge`: followed by an extension's number ([supervisor.md](supervisor.md)) |
| `*4` | `voicemail.leave`: followed by an extension's or a shared box's number, leaves a message there without ringing |
| `*90` | `intercom`: followed by an extension's or a paging group's number, calls it over intercom ([ring-groups.md](ring-groups.md#intercom)) |
| `*51*` | `officehours.open`: followed by a schedule's code, opens its office hours ([office-hours.md](office-hours.md)) |
| `*52*` | `officehours.closed`: followed by a schedule's code, closes them |
| `*53*` | `officehours.resume`: followed by a schedule's code, follows the schedule again |

The codes that switch a call forward on take the number after them, and alone the number used last:
`*21*0171 39200001` sends every call to that mobile, `#21` stops it. So does the on code with the own
extension's number (`*21*201` from 201), for phones whose `#` key sends what was dialled. A person changes their own forwards
this way and nobody else's: the engine refuses these codes to a call that was transferred or placed for
somebody (P147a), and at a shared phone they act for who is logged in. The phone hears the number or that
the forward is off, and without prompts a tone of one second: 1400 Hz for on, 900 Hz for off, 400 Hz for
refused. The call log keeps the code without the number, which may be a help line's. The audit log has the
number and the phone.

#### The phone of an extension without a person

Anybody can stand at a phone in reception, at a door or in a workshop, and calls to an outside number
cost money. So the phone of an extension without a person sends its calls to an extension only, until an
administrator allows more (#3260, `forwarding/nobodysphone.go`):

- **For the server:** `phones_forward_outside` of `PATCH /api/calling/settings`, off at first. It takes
  server.config, and in a browser or app session a step-up to turn it on.
- **For one extension:** `phone_forwards_outside` of its forwarding settings: `server` (at first), `on` or
  `off`. Whoever may change its forwarding may change this, without a step-up.

Everything else stays: the number is read as the extension would dial it, so barred, blocked and emergency
numbers and help lines are refused, and each forwarded call counts against the extension's call limits.

When it ends, by either setting, the forwards to outside numbers that a dial code set at these extensions
are switched off (`call_forwards.by_phone`), each with an entry `extension.call_forward_changed` whose `by`
is `phone_forwards_outside`. Forwards set in the console or through the API stay, and so do those to an
extension. An extension with a person has no such setting: once it gets one, that person's phone sets
every forward. The extension's own choice ends (`server` again) when it gets a person, when its person
leaves, and when it moves to another company.

A shared phone nobody is logged in at reaches only the hot desking code while its `idle_calls` is
`emergency`, whatever is set here. With `all` it dials as its home extension, whose permission counts
([hot-desking.md](hot-desking.md)).

Many networks use `*67*` for busy. NeoPBX does not, because `*67` before an emergency number calls the
emergency services in every country. Installations where one of these codes was taken get theirs switched off
under a spare code (migration 0140).

A phone sends what its own dial plan lets through. The plan NeoPBX sets on a Grandstream DP755 passes
these codes, but its `#` key also sends, so there the own number after `*21*` is the sure way to switch
a forward off. When an admin gives a forward another code that starts with `#`, that plan does not pass it,
and the forward is switched off in the console, the web caller or an app.

Parking, hot desking, intercom and office hours resolve their codes in the engine's directory instead of a handler, because a phone also transfers calls to them; their own settings change the same rows.

Intercom and office hours became rows of the table with migration 0104 (#395), so the one check
below covers every code. A fresh installation gets the codes above. An installation from before
keeps the intercom code people dialled, `*9` or the one saved, and its office hours codes move from
`*31*`, `*32*` and `*33*`, which the status codes `*31` to `*33` start, to `*51*`, `*52*` and
`*53*`; a code another feature already held goes in switched off. `*9` starts the voicemail menu's
`*97`: the engine tells them apart as before (`*9` and an extension's or paging group's number is
intercom, anything else goes on to the other codes), and `GET /api/feature-codes` names such a pair
in `overlaps`, which the Dial codes page shows on both rows until one of them changes.

The console lists them under Call rules, **Dial codes** (`/admin/lines/dial-codes`, route.view):
each code with the feature's name, what dialling it does, and whether it is on, off or calls the
emergency services. The status codes take the status's own name, also the names an admin gave the
two own statuses. Someone who may change the server's settings (server.config) opens a code to
change it or switch it off; the sheet takes what `neopbx dial-codes set` takes and shows the same
refusals.

A status code answers, plays a short tone (1400 Hz) and hangs up; the call is journalled with the
outcome `feature`. An admin changes a code or switches it off (`PATCH /api/feature-codes/{id}`,
server.config); a code starts with `*` or `#`, has 2 to 8 characters, and a new or changed code
may not start another one or be started by one when the shorter of the two takes digits after it
(`feature_code_invalid`). So `*21` can switch a forward off beside `*21*` and a number: the engine takes a
code that is dialled whole first. A phone whose own dial plan sends a finished code at once may send the
shorter one too early; the sheet of the code says so. Switching a code that
overlaps another on or off is not refused for the overlap. The engine reads emergency numbers and the codes that hide or show the caller's number
(`#31#`, `*31#`) before any dial code, so a code is refused (`feature_code_invalid`) when it:

- is an emergency number of the server's country in any of its forms (`*31#112`, for instance);
- takes digits after it (pickup, park, voicemail, listening in, hot desking) and the start of such
  a form: pickup on `#3` would read `#31#112` as a pickup of extension `1#112`;
- is `#31#` or `*31#`, or starts with one of them;
- is the start of `#31#` (`#3`, `#31`), whatever it takes: a phone's digit map cannot tell a
  finished `#31` from the start of `#31#`.

A code saved before these checks, or one a server holds when it starts, never runs as itself: the
emergency number wins. `GET /api/feature-codes` marks it with `emergency_clash`, the Emergency calls
page names it with a link to the Dial codes page, and Admin Home shows the attention item
`dial_code_emergency`, which opens that page, until the code changes there or with `neopbx
dial-codes set`.

## The API

| Route | Who |
|---|---|
| `GET /api/me/status` | the signed-in account's own extension; 404 `no_extension` without one |
| `GET /api/statuses` | the extensions the presence list shows ([presence.md](presence.md#who-may-see-whom)) |
| `GET /api/extensions/{id}/status` | own extension; else those the presence list shows ([presence.md](presence.md#who-may-see-whom)) |
| `PUT /api/extensions/{id}/status` | own extension; else status.edit or extension.edit in its department |
| `GET /api/extensions/{id}/forwarding`, `.../forwarding/exceptions`, `.../status-schedule` | own extension; else status.edit, forwarding.edit, extension.view or extension.edit: whoever sets a status sees where the calls go with it |
| `PATCH /api/extensions/{id}/forwarding`, `POST`, `PATCH`, `DELETE` of exceptions and schedule entries | own extension; else forwarding.edit or extension.edit in its department |
| `PUT /api/extensions/{id}/forwarding/calls/{case}` | as the row above; body `enabled` and, when it changes, `number` |
| `GET /api/extensions/{id}/forwarding/targets` | own extension; else forwarding.edit or extension.edit, and with `ref` whoever reads the rules; the departments the account's directory shows, in multi-company mode the extension's |
| `GET /api/feature-codes`, `GET /api/status-settings` | any signed-in account |
| `PATCH /api/feature-codes/{id}`, `PATCH /api/status-settings` | server.config; a browser session needs a step-up first, an API token does not (#370) |

The forwarding settings carry `updated_at`, their version: when they were last saved (the mobile
number, the status names or a profile), the extension's creation before the first save. A status
change does not move it. `PATCH /api/extensions/{id}/forwarding` with `If-Match` set to that
version is refused with 412 `changed_meanwhile` when someone saved the settings since, an admin
or the person in the web caller; the person page sends it and names what changed (#890). Without
the header a change goes through.

An extension the account may not see answers 404; one it sees but may not change answers 403. Every
change writes an audit entry: `extension.status_changed`, `extension.forwarding_updated`,
`extension.call_forward_changed`, `extension.forward_exception_created`, `_updated`, `_deleted`,
`extension.status_schedule_created`, `_deleted`, `settings.feature_code_updated`,
`settings.status_names_updated`. A change by dial code, in the voicemail menu, by schedule, office hours or expiry is written by the system
with `by` in its details.

The command line has the groups `statuses`, `forwarding` and `dial-codes`:

```sh
neopbx statuses mine
neopbx statuses set 5 --status custom_1 --message "Back at 1 pm" --duration-seconds 3600
neopbx forwarding get 5 --json
neopbx forwarding set 5 --mobile-number "030 23125090" --mobile-confirm true
neopbx forwarding calls 5 all --enabled true --number "0171 39200001"
neopbx forwarding add-exception 5 --caller-pattern "+4940*" --destination '{"kind":"extension","id":"7"}'
neopbx dial-codes set 3 --code "*78"
```

## The console

- **Status and forwarding** (`/phone/status`, every signed-in account): the status with its message and end, the
  form that sets a new one for a while, the call forwards, the rules per status (one tab each), my mobile, the names
  of the own statuses, the exceptions and the status schedule.
- **Statuses** (`/supervisor/live/statuses`, presence.view): who is available, away or busy, filtered by status,
  every 15 seconds. An account with status.edit, forwarding.edit, extension.view or extension.edit opens an
  extension's page (`/supervisor/live/statuses/{id}`), the same parts for that extension.

## Seams for later parts

- **Ring groups** ask `State.IgnoresRingGroups(now)` before they ring a member.
- **Queues** read `Profile.Queues` of the new status on `extension_status_changed` and log the agent
  in or out.
- **Voicemail** registers its destination kind; it is then a target of rules and exceptions at once.

## Tests

```sh
cd neopbx-server
go test ./forwarding ./engine
go test -run TestStatusAndForwarding ./console/
go test -tags calls -run 'TestNoAnswerForwards|TestDoNotDisturbForwards|TestMyMobileRings|TestStatusDialCode|TestAnExceptionByOfficeHours' ./calls/
cd ../web-ui && npx vitest run tests/unit/forwarding
NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test e2e/forwarding
```

The engine's rules run against the fake Asterisk (`forwarding/engine_test.go`): every condition for
internal and external callers, temporary statuses, call waiting, do not disturb, my mobile with
rebound, exceptions by caller and hours, loops and the depth limit, barring, blocks, refused
ranges, emergency numbers and the department's trunks. The call tests place the same calls through
the real Asterisk and the carrier simulator with audio checked by frequency.

## Statuses and queue logins

A change of status, by hand, by dial code, by its schedule or when its time runs out, applies the
new status's `queues` mode to the extension's queue logins (#321):

- `log_out` logs the agent out of every queue they are logged in to and remembers which. So with
  the defaults, an agent who goes away or switches on do not disturb leaves their queues.
- `keep` logs them in again to the queues their status logged them out of, and leaves the rest.
- `log_in` logs them in to every queue they are an agent of.

A login or logout by hand (the console, the web caller, the phone app, `*62`/`*63`) ends what the
status did: a later status does not log the agent in again where they chose otherwise. Supervisor >
Live shows an agent the status logged out as "Logged out by status" (`by_status`).

