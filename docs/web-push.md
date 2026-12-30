# Web Push for incoming calls

When no tab of the web caller is open, the browser cannot ring: there is no page to hold the SIP
registration. Web Push closes that gap. The server tells the browser's push service "a call is
coming"; the browser shows a notification even with every tab closed; a click opens the web caller,
which registers and takes the call if it still rings.

```
call engine --live events--> webpush.Notifier --RFC 8291, VAPID--> push service of the browser maker
                                                                       |
                                       service worker <-- push --------+
                                       notification --click--> /phone?answer=<call id> --> pickup *20*<own number>
```

The code: `neopbx-server/webpush` (keys, encryption, subscriptions, sending, the notifier),
`neopbx-server/console/routes/webcaller` (the API), `web-ui/src/service-worker/index.ts` and
`web-ui/src/lib/webcaller/{push.ts,sw-logic.ts,install.svelte.ts}` (the browser's side).

## Keys

The server signs every push with its VAPID key pair (RFC 8292, ES256). It makes the pair on first
use and keeps the private key in `server_config` (`webpush.vapid_private`), sealed with a key made
from the server secret, like the other secrets in the store; the public key is
`webpush.vapid_public` and `GET /api/webcaller/push` answers it. A stored key the server cannot
open any more (a new server secret, a backup restored without its keys) is replaced, and every
subscription is dropped, because browsers subscribed with the old key.

The token's contact (`sub`) is the console's address (`NEOPBX_PUBLIC_URL` / `server.public_url`)
when it is https, else `https://neopbx.org`. Apple's push service refuses a token without one.

## Subscriptions

A browser subscribes in Settings of the web caller, "Get calls on this browser when no tab is
open": it asks for notification permission when it was not given, subscribes with the server's key
(`userVisibleOnly: true`) and sends `PushSubscription.toJSON()` to
`POST /api/webcaller/push/subscriptions` with a label such as "Firefox, Linux".

- The endpoint must be an https address, without a port or credentials, of a browser maker's push
  service: `fcm.googleapis.com` (Chrome, Edge on Android, Opera, Samsung Internet),
  `updates.push.services.mozilla.com` (Firefox), any host under `push.apple.com` (Safari, Home
  Screen web apps on iOS) and any host under `notify.windows.com` (Edge on Windows). Anything else is
  refused (`push_endpoint_refused`), so the server never posts to an address a browser made up, and
  its client connects only to public addresses (`ssrfguard`).
- The browser's keys must be a P-256 point and a 16-byte secret (`push_keys_invalid`).
- An endpoint the server knows moves to the account that subscribes with it. An account keeps at
  most 10; a new one beyond that replaces the oldest.
- A subscription belongs to the browser session that made it (only a session may subscribe) and
  goes with it: a sign-out, Sign out everywhere, a session an admin ends and the housekeeping of
  ended sessions delete it. Pushes stop as soon as the session ends, including when it reaches
  the inactivity limit. Remembered sessions have no inactivity limit. The web caller also ends
  the browser's own subscription at the push service when the person signs out, so a shared
  computer never shows the next person the calls of the one who left.
- The list (`GET /api/webcaller/push/subscriptions`) names the push service's host, the label, when
  the last push went out and the last error; it never answers the endpoint or the keys.

## What is pushed

The notifier is an `engine.Sink` next to the console's live events and presence (`sinks` in
`pbxlink.go`). The shared `notifications.Notifier` hands live call events to separate browser and phone queues.
The browser queue holds 1024 events; a full queue drops an event rather than hold up the engine.

| Event | Push | To |
|---|---|---|
| `call.ringing` | `{"type":"call","call_id":"...","at":"..."}`, TTL 45 s, Urgency high, Topic the call's id | the accounts of the called extension and of every extension whose device rings, once per call and account |
| `call.changed` while a queue offers its caller to agents, or while someone rings to join an answered call (`POST /api/calls/{id}/add`) | the same `call` push; for an added person the caller it may name is the person who adds them | the accounts of those agents, once per call and account; the account of the person who is added |
| `call.ended` without an answer, or taken by fax detection without a page | `{"type":"missed","call_id":"...","at":"..."}`, with `"as_fax":true` for a call fax detection took that brought no page; TTL 1 hour | the accounts that got the call's push |
| A fax arrives in a box (`fax.Service.SetReceivedPush`) | `{"type":"fax","fax_id":"...","at":"..."}`, never with a sender, number or subject | the people who read the box (`fax.Readers`, the same as the phone app's fax push; a person's own box only them, P107) |
| A new voicemail message (`voicemail.Service.SetPush`, `notifications.Notifier.Voicemail`) | `{"type":"voicemail","message_id":"...","at":"..."}`, never with the caller; the notification "New voicemail" opens the Voicemail tab | the box's people (`mobilepush.VoicemailAccounts`: the person of a personal box, the people of the extensions a shared box has as members), the same as the phone app's voicemail push |
| Somebody waits to be let into a meeting while nobody who runs it is there (`meetings.Service.SetKnocked`) | `{"type":"knock","meeting_link":"...","at":"..."}`, TTL 5 minutes, Urgency high, at most one a minute per meeting, never with the name of the meeting or of who waits; a click opens the meeting. An open tab that shows the notice itself closes it | the meeting's organiser |
| `POST /api/webcaller/push/test` | `{"type":"test","at":"..."}`, at most 3 a minute per person (429 `push_test_rate_limited`, #465) | the signed-in account |

- No push goes to an extension whose current status has `push` off, unless the emergency service may
  be calling back ([forwarding.md](forwarding.md#a-call-back-after-an-emergency-call)).
- No push goes to the caller's own extension, to an extension without an account or switched off,
  or to an account whose web device holds an open SIP socket: that tab rings by itself.
- Without the setting "Show the caller in push notifications" (`webcaller.push_show_caller`, off by
  default) a push carries no caller: the notification says only "Incoming call, open the phone to
  answer". With it on, `from_name` and `from_number` come along. The message is encrypted for the
  browser (RFC 8291, aes128gcm, one record of at most 4096 bytes), so the push service cannot read
  it either way; the setting decides whether the caller leaves the server at all.
- "Push incoming calls to browsers without an open tab" (`webcaller.push`, on by default) switches
  all of it off, the chat and fax pushes too (`notifications.Notifier` checks it for each). Both settings are in `GET` and `PATCH /api/webcaller/settings` (server.config),
  `neopbx webcaller settings-set`, and in the web caller's settings for people with that permission.
  A change from a browser session needs the password again (step-up); an API token does not.
- A push service that answers 404 or 410 has forgotten the subscription: the server deletes it.
  Any other failure is kept as the subscription's `last_error`.

A `fax` push shows "New fax" with "Open NeoPBX to read it." and opens `/phone/fax?fax=<id>`; the
tab opens the fax only if the person still reads it. It has the tag of the page's own notice of a new
fax (`neopbx-fax-<id>`), so a hidden open tab and the push show one notification. While a web
caller tab is visible, it says a new fax or chat message in the page, so the service worker closes
the push's notification as soon as it showed it: the browser still sees a notification for the push
(Safari counts silent pushes against the subscription, Chrome shows its own notice for one), and
the person sees the page's line only. A ringing or missed call keeps its notification.

The service worker shows `call` and `missed` with the same tag (a `missed` with `as_fax` says "Missed call, sounded like a fax machine"), so "Missed call" replaces "Incoming
call". It takes the sentences in the person's language from the app (the app hands them over when it
starts); until then they are English.

## The click

A click on a call's notification focuses an open tab of the web caller and tells it the call's id,
or opens `/phone?answer=<call id>`. Once the softphone is registered, the phone page reads the live
call (`GET /api/calls/live`): when it still rings, the page dials the pickup code with its own
number (`*20*<number>`, the engine's directed pickup), which joins the browser to the ringing call.
A person may always pick up a call that rings at their own extension, whatever the department's
pickup rule. A queue's offer and a call the person is added to do not ring as a call of their own: the page
asks for them by their id (`POST /api/me/calls/{id}/answer`), and the browser answers that call by itself. When the call ended or someone else took it, the page says so.

## What browsers allow

From the browser makers' own documentation (December 2026):

| Browser | Web Push | Notes |
|---|---|---|
| Chrome, Edge and other Chromium browsers on Windows, macOS, Linux | yes, in a normal tab | Pushes arrive only while the browser runs (it may run in the background with no window). Every push must show a notification; Chrome shows a generic one otherwise. |
| Chrome on Android | yes | Arrives also when Chrome is closed. |
| Firefox on the desktop and on Android | yes | On the desktop only while Firefox runs. Pushes that show no notification count against a quota that resets on each visit. |
| Safari on macOS 13 (Ventura) and later | yes | Safari need not run. Every push must show a notification; a push that does not revokes the subscription. Permission is asked only after a click. |
| Safari and every other browser on iPhone and iPad | only for a web app added to the Home Screen, iOS and iPadOS 16.4 and later | In a normal tab there is no push; the web caller says so and how to add it (Share, Add to Home Screen). The manifest has `display: standalone`, which iOS needs for a Home Screen web app. |

So on a desktop a browser that is quit gets nothing, and no browser can ring as loudly as a phone
app: the notification is the browser's own and plays the system's notification sound once. Pushes
are delivered by Google, Mozilla, Apple or Microsoft; a server without a way out to the internet
cannot push.

## Installable

`web-ui/static/manifest.webmanifest` names the app, its start (`phone`), `display: standalone` and
the NeoPBX app icons, copied unchanged from the branding repository (`static/img/brand/UPSTREAM.md`).
The caller's pages link it with an `apple-touch-icon`. The service worker (`/service-worker.js`,
scope the console's root) caches the app's built files, its static files and the phone page, and
answers them from the cache; a page of the web caller opens from the cache while the network is
gone. It never caches the API, the sockets, the boot script, the branding or uploads
(`sw-logic.ts`, `cacheable`). The server sends the service worker and the manifest with
`Cache-Control: no-cache`, so a new build reaches installed apps at their next start. Chrome and
Edge offer to install the app; Settings shows an Install button then.

## Tests

```sh
cd neopbx-server
go test ./webpush/                                 # RFC 8291 example, VAPID, fake push service, notifier
go test ./console/ -run 'TestPushSubscriptions|TestWebCallerProfile'
go test ./console/webui/ -run ServiceWorker
cd ../web-ui && npx vitest run tests/unit/webcaller
```

The fake push service in `webpush_test.go` checks each push's VAPID token with the server's public
key and decrypts the message with the browser's private key, as a push service and a browser would.
