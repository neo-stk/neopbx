# Door stations

A door station is an extension without a person whose station opens a door when it hears a code during
a call. The people the administrator listed for the door open it from an answered call with one key on
any phone, or with a button in the web caller, the desktop app and the phone app. The picture of the
station's camera shows while it rings and during the call.

| Package | What it is |
|---|---|
| `neopbx-server/doors` | The doors, the people, the sealed code, the camera's picture, the audit entries, the `pbx.Part` |
| `neopbx-server/engine` (`door.go`) | Who opens a door in a call, the code as tones, the parties' tones kept from the station |
| `neopbx-server/recording` (`companion.go`, `SecretTones`) | Silence in the recording meanwhile |
| `neopbx-server/console/routes/doors` | The API |
| `web-ui/src/lib/extensions/DoorSection.svelte`, `DoorSheet.svelte` | The console: **Admin › Devices › Rooms and doors**, an extension's page |
| `web-ui/src/lib/caller` (`DoorPicture.svelte`, `CallPanel.svelte`), `apps/mobile/lib/features/calls` (`door_camera.dart`) | The call screens |

## Who sets a door up

Making an extension a door station, changing its code, camera or list, and removing it need `door.edit` in the
door's department. Only the owner and the system administrator hold it by default, because whoever has it
decides who gets into the building. `extension.edit` is not enough: a department's manager could list
themselves. The owner can give it to the manager and group admin roles or to a custom role based on them; a
custom role made before the right existed does not have it. With `extension.view` a person sees the door, its
key and its list, without the camera's address and login.

Whoever has a listed extension opens the door, so handing one out needs `door.edit` in the door's department too,
next to the right it needs anyway. Without it the request is refused with 403 `extension_opens_door`, and nothing
changes (`doors/holders.go`):

| What | Where |
|---|---|
| Giving the extension to a person, also to oneself | `PATCH /api/extensions/{id}`; every change of an extension's person goes through `calling.Store.UpdateExtension`, which asks (`calling.HolderChange`). Bulk changes and imports cannot name the person of an existing extension, and the directory sync does not touch extensions. |
| A new phone for it, or its SIP login on another phone | `POST /api/devices`, `POST` and `PATCH /api/phones`, `PUT /api/phones/{id}/handsets/{slot}` |
| Its SIP login shown or renewed | the password routes of `/api/devices`, `/api/phones/{id}/provisioning` with its QR code, rotation and window |
| A login at a shared phone without the person's PIN, or a PIN set for them | `POST /api/hotdesk/devices/{device_id}/login`, `PATCH /api/extensions/{id}/hotdesk` |
| Another mobile number or other forwarding, while a door that lists it has `outside` on | `PATCH /api/extensions/{id}/forwarding`, its exceptions, the bulk change |

The door station's own extension takes the same right for all but the forwarding, since its login and its phone's
file bring the code, and so does moving it to another department (`calling.DepartmentChange`): `door.edit` there
decides about the door from then on.

Whoever signs in as a person has their extension and their rights. So for somebody whose extension is on a door's list,
or who holds `door.edit` in a department themselves, managing how they sign in needs `door.edit` in that
department next to `account.edit` (`access.OpensDoorBeyond`). Without it the request is refused with 403
`account_opens_door`, and nothing changes:

| What | Where |
|---|---|
| A password link | `POST /api/users/{id}/password-link` |
| An app invitation | `POST /api/users/{id}/app-invitations` |
| Another mail address, or confirming the one they have | `PATCH /api/users/{id}`, `POST /api/users/email-confirmations` (skipped with `account_opens_door`) |
| The sign-in source, or letting a directory entry go | `PUT /api/users/{id}/sign-in-source`, `POST /api/users/{id}/directory-entry/release` |
| **Sign in as** | `POST /api/impersonation/start` |
| Turning off the second factor, also by removing the passkey that is it | `DELETE /api/users/{id}/second-factor`, `DELETE /api/users/{id}/passkeys/{passkey_id}` |

A password link or an app invitation made before the person got onto the list, or got the right, stops working while
its maker does not have it, and a running **Sign in as** ends at its next request. Everything else about the account stays with `account.edit`: the name, the language, ending sessions,
disabling and enabling. A manager who should help such people back into their account needs `door.edit`; otherwise the
owner or a system administrator does it. `GET /api/people/{id}` says so in `may.manage_sign_in`, and the console leaves
those controls out.

What people do for themselves needs nothing more: their own phones and apps, their own PIN, a login at a shared
phone with it, their own mobile. A manager who should set up phones for people on a door's list needs `door.edit`.

An extension opens the door for the person it was listed for (`door_people.account_id`). It stays on the list but
opens nothing (`blocked`) while it or their account is off (`off`), and after it lost them (`holder`): their account
was deleted, or somebody took the extension from them, which needs no `door.edit`. It opens the door again once
somebody with `door.edit` gives it to a person or saves the door's list. An extension that was nobody's when it was
listed, such as the desk phone at the reception, opens the door as it is.

## Who opens a door

All of this holds for every opening, whatever asks for it:

- The call is answered and the station is one of its parties. The person does not have it on hold.
- The person's own extension is a party too, on any of its devices. Nobody opens a door for someone
  else: neither `call.control` nor an API token of a department does.
- The door lists the extension, the extension is turned on and, in multi-company mode, in the door's
  company. A move to another company takes it off the list.
- The right goes with the extension, like a key that hangs at a desk: whoever somebody with `door.edit` gives
  it to next opens the door too. The door's page and the API name who has each one now (`holder`).
  During a call the right to open from the console and the apps ends when the extension goes to somebody else,
  who is not on that call and does not open the door from it either (#2777).
- The person's last opening of the door is three seconds ago, and they opened it fewer than six times
  in the last minute; all people together fewer than twenty times.

A phone number opens nothing. The setting `outside`, off for a new door, lets the number a listed
person's call goes on to press the key: their mobile, or one they transfer the door to. A mobile counts as
the extension it belongs to, also when several rang at once in a queue. A caller from outside who is put
through to the door never opens it, whatever number they show, nor does a phone of another phone system, nor a
number that somebody else sent the call to or added for the listed person (`call.control`).

## How the code reaches the station

The engine sends the code to the station's channel alone, 160 ms per tone and 120 ms between them, as
telephone events (RFC 4733) or SIP INFO (`tones`, which sets the DTMF mode of the station's endpoint in
Asterisk). In a call with a door station every other party joins the bridge with `absorbDTMF`, so nothing
anybody presses reaches the station, the code itself included: a party who knows it opens nothing.
`POST /api/calls/{id}/dtmf` is refused on such a call. When the station leaves the call, the parties'
tones pass again. The same holds in a conference room that passes tones on (`dtmf_passthrough`) while a
door station is in it, and the tones of a page reach nobody who is paged. The engine opens no door from a
room or a page.

The key and the apps open doors while the server runs. With the server down no call opens a door. A station then
has two kinds of calls: inbound calls it rings for as the fallback destination, and its own emergency calls. Both
sides talk, and the failsafe sets the station's channel to no tones (`PJSIP_DTMF_MODE()=none`) before it connects
them, whether the station takes telephone events or SIP INFO (`astconf.Device.DoorStation`,
`neopbx-failsafe-door`). A call with a door that was up when the server stopped goes on without its tones, as
before. There is no setting for it: the only people a door could open for are callers from outside. When the doors
cannot be read, no new configuration is written for Asterisk.

With the server down nobody hears the doorbell either: whoever rings at the station is told that only emergency
calls work, and no phone rings (#2904).

The code is a secret:

- It is sealed in the database with a key made from the server secret (`doors.SealPurpose`), and no answer
  of the API holds it, only `has_code`. A restore under another server secret leaves the door without a
  code until it is entered again.
- It is in no log line and no audit entry; an error of Asterisk's REST interface leaves the query out.
- Telephone events and SIP INFO are no sound, so nobody on the call hears it. The recording of the call is
  muted from before the first tone until half a second after the last: it keeps its length and holds
  silence there, about 1.6 seconds for a code of four digits.
- The live board and the call log show nothing of an opening.

Every opening writes `door.opened` into the audit log: which door, which extension and whose it was at that
moment (`person`), on which call, and through what
(`via`: `key`, `api` for the apps, `outside_phone`). `door.added`, `door.updated` and `door.removed` say what
an administrator changed, without the code, the camera's password or its whole address.

## Two stations' settings

| Station | The code | How it takes the code |
|---|---|---|
| Grandstream GDS3710, GDS3712, GDS3702, GDS3705, GDS372x | Remote PIN to Open the Door (`P10457`), up to 8 digits; Enable DTMF Open Door (`P14858`) | Telephone events or SIP INFO; NeoPBX writes both settings into the station's file |
| Akuvox | `Config.DoorSetting.DTMF.Option` (1 to 4 digits) and its code | Telephone events or SIP INFO, by the account's DTMF type; set the code on the station |

The Grandstream settings are in the Configuration Template archive (GDS3710 1.0.13.15, GDS3702 and
GDS3705 1.0.3.18, GDS372x 1.0.3.9). On another model the phone's page warns that the code is to be set on
the station too (`door_code`). A station that listens for tones in the sound itself (in-band) hears what
the people on the call play into it: turn that off on the station.

## The camera

`camera_url` is where the server fetches the picture: a JPEG, a PNG, or an MJPEG stream, of which it takes
the first picture. The GDS37xx answers one at `/snapshot/view0.jpg`. The server signs in with
`camera_user` and `camera_password` (Digest with MD5 or SHA-256, or Basic). The password is sealed and
never answered; the address and the user name are answered to people who may change the door. A new host
in the address drops the password, so it is not sent there.

`camera_certificate` pins the camera's certificate by its SHA-256, optional and for an `https` address only.
`POST /api/doors/{extension_id}/camera-certificate` (**Take the one it shows now** on the page) reads the one
an address shows now, with the TLS handshake alone, for the person to compare and save; a person reads 20 in five
minutes. With a pin that
certificate is the only one: its name, its end and who signed it do not matter, and a camera with another one
gets no request, so neither the login nor what the address holds. `camera_changed_at` says since when it shows
another one, and the page says so too. A new host in the address drops the pin, as it drops the password.

`GET /api/calls/{id}/door/picture` answers the picture of this second to a person whose own call with the
door rings or is up and whom the door lists, and 404 to everyone else and after the call. The caller learns
neither the address nor the login.

| Limit | Value |
|---|---|
| The camera is asked | at most once a second, for all viewers together; three seconds after a failure |
| One person asks | at most six times in two seconds |
| A picture | up to 2 MB and 8192 pixels a side, and it has to be a JPEG or PNG |
| One fetch | 5 seconds; a redirect is refused |
| Where it may be | `https` anywhere, `http` only in the server's networks (private addresses and the local networks of the server settings); never the server itself or a link-local address. The address is checked when the connection is made, whatever the name said before |

Without a pin, an `https` address that is an IP address in the server's networks is taken with any certificate: no
authority signs for one, and `http` is allowed there too.

The phone app and the desktop app show the same picture as the web caller. A desk phone shows the video of
the SIP call when the phone and the station both have it; NeoPBX writes no camera address into desk
phones' files.

## The API

| Route | Permission |
|---|---|
| `GET /api/doors` (`extension_id` for one), `GET /api/doors/{extension_id}` | extension.view |
| `PUT`, `DELETE /api/doors/{extension_id}`, `POST /api/doors/{extension_id}/camera-certificate` | door.edit; a browser session steps up |
| `POST /api/calls/{id}/door/open`, `GET /api/calls/{id}/door/picture` | a person listed for the door, on their own call |

`GET /api/me/calls` names the door in `door` (`name`, `can_open`, `camera`) for the people listed. The command
line has `neopbx doors` and `neopbx my-calls open-door`.

## Tests

```sh
cd neopbx-server
go test ./doors/
go test -run 'Door|TonesPass' ./engine/ ./recording/
go test -run ADoor ./console/
go test -tags calls -run TestADoorStation ./calls/
go test -tags browsercalls ./calls/browsercalls/ -calls.grep 'the door rings'
```

The call test rings a farm phone that plays the station through the real Asterisk, as telephone events and
as SIP INFO: what the others press does not arrive, the code arrives once, and the recording holds silence
and no tones.
