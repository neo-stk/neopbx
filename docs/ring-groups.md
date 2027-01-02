# Ring groups, paging and intercom

This page describes ring groups, paging groups and intercom: what they do on a call, how they are
stored, the API, the command line, the console pages and the tests. It builds on
[calling.md](calling.md) (the number space, destinations, the engine's registry) and
[engine.md](engine.md) (applications).

The code:

| Package | What it is |
|---|---|
| `neopbx-server/ringgroups` | The tables, the engine's applications (`ring_group`, `page`, `intercom`), the auto-answer data, the intercom code in the directory |
| `neopbx-server/console/routes/ringgroups` | The API |
| `neopbx-server/engine/groups.go` | The engine's helpers the applications use (below) |
| `web-ui/src/lib/ringgroups`, `web-ui/src/routes/(console)/admin/incoming-calls/ring-groups`, `.../admin/devices/paging` | The console pages, the member list and the destination picker |

## Ring groups

A ring group is an internal number that rings its members, extensions in an order, by a strategy.
It belongs to a department. In single-company mode its members may come from any department; in
multi-company mode only from its own.

| Strategy | What rings | `ring_seconds` |
|---|---|---|
| `ring_all` | every member at once; the first to answer takes the call | the whole ring time |
| `hunt` | one member after the other, starting at a member picked at random, once round the list | per member |
| `prioritised_hunt` | one member after the other, in the order of the list | per member |

The ring time is 5 to 600 seconds, 20 by default (3CX's default).

Each member rings like a call to the extension does: all of its registered devices at once. A
member is left out when:

- it is in another call (it called and has not hung up, or it answered a call),
- its status refuses ring group calls (`ringgroups.Availability`, see below),
- it has no registered device,
- it is the caller.

Members do not follow their own forwarding in a ring group, as in 3CX: when nobody answers, the
call goes to the group's no-answer destination (`no_answer_destination`, any destination kind,
another ring group too; the voicemail of an extension that does not answer there takes the call), else
it ends with `no_answer`, or `busy` when every member was busy. A
ring group cannot name itself or a chain of ring groups that leads back to it. At call time a call
enters at most eight ring groups, however it comes back to one: straight from another group, or
through a queue, a menu or a forward. The ninth ends it with `no_answer`, so groups that point at
each other through other kinds cannot ring forever. A menu that leads back to a group is allowed
when it is saved: the caller chooses that path.

A ring group may follow office hours (`schedule_id`, none by default; **Office hours** in the
group's sheet), as an IVR menu does: outside them its calls go to the destination of the state
(`closed_destination`, `break_destination` and `holiday_destination`; a break or a holiday without
its own takes the closed one) without ringing a member, and the journal has an `hours` segment with
the state. A state without a destination rings the members as usual. The destinations let go like
the no-answer destination when what they name goes, and the office hours list the group among their
uses (`ring_group`).

The journal: the call has the usual `ring` segment for the whole time it rang and one segment
`ring_group_member` per member, whose target is the group (`{kind: "ring_group", id}`), with the
member's extension and its result: `answered`, `answered_elsewhere`, `no_answer`, `busy`,
`unavailable`, `cancelled`, `in_call` (left out, in a call) or `status` (left out by its status). A
member left out has a segment of no length. The reports per ring group (REP-19, REP-20) read them.

## Paging groups

A paging group is an internal number that speaks through its members' phones. Every registered
device of every member is called with the auto-answer headers of its vendor (below); each device
that answers goes into the call's bridge listen-only (`asterisk.BridgeOptions{Mute: true}`), so the
caller's voice goes one way to all of them and the devices do not hear each other. The bridge sends
its audio through Asterisk's core (`proxy_media`): in a native bridge of two Asterisk ignores the
mute, so a page to one phone would carry that room back to the caller. The caller is answered when
the first device answers.

- `senders` says who may page the group: `everyone` (also callers from outside, when a DID points
  at it), `department` (extensions of the group's department, the default) or `listed` (the
  extensions in `sender_ids`). Anyone else gets `barred`.
- A device in a call is left out, unless `include_busy` is on. **A member in an emergency call is
  never paged**, whatever the settings say.
- A device that does not answer by itself within 15 seconds is dropped; the page goes on with the
  others.
- The page ends when the caller hangs up, when every paged device hung up, or after `max_seconds`
  (300 by default, 0 for no limit).

The journal has a `page` segment from the first answer, whose target is the paging group
(`{kind: "paging_group", id}`), and every paged device is a leg.

Multicast paging, where the phones listen to a multicast address themselves (CALL-15, PHN-33), is
provisioning's part: the phones are configured, not called.

## Intercom

The intercom code, `*90` on a fresh installation, and an extension's number call that extension over
intercom: its registered devices that are not in a call get the auto-answer headers, and the first
that answers talks with the caller both ways. The code and a paging group's number page that
group, as dialling its number does.

The code is the `intercom` row of the dial code table ([forwarding.md](forwarding.md#dial-codes)):
the intercom settings and the Dial codes page change the same row, under the same check, and
switching it off there turns intercom off. An installation from before #395 keeps `*9` (3CX's) or
its saved code.

`scope` says who may call whom: `off`, `department` (caller and extension of the same department,
the default) or `everyone`. Calls from outside never reach intercom. An extension in an emergency
call answers busy.

The code goes into the engine through the directory: `Runtime.Directory` wraps the engine's
directory, and a dialled number that starts with the code resolves to the destination kind
`intercom` with the extension's id. When the rest is neither an extension nor a paging group, the
whole number goes to the directory as dialled, so other codes that start with the same digits work.

## Auto-answer headers per vendor

`ringgroups/autoanswer.json` is data: per vendor the SIP headers that ask a phone to answer by
itself, with the vendor's own documentation as the source. The engine adds them to the INVITE with
`PJSIP_HEADER(add,<name>)` channel variables (`engine.Call.DialWith`).

| Vendor | Headers |
|---|---|
| `generic` (the default, the web caller) | `Call-Info: <sip:auto-answer.invalid>;answer-after=0`, `Alert-Info: <http://auto-answer.invalid>;info=alert-autoanswer;delay=0` |
| `yealink` | the same two forms |
| `snom` | `Alert-Info: <http://www.notused.com>;info=alert-autoanswer;delay=0` |
| `fanvil` | the same two forms as generic |
| `grandstream` | `Call-Info: answer-after=0` |
| `mitel` | `Alert-Info: <http://auto-answer.invalid>;info=alert-autoanswer;delay=0` |
| `panasonic` | `Call-Info: <sip:auto-answer.invalid>;answer-after=0` |

`Runtime.VendorOf` names a device's vendor from the provisioned phone that uses it (a DECT base's
handsets have the base's); the ring group store keeps that in memory with the groups. Every other
device, such as the web caller or a phone set up by hand, gets the generic headers.

The phone must allow it, and anybody who can send the phone a call could use the header. So
provisioning switches answering by header on only for the models whose maker also documents how the
phone refuses calls from anywhere but the server (`provisioning.AnswersByHeader`):

| Phones | Answers by header | Takes calls from the server alone | During a call |
|---|---|---|---|
| Yealink desk phones on firmware 83, 84 and 86, T56A, T58V, T58A, T58W, CP965 | `features.intercom.allow` 1 | `sip.trust_ctrl` 1 | rings (`features.intercom.barge` stays 0) |
| Snom desk phones, PA1+, SP800 | `answer_after_policy` not_busy | `filter_registrar` on | rings |
| Mitel | `sip allow auto answer` 1 | `sip whitelist` 1 | rings (`sip intercom allow barge in` 0) |
| Panasonic KX-HDV | `SIGNALING_AUTO_ANS_ENABLE_n` Y, the factory setting | `SIP_DETECT_SSAF_n` Y | the server asks no phone in a call |

Panasonic's release notes name an INVITE with `answer-after=0` for BroadWorks' group paging and not the
header, which BroadWorks sends as Call-Info. A phone that reads another form rings.

NeoPBX sets up no other phone for it. Such a phone rings for a page or an intercom call, unless its
maker switched answering by header on:

- Grandstream: Accept Incoming SIP from Proxy Only compares the address in the request with the
  server's, and in a call from any phone system that address is the phone's own. It would refuse every
  call, so the driver leaves it and answering by header off. Authenticate Incoming INVITE makes the
  phone ask the caller for its SIP password, which only the server has; NeoPBX does not answer that yet.
- Snom C520, AudioCodes, Avaya, Alcatel-Lucent: the documents name a switch for answering and no setting
  that lets in the server alone.
- Yealink DECT bases, Snom C620: the documents name the limit (`sip.trust_ctrl`,
  `trusted_servers.only_accept_sip_account_servers`) and no switch for answering.
- Fanvil: no parameter reference is public.
- Snom M300 to M900, Auerswald, Cisco, Mediatrix: no setting for answering by header.
- Algo paging adapters answer every call to their page extension by themselves.

Only the server puts such a header on a call. It is on both sides of every call as a party of its own
and passes no header on: a call from a line, over a bridge or from another phone that asks for an
answer reaches the phone without the request (`calls/answers_itself_test.go`). Who may ask is the
intercom scope and a paging group's senders, both within the caller's company.

A call a person starts in the console, in an app or in the browser extension they paired rings their
own phone first. When that is one desk phone from the table and it is free, the server asks it to
answer, so nobody has to lift the handset (`engine.Config.AnswersItself`). It rings as before for an
emergency number or a help line, for a call an API token, a call flow or an administrator signed in as
the person places, when more than one device would ring, while the person is in an emergency call, and
while intercom is off.

## Seams for other parts

- `ringgroups.Availability` (`TakesGroupCalls(extensionID) bool`): whether a member takes ring
  group calls now. The server passes `forwarding.GroupAvailability`: a member in do not disturb,
  or whose current status has "ignore ring group calls" on, is left out; a ring group never
  follows a member's forwarding. A call that may be the emergency service calling back rings those
  members too ([forwarding.md](forwarding.md#a-call-back-after-an-emergency-call)). Nil lets every
  member take them.
- `ringgroups.VendorOf` (`func(deviceID) string`): provisioning names the vendor of a desk phone.
- `ringgroups.Runtime.Bus`: the live state goes on the event bus as `ring_group_call`
  (`ring_group_id`, `call_id`, `state` ringing, answered, no_answer or cancelled, `ringing` the
  extensions that ring now, `answered_by`), `paging_call` (`paging_group_id`, `call_id`, `state`,
  `devices`, `answered`) and `intercom_call` (`extension_id`, `call_id`, `state`).

The engine's helpers in `engine/groups.go`, for applications that ring or page many devices:
`DialWith` (a dial with channel variables), `DeviceInCall`, `ExtensionInEmergencyCall`, `Join`
(a leg into the call's bridge, listen-only or not), `MarkAnswered`, `AddSegment`, `CloseSegment`,
`NameCallee` and `From`.

## The API

| Route | Permission |
|---|---|
| `GET /api/ring-groups`, `GET /api/ring-groups/{id}` | ringgroup.view |
| `POST /api/ring-groups`, `PATCH /api/ring-groups/{id}`, `DELETE /api/ring-groups/{id}` | ringgroup.edit |
| `GET /api/paging-groups`, `GET /api/paging-groups/{id}` | ringgroup.view |
| `POST /api/paging-groups`, `PATCH /api/paging-groups/{id}`, `DELETE /api/paging-groups/{id}` | ringgroup.edit |
| `GET /api/intercom/settings` | ringgroup.view |
| `PATCH /api/intercom/settings` | ringgroup.edit from a system role |

A group of a department the permission does not reach answers 404. Members and senders must be
extensions the account can see (extension.view or ringgroup.edit in their department); a
no-answer destination must lie in a department the account sees. `member_ids` replaces the members
and their order. Every change writes an audit entry: `ring_group.created`, `ring_group.updated`,
`ring_group.deleted`, `paging_group.created`, `paging_group.updated`, `paging_group.deleted`,
`intercom.settings_updated`. Deleting a group frees its number and releases every reference to it
(`calling.ReleaseDestination`); deleting an extension takes it out of every group.

The command line has the groups `ring-groups`, `paging-groups` and `intercom`
([command reference](https://docs.neopbx.org/command-line/reference)):

```sh
neopbx ring-groups create --number 600 --name Support --strategy prioritised_hunt --members 7,8,9
neopbx ring-groups update 3 --no-answer '{"kind":"extension","id":"5"}'
neopbx paging-groups create --number 650 --name Warehouse --senders listed --sender-ids 4 --members 7,8
neopbx intercom set --code '*9' --scope department
```

## The console

- **Ring groups** (`/admin/incoming-calls/ring-groups`, under **Admin › Incoming calls**): the list with number, name, strategy, members and where
  unanswered calls go; a sheet to add or change one with the strategy, the ring time, the
  members and the destination picker. Members are ordered by dragging a row by its handle, by Alt
  and an arrow key, by picking a row up with Space and moving it with the arrows, or through the
  row menu; each move is announced.
- **Paging** (`/admin/devices/paging`, under **Admin › Devices**): the list with members and who may page; a sheet with the
  members, who may page (with the list of senders), whether phones in a call are paged and the
  longest page; the intercom code and scope below the list, changed in a dialog.

## Tests

```sh
cd neopbx-server
go test ./ringgroups ./console/ -run 'RingGroup|PagingGroup|Intercom'
go test -tags calls -run 'TestRingGroupHunt|TestRingAllGroup|TestPageCarries|TestIntercomAsks' ./calls/
cd ../web-ui
npx vitest run tests/unit/ringgroups
npx playwright test e2e/ringgroups --project chromium   # against a seeded stack, docs/test-stack.md
```

- `ringgroups/ring_test.go` and `page_test.go`: the engine against the fake Asterisk: every
  strategy, members left out by call, status and registration, the no-answer destination and
  chains that loop, busy, the live events, a DID to a group; pages listen-only in one bridge,
  the headers per vendor, busy devices, the emergency rule, senders, the end of a page; intercom
  with its headers, its scope and the emergency rule.
- `ringgroups/store_test.go`: the tables on SQLite and PostgreSQL, the number space, references
  that go, loops, multi-company members, the intercom settings, the auto-answer data.
- `calls/ringgroups_test.go`: through the real Asterisk with audio checked by frequency: a hunt
  that moves on, ring all, a page whose devices hear only the caller while the caller hears
  nothing, intercom with its headers and audio both ways.
- `console/ringgroups_routes_test.go`, the contract cases `cases_ringgroups_test.go`, the unit
  tests in `web-ui/tests/unit/ringgroups` and the browser tests in `web-ui/e2e/ringgroups`.

## Left open

- Multicast paging is provisioning's.
- Rights per person for intercom beyond the scope (3CX's "intercom" call operation right).
