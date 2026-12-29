# BLF and presence

This page describes how NeoPBX knows what every extension is doing, who may see it, how desk phones
get their BLF lamps, how a call is picked up, how a device's programmable keys are kept, and where
the message lamp comes from. The code is in `neopbx-server/presence` (the model, the store, the
`pbx.Part` and the service), `neopbx-server/console/routes/presence` (the API) and
`neopbx-server/engine/pickup.go` (pickup in the call engine).

## What an extension is doing

`presence.Service` works out an entry per enabled extension (`GET /api/presence`):

| Member | Comes from |
|---|---|
| `department_name` | the display name of the extension's department (only for departments in the caller's presence directory) |
| `numbers` | extra dialable numbers the caller may already see elsewhere: direct DIDs (`did`) pointing to the extension in visible departments, the extension's forwarding `mobile_number` (`mobile`) only for the caller's own extension or callers with `status.edit`, `forwarding.edit`, `extension.view` or `extension.edit` in its department, and matching entries from the caller's personal phonebook and company phonebooks reachable via `phonebook.view` (respecting published departments and multi-company mode) |
| `status`, `status_message` | the statuses people set, through the interface `presence.Statuses` (`forwarding.PresenceStatuses`): `available`, `away`, `dnd`, `custom_1` or `custom_2` |
| `line` | the call engine's live events (who is on a call now and whom it rings for, decision P144) and the registrations (a shared phone counts for the person logged in at it): `offline` (no device registered), `idle`, `ringing` (a call rings there), `calling` (its own call rings elsewhere), `in_call`, `on_hold` (its phone holds the call) |
| `ringing` | a call rings at the extension now, also while it is in another call |
| `devices_online` | the devices whose PJSIP endpoint is registered, also those Asterisk has not checked yet after its start |
| `changed_at` | when the line or the status last changed, or when the server started |

The service follows the engine as its `engine.Sink` (call started, ringing, answered, held, resumed,
ended) and Asterisk's events through `pbx.Options.Observe` (registrations, a new connection). Every
change goes out as `extension.presence` ([live-events.md](live-events.md#extension)) to the console,
the web caller, the apps and the webhooks, so they show what the lamps show. A call flow that asks
what an extension does reads the same (`Service.LiveState`). The status part calls
`Service.StatusChanged` after a change.

## Who may see whom

Presence is a directory view, as `access.Grants.Directory` describes it in
[accounts.md](accounts.md):

- an account sees its own departments, the departments `presence.view` reaches, and outside
  multi-company mode the published departments;
- outside multi-company mode a department can also share its presence with other departments
  (`presence_shares`): their people see it as if it were their own;
- an extension's phones see what the extension's account sees, plus the extension's own
  department; an extension without an account sees its department, the published ones and those
  shared with it;
- in multi-company mode a company sees only itself: published departments and shares do not count
  there, and a share is refused (`presence_share_multi_company`);
- a scoped API token sees presence only when `presence.view` is among its permissions.

`extension.view`, `status.edit`, `forwarding.edit` and `extension.edit` alone show nobody's status. Who
may set a status without seeing it gets back what they set, with `on_call` always false.

The same rule (`presence.World.SeenBy`) decides the presence list, the list of statuses, one extension's status,
which extension a call flow's editor may newly ask for ([call-flows.md](call-flows.md)),
`GET /api/call-control/state`, the SIP subscriptions of the phones, and who gets
`extension.presence` on an open socket: the server asks it for each socket with the rights its account has now. A change of a
membership, a role a person holds, multi-company mode or an extension's person reaches the open
sockets at once, any other change of rights within 10 seconds. The targets of BLF keys follow the
same departments; a token that manages phones knows them without `presence.view`
(`presence.World.DirectoryOf`), but not what they do.

## BLF lamps on desk phones

`presence.Part` is the `pbx.Part` after core calling's. It writes:

- one hint per enabled extension into the hint context of its department,
  `neopbx-hints-d<department id>`:
  `exten => 202,hint,PJSIP/dev-4&PJSIP/dev-5&Stasis:ext-202,CustomPresence:202`. An extension
  without a device gets a hint of `Stasis:ext-<number>` alone, so a key on it is offline instead of
  refused;
- one subscribe context per set of departments people see, `neopbx-blf-<id>`, which includes the
  hint contexts of those departments and nothing else;
- when a phone's context changes, because its extension moved or a presence setting did, Asterisk ends
  what the phone follows once the new context is there, with a last NOTIFY that says nothing about
  anybody and asks the phone to subscribe again (`docker/asterisk/end-subscriptions.patch`, build level
  5, #2871). Message lamps go on;
- `subscribe_context` of every device endpoint is the context of its person's set. A phone that
  subscribes to an extension outside it gets 404 from Asterisk: there is no hint for it there.

Asterisk takes the busiest state of the devices in a hint. The server adds its own device state
`Stasis:ext-<number>` through ARI: `BUSY` while the person is in do not disturb, `UNAVAILABLE`
otherwise, which leaves the devices' states to speak and makes an extension without a registered
device offline. The person's status also goes to `CustomPresence:<number>` through the dialplan
function `PRESENCE_STATE` (`dnd`, `away` with the status name as subtype and the message, or
`available`). Asterisk keeps both in its database. When an extension is deleted, switched off or gets
another number, the server removes the old number's two states, after each new connection to
Asterisk also those of numbers that went while the server was down.

What a phone sees, as the call tests check it through Asterisk 24:

| State | dialog-info (BLF) | PIDF (presence) |
|---|---|---|
| idle | `terminated` | `open`, note `Ready` |
| ringing | `early`, `direction="recipient"`, the caller in `remote` | `open`, note `Ringing` |
| in a call | `confirmed` | `open`, note `On the phone` |
| on hold | `confirmed` with `+sip.rendering=no` on the side that hears music on hold | `open`, note `On hold` |
| do not disturb | `confirmed` | the person's presence `dnd` |
| away and other statuses | `terminated` | the person's presence `away` with the status as subtype |
| offline | `terminated` | `closed`, note `Unavailable` |

- Asterisk's PJSIP driver marks the held side: when B holds a call with A, A's lamp shows the hold.
  The API's `on_hold` is the side that holds.
- A lamp of an extension that rings during a call blinks (`notify_early_inuse_ringing`).
- Asterisk writes the person's presence into PIDF only for phones that say they are Digium or
  Sangoma phones; other phones see away and do not disturb through the API, the web caller and
  the apps.
- Asterisk keeps the version of each dialog-info subscription across a refresh.

## Pickup

Pickup is a feature code of the call engine (`engine.Pickup`), `*20*` by default. Its code is the
`pickup` row of the dial code table ([forwarding.md](forwarding.md#dial-codes)), so an admin can
change it; without that row pickup is off. `presence.PickupCode` is the default the seed's keys use:

- `*20*202` picks up the call that has rung longest at extension 202 (directed pickup). A BLF key
  dials it when a phone is set to pick up with that code.
- `*20*` alone picks up the call that has rung longest at any extension the caller may pick up
  (group pickup).

"Rung longest" counts from when a phone started to ring, not from when the call started: a call
that spent time in a menu or a queue before it rang waits behind one that has rung longer.

The picking phone's channel joins the ringing call: the devices that still ring stop with "answered
elsewhere", the caller is answered and bridged with the picking phone, and the call's journal names
the picking device as the one who answered and as a leg with the role `pickup`; the ring segment
closes with `picked_up`. A pickup that finds nothing is a call of its own that ends with
`nothing_to_pick_up`; one at an extension the caller may not pick up ends with `pickup_refused`.
The rule is checked before the engine looks for a ringing call, so a refused pickup ends the same
way whether or not a call rings there, and tells nothing about the other extension.

A person who got an extension picks up nothing that rang there before they had it, by code or through the
API.

Through the API `POST /api/calls/pickup` does the same from one's own devices
([call-control.md](call-control.md#picking-up-a-call)).

A call back from an emergency service follows the same rule: the people it rings, and whoever may pick up
there. An outgoing emergency call rings no extension, so nobody can pick it up.

Who may pick up is a rule of the target's department (`department_presence.pickup`):

- `department` (the default): every extension of the department, and people whose role brings
  `call.control` there;
- `permission`: only people with `call.control` in the department.

The engine asks `presence.Service.MayPickUpAll`, beside its loop, so a store that answers slowly
holds up only the pickup and no other call: once for a directed pickup, and once for every
extension where a call rings for a group pickup. It reads the store again when extensions or
devices changed since its last reading, and the picker's grants once per pickup, so a role that
lost `call.control` picks up nothing from that moment. A rule that has not answered after 5
seconds ends the pickup as one that finds nothing; its late answer is dropped. A picker who hangs
up while the rule is asked takes nothing over, and a call answered meanwhile is no longer there to
pick up.

## Keys of a device

`device_keys` holds a device's programmable keys in order (position 1 is the first key of the
phone, then its expansion modules). A key has a kind, a label and a target:

| Kind | Target |
|---|---|
| `blf`, `intercom` | an extension the device's person may see (`extension_id`) |
| `bridge` | an extension of another server: the number as dialled here, with the bridge's prefix ([bridges.md](bridges.md#lamps-for-the-other-sides-extensions)) |
| `speed_dial` | a number or a dial code: digits, `*`, `#`, `+` |
| `dtmf` | tones sent during a call: digits, `*`, `#`, `A` to `D` |
| `park` | a shared parking slot |
| `queue_login` | a queue's number, or empty for every queue |
| `status` | a status: `available`, `away`, `dnd`, `custom_1` or `custom_2` |
| `line` | the line (1 to 16) |
| `voicemail`, `none` | nothing |

A deleted extension leaves its keys in place without a target. The kinds are the provisioning
profile's, plus `bridge`, `queue_login` and `status`. Provisioning writes a `bridge` key as a BLF key on
its number, a `queue_login` key as a BLF key on
`*64<queue>*<own number>` ([queues.md](queues.md)) and a `status` key as a speed dial key on the
status's dial code ([provisioning.md](provisioning.md)). A phone NeoPBX provisions is told to fetch
its files when the keys change.

When someone other than the device's person lists the targets or saves the keys, a new target must
be an extension both of them may see. A key the list already holds may stay. Reading the keys
shows the number, name and label of a target only to someone who may see that extension; for
anyone else the key keeps its `extension_id` (so saving the list keeps it) with an empty `number`,
`name` and `label`, and the console shows it as "Hidden extension". Saved again with an empty
label, such a key keeps the label it had. The preview of a phone's files
(`GET /api/phones/{id}/config`) shows such a key as an empty key. The phone's own keys in the
phone's answer (`GET /api/phones/{id}`, the phone list and the answer to a save) keep their place
and kind with an empty `value` and `label`; saved again so, such a key keeps its number and label.

## Message lamps

The voicemail part implements `presence.Mailboxes` (which extensions have a box) and calls
`Service.SetMessages(extension, new, old)`. The part gives every device of such an extension the
mailbox `<number>@neopbx`, and the counts go to Asterisk's `res_mwi_external` through ARI; phones
get the lamp unsolicited after they register and in a `message-summary` subscription.

## The API

| Route | Who |
|---|---|
| `GET /api/presence`, `GET /api/presence/{extension_id}` | any signed-in account, for the extensions it may see |
| `GET /api/me/favourites`, `PUT /api/me/favourites` | any signed-in account, for extensions it may see in presence; works without a web device and stays in sync with the person's web device BLF keys when one exists |
| `GET /api/devices/{id}/keys`, `GET /api/devices/{id}/keys/targets` | the device's own person, or `device.view` in its department |
| `PUT /api/devices/{id}/keys` | the device's own person, or `device.edit` in its department. It replaces the whole list, so the console sends the `revision` it loaded in `If-Match`; when the keys changed since, the server answers 412 `changed_meanwhile`, and the page puts the one change on the list that holds now |
| `GET /api/departments/{id}/presence` | `department.view` |
| `PATCH /api/departments/{id}/presence` | `department.edit` |

Changes write the audit entries `device.keys_updated` and `department.presence_updated`. The
command line has `neopbx presence list|show`, `neopbx devices keys|set-keys|key-targets` and
`neopbx departments presence|set-presence`.

The console shows a device's keys at `/admin/devices/<id>/keys` (or `/phone/devices/<id>/keys` for a person's own phone) and a department's rules on its page,
under "Presence and pickup".

## Tests

```sh
cd neopbx-server
go test ./presence/ ./engine/ -run 'Pickup|Hold|Presence|Keys|Scope'
go test ./console/ -run 'DeviceKeys|PresenceRefusal'
go test -tags calls -run 'TestBLF|TestAPhoneSubscribes|Pickup|TestTheMessageLamp' ./calls/
cd ../web-ui && npx vitest run tests/unit/presence
NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test e2e/presence
```

The call tests subscribe phones of the phone farm to dialog-info and presence and check each lamp
state, refuse a subscription across departments, pick up a ringing call directly and as a group
with audio both ways, refuse a pickup from another department, and light and clear the message
lamp.
