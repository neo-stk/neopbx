# Bridges

A bridge connects this phone system with another one, most often a second NeoPBX server, and
works with any SIP phone system that can register or take calls by address. People dial the
other side's internal numbers with the bridge's prefix in front. Calls from the other side reach
the internal numbers the bridge allows, and the caller's number gets the prefix, so it can be
dialled back. This page covers what a bridge does on a call, how two admins set one up, the
loop protection, the API, the command line, the console page and the tests. It builds on
[calling.md](calling.md) (trunks, the number space) and [engine.md](engine.md).

The code:

| Package | What it is |
|---|---|
| `neopbx-server/bridges` | The table, the pairing code, the checks, the `pbx.Part` and the routing source that adds bridges to the engine's trunks |
| `neopbx-server/engine/bridge.go` | Routing across a bridge, the calls that come in over one, the loop protection |
| `neopbx-server/console/routes/bridges` | The API |
| `neopbx-server/asterisk/astconf` | The `peer` trunk mode for a bridge the other side registers at |
| `web-ui/src/routes/(console)/bridges`, `web-ui/src/lib/bridges` | The console page |

## How the servers find each other

A bridge has one of three modes:

| Mode | What it is | Asterisk |
|---|---|---|
| `accept` | The other server registers here, with a username and password this server made. Works when the other server sits behind a router. | A trunk in mode `peer`: an endpoint with `auth`, `identify_by=username`, an AOR for one contact and no registration |
| `register` | This server registers at the other one. Made from the other side's pairing code. | A registering trunk; the From user is the username the other side knows this server by |
| `address` | Both servers have fixed addresses and reach each other directly. | A trunk by address, matched by the other side's IP |

Each bridge is the Asterisk trunk `trk-b<id>` (decision P8 names trunks `trk-<id>`), on UDP, TCP or
TLS. A bridge on a transport the server does not offer (TLS before there is a certificate) stays
out of Asterisk with a warning in the log. A bridge that is off is left out too.

## Pairing in two steps

1. On one server the admin adds a bridge (`accept` or `address`) and copies its pairing code.
2. On the other server the admin chooses **Pair with a code**, pastes it and sets a prefix.

The code is one line, `npbx1-` and the base64url form of a JSON object:

```json
{"mode": "register", "name": "Hamburg office", "host": "pbx.example.net", "port": 5061,
 "transport": "tls", "username": "trk-b3", "password": "...", "server_id": "3f9c..."}
```

The mode in the code is what the pasting side does: a code of an `accept` bridge says
`register`, one of an `address` bridge says `address`. The host and ports come from the server's
public host name or its external address (Settings › Network); without one the bridge exists and
the code waits until there is an address. The code carries the bridge's password, so showing it
needs a step-up from a browser session (decision P26) and writes the audit entry
`bridge.code_shown`. A new password (`accept` bridges only) cuts the other side off until its admin
pairs again with the new code. The code of an `address` bridge carries a password too, which signs the
lamps' states ([below](#lamps-for-the-other-sides-extensions)); calls over such a bridge do not use it. A server refuses its own code: `server_id` is a random id each
server makes once (`bridges.server_id` in `server_config`).

The password is stored sealed with core calling's key, like the trunk passwords, and never
answered by the API.

## The numbers

| Setting | What it does |
|---|---|
| `prefix` | One to four digits, not starting with 0, that people here dial before a number of the other side. It must not overlap another bridge's prefix or start a number of the number space, must not start like the country's national or international prefix, and no emergency number or help line may start with it, of the server's country or of a site's own (Germany: 116; with a site in France: 3 and 39 too). A help line never goes across a bridge whatever the prefix, also behind an outside line: it goes out through the outbound rules, and one of a site's own country over that site's line ([calling.md](calling.md)). The prefix is checked when it is set, so a bridge saved before can still be renamed and switched off. A change of the server's country is refused while a bridge's prefix would no longer fit the new country, naming the bridges (`country_bridge_prefixes`); give them other prefixes first. In a country without a national prefix (Italy, Luxembourg), where every national number is dialled as it is, it must not start or lie inside a range of the country's number plan either: its mobile and service ranges (Italy: 3, 800; Luxembourg: 621, 691, 800). Numbers the plan does not list, such as Luxembourg's landlines, are not checked: pick a prefix no number of the country starts with. |
| `send_prepend` | Digits put before each number that goes across, for another side whose numbers need a lead digit. Usually empty. |
| `exposed` | The internal numbers calls from the other side may reach: numbers and ranges such as `200-299,301`. Empty is the extensions, ring groups, queues, menus and call flows; every other kind (paging groups, intercom, voicemail boxes and the voicemail menu, conference rooms, meeting dial-in, park slots and codes, fax numbers, Discord channels, route points, queue and hot desk codes, office hours codes) is reached only when its number is in the list. A number in the list is reached whatever its kind. A menu or call flow the call reaches passes it on as it is built. |
| `department_id` | A bridge limited to a department: only its people may call across, and calls from there reach only its numbers, by the same rule as `exposed`. Null is every department. Deleting the department deletes the bridge. |
| `outside_calls` | Whether the other side may place outside calls over this server's trunks (below). Off by default. Turning it on takes both limits below. In a browser or app session a step-up is needed to turn it on and, while it is on, to raise a limit or change the host or port. |
| `outside_daily_minutes` | How many minutes of those calls a day, 1 to 14400, whatever the kind of number. |
| `outside_call_limit` | How many of those calls at once, 1 to 1000; 3 for a new bridge. |
| `share_presence` | Whether the other side sees if an extension it reaches is free, ringing or busy ([below](#lamps-for-the-other-sides-extensions)). Off by default. |
| `call_limit` | Calls at once in both directions; 0 for no limit. A call over the limit is refused with a busy cause. |
| `max_hops` | How many servers a call may have passed before it is refused; 0 for the default of 4. |
| `inbound`, `outbound`, `enabled` | Take calls from the other side, send calls there, and the bridge as a whole. |

The number space refuses a new number that starts with a bridge's prefix (`number_bridge_prefix`,
through `calling.RegisterNumberCheck`), so a prefix keeps working when numbers are added later.

## On a call

**Out.** The engine's decision looks at the internal numbers first, then at the bridges: the
longest prefix that fits wins. The prefix comes off, `send_prepend` goes on, and the call goes
out over the bridge with the caller's extension number as the caller ID and the caller's name in
the connected line. Outbound rules, number blocks on outside numbers and the caller ID rules of
trunks do not apply: a bridge call is an internal call to the other side. An extension barred from
outside calls may still call across. Emergency calls never use a bridge.

The dry run of call routing (**Try a number**, `POST /api/outbound-rules/dry-run`) decides the
same way: such a number answers `outbound` with the bridge as its one trunk and `bridge` true.

### As a way out

An outbound rule may name a bridge next to trunks (`trunk_ids`: `b` and the bridge's id, #443), so a
call goes out over the other server's trunks, for example when ours fail. It is an outside call here
like any other: the extension's barring, the block lists, the refused ranges, the allowed countries
and the call limits with their daily minutes decide first, and a bridge limited to a department takes
only its calls. The number goes across in E.164 (`+4940...`), without the prefix and without
`send_prepend`, with the extension's number as the caller; the other server shows a number of its own
line. When the other server says it has no route, does not take the number (404) or is full (503), the
next trunk of the rule is tried; a busy number ends the call.

An emergency call and a help line never go over a bridge, whatever the rule strips or puts in front:
the bridge is skipped (`help_line` in the dry run) and the rule's trunks or the next rule take the
help line; without one there is no route. Emergency calls do not use rules at all.

### Outside calls from the other side

`outside_calls` lets the other side place outside calls over this server's trunks. It is off for every
bridge until a system role turns it on, and the audit log names the change. They are billed here, so
this server decides about each of them, whatever the other one allowed: its outbound rules (those of the
bridge's department and of the whole server), block lists, refused ranges, allowed countries, and the
call limits. The bridge counts as one caller (`bridge:<trunk id>` in the journal's `outside_for`) with
its own calls at once and daily minutes; the daily minutes per kind of number of its department or of
the server ([security.md](security.md)) apply too. A bridge that had this on before it had limits of its
own goes on with its department's or the server's, and Admin Home asks for the daily minutes
(`bridge_without_limit`). The call shows the main number of the line, or what the rule sets. Only a
number in E.164 with its plus is taken. An emergency number or a help line, of this server's country or
of a site's, is refused with `bridge_refused` and never sent out, and its number is kept nowhere, live
events included. The call never leaves over a bridge again, neither the one it came from nor another
one, also when somebody here forwards it to an outside number: a rule that names a bridge goes on to its
next line. Every refusal answers 404, so the other server tries its next trunk. In multi-company mode a
bridge without a department has no trunk it may use.

**In.** A call over a bridge goes to the number in the request URI. The engine refuses it when:

- the bridge does not take calls (`inbound` off or the bridge off),
- the call is over the bridge's limit (busy),
- the number is not in `exposed`, or not an internal number,
- the bridge is limited to a department and the number belongs to another one,
- the bridge has no `exposed` list and the number is not an extension, ring group, queue, menu or call flow,
- the call went in a circle or passed too many servers (below).

A number that exists here but that the bridge does not reach has the outcome `bridge_refused` in the call
log, with the hint to add it under **Numbers the other side reaches**, and a line in the server's log. The
other side hears the same as for a number nobody has (`unknown_number`).

The caller's number gets the prefix (`95` and `201` show as `95201`), so a phone can call back by
pressing redial. A caller in E.164 form (a call the other side took from outside and forwarded) is
shown in this country's national form instead, without the prefix.

A caller who came over a bridge and reaches a menu with direct dialling dials there only the
extensions the bridge reaches by the same rules: those in `exposed`, and of the bridge's department
when it is limited to one. Any other number counts as a wrong key. Callers who did not come over a
bridge dial every extension the menu offers.

The same holds in a call flow whose `transfer` step takes its number from what happened on the call
(a template with a name in it, such as the digits of an `input` step): the number must be one the
bridge exposes, or an extension, ring group, queue, menu or flow of the bridge's department, and
never an outside number. Otherwise the call goes to the flow's fallback, or the caller hears that the
service is not available. A number the admin wrote into the step, and the step's fixed destination,
are not limited. A call taken over after a restart knows its bridge by its caller's trunk.

## Lamps for the other side's extensions

A key on a phone here can show whether an extension of the other server is free, ringing or busy
(TRK-24). The other server decides: `share_presence` is off for every bridge until a system role turns
it on there, and the audit log names the change. Each side decides for its own extensions.

**What goes across.** For each extension a call over the bridge reaches (`exposed`, the bridge's
department), its number and one of three states: `free`, `ringing`, `busy`. Do not disturb is busy. An
extension without a registered phone is free, so nobody over there learns when a phone is off. No name,
status, number called or detail of a call is sent. In multi-company mode a bridge without a department
shares nothing. A bridge that does not take calls shares nothing.
An extension hidden in the phonebook ([phonebook.md](phonebook.md#hiding-an-extension)) is shared only
when `exposed` names its number by itself, as in `200-299,250`; a range that holds it is not enough.
Calls reach it as before.

**How.** The sharing server sends the states as text in SIP MESSAGEs over the bridge's own connection:
what changed at once, everything again each minute and
when the link comes back. The first line is `neopbx-presence 2 <server id> <time> <proof>`: the sender's server id, the time in
milliseconds and an HMAC-SHA256 over the text with the bridge's password as the key. Each further line is a number and a state,
`-` for a number that is no longer shared. There is no request: the other side cannot subscribe or ask, so
nothing it sends makes this server work. It works between two NeoPBX servers only.

**What the other side takes** (`bridges/presence.go`): texts of a bridge that is on, in this form, made
with the bridge's password by the server it was paired with and no more than five minutes off this server's
clock, whatever the bridge's mode and transport. A text counts once, and up to ten seconds after a later one,
as the network may bring it late; a number keeps what the latest text said. The time of the newest text of
each bridge is saved before its states show, so none counts again after a restart (`bridges.presence_heard`). A text that comes while the server reads its
bridges, at the start or after a change, waits for that. At most 64 of each bridge wait. One further ahead than two
clocks may differ is left out, so states count again after both servers' clocks were set back. Texts that do not count leave a
line in the log that says why, at most one a minute. A bridge by address from before its code carried a
password, or one both admins typed in without a code, has no password in common and shows no lamps: remove
it on both servers and pair them again with a new code. The bridge's form says so while it has no password. Asterisk refuses a text longer than 4,096 bytes with its headers and hands on at most 100
texts of one endpoint at once and 20 a second after that (`message-limits.patch`). Texts inside a call have
the same limits and a count of their own, so a phone that floods a call with them does not delay the
lamps. Of those outside of calls the server
takes at most 500 numbers a bridge, and at most 50 states a second after a first 1,500. More is dropped before it
is read, with one line in the log a minute. A state nobody repeats for three minutes goes away, and all
of a bridge's states go as soon as Asterisk sees its line down.

**On the phones.** The receiving server sets the device state `Stasis:bridge-<trunk>-<number>`, and one
hint pattern per bridge and length of number (`exten => _95XXX,hint,...`, `astconf.BridgeHint`) follows
it, in the hint context of the bridge's department, or for every phone when it has none. The patterns take
digits only: what a phone subscribes to becomes part of the hint. In multi-company mode a bridge without
a department gets no hint. A key for a number the other side does not share shows as not available, which in the
dialog events most BLF lamps follow looks the same as free ([presence.md](presence.md)), as for an
extension here whose phone is off. The
key's kind is `bridge` with the number as dialled here, such as `95201`; a line key or a softphone that
subscribes to that number shows the same. Pressing it calls the extension. It cannot pick up a call that
rings there.

## Loop protection

Two servers that route to each other could send a call back and forth until both run out of
channels. Every call that goes across a bridge carries the SIP header `X-NeoPBX-Path`, the ids of
the servers it passed, oldest first. A server refuses a call whose path holds its own id, or that
already passed `max_hops` servers, with Q.850 cause 25 (exchange routing error, which Asterisk
answers as 483 Too Many Hops). A phone system that drops the header still gets the hop limit of
its own side.

## The API

Every route needs `trunk.view` to read and `trunk.edit` with a scope over every department to
change; a bridge limited to a department is listed for the accounts that may see that department.

| Route | What it does |
|---|---|
| `GET /api/bridges` | The bridges, by name |
| `POST /api/bridges` | Adds a bridge; the answer carries its pairing code when there is one |
| `POST /api/bridges/pair` | Adds a bridge from another server's code |
| `GET /api/bridges/{id}` | One bridge |
| `PATCH /api/bridges/{id}` | Changes a bridge |
| `DELETE /api/bridges/{id}` | Deletes a bridge; calls across it end |
| `POST /api/bridges/{id}/code` | The pairing code (step-up for browser sessions) |
| `POST /api/bridges/{id}/password` | A new password and the new code (step-up for browser sessions) |
| `GET /api/bridges/{id}/status` | Whether the link holds, the calls on it and the last refusal |

Refusals have codes, among them `bridge_prefix_invalid`, `bridge_prefix_taken`,
`bridge_prefix_number`, `bridge_prefix_outside_line`, `bridge_exposed_invalid`,
`bridge_srtp_needs_tls`, `bridge_code_invalid`, `bridge_code_own`, `bridge_no_code` and
`bridge_no_password`; `bridges.Refusals` lists them all. Audit actions: `bridge.created`,
`bridge.paired`, `bridge.updated`, `bridge.deleted`, `bridge.code_shown`,
`bridge.password_changed`.

## The command line

`neopbx bridges list|show|create|pair|update|delete|code|new-password|status`
([neopbx bridges](https://docs.neopbx.org/command-line/reference/bridges)). `pair` reads the code from a flag;
`code` and `new-password` print the code.

## The console page

**Lines › Bridges** lists the bridges with their mode, the other side, the prefix, what they
reach and the link's state. **Add bridge** opens a sheet; after the save the pairing code shows
in a dialog. **Pair with a code** takes the other side's code. The row menu edits, shows the code,
makes a new password and deletes.

## Tests

- `engine/bridge_test.go`: the longest prefix, the prefix off and `send_prepend` on, the caller ID,
  the refusals in (not exposed, department, limit), every kind of number with and without
  `exposed`, the path header out, a call that comes back and the hop limit, emergency calls that
  skip bridges.
- `engine/bridge_route_test.go`: a bridge as a rule's way out, the next trunk after a refusal, no
  emergency call or help line across in either direction, and what this server decides about outside
  calls from the other side.
- `calls/bridge_outside_test.go`: a phone at a server without a trunk calls an outside phone over the
  other server's trunk, with audio both ways and the number that server's rule sets.
- `bridges/bridges_test.go`: the checks, the code round trip, the own code, the number space check.
- `asterisk/astconf`: the `peer` trunk in the sample configuration, checked against Asterisk 24.
- `console/bridges_routes_test.go`: permissions, step-up, the audit entries, the answers.
- `bridges/presence_test.go`: what a bridge shares, what the texts hold, what the other side takes,
  a line that goes down and a flood that is dropped.
- `calls/bridge_presence_test.go`: a phone in Berlin subscribes to 9201 and shows Hanna in Hamburg
  free, ringing and on a call, through two servers, each with its engine, presence service and
  Asterisk; Berlin's switch on and off; a subscription that is no number is refused.
- `calls/bridge_test.go`: two sandboxed NeoPBX servers, each with its own Asterisk, paired
  through the API; a phone on each side calls the other across the bridge and both hear the other's
  tone; a number the other side does not expose is refused, and so is a paging group when the
  bridge has no `exposed` list ([call-tests.md](call-tests.md)).
- `web-ui/e2e/bridges/bridges.spec.ts`: the page against the seeded server.
- The contract suite's group `bridges`.

The seed (`cmd/devseed`, step `bridges`) adds "Hamburg office" (registers here, prefix 95,
reaches 200-299, 8 calls at once) and "Munich branch" (by address 198.51.100.40, prefix 76, off,
Sales only).

