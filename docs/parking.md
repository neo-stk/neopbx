# Call parking

A parked call waits on a shared parking slot, with music on hold, until someone takes it: by
dialling the slot, by a BLF or park key, from the console or the web caller through the API. When
nobody takes it in time, it comes back to the person who parked it. This page describes how
parking works and how it plugs into the call engine.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/engine` (`park.go`) | Parking in the call engine: the destination kinds, the park and retrieve applications, the codes, the slots' lamps |
| `neopbx-server/parking` | The slots and the settings in the store, the engine's source, the directory, the `pbx.Part` |
| `neopbx-server/console/routes/callfeatures` (`parking.go`) | The API |
| `web-ui/src/routes/(console)/parking` | The console page |

## Slots

A slot is an internal number of the number space (kind `park_slot`), so nothing else can take its
number. It belongs to a department and has:

| Member | Default | What it does |
|---|---|---|
| `number`, `name` | | The slot's internal number and what people call it |
| `timeout_seconds` | 180 | How long a call stays parked before it comes back (10 to 3600) |
| `capacity` | 1 | How many calls the slot holds at once (1 to 20); a park orbit holds several |
| `music_class` | empty | The music on hold class parked callers hear; empty plays the class of the slot's department (music on hold, department classes) and, when the department has none, the call handling settings' class; a class that does not exist is refused (`music_class_not_found`) |
| `return_destination` | null | Where a call goes when its time is up; null rings the parker |

The parking settings (`/api/parking/settings`) hold the two dial codes and
`max_parked_calls`, a limit on the calls parked on the whole server (0 for none). The codes are
the rows `park` and `park.retrieve` of the feature code table ([forwarding.md](forwarding.md)), so
`neopbx dial-codes` changes them too, and no code there may equal or start another; an empty code
switches the row off and keeps its code.

In multi-company mode a slot serves only its own department: only extensions of that department
park on it and take calls from it. Outside multi-company mode every extension may use every slot.
The API answers parking on or retrieving from another company's slot with `park_slot_not_found`,
the same as for a slot that does not exist.

## Parking and taking a call

What happens when a device reaches a slot depends on how:

- **A blind transfer to the slot's number parks.** A phone's REFER, a park key (which transfers
  to the slot) or the API's park request: the other party stays in the call's mixing bridge and
  hears music on hold, and the transferring extension is the parker. A slot that is full, or one
  the extension may not use, refuses the transfer; the phone keeps its call.
- **Dialling the slot's number takes the call** that has waited longest there. The device's
  channel joins the parked call, as a pickup does, and the two talk. A slot without a call says
  so (`park.empty`) and hangs up. A slot the caller may not use answers the same way, whether or
  not a call waits there; the journal records `pickup_refused` for it, `nothing_to_pick_up` for an
  empty slot the caller may use. A retrieval code without a slot passes over such slots.

Two dial codes do the same without a slot's number:

| Code | Default | Dialled alone | Followed by |
|---|---|---|---|
| Park | `*00*` | rings while the phone holds its other call; the phone's attended transfer to the code then parks on the first free slot | a slot's number: parks there (by blind transfer) |
| Retrieve | `*10*` | takes the call that waited longest on any slot the caller may use | a slot's number: takes from that slot; a slot's number, `*` and an extension's number: the call that extension parked |

A blind transfer to the park code alone parks on the first free slot the parties may use. The
codes may not start each other; the console and the API refuse such a pair.

### When nobody takes it

When the slot's time is up, the call rings the parker's devices (or the return destination) with
the parked party's caller ID; the music goes on while they ring. When nobody answers, the engine
asks what follows a call nobody answered (forwarding, voicemail), else the call ends.

When Asterisk makes no channel for that call, or the phones cannot be read, nobody was asked to take it: the call
goes back to its slot, the caller keeps the music, and the return is tried again ten seconds later (#2995). The same
goes for a parked call that a person takes through the API or the console.

When no phone of whoever it comes back to rings and nothing else takes it, such as voicemail, the call stays on its slot
(#3014): the caller keeps the music, and it comes back a minute later. That is so when no phone is registered, when a
registered one gives no sign of life (its power or network is gone), and when a phone app that got a push does not come.
The last try begins within ten minutes after its time was first up and may ring on past them; then the call ends. It holds for a return destination that reaches nobody as well.
Once a phone rang or sent a session progress (SIP 183), or the app came, it is a call nobody answered. A number outside counts as rung when nobody answers
there, since a line may give the ringing as sound alone.

A dead phone is tried for a whole ring time. From the second try on the call keeps its slot meanwhile: the lamp and the
lists show it as parked, nobody else parks there, and whoever dials the slot takes the call, which ends the try. It
gives the slot up as soon as it is with something that has the caller for itself, such as a queue, a menu or an
announcement, or somebody sends it on. On the first try the slot is free, as for every call that comes back.

A person who takes a parked call through the API and has no phone that rings leaves it on its slot with its time.

### Across a restart

A call parked when the server restarts or updates stays on its slot (#2016). The parked party
waits in the call's bridge, where Asterisk keeps playing the slot's music, and the new engine puts
the call back on its slot: its time runs on from when it was parked, and when it is up the call
comes back as it would have, to the return destination or ringing the parker. The slot's lamp and
the parked lists show it again as soon as the engine is connected, and dialling the slot or the
retrieve code takes it. This holds whoever parked the call, its caller or the person called. A call
that has left its slot (it came back, someone took it) is not put back on it, unless the phone it rings gives no sign of
life (above). A slot holds no more
calls after a restart than it takes: the calls parked last keep it, and an earlier one comes back
as its time would. When the slots cannot be read from the database at the start, the engine keeps
the parked calls and tries again every two seconds, for up to 30 seconds.

### The journal

A parked call's record gets a segment `park` with the parker as its extension. It closes with
`retrieved` (someone took it), `timeout` (it came back) or `hung_up` (the parked party left). The
leg of the device that took it has the role `retrieve`.

## BLF and park keys

Every slot has a hint in its department's hint context: `exten => 700,hint,Stasis:ext-700`. The
engine sets the device state `Stasis:ext-<number>` to in use while a call waits on the slot and
to not in use otherwise, and again after every connect to Asterisk. A phone's BLF or park key on
the slot's number shows it; pressing the key transfers to the slot (park) or dials it (take). The
device keys of kind `park` hold the slot's number (presence.md).

## Live state

The engine tells the server after every change of a slot; the server publishes the bus event
`parking_changed` with `slot_id`, `department_id`, `number` and `calls`, and the live event
`parking.changed` ([live-events.md](live-events.md)), on which the Parking page loads again. `GET /api/park-slots`
answers each slot with the calls parked on it now (`calls`: who waits, who parked, since when,
when it comes back).

## The API

| Route | Permission |
|---|---|
| `GET`, `POST /api/park-slots`, `GET`, `PATCH`, `DELETE /api/park-slots/{id}` | parking.view, parking.edit |
| `GET /api/parking/settings` | parking.view |
| `PATCH /api/parking/settings` | server.config; a change from a browser session needs a step-up, an API token does not |
| `POST /api/calls/{id}/park` | your own calls; another extension's needs call.control in its department and in the call's |
| `POST /api/park-slots/{id}/retrieve` | your own extension; another's needs call.control |

The park request answers the parked call (`slot_id`, `returns_at`). The retrieve request rings
the extension's devices with the parked party; the first to answer talks with it. Every change
writes an audit entry: `park_slot.created`, `park_slot.updated`, `park_slot.deleted`,
`parking.settings_updated`, `call.parked`, `call.retrieved`. The command line has the group
`neopbx parking`.

## The console

The page Parking (`/supervisor/live/parking`, and Parking slots at `/admin/devices/parking` for `parking.edit`) lists the slots with the calls that wait on each, how long they have
waited and when they come back, live. Anyone with call.control (or the slot's own people) takes a
call from there to their own extension. Admins with parking.edit add and change slots in a sheet
and change the dial codes and the limit in the settings below the list.

## Tests

```sh
cd neopbx-server
go test -run 'Park|Slot|Retrieve|Lamps' ./engine/
go test ./parking/
go test -run 'ParkSlots|ParkingSettings' ./console/
go test -tags calls -run 'TestAPhoneParks|TestAParkedCallComesBack' ./calls/
```

The engine's rules are unit tests against the fake Asterisk (`engine/park_test.go`): parking by a
phone's transfer and taking by dialling, the return to the parker and what follows when nobody
answers, a full slot that refuses the transfer, the park code's first free slot, the retrieve code
with a parker, another company's slot, the API's park and retrieve, a slot's own music and the
lamps after a reconnect. The call tests park through the real Asterisk with phones of the farm
and check the audio by frequency both ways.
