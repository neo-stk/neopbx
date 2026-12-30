# Mobile push relay

[Deutsch](push-relay.de.md)

NeoPBX wakes the phone app for calls, chat, voicemail, faxes and people who wait to be let into a meeting. The app reads the details from the phone
system that sent the wake. NeoPBX selects `https://push.neopbx.org` by default. Change the mode in
Settings → General → Mobile push. Off stops sending new wakes. Own relay uses an HTTPS origin you
provide. The Phone system page shows registration and delivery counts since this server started. An own relay in a private network, such as `10.0.0.0/8`, is reached only when that
network is listed in `NEOPBX_PUSH_RELAY_NETWORKS` (CIDR, comma separated); the server reaches no
other private address for push.

## What the relay sees

The relay sees the NeoPBX server's relay id and connection address, the device's push token,
its platform, a wake kind, and a random handle. Apple and Google receive a device token and an
opaque wake payload. They can see delivery metadata such as the timing of the push. Callers'
names, numbers, chat text, voicemail, faxes and NeoPBX session credentials stay on the phone system.
The relay holds each request only while sending it. Logs show a short hash of a failed device
token. Metrics have platform, wake kind and result labels and carry no device or server id.

On iOS, a PushKit wake has `aps: {}`, `handle` and `server_id`. The push type tells the app it is
an incoming call. The app can immediately report the call to CallKit with a locally generated
UUID and a generic caller label. It then reads the pending call from its own server, updates the
label, and signs in to SIP. The wake handle has no call id or caller information in it. The app
uses the server id to find its saved account. A handle and server id grant no access by themselves.
Because the relay keeps no list of which device belongs to which server, any registered server can
send an opaque wake carrying its own server id to a push token it knows, within the limits in
[Limits](#limits). NeoPBX seals push tokens in its database and never returns them through the API, and the app
ignores wakes whose server id does not match a saved account.

After an answer on another device or when the caller hangs up, the relay sends Android an
`ended_elsewhere` data wake. iOS uses the alert token with a background notification. iOS can
coalesce or delay background notifications. The app checks whether the call still rings as soon
as it connects and follows the live events socket while it shows the call. A VoIP push is for a
new call that must be reported to CallKit. The relay uses the alert token for iOS chat,
voicemail and fax too. The system notification has a generic localised label and the app can fetch the
text from NeoPBX under its session. Android uses data messages for every wake.

## Phone system API

`GET /api/settings/push-relay` reports the mode, address, registration id and delivery status.
`PATCH /api/settings/push-relay` takes `mode` (`default`, `off` or `own`) and `url` for an own relay.
Set `register` to `true` to register now, and give `registration_key` for a closed relay. The
registration key is used once. NeoPBX seals the issued credential in its database. The API
answers the server id, which apps use to find their account. The default relay registers on the
first phone's token registration. The mode and URL apply to new wakes right away.

Both settings routes need `server.config`. Changes from a browser session require a step-up.
For a closed relay, send the key on standard input to keep it out of the command line:

```sh
neopbx settings push-relay-set --mode own --relay-url https://relay.example.com \
    --register true --registration-key-stdin
neopbx settings push-relay
```

A signed-in phone uses `PUT /api/me/devices/{id}/push` with its session, CSRF token and
`X-Neopbx-Sip-Password`. The id is the device id of its own extension. The route takes `platform`
(`ios_voip`, `ios_alert` or `android`), `kind` (`voip` for `ios_voip`, `alert` for the others),
`app_version`, `app_id`, `token` and `device_credential`. Generate the device credential by
concatenating two independently generated 16-byte values encoded in unpadded base64url. Keep it
in the app's secure storage. Send the same credential for both iOS registrations. Refresh the
registration when the push service issues a new token. The result `server_id` may be empty while
the relay is off or awaiting registration.

The registration also carries `alerts_off`, the alert wakes the app's notification settings turned
off (`message`, `voicemail`, `fax`, `knock`), each at most once; left out, every alert is on. The server
sends no wake of such a kind to the device, through the relay or otherwise, and keeps no pending
item for it. The app sends the field only when something is off, and registers again whenever a
switch changes. Calls always wake the phone.

A sign-in without a calling device, such as a person whose voicemail box stays while they have
no extension, registers the phone for the account's notices instead: `PUT /api/me/push` with the
session or app session and the same body, but only an alert token (`android` or `ios_alert`;
`ios_voip` is refused with 400 `mobile_push_input_invalid`, since only a calling device takes
calls). A sign-in that has an active calling device is refused with 409 `mobile_push_has_device`:
its device takes the phone's wakes. Message, voicemail and fax wakes of the account reach it, by
the same `alerts_off`; calls never do. There is one such registration per sign-in. It ends with the
sign-in (sign-out, a revoked or expired session, a new sign-in of the app on the same phone), with
the account's disabling and with its deletion, and it is never tied to an extension, so it never
passes to an extension's next holder or to the phone's next sign-in. A new device credential drops
the earlier registration's items. A credential that a registration of another account holds is
refused with 409 `mobile_push_credential_taken`; one that another sign-in of the same account
holds replaces that sign-in's registration. A token registered here leaves the phone's calling device
registration and the other way round, also when both registrations come at the same moment, so
the phone gets each wake once. A wake already on its way while the token moves is dropped, not
sent twice; its item stays in the registration it was meant for. `DELETE /api/me/push` ends it
(`removed` says whether there was one), and `GET /api/me/push/pending?handle=<handle>` with
`Authorization: Device <device_credential>` lists its items. The app registers here only after the
phone system said the sign-in has no extension, never because it does not know its calling device
yet, as at a cold start. It switches to the calling device's registration, with a new credential,
as soon as the sign-in has one (at the next start, call or return to the screen), and back here
when the extension is taken away while the app runs. When an administrator takes the extension
away or deletes it, or deletes the calling device, NeoPBX moves the phone here itself, also while
the app is closed: the calling device's alert token (`android` or `ios_alert`) becomes this
sign-in's registration with the device's credential and `alerts_off`, so the app lists its items
here with the credential it has. The `ios_voip` token ends with the device, and the device's
pending items stay behind. Nothing moves for a sign-in that has ended, that still has another
active calling device, or whose credential a registration of another account holds.

After a wake, use `GET /api/me/devices/{id}/push/pending?handle=<handle>&limit=20&offset=0` with
`Authorization: Device <device_credential>`. The phone can look up one handle or omit the filter
to list pending items. It receives `items`, `total`, `limit` and `offset`. A call has `item_id`
(the call id), `state` (`ringing` or `missed`), `from_name` and `from_number`. Chat, voicemail and
fax items give the id to fetch through the regular signed-in API. A fax wakes the people who read
its box when it arrived, and the person who sent it when it went out or failed ([fax.md](fax.md#where-it-goes)). A `knock`
wakes the Android phones of a meeting's organiser when somebody waits to be let in and once more when nobody does
([meetings.md](meetings.md#who-knocks)); its item is the meeting's id, and the app reads who waits. Only the device can read these
pending items. A mobile push registration and its pending items go away with the sign-in or the
device. Pending items expire after seven days. The phone can also use
`DELETE /api/me/devices/{id}/push` with its session and SIP password to remove its registrations.

A phone a wake rang declines that call with `POST /api/me/devices/{id}/push/decline` and the
wake's `handle`, with its device credential and no session. The call stops ringing on this phone
and is no missed call here; the person's other devices keep ringing. When no other device of the
person rings, the person declined the call, as on a desk phone.

`POST /api/me/devices/{id}/push/test` with the session and SIP password rings the person's own
phone as a test: an `incoming_call` wake after `delay_seconds` (0 to 60), so the person can close
the app or lock the phone first. Its pending item has `item_id` `test` and no caller, and its state
says what became of it: `test_waiting` before it goes out, `test_sent` once the relay took it, and
`test_failed` when the relay, Apple or Google refused it. One device may ask once a minute.

The call engine offers a sleeping device when the person's routing or queue offer actually rings
that device. A connected SIP device rings through SIP. A connected app device whose socket carried
nothing for 40 seconds rings through SIP and gets a wake too: the phone may have frozen the app
([mobile.md](mobile.md#off-the-screen)). A waking phone app registers and calls
`POST /api/me/calls/{id}/answer` with its `device_id` to take the exact ringing call it showed; the
engine rings only that device with `X-NeoPBX-Take: <call id>` and leaves any other simultaneous
ringing call untouched ([own-devices.md](own-devices.md)). Desk phones and the web caller keep
directed pickup as before. Each mobile device gets one incoming wake per call. Delivery runs
through bounded queues outside the call engine. The device reports a missed call via its pending
list if nobody answered it.

### The app's side

The phone app (`apps/mobile/lib/features/push/`, [mobile.md](mobile.md#push)) registers with
every signed-in phone system once the server issued its calling device and SIP password, and
again when the platform gives it a new token. It keeps one device credential per sign-in in the
phone's secure storage, and the server id the registration answers to find the phone system a
wake belongs to. A wake for a server id the app does not know (any more) ends its call as soon
as Dart reads it; until then the call screen shows it, as on iOS every VoIP push must. For a
call, the app reads the pending item by its handle, shows the caller, follows the item while the
call rings and answers with `POST /api/me/calls/{id}/answer`. Signing out or removing the phone
system ends the app session, and the server removes the registration with it; the app deletes
its credential.

### Device integration

The mobile routes refer to the existing `devices.id`. The phone obtains an app device and its
SIP password through `POST /api/webcaller/credentials` with `client_kind: mobile`
([own-devices.md](own-devices.md)). The two
packages share the app device id and SIP credential. `mobilepush.verifyDevice` checks the id,
extension ownership and the SIP credential. Removing the device through `DELETE /api/me/devices/{id}`
or `DELETE /api/devices/{id}` cascades to mobile push data and
triggers an immediate refresh of the wakeable device set through `calling.Store.OnChange`.
Declining a call on another device of the person ends the mobile wake without recording a missed call.
The pending credential belongs to the registration and works after the SIP password has expired,
while the sign-in is still valid. Re-register both tokens after a new sign-in.

## Relay protocol

1. `POST /v1/register` takes an empty body over HTTPS and answers `201` with `server_id` and `key`.
2. A closed relay requires `Authorization: Bearer <registration_key>` for registration.
3. An open relay uses rate limits by connection address and for all registrations together.
4. `POST /v1/wake` takes JSON with exactly `token`, `platform`, `kind` and `handle`.
5. The handle is 16 random bytes in unpadded base64url. Use the same handle to end a wake.
6. Send `X-Neopbx-Server`, `X-Neopbx-Timestamp`, `X-Neopbx-Nonce`, `X-Neopbx-Epoch` and `X-Neopbx-Signature`.
7. The timestamp is RFC 3339 UTC in milliseconds with `Z`. The nonce is a fresh opaque handle.
8. The signature is unpadded base64url HMAC-SHA256 with the per-server key text from step 1.
9. On HTTP `409 stale_epoch`, use the returned `epoch`, make a new nonce, and sign again.
10. HTTP `200` with `sent` means the provider accepted the wake. `gone` means delete that token.

Join these lines with LF, with no trailing LF. Use lowercase hex for the hash of the exact JSON
body. The signature covers the epoch so a wake captured before a relay restart cannot be replayed.

```text
POST
/v1/wake
<server_id>
<timestamp>
<nonce>
<epoch, empty before the first wake>
<sha256_of_body>
```

```json
{
  "token": "<opaque push token>",
  "platform": "android",
  "kind": "incoming_call",
  "handle": "<base64url handle>"
}
```

Kinds are `incoming_call`, `ended_elsewhere`, `message`, `voicemail`, `fax` and `knock`. `ios_voip`
takes `incoming_call`. `ios_alert` takes `ended_elsewhere`, `message`, `voicemail` and `fax`.
`android` takes all six. A relay from before `fax` or `knock` refuses such a wake as
`invalid_request`: the phone then gets no notice of it, and the other kinds are not affected. An authenticated
wake admits a timestamp up to 30 seconds old and 5 seconds ahead. Nonces are single use within
that window. The limits are in [Limits](#limits).

`rate_limited` is HTTP 429. `platform_off` and `provider_unavailable` are 503. `provider_refused`
is 502. An invalid signature is 401 and an already-used nonce is 409. `invalid_request` is 400.
`gone` means APNs confirmed an unregistered or expired token, or FCM confirmed a removed or
invalid device token. A topic mismatch, credential failure or quota error leaves the token in
place. Delivery has a four-second budget. The relay honours `Retry-After` when it falls within
that budget and retries only statuses the provider allows in that time. A failing provider's
circuit opens after five failures and gives it at least 30 seconds before a probe.

## Limits

Anyone can register with an open relay, and a server id costs nothing. The limits therefore
hold for the address a request comes from as well as for the server id, so a party cannot
take the share of other phone systems by registering more ids.

The source address is an IPv4 address or the IPv6 /64 it is in. Behind a reverse proxy, list
the proxy's networks in `NEOPBX_RELAY_TRUSTED_PROXIES`. The relay then walks `X-Forwarded-For`
from the last hop until it reaches an address outside the trusted networks, and uses that one.
Without it, every phone system behind the proxy shares one source.

| Limit | Default | Setting |
|---|---|---|
| Wakes of the whole relay | 300 a second, burst 600 | `NEOPBX_RELAY_WAKES_PER_SECOND` |
| Wakes from one source address | 60 a second, burst 240 | `NEOPBX_RELAY_SOURCE_WAKES_PER_SECOND` |
| Wakes of one server id | 30 a second, burst 120 | `NEOPBX_RELAY_SERVER_WAKES_PER_SECOND` |
| Registrations from one source address | 60 an hour, burst 5 | `NEOPBX_RELAY_SOURCE_REGISTRATIONS_PER_HOUR` |
| Registrations of the whole relay | 20 a second, burst 3600 | fixed |
| Deliveries in progress | 128, of which chat, voicemail and fax may use 96 | fixed |

A wake is admitted only when its source, its server id and the whole relay all have room. The
bursts are four seconds' worth of the rate for a source and a server, and two seconds' worth for
the whole relay. Calls (`incoming_call` and `ended_elsewhere`) can use every bucket to the end.
Chat, voicemail and fax wakes leave a quarter of a source's or server's bucket and half of the whole
relay's bucket to calls.

When the whole relay's bucket falls below half, the relay is short and sheds load fairly. It
admits only calls, and only from networks whose use over the last few seconds is below an equal
share of half the relay's rate. A network is an IPv4 /24 or an IPv6 /48. The other half refills
the bucket, so a phone system that sends few wakes keeps getting through while others send as
fast as they can. When the relay has room, anyone can use it. New registrations share their budget
in the same way, counted over the last minute. Below a quarter of it, the networks of one IPv6 /32
have one share together.

A wake that the provider refuses or reports gone costs its source and server four more wakes.
The relay's memory stays bounded whatever is sent: it keeps at most 16384 sources, server ids
and networks each, and drops idle entries first when a list is full. Nonces are kept for the
timestamp window only.

Raise the whole relay's rate when your Apple and Google quotas and the machine allow more. Raise
the per-source rate when several phone systems send from one address. Lower the registration
rate or close registration with `NEOPBX_RELAY_REGISTRATION_KEY` for a relay that only your own
servers use. Restart the relay after a change.

These limits do not stop a party that holds addresses in many networks, such as a botnet: each
of its networks gets a share while the relay is short. A closed relay is the defence for that.
The relay keeps no accounts and nothing about callers.

## Run your own relay

Use a phone build whose bundle or package matches the provider project you configure. Build the
relay from the checkout with `cd relay && go build -o neopbx-relay ./cmd/neopbx-relay` or
`docker build -t neopbx-relay relay` from the repository root. This module uses the Go standard
library. The server reuses its wire types and signing code without importing the provider clients
into the server binary.

Apple needs a Push Notifications signing key (`.p8`), its key id and Apple team id. Give the app
both the alert and VoIP capabilities. The relay signs ES256 provider tokens and connects over
HTTP/2. Calls use the bundle id plus `.voip`, priority 10 and immediate expiry. Regular alerts
use the bundle id, priority 10 and a one-minute expiry. iOS cancellation uses a background
push with priority 5 and immediate expiry. Run a separate relay for sandbox builds.

Enable Firebase Cloud Messaging HTTP v1 for the app's Google project. Create a service account
with permission to send FCM messages for that project. Put its JSON file on the relay machine.
The relay exchanges a short-lived signed OAuth assertion for an access token and sends Android
data messages with high priority and a TTL of 20 seconds for calls or 60 seconds for alerts.

The relay starts when either provider key is missing. `GET /health` reports `ios_voip`,
`ios_alert` and `android` as booleans. Serve the relay over HTTPS. Set its TLS files directly or
bind it to loopback behind a reverse proxy that holds the certificate. Keep `/metrics` on the
operator's network. Avoid logging sensitive headers or request bodies in the proxy.

| Variable | Value |
|---|---|
| `NEOPBX_RELAY_LISTEN` | Listen address, `127.0.0.1:3379` by default. The image listens on port 3379 on its container network. |
| `NEOPBX_RELAY_MASTER_KEY_FILE` | A file containing 32 raw random bytes, used for server credentials. With no file, credentials last for one process only. |
| `NEOPBX_RELAY_TRUSTED_PROXIES` | Comma-separated CIDR networks of your reverse proxies. Unset means use the connection address for limits. |
| `NEOPBX_RELAY_WAKES_PER_SECOND`, `NEOPBX_RELAY_SOURCE_WAKES_PER_SECOND`, `NEOPBX_RELAY_SERVER_WAKES_PER_SECOND`, `NEOPBX_RELAY_SOURCE_REGISTRATIONS_PER_HOUR` | Limits, see [Limits](#limits). Unset keeps the default. |
| `NEOPBX_RELAY_REGISTRATION_KEY` | Shared secret for closed registration. An unset value allows open registration. |
| `NEOPBX_RELAY_TLS_CERT_FILE`, `NEOPBX_RELAY_TLS_KEY_FILE` | HTTPS certificate chain and private key. Set both for direct HTTPS. |
| `NEOPBX_RELAY_APNS_KEY_FILE` | Apple `.p8` file. Leave unset to turn off Apple delivery. |
| `NEOPBX_RELAY_APNS_TEAM_ID`, `NEOPBX_RELAY_APNS_KEY_ID` | Apple team and signing key ids. |
| `NEOPBX_RELAY_APNS_BUNDLE_ID` | Apple bundle id, `org.neopbx.app` by default. |
| `NEOPBX_RELAY_APNS_ENVIRONMENT` | `production` (default) or `sandbox`. |
| `NEOPBX_RELAY_FCM_ACCOUNT_FILE` | Google service account JSON. Leave unset to turn off Android delivery. |
| `NEOPBX_RELAY_FCM_PACKAGE_ID` | Android package id, `org.neopbx.app` by default. |

Generate the master key with `openssl rand -out master.key 32` in a private folder. Give the relay
user read access to these files and no other account except the owner. The
[systemd unit](examples/neopbx-relay.service) uses `/etc/neopbx-relay/relay.env`. The
[Compose example](examples/neopbx-relay.compose.yml) uses a `relay.env` next to it and a read-only
`keys` folder. For the image, make the files readable by UID 5062. Its default healthcheck
expects loopback HTTP on port 3379. Put HTTPS in front of this listener with the example.

For a systemd install, create the `neopbx-relay` service user and group, install the binary in
`/usr/local/bin`, and copy the unit to `/etc/systemd/system`. Put your settings and key paths in
`/etc/neopbx-relay/relay.env`, readable only by the service operator. Then run
`systemctl daemon-reload` and `systemctl enable --now neopbx-relay` as root. The unit runs the
relay without root privileges.

For Compose, place the environment file next to the example, use the mounted `/keys/` paths in
its settings, and run `docker compose -f docs/examples/neopbx-relay.compose.yml up -d --build`
from the checkout. The `keys` folder next to the example stays outside version control.

### Rotate keys

For Apple or Google, create the replacement key with the same app permissions, replace the
file or change its path, and restart the relay. Verify delivery before removing the old key
from the provider account. A registration key change applies to new registrations after restart.
Save the master key across ordinary restarts. A master key change expires every server credential.
Rotate it if exposed and register each NeoPBX server again. The relay has one in-memory replay and
rate-limit state. Run one active instance per relay origin.

### Tests

`cd relay && go test -race ./...` runs local APNs and FCM fakes. `TestFloodingPartyCannotTakeHonestCallWakes`
runs a party with many server ids in twelve networks next to an honest phone system and checks
that every one of the honest system's call wakes arrives. The console tests
`TestMobilePushThroughConsoleRelayAndProviders` and `TestMobilePushNotifierDiscardsOnlyGoneTokensAndReportsErrors`
check a fake Asterisk, a real relay and local providers, plus a separate fake relay. The CI job `mobile push (Android)` runs the
relay with the fake Google service next to a real server and Asterisk, and rings the phone app on
an emulator with its process gone ([mobile.md](mobile.md#push)). Set
`NEOPBX_TEST_POSTGRES_DSN` to run the same server tests on PostgreSQL as well as SQLite.
