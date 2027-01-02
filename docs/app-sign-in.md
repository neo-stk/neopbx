# App sign-in

NeoPBX apps use the same accounts and permissions as the console. They keep a separate
session for each install. Open **Your account › Sessions** to see app names, last use and the
option to end a session. Administrators with `account.sessions` can do the same from the
account's Sessions section, within the same department and rank rules as browser sessions.

## Discovery

1. Ask the person for their server address or read it from a setup link. Show the address
   before accepting a credential. Use HTTPS with normal certificate and host verification.
2. Call `GET /api/app/discovery` without cookies or credentials. Successful API answers use
   `{"success": true, "data": ...}`, and failures use
   `{"success": false, "error": "...", "code": "..."}` (with `retry_after_seconds` on
   `423 account_locked`). Check that `product` is `NeoPBX` and that the app supports at least
   `minimum_app_version`. `version` carries the server release. The current sign-in protocol
   version is 1. Send it in `X-NeoPBX-App-Version` on app sign-in, refresh and step-up requests.
3. Offer the enabled methods. `password` and `passkey` report whether password and passkey
   sign-in are available, `passkey_platforms` lists the supported platforms at the requested
   origin, `providers` lists enabled providers by `id`, `name` and `icon_url`, and
   `return_urls` lists the registered return addresses for provider sign-in. Resolve icon paths
   on the same origin. Do not follow redirects to a different origin.

## Install key and session tokens

Create one P-256 signing key per server and local account profile. Generate it in the iOS
Secure Enclave or Android Keystore when available. Keep the private key non-exportable.
Desktop builds should use the operating system's key store. Keep the token pair in secure
storage, separate from ordinary settings, logs, crash reports, browser cookies and backups.

Send a DPoP proof as defined by RFC 9449 in the `DPoP` header. Use a compact ES256 JWT
with `typ: dpop+jwt` and the public P-256 JWK in its header. Encode the signature as
64 bytes of `r || s` in base64url without padding. Include a fresh random `jti` of 16 to 100
characters (at least 128 bits of entropy), the request method in `htm`, the absolute HTTP
request URL in `htu` without the query or fragment, and the current Unix time in seconds in
`iat`. Use the HTTPS URL for a WSS upgrade. The server checks the signature, time within 60
seconds and replay of the proof ID. The first proof carries the public key for the install,
and later proofs must use that same key. Every request with an access or refresh token also
puts the unpadded base64url SHA-256 of that token in `ath`. Public sign-in requests omit
`ath`.

The server issues a token pair object with `session_id`, `token_type` (`DPoP`),
`access_token`, `refresh_token`, `access_expires_at` and `refresh_expires_at`.
`POST /api/app/sign-in/password` returns the pair in `data.session`; the other sign-in routes
and `POST /api/app/refresh` return the pair directly in `data`. The `npa_` access token lasts
ten minutes.
Send `Authorization: DPoP <access-token>` and a fresh proof on API requests and the
`/ws/console-events` and `/ws/sip` upgrades, and omit `Origin` on native WebSocket handshakes.
Read `device_id`, `device_name`, `client_kind`, `username`, `password`, `extension`,
`display_name`, `domain`, `socket_path` and `expires_at` from `POST /api/app/sip-credentials`
when you need the install's SIP login, and offer `Sec-WebSocket-Protocol: sip` on the SIP
upgrade. The install's calling device is also registered as one of the
person's own devices ([own-devices.md](own-devices.md)), so it appears in
`GET /api/me/devices` with `client_kind` (`mobile` or `desktop`) alongside browsers and
desk phones; renaming it via `PATCH /api/me/devices/{id}` renames the app session too,
and removing it from either `/api/me/devices/{id}` or `/api/me/app-sessions/{session_id}`
removes both together. The returned `device_id` goes in the `device` query member of the
SIP upgrade. A live events socket stays open as long as the session's newest access token
lasts, also when it was opened with an older one. Reconnect with a new access token when it
closes at access expiry. An accepted SIP socket stays open as long as the session, so an
ongoing call can continue.

The `npr_` refresh token remains usable for 90 days since the last rotation, up to 365
days after sign-in. Send it in the JSON body of `POST /api/app/refresh` as `refresh_token`.
Use the token's digest in the proof's `ath`. The server rotates both tokens on every
successful refresh. It stores only the token digests and the install key's thumbprint,
keeps spent refresh digests until the session ends, and records which refresh token a
spent one produced, how often it got a fresh pair again, which
unused tokens a fresh pair replaced (superseded), and whether the current pair has been used
(on an API call, a socket upgrade or a refresh).

Every refresh needs a valid proof from the session's install key, checked before the
server looks at spent state. A refresh token alone (in a log, or a backup of one file)
therefore gains nothing and ends nothing. A refresh with a known token and the session's
key is answered like this:

| The token | Answer |
| --- | --- |
| The current refresh token | `200`, the pair rotates. |
| The token before it, while the pair it got is unused: its access token never used, its refresh token unspent | `200`, a fresh pair; the unused pair stays known as superseded and the server writes `app_session.refresh_reissued`. There is no time limit other than the session's own expiry. |
| The token before it, answered this way ten times already | `401 session_not_kept`; the session ends and the server writes `app_session.not_kept`. |
| Any other spent token: its pair was used, a superseded token, or an older one | `401 refresh_reused`; the session ends and the server writes `app_session.refresh_reused`. |
| An unknown token, a session that ended, or a proof from another key | `401 token_invalid`; nothing changes. |

A session that ends this way takes its calling device and push registration with it, and
Asterisk drops the device. The bound of ten ends a session whose device keeps sending the
same token because it can't store what the server answers.

On Linux the app keeps the install key in the same Secret Service (GNOME Keyring, KWallet)
as the token pair, because Linux has no key store on every computer. There the key proof
protects against a token that leaked alone, such as a log or a backup of one file, not
against a copy of the whole keyring. The server sends no nonce for the proof.

If the keyring refuses a renewed pair and the app quits before it is stored, the next
start has only the token before it. One such renewal is enough to end the session when
the app used the renewed access token before it quit, as it does when a request asked for
the renewal: the server answers `401 refresh_reused`, ends the session and writes
`app_session.refresh_reused`. The person sees the sign-in page with "The new sign-in
couldn't be stored on this device. Unlock the device or its keyring, check its storage,
then sign in again." If the renewed pair was never used, the server answers again and the
person stays signed in.

The database serializes concurrent refreshes for the same install so two requests cannot
both leave active pairs or invalidate each other in a loop. On SQLite, all writes share
one connection opened with `BEGIN IMMEDIATE` in WAL mode, so refresh transactions run one
after the other without read-to-write lock upgrades. On PostgreSQL (`READ COMMITTED`),
`POST /api/app/refresh` locks the session row with `SELECT ... FROM app_sessions WHERE id = ? FOR UPDATE`
before reading `access_used` or `app_refresh_tokens`; a concurrent refresh waits on that
row lock and then sees the committed `spent`, `superseded`, `reissues`, `replaced_by` and `access_used`
values. The first API call or socket upgrade with a new access token marks the pair used
via `UPDATE app_sessions SET access_used = 1 WHERE id = ? AND access_hash = ?`, which
waits on the same row lock and fails with `401` if a re-issue already replaced
`access_hash`. Any number of simultaneous refreshes of the same token therefore finish
with a live session and one usable pair.

Refresh shortly before access expiry or when resuming the app with an expired token.
Serialise refresh calls for the same install across foreground and background wakes, and
save both new tokens atomically before using them. If the connection drops before you can
store the response, or the server answers 5xx, keep the old refresh token and send it
again later: only once every proof you sent with it is stale (its `iat` plus 60 seconds,
plus a margin), so an earlier request that arrives late can't be taken after a later one,
and then with backoff, so lost answers don't use up the server's ten answers again. Keep
the count and the time of the last request across a restart, and stay signed in
meanwhile. Wipe local credentials and
ask for a new sign-in only on a `401`, and tell the person why: `refresh_reused` (an older
copy of the sign-in was used, check Sessions), `token_invalid` (the server no longer knows
the sign-in) or `session_not_kept` (the device did not store the renewed sign-in).

Up to ten installs per account can stay signed in. An additional sign-in evicts the
least recently used install. A new sign-in using an existing install key replaces
that install's tokens. Disable, account removal, password change and signing out
everywhere end the app sessions. Changing a password in the browser still keeps the
browser that made the change. Remove the app's own session with
`DELETE /api/me/app-sessions/{session_id}` when signing out. The app also lists and ends the
person's browser sessions with `GET /api/me/sessions` and `DELETE /api/me/sessions/{id}`, and
`POST /api/auth/logout-everywhere` ends every browser and app session of the account,
this install's too. Ending a browser session, another install of the person (also by removing
its device under Your devices) or every session needs the app's step-up (below) first and otherwise answers 403 `step_up_required`; the lists
and ending the install itself do not. Wipe the token pair,
install key, any pending handoffs, the SIP credential and cached account data.
Also wipe them if the server refuses renewal.

## Password and second factor

1. Send a proof and `username`, `password` and `install` to
   `POST /api/app/sign-in/password`. An install has `kind` (`mobile` or `desktop`) and an
   optional `name` of up to 64 characters without control characters or `" < > \ ;`, for
   example `NeoPBX on Pixel 9`. The server uses the same password and LDAP checks, login
   limits and lockout as the console.
2. If `second_factor_required` is false, store the pair in `session`. Otherwise send
   `challenge`, `code` and the same `install` to `POST /api/app/sign-in/second-factor`
   with a fresh proof. Use a method listed in `methods` (`totp` or `recovery_code`).
   The challenge works only with the key that gave the password and expires in five
   minutes or after five attempts. 429 `second_factor_locked` means that the account had too
   many wrong codes: show the sentence, and offer a recovery code or a passkey.
3. Take the pair from the second response if a code was required. If the server requires
   a second factor and the account needs to set one up, finish the account setup in the
   browser before trying again.

## Passkey

1. With the install proof, send `install` to `POST /api/app/sign-in/passkey/options`.
2. Ask the system authenticator for a discoverable assertion using `options.publicKey`.
   Use the relying party ID supplied in the options. The server uses the host of the
   console address as its relying party ID when one is configured, and the request's
   host otherwise. Native apps require a DNS name and HTTPS with verified domain
   association. A desktop WebAuthn client uses the console origin.
3. Send `ceremony`, `credential` and the same `install` with a fresh proof to
   `POST /api/app/sign-in/passkey`. User verification is required. Store the returned pair.

A sign-in does not confirm sensitive settings. Use `POST /api/app/step-up` with the
password and second-factor code if required. To use a passkey for that step, obtain the
options from `POST /api/app/step-up/passkey/options` and send `passkey` with `ceremony`
and `credential` to the step-up route. The passkey must have verified the person. Accounts
that sign in only through an identity provider have no local password and need a passkey to
step up in the app. The step-up expires in five minutes and answers `step_up_until`.
Browser-only actions such as changing the account password stay in the console.

### Domain association for custom builds

`GET /api/settings/apps` shows the settings, and `PATCH /api/settings/apps` changes the
supplied fields. Use `neopbx server app-settings` and `neopbx server app-settings-set` or
the API with `server.config`. Browser and app sessions require step-up to write them.
The package and bundle IDs default to `org.neopbx.app`. The Apple team ID and Android
certificate fingerprints start empty, so a new server makes no claim to a released build.

- iOS. Set `ios_bundle_id` and `ios_team_id`. The server publishes the ID in
  `/.well-known/apple-app-site-association`. The build needs `webcredentials:<host>`
  for passkeys and for iOS 17.4+ HTTPS callbacks in `ASWebAuthenticationSession`, and
  `applinks:<host>` when opening `/app/return` as a Universal Link from another domain.
- Android. Set `android_package_name` and `android_sha256_fingerprints` to the package and
  SHA-256 fingerprints of the signing certificates installed on the phones. The server
  includes them in `/.well-known/assetlinks.json`. WebAuthn checks the matching
  `android:apk-key-hash:` origin. For a registered HTTPS callback, the app declares
  an Android App Link limited to `/app/return` on that host or uses Chrome Auth Tab.
- Return addresses. Register each exact `https://<server>/app/return` or
  `<reverse-domain-scheme>:/sign-in` (or `/oauth/callback`) in `return_urls`. The default
  for both iOS and Android is the custom scheme `org.neopbx.app:/sign-in`. HTTPS addresses
  claimed by a native app need association files from the host that serves them.

The server keeps the association settings in memory for 3 seconds, and a change through
`PATCH /api/settings/apps` takes effect at once. Requests for the two association files count
against the address's limit for signed-out API calls (`NEOPBX_RATE_LIMIT_API`).

## Identity provider

1. Make a random `state` (16 to 128 characters of `A-Z`, `a-z`, `0-9` and `._~-`) and PKCE
   `code_verifier` (43 to 128 characters of the same set). Compute the unpadded base64url
   S256 `code_challenge`. Send `provider_id` (as a string), `return_url`, `state`,
   `code_challenge` and `install` with a proof to `POST /api/app/sign-in/provider/start`.
   Choose a return address from `return_urls` that the app handles. Use the custom scheme
   (`org.neopbx.app:/sign-in` by default) on both iOS and Android unless the build claims
   the server's HTTPS host and runs on an OS version that intercepts HTTPS callbacks.
2. Open the returned `browser_url` in the system browser right away. The launch ticket in
   it works once and expires after two minutes. The browser runs the server's existing
   OIDC flow, including its own state cookie, nonce, S256 PKCE and provider checks. The
   server asks the provider for a fresh sign-in (`prompt=login`), so a session the browser
   already has at the provider does not answer by itself where the provider honours it.
3. After the provider's answer the browser shows a NeoPBX page that names the install
   (its `install.name`), the account and the server, with **Sign in** and **Cancel**. The
   page's ticket works once and expires after five minutes. **Sign in** sends the browser
   to the registered app address with a fragment containing `code` and `state`. **Cancel**
   sends `error=sign_in_cancelled` and `state`. When the provider or server refuses sign-in,
   the fragment has `error` and `state` without the page. Send a name the person
   recognises, such as `NeoPBX on Pixel 9`, because the page shows it.
4. Check the returned address and compare state against the pending sign-in before acting
   on it. Treat `sign_in_cancelled` as the person cancelling, not as a failure. Send `code`, `state`, `code_verifier` and the original `return_url` with a fresh
   proof to `POST /api/app/sign-in/provider/exchange`. The one-time code expires after one
   minute. Store the pair and discard the state, verifier and code.

The code is bound to the flow that started it: the exchange refuses it without the same
install key (DPoP thumbprint), the PKCE verifier of the `code_challenge`, the same `state`,
the same return address and the same server origin, and it works once.

The custom scheme is the default for both platforms and for self-built apps because an
HTTPS redirect on the server's own host does not open the app on every supported device.
Every app can register a custom scheme, so another app on the phone could receive the
return. An HTTPS return on the server's host that the operating system hands only to the
app with the domain association is the stronger option for builds that have it: register
`https://<server>/app/return` in `return_urls`, set the build's IDs in the app settings, and
use it where the platform intercepts it:

- On iOS, Universal Links do not open an app on a same-domain redirect in Safari (Apple:
  "Allowing apps and websites to link to your content", "TN3155: Debugging universal links").
  Starting with iOS 17.4 and macOS 14.4, `ASWebAuthenticationSession.Callback.https(host:path:)`
  intercepts HTTPS callbacks directly when the app declares `webcredentials:<host>` in
  Associated Domains and the server hosts `/.well-known/apple-app-site-association` (Apple:
  "Authenticating a user through a web service", `ASWebAuthenticationSession.Callback.https(host:path:)`).
  Because the NeoPBX iOS app supports iOS 16, it defaults to the custom scheme and can opt
  into the HTTPS callback on iOS 17.4 and later when the server lists its host and Apple
  team ID.
- On Android, an HTTPS callback needs a verified Android App Link with
  `delegate_permission/common.handle_all_urls` in `/.well-known/assetlinks.json` (Google:
  "Verify Android App Links") or Chrome Auth Tab (`AuthTabIntent`), which verifies the host
  via Digital Asset Links and falls back to Custom Tabs on older browsers (Google:
  "Simplify authentication using Auth Tab").

`GET /app/return` serves a small static HTML landing page in the person's language for any
HTTPS return that the system browser does not intercept (for example an unverified host,
an older browser, or a person who does not have the app installed). It sends
`Referrer-Policy: no-referrer`, `Cache-Control: no-store`, and a hash-locked
`Content-Security-Policy` with no external resources and no network requests of its own, so
the one-time code in the URL fragment stays in the browser. Tapping **Open NeoPBX** passes
the same fragment to the server's registered custom scheme.

## Step-up through the identity provider

An app session confirms a protected action (ending another sign-in of the person) with
`POST /api/app/step-up`: the password and code, a passkey, or, for an account that signs in
through an identity provider, a confirmation at that provider. The last one works like the
console's step-up ([identity.md](identity.md), "Step-up") and like the app's own provider
sign-in above:

1. Make a random `state` and a PKCE `code_verifier` as for the sign-in. Send `return_url`, `state`
   and `code_challenge` with the app session's access token and a DPoP proof to
   `POST /api/app/step-up/provider/start`. An account without a provider gets 409
   `not_provider_account`.
2. Check that `browser_url` is this server's `/api/app/step-up/provider/browser?ticket=...` and open
   it in the system browser (ASWebAuthenticationSession on iOS and macOS, Auth Tab or Custom Tabs
   on Android, the default browser on a computer), never in a web view inside the app. The ticket
   works once and expires after two minutes. The server asks the provider for a sign-in no older
   than five minutes (`prompt=login`, `max_age=300`), and the ID token's `auth_time` must lie inside
   them.
3. The browser comes back to the return address with `code` and `state` in the fragment, or with
   `error` and `state`. There is no confirmation page: the code is no use to anyone but this app
   session. `error` is the console's word for why: `not_signed_in_again` (the provider let the
   person through on an older sign-in), `no_sign_in_time` (it sent no `auth_time`, Entra ID's
   default: another try fails the same way until its administrator changes that), `other_person`,
   `too_late`, `refused` (also a cancel at the provider), `unavailable` or `signed_out` (the app
   session ended meanwhile). Check the address and the state as for the sign-in.
4. Send `{"provider": {"code", "code_verifier", "state", "return_url"}}` to `POST /api/app/step-up`
   from the same app session. The code works once and for one minute, only for the app session
   that started it (its id and creation time), with the account's current `app_auth_version`, the
   verifier of the challenge, the same state, return address and server origin. A code that does
   not fit is spent and answered 403 `step_up_failed`.

## QR, link and setup file

1. In the web caller, desktop caller or **Your account**, open **Set up the phone app**.
   The signed-in person's request to `POST /api/me/app-enrolments` returns the link
   and expiry. The account comes from the authenticated request. The optional `name`
   overrides the name supplied by the phone. The latest link replaces any previous
   link from that account immediately (**Replace** issues a new one; **Hide** clears it
   from the page and calls `DELETE /api/me/app-enrolments` so the code stops working
   at once).
2. Scan the QR code in the app, open the link, or import the `.enrolment` file.
   All three carry the same URI. The file is the URI as one UTF-8 line.
3. Ask `POST /api/app/enrolment` with `secret` whose account the code signs in. It needs no
   sign-in and no proof, does not use the code, and answers `username`, `display_name`,
   `install_name` (the name the link gives the install, empty when the app names it) and
   `expires_at`. Every code that would not sign in (unknown, used, replaced, withdrawn,
   expired, or its account was disabled, changed its password or lacks a second factor the
   server requires) answers `404 enrolment_invalid`. Show the account next to the server
   address. Show only what the server answers: a name in the link itself proves nothing.
4. Confirm the server address and the account, and send the `secret` and `install` with a
   fresh proof to `POST /api/app/sign-in/enrolment`. The server signs the app into the account that
   created the link. The grant works once and expires in five minutes. When redeemed,
   the server publishes `app_enrolment.redeemed` over `/ws/console-events` to that
   person's own browsers ([live-events.md](live-events.md)), which clears the shown code
   at once, confirms the setup with the device's name and reloads the app sessions list.

The format is
`neopbx://enrol#v=1&server=https%3A%2F%2Fpbx.example.com&secret=<one-time-secret>`.
Treat the fragment as URL-encoded fields and reject other versions, duplicate fields and
invalid addresses. The secret never goes in the URL of an HTTP request.

Admins cannot enrol another person's app. Otherwise an admin with account management
permission could turn a link into a long-lived session with that person's rights. On the
command line, `neopbx account enrol-app --password-stdin` uses a full, writable API token
and confirms the account password and any second factor. Use `--code-fd` or `--code-stdin`
when needed. The command prints the link and draws a QR code when output is a terminal.
`neopbx account cancel-app-enrolment` cancels a pending setup link.
`neopbx account app-sessions` and `neopbx account remove-app-session` manage installs.

## Invitation

An invitation sets up a new person's phone app from one code an admin hands them. It is meant
for the first day: the account exists, and the person has never signed in.

1. An admin with `account.edit` on the account and a rank above it, after a step-up (an API
   token with `account.edit`, which the command line uses, needs none), chooses how long it works
   (1 hour, 24 hours, 3 days or 7 days; 24 hours by default) and sends
   `POST /api/users/{id}/app-invitations` with `hours` and optionally `send_mail`. On the console
   this is **Invite to the app** on the person's page and at the end of **Add a person**; on the
   command line `neopbx users app-invite <id>`, which draws the QR code on a terminal. The answer
   carries the link `https://<server>/invite#v=1&secret=<secret>` once, with `server` and the
   invitation. The server keeps the SHA-256 of the secret (256 bits from the system's random
   source) and never writes the secret to its log, the audit log or the page's address.
2. The same link is the QR code, the link to tap and the `.enrolment` file (the link as one
   UTF-8 line). The admin can print a page with the person's name, the server, the code and three
   steps, or choose **Send by mail**, which puts the link into the product's mail queue to the
   account's address and says so.
3. The app's start screen accepts it from **Scan QR code**, from a link and from a file. The
   browser page offers `neopbx://invite#v=1&server=<origin>&secret=<secret>` to open the app.
   The app asks `POST /api/app/invitation` with `secret` whose account it is and shows the
   person's name, username and the server address with **Continue** before it makes a key.
4. `POST /api/app/sign-in/invitation` with `secret`, `install` and a proof from the install key
   uses the invitation and answers a token pair. The session lasts one hour, a refresh does not
   stretch it, and until the person has their own sign-in every route but `GET /api/app/setup`,
   `POST /api/app/setup/password`, `POST /api/app/setup/passkey/options`,
   `POST /api/app/setup/passkey` and `DELETE /api/me/app-sessions/{session_id}` answers
   `403 sign_in_setup_required`, and both sockets refuse it. The app shows only the choice of a
   password or a passkey. `password` in the answers is false while the server requires a second
   factor; the person then makes a passkey in the app or opens the link in a browser.
5. Setting the password or making the passkey ends the setup: the session counts as the
   account's first sign-in, lasts like any other, and the app refreshes it for the long-lived
   pair. A passkey must name the account and verify the person, and the answer carries the
   account's recovery codes once.

Opened in a browser, `/invite` reads the secret from the fragment, takes it out of the address
bar, asks `POST /api/auth/invitation` whose account it is and sets the password with
`POST /api/auth/invitation/password`. Using it in the browser ends it for the app and the other
way round.

Rules the server holds:

- An invitation is for one local, active account that has never signed in and has neither a
  password nor a passkey. Every use checks that again, so it stops working when the account gets
  a password through a password link, is disabled, or signs in.
- Every use also checks that the admin who made it may still manage the account (`account.edit`
  and a rank above it). It stops working when the account got a higher role since, such as a
  system role, or when that admin lost the role, was disabled or deleted. Whoever holds the code
  becomes the account, so a code never reaches further than its maker.
- It works once. A new invitation for the account ends the open one (`replaced`) and ends a setup
  session an earlier invitation left unfinished. An admin can withdraw an open one with
  `DELETE /api/users/{id}/app-invitations/{invitation_id}`.
- `GET /api/users/{id}/app-invitations` lists the newest 20 with their state (`open`, `unusable`,
  `used`, `withdrawn`, `replaced`, `expired`), who made each, and for a used one where (`app` or
  `browser`), from which address and which install. `possible` says whether the account can get
  one now. `unusable` is an open invitation its use would refuse now (its maker no longer
  manages the account, or the account cannot take an invitation any more); the list computes it
  with the same check as the use, and it turns `open` again if that changes back, until it is
  withdrawn, replaced or expires. The audit log has `app_invitation.created`, `.withdrawn`, `.expired`, `.used` (with
  the person as actor and their address) and `.setup_finished`.
- An invitation that is unknown, used, withdrawn, replaced, expired or whose account cannot take
  it any more answers `404 invitation_invalid` with the same sentence. Every request counts
  against the sign-in limit of its address, and the uses of one account's invitation count
  against 10 per 15 minutes from all addresses together.
- When it is used the person gets a mail at the account's address, if there is one: the account
  was set up in the app named so-and-so, or a password was chosen in a browser, with the time and
  the address.

How it differs from what an admin could already do:

- **Password link.** The link sets a password in a browser and works for any local account; an
  invitation also signs the phone app in, and only for an account that never signed in.
- **Sign in as.** An admin who signs in as someone acts in the console under their own name,
  recorded in the audit log, and gets no session of the person's own. An invitation hands a
  session to whoever uses the code, and that holder chooses the password or passkey. The admin
  never learns the person's password, but the admin holds the code until it is used, as with a
  password link: an admin who uses it themselves becomes the account. The use is in the audit
  log with its address and install, the account's address gets a mail, and the person finds
  their code already used.
- **Enrolling someone else's app.** Admins still cannot enrol another person's app: an enrolment
  turns a signed-in person's code into a long-lived session with their rights. An invitation is
  limited to an account with no sign-in of its own, so there is nothing yet to take over, and
  the first use replaces the admin's code with the person's own sign-in.

## Threats

- **Stolen phone.** The operating system protects the key and token storage. A thief who
  can use the unlocked app can act as the person until the install is removed. Revoke
  it in the console. New API requests and socket upgrades fail immediately. Open sockets
  check the session again and close when it is gone. The app lists the person's browser
  sessions with their addresses and user agents without a step-up. Ending one of them, another
  install or every session needs the app's step-up with the password or a passkey, so a thief
  holding the unlocked phone cannot end the browser the person signs in with to remove the
  install. A browser still ends the app without a step-up. The app lock asks for biometrics or
  the device passcode after the chosen timeout.
- **Stolen refresh token.** The private key is also needed, and a request without a valid
  proof from the install key fails before spent tokens are checked and never ends the
  session. A valid proof with a spent token revokes the session and records reuse whenever
  the produced pair has been used, a superseded or older token is presented, or the token
  came back more than ten times. On Linux the key sits in the same keyring as the tokens,
  so a copy of the whole keyring carries both (above). Serialise refresh calls and store
  each new pair before using it.
- **Photographed QR code.** The first person to use the code can sign in. The short expiry,
  single use and ability to replace the link limit that window. Show the code only while
  setting up a phone and remove an unexpected install from Sessions. Asking whose account a
  code is for tells its holder nothing more than using it would.
- **Photographed invitation.** Whoever uses the code first gets the account: they choose its
  password or passkey and the session is theirs. The window is the invitation's lifetime and ends
  at the first use, in the app or a browser. The person notices when their scan or link answers
  that the code does not work; the admin's page then shows the invitation as used, with the
  time, the address and the install's name, the install appears under the person's sessions, and
  the account's address gets a mail about the setup. The admin ends that session, disables the
  account or sends a password link. Invitations are limited to accounts that never signed in
  and have no password or passkey so that a code can never take over a sign-in someone already
  has, and an unfinished setup session lasts one hour and can do nothing but finish the setup.
  Hand the code over in person or choose a short lifetime, and use **Send by mail** only to an
  address only the person reads.
- **Malicious app claiming a return link.** Both iOS and Android default to the custom
  scheme so provider sign-in works on every supported OS version. Builds that claim the
  server's host can use `https://<server>/app/return` on iOS 17.4+ via
  `ASWebAuthenticationSession.Callback.https(host:path:)` and on Android via a verified
  App Link or Chrome Auth Tab. A different app that intercepts a custom scheme link of a
  sign-in the real app started cannot redeem the code: that needs the original install's
  key and PKCE verifier, and a mismatched state or return address is rejected.
- **Sign-in started by another app or another person** (RFC 8252 section 8.6). A malicious
  app, or someone who sends the person a browser link from `provider/start`, holds the key
  and verifier of its own flow, so a code for that flow would sign the person's account into
  it. The server never lets such a flow finish without the person: it asks the provider for
  a fresh sign-in (`prompt=login`) and, since not every provider honours that, always shows
  its own page that names the install, the account and the server and waits for **Sign in**.
  The page sends no code until then, works once, expires after five minutes, takes the answer
  only from the server's own page (CSRF token), and cannot be framed. The browser link
  works once and expires after two minutes. What stays open: an app that the person asks to
  sign in to NeoPBX can pick a name like the real app's, and a person who confirms a sign-in
  they did not start signs that install in. The page tells them to continue only for a
  sign-in they started on that device. An unexpected install shows in **Sessions**, where
  the person can remove it. The HTTPS return above also keeps a code for the real app's own
  flow from reaching another app.
- **Hostile server address.** A hostile server can call itself NeoPBX. HTTPS authenticates
  the address. It does not show who runs the phone system. Ask the person to verify the
  address before giving credentials or opening a provider, and keep credentials scoped to
  the confirmed HTTPS origin. Loopback HTTP is allowed for development.

## Calling device integration

The unique nullable `devices.app_session_id` joins `devices` to `app_sessions.id`. The
first `POST /api/app/sip-credentials` request creates a linked calling device when the
person has an extension, registering it as one of their own devices (`client_id` set to
`app_<session_id>`, `client_kind` set to `mobile` or `desktop`, `devices.kind` set to
`app` for mobile and `web` for desktop) under `NEOPBX_OWN_DEVICES_MAX`. Browser cookie
sessions cannot open `/ws/sip` for a device linked to an app session.

Renaming the device via `PATCH /api/me/devices/{id}` or `PATCH /api/devices/{id}` updates
`app_sessions.name` in the same transaction. Removing the app session cascades to its
device, and removing the device via `DELETE /api/me/devices/{id}` or
`DELETE /api/devices/{id}` ends the linked app session and writes `app_session.removed`.
Every way the session or device goes closes the install's open `/ws/sip` socket at once and
takes the endpoint out of Asterisk's configuration. That includes housekeeping, which removes
an expired app session with its device.
An administrator deleting another person's app-linked device via `DELETE /api/devices/{id}`
needs the same `account.sessions` permission and rank check as ending that person's
sessions.

A phone app's mobile push registration (`PUT /api/me/devices/{id}/push`, see
[push-relay.md](push-relay.md)) belongs to that install's calling device and app session;
other app installs and browser sessions cannot overwrite or remove it. Removing the app
session or its device (or ending the session through refresh reuse, eviction, password
change, disable, deletion or sign-out everywhere) also removes its push registration,
tokens and pending wake items and stops wakes for that device immediately. Signing in again
on an existing install key clears any previous push registration and pending wake items for
that install before the new sign-in registers fresh tokens.
