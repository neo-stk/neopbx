# Hot desking

A shared desk phone belongs to nobody until someone logs in at it with a dial code and their PIN.
From then on, until they log out, the phone rings for their extension and calls as it; at the
phone's logout time it logs out by itself. This page describes how that works.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/hotdesk` | The shared phones and the people who may log in, the engine's directory, the dial code's application, the `pbx.Part`, the automatic logout |
| `neopbx-server/pinhash` | The stored form of the PIN |
| `neopbx-server/console/routes/callfeatures` (`hotdesk.go`) | The API |
| `web-ui/src/routes/(console)/admin/devices/hot-desking` | The console page |

## Shared phones

A desk phone, an analogue adapter or a SIP device of any extension can be shared; a web caller
or an app belongs to its person and cannot. The extension it belongs to is its home: while nobody
is logged in, the phone rings for that extension. Give the shared phones an extension of their own
(the seed's "Hot desk", 290).

What the phone calls while nobody is logged in is `idle_calls`: `emergency`, the default of a new
shared phone, reaches emergency numbers and the hot desking code alone; `all` reaches whatever the
home extension may call. Phones shared before this setting existed keep `all`. The engine applies it
before pickup, dial codes and routing (`engine.Device.Only`), and to a transfer the idle phone asks
for. Emergency calls always go out, with the phone's own emergency caller ID, also while someone is
logged in.

A shared phone may have a daily logout time (`HH:MM` in its department's time zone, else the
server's). The job "hot desk logout" logs every phone out whose logout time has come since its
login, every 30 seconds.

## Who may log in

An extension may log in at shared phones when an admin allowed it (`allowed`, permission
extension.edit) and it has a PIN. People set their own PIN in the console (My status, part "PIN for
shared phones") or the API; admins set anyone's on the Hot desking page. A PIN has 4 to 12 digits and is neither one digit
repeated nor a run. It is stored as an HMAC-SHA256 under a key made from the server secret
(package `pinhash`), and never answered, logged or audited. In multi-company mode an extension logs
in only at its own company's phones.

## Logging in and out

The dial code is `*77*` by default (`/api/hotdesk/settings`). It is the row `hotdesk` of the feature
code table ([forwarding.md](forwarding.md)), under that table's rules:

| Dialled | What happens |
|---|---|
| `*77*201` | The phone asks for the PIN (`voicemail.enter_pin`); the right PIN and # log extension 201 in, and the phone says so with the extension's number |
| `*77*` while someone is logged in | Logs out |
| `*77*` while nobody is | The phone asks for the extension, then the PIN |

A wrong PIN is said and asked again, three times per call. Five wrong PINs in a row lock the
extension out of hot desking for 15 minutes (audit `hotdesk.locked`); then it has five tries
again. A new PIN ends the lockout. A phone that is not shared, an extension that may not log in or has no PIN hears
`phone.hotdesk_refused`. A login at a second phone logs the first one out (roaming).

Admins also log people in and out from the console or the API (`/login`, `/logout`). The login asks for
no PIN, so it needs `device.edit` in the department of the phone and in that of the extension, as adding
a phone to the extension does; one's own extension needs it for the phone only,
unless an admin is signed in as the person.

## How the phone follows the person

The phone's PJSIP endpoint stays `dev-<id>` with its own login. What
changes is the mapping from device to extension:

- **In the engine.** `hotdesk.Store.Directory` wraps the engine's directory: the phone's device
  answers with the logged-in extension (`DeviceByResource`), so its calls come from that extension
  with its rights and caller ID; the extension's devices include the phone (`Devices`), so calls
  to the extension ring it, and its home extension's no longer do. A login from the phone counts at
  once; the store writes it in the background.
- **In the live state.** The live hub ([live-events.md](live-events.md)) reads devices through the
  same directory, so the live calls and presence count the phone for the person logged in. A
  device's registration is read again at its next registration event.
- **For a call that is up.** It stays with the extension that was logged in when it began, also after a
  logout, the next login or a restart of the server: that person sees and controls it from the console and
  their apps, and whoever logs in next does not ([calling.md](calling.md)). The handset itself still talks,
  holds, transfers and hangs up.
- **In Asterisk.** `hotdesk.Part` (after core calling's and presence's parts) gives the phone's
  endpoint the person's caller ID name and number, message lamp and BLF scope, and moves the device
  from its home extension's hint into the person's.
  Presence's part gives it the lamps of the extensions that person may see, also when they have no
  device of their own.
- **On the phone.** Its files hold the person's name, extension, language and keys
  ("What the phone's files hold" below), and it is told to fetch them after every login and logout.

After every login and logout the server publishes the bus event `hotdesk_changed` (`device_id`,
`extension_id`, `department_id`, `by`: phone, api, automatic, roaming or company_move). The live event
`hotdesk.changed` ([live-events.md](live-events.md)) carries the same to the console, and the Hot
desking page loads again on it.

## What the phone's files hold

The phone signs in with its own SIP login whoever uses it: no person's SIP password is ever in a
shared phone's file. The rest is built at every fetch from who is logged in then
(`provisioning/dbstore/hotdesk.go`, [provisioning.md](provisioning.md)):

| | Somebody is logged in | Nobody is |
|---|---|---|
| Line | Their extension and name | "Hot desk" and the home extension's number |
| Language | Theirs | The phone's |
| Keys | Those of their own desk phone, else their web caller's, which holds their favourites | The home device's, else the phone's own |
| Login key | "Log out" on the first key that is no line key | "Log in" there |

Both login keys dial the hot desking code; the keys from there on move up by one. A key to an
extension the person may not see is empty. The keys an admin set on the shared phone itself are not
the person's, so they are not shown to them.

Every key of the phone and of every expansion module it can have is written, the unused ones as
empty, so a key of the person before does not stay. A shared phone keeps no list of its calls where
the model's file can say so: Yealink's `features.save_call_history` and Grandstream's Call Log. The
other models get the warning `history_stays`.

The job `shared-phones` tells the phone with a SIP NOTIFY: at once, after a login or logout by dial
code six seconds later, when that call is over, and again every minute, up to ten times, until it
fetched its files after the change. A phone that is not registered is told once it is back. Like a
change of keys it opens no provisioning window. A change of the person's keys tells the phone too.
The preview of the files (`GET /api/phones/{id}/config`) leaves out the keys of a person whose
devices the reader may not see.

## The API

| Route | Permission |
|---|---|
| `GET /api/hotdesk/devices`, `GET /api/hotdesk/devices/{device_id}` | device.view |
| `PUT`, `DELETE /api/hotdesk/devices/{device_id}`, `POST .../login`, `POST .../logout` | device.edit |
| `GET /api/hotdesk/settings` | device.view |
| `PATCH /api/hotdesk/settings` | server.config; a change from a browser session needs a step-up, an API token does not |
| `GET`, `PATCH /api/extensions/{id}/hotdesk` | your own extension (its PIN); others' and `allowed` need extension.view, extension.edit |

Every change writes an audit entry: `hotdesk.device_added`, `hotdesk.device_updated`,
`hotdesk.device_removed`, `hotdesk.logged_in`, `hotdesk.logged_out`, `hotdesk.locked`,
`hotdesk.user_updated`, `hotdesk.settings_updated`. The command line has the group
`neopbx hot-desking`.

## The console

The page Hot desking (`/admin/devices/hot-desking`, under **Admin › Devices**) lists the shared phones with who is logged in since when and
their logout time, live. Admins share a phone, change its logout time and what it calls while idle, log someone in or out, and
change the dial code there. On Status and forwarding (`/phone/status`) every person whose extension may log in at shared
phones sets their own PIN; the page says when wrong PINs locked the extension out.

## Tests

```sh
cd neopbx-server
go test ./hotdesk/ ./pinhash/
go test -run HotDesking ./console/
go test -run TestASharedPhone ./console/ ./presence/ ./provisioning/dbstore/
go test -run TestAnIdleSharedPhone ./engine/
go test -tags calls -run TestASharedDeskPhoneRingsForWhoLoggedIn ./calls/
```

The tests share only desk phones, need the permission for a login, move a login between phones,
map the phone to its person in the engine's directory and in Asterisk's configuration, log in and
out by phone with the code and the PIN through the engine, lock an extension out after five wrong
PINs and keep the PIN out of the audit log, and log out at the logout time. The call test logs a
phone of the farm in through the real Asterisk, rings it for the extension with audio both ways,
logs it out and checks it no longer rings.
