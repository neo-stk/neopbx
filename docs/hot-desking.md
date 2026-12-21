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
is logged in, the phone rings for that extension and calls as it. Give the shared phones an
extension of their own (the seed's "Hot desk", 290) and bar its outside calls if an idle phone
should only reach colleagues and emergency numbers; emergency calls always go out, with the
phone's own emergency caller ID, also while someone is logged in.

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
extension out of hot desking for 15 minutes (audit `hotdesk.locked`); a new PIN ends the lockout. A
phone that is not shared, an extension that may not log in or has no PIN hears
`phone.hotdesk_refused`. A login at a second phone logs the first one out (roaming).

Admins also log people in and out from the console or the API (`/login`, `/logout`).

## How the phone follows the person

The phone's PJSIP endpoint stays `dev-<id>` with its own login: nothing on the phone changes. What
changes is the mapping from device to extension:

- **In the engine.** `hotdesk.Store.Directory` wraps the engine's directory: the phone's device
  answers with the logged-in extension (`DeviceByResource`), so its calls come from that extension
  with its rights and caller ID; the extension's devices include the phone (`Devices`), so calls
  to the extension ring it, and its home extension's no longer do. A login from the phone counts at
  once; the store writes it in the background.
- **In the live state.** The live hub ([live-events.md](live-events.md)) reads devices through the
  same directory, so the live calls and presence count the phone for the person logged in. A
  device's registration is read again at its next registration event.
- **In Asterisk.** `hotdesk.Part` (after core calling's and presence's parts) gives the phone's
  endpoint the person's caller ID name and number, message lamp and BLF scope, and moves the device
  from its home extension's hint into the person's.
- **On the phone's keys.** After every login and logout the server publishes the bus event
  `hotdesk_changed` (`device_id`, `extension_id`, `department_id`, `by`: phone, api, automatic,
  roaming or company_move). Provisioning listens to it to push the logged-in person's keys (the
  seam; see "What is not there yet"). The live event `hotdesk.changed` ([live-events.md](live-events.md)) carries the
  same to the console, and the Hot desking page loads again on it.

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
their logout time, live. Admins share a phone, change its logout time, log someone in or out, and
change the dial code there. On Status and forwarding (`/phone/status`) every person whose extension may log in at shared
phones sets their own PIN; the page says when wrong PINs locked the extension out.

## What is not there yet

- Provisioning does not listen to `hotdesk_changed` yet: a phone keeps the keys of its own profile
  after a login.
- An idle shared phone does not show its own display text; it shows its home extension.

## Tests

```sh
cd neopbx-server
go test ./hotdesk/ ./pinhash/
go test -run HotDesking ./console/
go test -tags calls -run TestASharedDeskPhoneRingsForWhoLoggedIn ./calls/
```

The tests share only desk phones, need the permission for a login, move a login between phones,
map the phone to its person in the engine's directory and in Asterisk's configuration, log in and
out by phone with the code and the PIN through the engine, lock an extension out after five wrong
PINs and keep the PIN out of the audit log, and log out at the logout time. The call test logs a
phone of the farm in through the real Asterisk, rings it for the extension with audio both ways,
logs it out and checks it no longer rings.
