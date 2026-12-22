# What the console needs from the server

The shell, the state modules and the public pages of `web-ui` call these addresses. The server
builds them; until it does, `e2e/fixture-server.ts` answers them from `tests/fixtures` for the
kit's browser tests and screenshots. The fixtures are the reference for every answer below, and
the unit tests read them through the same valibot schemas the console uses, so a fixture that
leaves the shape fails there.

Rules for all of them:

- Every JSON answer is an envelope: `{ "success": true, "data": ... }`, or
  `{ "success": false, "error": "<sentence in the person's language>", "code": "<word>" }` with a
  4xx or 5xx status; `code` may be missing. The exceptions are the two strings answers
  (`/api/console/strings/{lang}` below and `/api/i18n/strings/{code}`) and `/api/openapi.json`,
  which answer their JSON as it is, and the files of the next section. openapi.json in the
  server is the reference for every answer, and the server's contract suite holds the real
  answers against it.
- A refused CSRF token is `403` with `code: "csrf_invalid"`. A 403 without `error` reads as "You
  don't have permission"; with `error` the console shows that sentence.
- A missing or ended session is `401` with a `code` of the form `session_<word>` (`session_required`,
  `session_idle`, `session_expired`, `session_signed_out`): the sign-in page says why.
- While an admin views the console as someone else, every request carries `X-NeoPBX-Viewing-As: 1`.
  A request the server no longer takes as that account is answered with `code:
"impersonation_ended"` (any 4xx), and the console loads again.
- A session that must set up a second factor first gets `403` with `code:
"second_factor_enrolment_required"` for everything but the set-up; the console then goes to the
  sign-in page, which does the set-up and comes back.
- Reads that the person did not cause (polls, page data) carry `X-NeoPBX-Background: 1`. They do
  not count as activity for the idle sign-out; writes and the session guard's ping do.
- Writes carry `X-CSRF-Token` (from the bootstrap). A write without a body sends none and no
  `Content-Type`.
- Reads that fail with a network error, 502, 503 or 504 are tried twice more; writes never are.
- Times are RFC 3339 UTC with milliseconds and `Z` (`2026-12-05T09:41:12.000Z`), or `null`. Ids are
  strings. Members are snake_case. Lists take `limit` and `offset` and answer
  `{ items, total, limit, offset }` with the limit and offset applied (`Page` in openapi.json).
- Icon names (`icon` members) are Material Symbols names that the console's font holds
  (`static/fonts/MATERIAL_SYMBOLS_VERSION.txt` lists them). A name the font lacks draws nothing:
  add it to the font with `node scripts/update-material-symbols.ts` (the scan reads
  `neopbx-server/console/access`, or add it to `EXTRA_ICONS` in `scripts/icon-names.ts`).

## Pages and files the server serves

| Address                                  | What                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /` and every page address           | The built `index.html` (the app's fallback page). `build/routes.json` lists the pages with the pattern each matches; an address no page matches is answered with 404 and the same page.                                                                                                                                                                                                                                                                                                              |
| `GET /_ui/...`, `/fonts/...`, `/img/...` | The build's own files.                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `GET /console-boot.js`                   | The boot script: the content of `boot/console-boot.js` (copy it into the server with the build), then the boot object as JSON, then `);`. Every `<` in the JSON is written as `<`. `Content-Type: application/javascript`, `Cache-Control: no-store`.                                                                                                                                                                                                                                                |
| `GET /css/branding.css`                  | The palette of the console as variables: `:root[data-theme='light'] { --bg-primary: ...; }` and the same for dark, with the names `tokens.css` reads (`--bg-primary`, `--bg-secondary`, `--bg-tertiary`, `--bg-elevated`, `--text-primary`, `--text-secondary`, `--accent-blue`, `--accent-blue-hover`, `--accent-blue-muted`, `--accent-green*`, `--accent-red*`, `--accent-yellow*`, `--accent-purple*`, `--border-primary`, `--border-secondary`). Without it the defaults in `tokens.css` apply. |
| `GET /branding/favicon.svg`              | The favicon: the NeoPBX favicon (`static/img/brand/favicon.svg`) unless the admin uploaded one.                                                                                                                                                                                                                                                                                                                                                                                                      |
| `GET /api/health`                        | Used by the fixture server and the browser tests to wait for the server.                                                                                                                                                                                                                                                                                                                                                                                                                             |
| An error the server decided on           | The app page with the error status and `<meta name="neopbx-error" content="403\|404\|500" data-title="..." data-message="...">` in its head (title and message only for a 403 with its own words). The app shows its error page at that address.                                                                                                                                                                                                                                                     |

### The boot object

```json
{
	"lang": "de",
	"dir": "ltr",
	"theme_mode": "system",
	"palettes": { "light": { "bgPrimary": "#ffffff", "...": "..." }, "dark": { "...": "..." } },
	"branding_revision": "1",
	"app_name": "NeoPBX",
	"server_name": "Fernhill IT head office",
	"logo_url": "",
	"logo_dark_url": "",
	"signed_in": true,
	"strings_url": "/api/console/strings/de?v=<revision>",
	"public_paths": ["/login", "/setup", "/error"]
}
```

- `lang` and `dir`: the request's language (the signed-in account's language, then the
  `neopbx_lang` cookie, then `Accept-Language`, then the server default) and its direction. The
  account's language comes first so that on a shared browser one person's choice on the sign-in
  page does not override another's account; an account without a language follows the cookie.
- `theme_mode`: `light`, `dark` or `system`: the signed-in account's own theme, else the console's
  default (Settings › Appearance). `palettes`: the two palettes in effect (the built-in ones or the
  admin's theme, with the accents laid over), keys as in
  `neopbx-server/console/static/files/config/theme-palettes.json`.
- `branding_revision`: changes with any change of the appearance; it is also the ETag of
  `/css/branding.css`. `server_name`: Settings › General's name of the server, `""` for none; the
  public pages show it under their heading instead of the address. `logo_url` and `logo_dark_url`:
  uploaded logos with their version, `""` for the NeoPBX logo.
- `signed_in`: the request came with a session cookie the server took. The error pages use it to
  decide whether to start the console.
- `public_paths`: pages that work without a session, under the base path of a console built for
  one (`/pbx/login`). The script skips the bootstrap request on them. Sign-in and first-run setup
  must be in the list.

The script sets `lang`, `dir`, `data-theme`, `data-theme-mode` and the accessibility attributes on
`<html>`, keeps the object in `window.__NEOPBX_BOOT__`, and starts the strings request and, outside
the public paths, the bootstrap request.

## The console

### `GET /api/console/bootstrap`

Everything the console needs before it draws a page. `401` when nobody is signed in.
`tests/fixtures/bootstrap.json` is a full answer; `src/lib/api/console.ts` is the schema.

| Member                                            | What                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `user`                                            | `id`, `username`, `display_name` (first and last name, else the username), `role`, `role_label` (the role's name in the person's language; a custom role's own name), `preferred_language` (or null), `theme` (the account's own theme: `""` follows the console, `light`, `dark` or `system`; saved with `PATCH /api/me`), `avatar_version` (changes with the picture, null without one), `accessibility` (the six settings below, null when never saved), `time_zone` (IANA name, `""` for the browser's), `formats` (a Formats locale, `""` for the language's default), `clock` (`""`, `12h` or `24h`). |
| `permissions`                                     | The permissions the person's role holds.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `access`                                          | The panel access policy or null: `sections` (section id to `none`, `read` or `write`), `pages` (`{ path }` exact or `{ prefix }` with its sub-pages, each with its `section`), `catalog` (each section's `read` and `write` permission, or null).                                                                                                                                                                                                                                                                                                                                                           |
| `is_owner`                                        | The owner: every permission.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `nav`                                             | The navigation, below. The shell shows exactly these pages.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `lang`                                            | `code`, `dir`, `strings_url`, `available`: each language with `code`, `name` (English), `native`, `flag` (a code of `static/img/flags`), `rtl`.                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `branding`                                        | `app_name`, `app_description`, `theme_mode`, `logo_url` and `logo_dark_url` (an uploaded logo on this server or `https://`, `""` for the NeoPBX logo), `footer_text`, `revision`.                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `palettes`                                        | `light` and `dark`, as in the boot object.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `session_policy`                                  | `idle_timeout_ms`, `warn_before_ms`, `max_age_ms` (0: no fixed end).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `csrf_token`                                      | Sent with every write.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `app_version`                                     | The server version, shown in the sidebar's footer.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `server_time_zone`                                | IANA name; schedules and reports count their days in it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `server_name`, `default_formats`, `default_clock` | Settings › General: the server's name, and the formats and clock of accounts on Automatic (`""` for none).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `password_policy`                                 | The rules a new password must meet, for Your account and Add person.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `formats_locales`                                 | The Formats locales Your account offers.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `impersonation`                                   | Null, or while an admin views the console as this account: `admin_username`, `admin_display_name`, `reason`, `started_at`, `expires_at`, `can_extend`, `server_now`.                                                                                                                                                                                                                                                                                                                                                                                                                                        |

The navigation: a list of areas `{ id, icon, text, href, entries }`, where each entry is
`{ id, href, text, keywords, tabs }` and each tab is `{ id, href, text, keywords }`:

- Areas are `phone`, `supervisor`, and `admin`, sent only when the account may open at least one
  entry in that area. When the account has only one area, the far-left area rail is hidden.
- `href`: the address without the base (`/admin/people/extensions`, `/admin/settings/mail`). The
  longest matching entry or tab address wins.
- `text` and `keywords` (more words global search finds it by) are in the person's language.
- `tabs`: sub-pages shown in one horizontal row under `h1` (hidden when an entry has only one
  visible tab), or as the eight sections in Settings.

### `GET /api/console/strings/{lang}`

The language's strings merged over English, as one nested object of the language file's shape,
**without** the envelope. `?v=` in `strings_url` is only for caching. The files are
`neopbx-server/console/static/files/lang/*.json`; an unknown language answers English.

### `PUT /api/console/language`

Body `{ "code": "de" }`. Saves the console language on the account and sets the `neopbx_lang`
cookie. Answers `{ "success": true }`.

### `PUT /api/accessibility`

Body: the account's accessibility settings, exactly these six members:
`{ "reduce_motion": "system"|"on"|"off", "more_contrast": "system"|"on"|"off", "underline_links": bool,
"readable_font": bool, "no_single_key_shortcuts": bool, "pause_live_updates": bool }`. The server keeps
them and sends them back in the bootstrap (`user.accessibility`). Answers `{ "success": true }`; a
refusal puts the old value back.

## Sign-in state

### `GET /api/auth/verify`

The session's state. The session guard asks every 5 minutes in the background, and pings it when
the person uses the page (at most once a minute); the ping carries no `X-NeoPBX-Background`, so
the server counts it as activity. `data`: `last_activity_at`, `idle_timeout_ms`,
`warn_before_ms`, `max_age_ms`, `absolute_expires_at` (null without a fixed end), `server_now`.
`401` when the session has ended.

### `POST /api/auth/logout`

Ends this session. Answers `{ "success": true }`.

## The public pages

The sign-in page (`/login`), the first-run setup (`/setup`) and the password link page
(`/set-password#<token>`) work without a session. They call, all in `src/lib/api/signin.ts`:

| Call                                                   | What for                                                                                                                                                                                                                                |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /api/auth/state`                                  | `setup_needed`, `signed_in`, `must_enrol` and the CSRF token for the page's writes. The sign-in page sends a new server to `/setup`, a session that must set up a second factor to that step, and a signed-in browser on to `?return=`. |
| `POST /api/auth/login`                                 | Username, password, `remember`. Answers a session, or `second_factor_required` with a challenge, or `must_enrol` when the server requires a second factor the account lacks.                                                            |
| `POST /api/auth/login/second-factor`                   | The challenge and a TOTP or recovery code.                                                                                                                                                                                              |
| `POST /api/me/second-factor/totp`, `.../confirm`       | The set-up of a required second factor before the sign-in ends; the page asks `GET /api/auth/state` again first, because the session's writes need its own CSRF token.                                                                  |
| `POST /api/setup`                                      | Makes the owner and names the default department; 409 `setup_done` afterwards.                                                                                                                                                          |
| `GET` and `POST /api/auth/password-links/{token}`      | Whose password a link sets with the rules it must meet (`password_policy`), and setting it; 404 `link_invalid` for an unknown, used or expired link.                                                                                    |
| `GET /api/i18n/languages`, `PUT /api/console/language` | The language menu: the list, and the choice in the `neopbx_lang` cookie.                                                                                                                                                                |

The sign-in page also calls `POST /api/auth/passkey/options` and `POST /api/auth/passkey` for a
passkey (alone, when `passkey_sign_in` in the state says so, or with the `challenge` as the second
step), and `/set-password` without a link calls `POST /api/auth/password-reset` with a username or
an address when `password_reset` says the server can send mail. The answer of the reset is the
same whether an account fits or not.

The console sends people to `/login?expired=1&return=<path>&reason=<code>` when a session ends;
`reason` is the code of the 401 (`session_idle`, `session_signed_out`, `session_expired`;
`session_required` says nothing because nobody was signed in). The page follows `return` only to a
path of this console that is not a public page (`lib/public/returnUrl.ts`).

## Notifications

### `GET /api/notifications?limit=10&offset=0`

The person's newest notifications. `data`: `{ items, total, limit, offset, unread }`; `unread` counts every
unread notification, not only those in `items`. Each item: `id`, `kind` (a stable word such as
`voicemail` or `missed_call`), `icon`, `title` and `detail` (text in the person's language;
`detail` may be `""`), `link` (a console address without the base; anything else opens the start
page), `read`, `created_at`.

### `POST /api/notifications/{id}/read` and `POST /api/notifications/read-all`

Mark read. Answer `{ "success": true }`.

## Search

### `GET /api/search?q=<words>&limit=8&offset=0`

The records the person may see that match the words, best first: people now, and whatever a
feature adds (extensions, numbers, contacts). Asked from two characters on, a moment after typing
stops. `data`: `{ items, total, limit, offset }`, each item `{ title, sub, href, icon }`, `sub` in the person's
language (`""` for none), `href` a console address without the base. Pages, actions and settings
are searched in the browser.

## People

### `GET /api/users/avatars`

Everyone who has a profile picture, for avatars that know only an id or a username. `data`:
`{ items: [{ id, username, avatar_version }], total, limit, offset }`. Asked at most once a minute.

### `GET /api/users/{id}/avatar?v=<avatar_version>`

The picture. The version in the address lets the browser keep it.

## Sign in as

### `POST /api/impersonation/extend` and `POST /api/impersonation/stop`

Extend once by 15 minutes, or go back to the admin's own session. `extend` answers `data`:
`{ active, username, admin_username, reason, started_at, expires_at, can_extend }`; `stop` answers
`{ "success": true }`.

## Certificates

Settings › Certificates (`src/lib/api/certificates.ts`, shape `CertificateStatus`; every route
needs `server.config`, every write a step-up in a browser session):

- `GET /api/certificates`: the certificate in use, each source, ACME, HTTPS and SIP over TLS. The
  page asks again every two seconds while `acme.ordering` is true.
- `PATCH /api/certificates/settings`, then `POST /api/certificates/source`: one save of the tab.
- `POST /api/certificates/upload` with the PEM texts the browser read from the chosen files.
- `POST /api/certificates/self-signed` and `POST /api/certificates/acme/order` (202).

## Extensions, devices and the number plan

The extension pages (`src/lib/api/extensions.ts`; docs/calling.md and docs/extensions.md describe
the model):

- `GET /api/extensions?q=&department_id=&enabled=&linked=&account_id=&limit=&offset=`: the list,
  and the person's extension on an account's page (`account_id`). Each item names the linked
  account's name (`account_name`).
- `POST /api/extensions`, `PATCH` and `DELETE /api/extensions/{id}`; `GET /api/numbers/free` fills
  in the next free number.
- `POST /api/extensions/bulk/check` answers what `POST /api/extensions/bulk` would do with each item;
  Add several and Import CSV show it before they make anything.
- `GET /api/devices?extension_id=`, `POST /api/devices`, `PATCH` and `DELETE /api/devices/{id}`,
  `POST /api/devices/{id}/password` and `.../password/reveal` (step-up in a browser session). The
  answers that carry the password also say where a device registers (`sip_server`, `sip_port`).
- `GET /api/devices/registrations?extension_id=`: whether each device is registered; the page asks
  every five seconds.
- `GET /api/dids?destination_kind=extension&destination_id=` and `PATCH /api/dids/{id}` with a
  `destination`: the DIDs of an extension.
- `GET /api/numbers?q=&kind=&department_id=` and `GET /api/numbers/space?department_id=`: the
  number plan.

## Live updates

### `GET /ws/console-events` (WebSocket)

One socket per tab for every signed-in person; the server checks the origin and the session on the
upgrade, and sends only what the account may see. Every message is a JSON object with a `type`:

- `{ "type": "notification", "id": "..." }`: a notification was added or changed; the bell loads
  its list again.
- Features add their own types (call state, queue state); pages listen with `onConsoleEvents`.

Ping every 30 s, close after 60 s without an answer, at most 10 sockets per account. The console
reconnects with backoff and closes the socket while the tab is hidden.

## Web caller

### `POST /api/webcaller/credentials`

The SIP login of the signed-in person's own web device, for browser sessions only. `data`:
`{ device_id, username, password, extension, display_name, domain, socket_path, expires_at }`.
The same password comes back while more than half of its time is left. 409 `no_extension` or
`device_disabled` when there is nothing to register.

### `GET /ws/sip?device=<device_id>` (WebSocket, subprotocol `sip`)

SIP over WebSocket (RFC 7118) to Asterisk, through the server: the session cookie and the origin
are checked on the upgrade, and the device must be the person's own. Close codes the web caller
acts on: 4000 another socket of the device took over, 4401 signed out, 4403 the device was
switched off, 1008 a message broke a rule, 1013 Asterisk went away (reconnect).
docs/web-caller.md has the limits.

## Kept in step with the server

- `kit/src/lib/i18n/format.ts` `LANGUAGE_FORMATS` (the default Formats locale of each console
  language) and `src/lib/i18n/currencies.ts` must match the server's humanize and money packages
  once they exist.
- The keys of `PREF` in `kit/src/lib/util/storage.ts` for the theme, the accessibility settings and
  the sidebar width are read by `boot/console-boot.js` too.

## Passkeys and mail

Your account calls `GET /api/me/passkeys`, `POST /api/me/passkeys/options` (step-up first),
`POST /api/me/passkeys`, `PATCH` and `DELETE /api/me/passkeys/{id}` (`src/lib/api/passkeys.ts`);
the step-up dialog calls `POST /api/auth/step-up/passkey` and sends the passkey's answer with
`POST /api/auth/step-up`. Settings › Mail calls `GET` and `PUT /api/settings/mail`, `POST
/api/settings/mail/test` and `GET /api/settings/mail/outbox` (`src/lib/api/mail.ts`). The shapes
are those of `openapi.json` (Passkey, PasskeyPage, PasskeyAdded, PasskeyOptions, MailSettings,
OutboxPage); docs/accounts.md and docs/mail.md describe the server's side.

## Ring groups and paging

Ring groups and Paging groups (`src/lib/api/ringgroups.ts`) call `GET`, `POST /api/ring-groups`,
`PATCH` and `DELETE /api/ring-groups/{id}`, the same for `/api/paging-groups`, `GET` and `PATCH
/api/intercom/settings`, and for the pickers `GET /api/extensions` and `GET /api/departments`
page by page. The shapes are those of `openapi.json` (RingGroup, RingGroupPage, PagingGroup,
PagingGroupPage, GroupMember, IntercomSettings, Extension); docs/ring-groups.md describes the
server's side.

## Incoming calls

Incoming calls (`src/lib/api/incoming.ts`) calls `GET /api/incoming-paths` with `q`,
`department_id`, `trunk_id`, `limit` and `offset` for the overview, `GET /api/incoming-paths/{did_id}`
for one number and `POST /api/incoming-paths/{did_id}/preview` while its page has unsaved changes.
A number's page reads `GET /api/dids/{id}`, `GET /api/ivr-menus/{id}`, `GET /api/ring-groups/{id}`
and `GET /api/queues/{id}` for the parts it changes, and saves with `PATCH` on the same addresses.
The shapes are those of `openapi.json` (IncomingPath, IncomingStep, IncomingKey,
IncomingSchedule); docs/incoming-paths.md describes the server's side.

## Security

The Security page (`/security`, server.config) calls `GET /api/security/status`, `GET` and `POST
/api/security/addresses`, `PATCH` and `DELETE /api/security/addresses/{id}`, `POST
/api/security/addresses/check`, `GET` and `PATCH /api/security/settings`, `GET
/api/security/events`, `GET` and `POST /api/security/feeds`, `PATCH` and `DELETE
/api/security/feeds/{id}`, `POST /api/security/feeds/{id}/fetch`, `GET` and `PUT
/api/security/password-policy`, `GET /api/security/weak-passwords`, `GET` and `PUT
/api/security/call-limits`, `PUT /api/security/call-limits/departments/{id}` and `GET
/api/security/countries` (`src/lib/api/security.ts`). Changes need a step-up in the browser. A
request from a blocked address gets 403 `address_blocked` on every route. The shapes are those of
`openapi.json` (SecurityEntry, SecurityStatus, SecuritySettings, SecurityFeed, SecurityCallLimits
and the rest); docs/security.md describes the server's side.
