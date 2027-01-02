# The server

`neopbx-server` is one Go module and one binary: the API, the web console and the web caller on
one HTTP listener (port 3376 by default) and, with `NEOPBX_HTTPS` on, on HTTPS (port 443), with SQLite or PostgreSQL as its one store. This page is
for people who work on the server: where things are, how a start runs, and how to add a route, a
migration, a setting or an environment variable.

## Package map

| Package | What it does |
|---|---|
| `.` (main) | The start order, the command table, the flags, the env file, the port check, reload and stop |
| `console` | The HTTP handler: the request pipeline and the list of route groups |
| `console/kit` | The route table, guards, answers (`kit.OK`, `kit.FailCode`), `kit.T`, `kit.Deps` |
| `console/routes/<area>` | One package per route group, each with `Register(d *kit.Deps)` |
| `console/config` | Every setting, read from the environment and the saved settings; the table in its package comment |
| `console/store` | The database, numbered migrations, `server_config` |
| `console/store/storetest` | Databases for tests, SQLite and PostgreSQL |
| `console/httpx` | JSON answers with ETag and gzip, the API's time type, client address and scheme |
| `console/middleware` | Security headers, CORS, JSON bodies, upload limits, the JSON rule for writes |
| `console/csrf` | The CSRF token and gate |
| `console/limits` | Rate limiters |
| `console/ws` | Websockets: registry, origin check, accepted sockets |
| `console/sipws` | The web caller's SIP socket to Asterisk, its credentials route and the call quality summaries of web and app devices ([web-caller.md](web-caller.md), [call-quality.md](call-quality.md)) |
| `console/routes/owndevices` | A person's own devices and live calls on them, moving and taking a call ([own-devices.md](own-devices.md)) |
| `console/i18n` | Language files, the request language, plural forms |
| `console/static` | The console's own files in the binary (`files/lang`, `files/themes`) |
| `console/webui`, `console/embedfs`, `cmd/embed-webui` | The web app in the binary or on disk |
| `console/jobs`, `console/housekeeping` | Background jobs and the deletion of old rows |
| `certs` | The server's certificate: the store in the data folder, the sources (ACME, uploaded, files, self-signed), renewal, the HTTPS listener's TLS settings, the copy for Asterisk ([certificates.md](certificates.md)) |
| `pbx` | The link to Asterisk: writes its configuration, keeps the ARI connection, runs the call engine, restarts Asterisk on request ([pbx-link.md](pbx-link.md)) |
| `asterisk`, `asterisk/ari`, `asterisk/astconf`, `asterisk/fake`, `engine` | The port to Asterisk, the configuration writer and the call engine ([engine.md](engine.md), [asterisk-config.md](asterisk-config.md)) |
| `asterisk/simulated` | An Asterisk in memory for the test stack and demos (`NEOPBX_ASTERISK_SIMULATED`, [live-events.md](live-events.md)) |
| `prompts`, `prompts/say`, `prompts/pack`, `console/media`, `audio`, `cmd/soundpack` | The prompt catalogue, the rules for speaking numbers and dates, sound packs, the media folder Asterisk plays from, audio formats and loudness, the sound pack build ([prompts.md](prompts.md)) |
| `provisioning` | Desk phones: the profile, the vendors' data, drivers and templates, the rules for phones' requests, resync, redirect services, SIP PnP ([provisioning.md](provisioning.md)) |
| `events` | The in-process event bus |
| `live`, `console/livepush` | The live state of calls, registrations, trunks and presence, and the console's events socket that sends it ([live-events.md](live-events.md)) |
| `console/routes/overview` | The start page's state of the phone system ([calls.md](calls.md)) |
| `metrics` | Prometheus metrics, nil-safe recorders |
| `logging`, `reload`, `timesync`, `serverzone`, `humanize`, `money`, `exportfile`, `gate` | Generic helpers |
| `internal/envvar`, `internal/envfile`, `internal/cron`, `internal/sqliteuri`, `internal/clientaddr`, `internal/testports`, `internal/productversion` | Small helpers only this module uses |
| `auth` | Passwords, TOTP, recovery codes, the permission names and built-in roles |
| `console/access` | Grants, the department scope of every permission check, panel access, the navigation |
| `console/authn` | Sign-in, the lockout, second factors, the pipeline's sign-in and access steps, step-up |
| `console/session`, `console/admintoken`, `console/auditlog` | Browser sessions, API tokens, the audit log |
| `console/appsession`, `console/routes/appsignin` | Native app sessions, DPoP proofs, enrolment and sign-in routes ([app-sign-in.md](app-sign-in.md)) |
| `console/lifecycle`, `console/passwordlinks`, `console/allowfrom` | Disable and delete, password links, the network allow list |
| `auth/oidc`, `auth/ldap`, `console/identity`, `console/ssrfguard` | Sign-in through OpenID Connect providers and an LDAP directory, and where the server may connect to ([identity.md](identity.md)) |
| `console/mail`, `console/brandmail`, `console/securitymail` | The mail settings, queue and transports, the one mail layout, the mails about accounts ([mail.md](mail.md)) |
| `backup`, `backup/target` | Backups and restores, the schedule, the targets (folder, SFTP, S3) ([backup.md](backup.md)) |
| `openapi` | The hand-written OpenAPI 3.1 file and its reader |
| `console/contract` | The contract suite: one request per route and role, cases per area, goldens, and the check of every answer against openapi.json ([contract-tests.md](contract-tests.md)) |
| `pbxcli`, `cmd/clidocs` | The command line `neopbx`, its command table and its reference ([cli.md](cli.md)) |
| `calls`, `calls/sandbox`, `calls/docker`, `carriersim` | Test tools: calls through a real Asterisk, the carrier simulator ([call-tests.md](call-tests.md)) |
| `realnet` | The real-network smoke test and the probe through a real trunk, `neopbx-server realnet` ([real-network-test.md](real-network-test.md)) |
| `cmd/repotool` | Repository checks: `bump-version`, `check-js`, `i18n-check`, `native-pins`, `numbers-check`, `parity`, `provider-docs`, `provider-sources` |
| `cmd/devseed` | Fills a marked test database with the sample company Fernhill IT ([test-stack.md](test-stack.md)) |
| `calling`, `console/routes/calling` | Core calling: extensions, devices, the number space, trunks, DIDs, call rules, the emergency route, the call journal, the engine's directory and the `pbx.Part` ([calling.md](calling.md)) |
| `forwarding`, `console/routes/forwarding` | Statuses, forwarding rules, exceptions, the status schedule, the dial code table, and the application that rings an extension by its status ([forwarding.md](forwarding.md)) |
| `ringgroups`, `console/routes/ringgroups` | Ring groups, paging groups and intercom: their tables, the engine's applications, the auto-answer headers per vendor ([ring-groups.md](ring-groups.md)) |
| `schedules`, `console/routes/officehours` | Office hours: schedules, public holiday sets as data, the override and its feature codes ([office-hours.md](office-hours.md)) |
| `ivr`, `console/routes/ivrmenus` | The digital receptionist: IVR menus, their recordings and the engine application ([ivr.md](ivr.md)) |
| `callflows`, `callflows/expr`, `console/routes/callflows` | Call flows: the document, the expression language, the check, drafts and versions, the interpreter, test runs ([call-flows.md](call-flows.md)) |
| `fax`, `fax/document`, `fax/ccitt`, `console/routes/fax` | Fax: boxes, received and sent faxes, the queue, TIFF and PDF conversion, mails and retention ([fax.md](fax.md)) |
| `numbering` | Number plans per country as data: E.164 conversions, emergency numbers, refused ranges ([calling.md](calling.md)) |
| `bridges`, `console/routes/bridges` | Bridges to other phone systems: the table, the pairing code, the trunks in Asterisk and the engine's routing source ([bridges.md](bridges.md)) |
| `mediaconf`, `music`, `console/routes/mediasettings`, `console/routes/music` | Media settings per device kind, trunk and device, the restrictions for what cannot meet them, and music on hold classes ([media.md](media.md)) |
| `recording`, `console/routes/recordings` | Call recording: rules, the recorder that runs next to each answered call, files, storage, retention, archive, encryption ([recording.md](recording.md)) |
| `phonebook`, `console/routes/phonebook` | The personal and company phonebooks, CSV and vCard, the lookup of a caller ([phonebook.md](phonebook.md)) |
| `lookup`, `console/routes/lookup` | Lookup providers: other systems asked who a number belongs to, NeoDesk first; the one place a number gets its name; the call journal sent to them ([lookup.md](lookup.md)) |
| `webpush`, `console/routes/webcaller` | Web Push for incoming calls: VAPID keys, encryption, subscriptions, the notifier; the web caller app's profile ([web-push.md](web-push.md)) |
| `notifications`, `mobilepush`, `console/routes/mobilepush` | Call, chat and voicemail notifications, device push registrations and relay settings ([push-relay.md](push-relay.md)) |
| `security`, `asterisk/ami`, `console/routes/security` | Attack protection: the address list in the console's pipeline and Asterisk's SIP ACL, automatic blocks from Asterisk's security events and failed sign-ins, feeds, password rules, limits of outside calls ([security.md](security.md)) |
| `presence`, `console/routes/presence` | BLF and presence: what each extension is doing, who may see whom, hints and subscribe scopes, pickup rules, device keys, message lamps ([presence.md](presence.md)) |
| `queues`, `queues/queuestore`, `console/routes/queues` | Call queues: the state machine inside the call engine, the tables and the API ([queues.md](queues.md)) |
| `monitor`, `supervisor`, `console/routes/supervision` | Listen, whisper and barge, queue supervisors, wallboards with kiosk links, the switchboard ([supervisor.md](supervisor.md)) |
| `widget`, `console/routes/livechat` | The live chat widget on websites: widgets, visitor sessions, the public routes, the challenge, guest calls through the guest socket ([live-chat.md](live-chat.md)) |
| `parking`, `conferences`, `hotdesk`, `pinhash`, `console/routes/callfeatures` | Call parking, conference rooms and hot desking, and the stored form of PINs people dial ([parking.md](parking.md), [conferences.md](conferences.md), [hot-desking.md](hot-desking.md)) |
| `doors`, `console/routes/doors` | Door stations: the door opened from a call, the people who may, the sealed code, the camera's picture ([doors.md](doors.md)) |
| `voicemail`, `console/routes/voicemail` | Voicemail: boxes, greetings, messages, the engine applications that take a message and run the dial-in menu, PINs, mails, retention and quota ([voicemail.md](voicemail.md)) |
| `speech`, `speech/whisper`, `speech/openai`, `transcripts`, `console/routes/speech` | Speech: the interface with three roles and its engines (whisper.cpp as a helper process, any OpenAI-compatible service), transcripts of voicemail and recordings, summaries, search ([speech.md](speech.md)) |
| `clicktocall`, `console/routes/clicktocall` | The browser extension's pairing, its token made only for calling, and its routes ([apps.md](apps.md)) |
| `webhooks`, `console/routes/webhooks` | Webhooks: the event catalogue, the queue of deliveries, signing, retries and pausing, the bridge from the event bus ([webhooks.md](webhooks.md)) |
| `routepoints`, `console/routes/callcontrol`, `console/apievents` | The call control API: route points, DTMF, the live state, the events socket for API tokens ([call-control.md](call-control.md)) |
| `console/routes/mcp` | The MCP endpoint over HTTP, `POST /api/mcp` ([cli.md](cli.md)) |
| `reports`, `console/routes/reports` | The report engine with every built-in report, CSV and PDF exports, scheduled reports by mail, the queue agents' states ([reports.md](reports.md)) |
| `eventlog`, `console/routes/logs` | The server's event log, its watcher and the retention of the logs ([reports.md](reports.md)) |
| `pdfdoc` | PDF documents with tables in every script of the console's languages ([reports.md](reports.md)) |
| `updater`, `cmd/releasesign` | Signed releases: the manifest and its ed25519 signature, the download, the swap of the binary, the rollback after failed starts, the release key and signing ([updates.md](updates.md)) |
| `storage`, `alerts`, `mailtemplates`, `console/routes/sysadmin` | The System page: storage and retention with the disk watcher, system notifications by mail, the texts of the mails, the advanced settings ([system.md](system.md)) |
| `failover` | The standby server: it keeps itself current from the active server's backups, watches it and takes over ([failover.md](failover.md)) |
| `chat`, `chat/channel`, `chat/sms`, `console/routes/chat` | Team chat, conversations with people outside through the message channel interface, SMS through seven.io or the test provider ([chat.md](chat.md)) |
| `meetings`, `console/routes/meetings` | Video meetings: the store, lobby and roles, the SFU's tokens, configuration and events, recordings, invitations, dial-in and dial-out in the engine ([meetings.md](meetings.md)) |
| `discord`, `discord/discordfake`, `discordcalls`, `console/routes/discord` | Discord voice channels: the bot's gateway and voice client with DAVE, the audio bridge to Asterisk over AudioSocket, a fake Discord for tests, the channels with their access rules, the routes ([discord.md](discord.md)) |

Folders copied from NeoDesk have an `UPSTREAM.md` that names the NeoDesk commit and what changed.

## Start order

`serve.go` runs these steps in order; a failing step ends the start with exit status 1.

1. An update that swapped the binary counts this start; the fourth start without the server
   becoming ready puts the previous binary back and ends with status 3 ([updates.md](updates.md)).
   The env file `NEOPBX_ENV_FILE` fills the environment (set variables keep their value). A file
   that is named but cannot be read ends the start, and every command, with status 1.
2. Flags set their variables (a flag wins). The log starts as text.
3. The env file gets the settings of this release it lacks, as commented-out lines.
4. The configuration is read from the environment; every value that does not read is named.
5. The port check: the listeners must not take a TCP port Asterisk uses: `NEOPBX_SIP_PORT`,
   `NEOPBX_SIP_TLS_PORT` and the port of `NEOPBX_ASTERISK_ARI_URL` (none with `NEOPBX_ASTERISK`
   off), and `NEOPBX_PORT`, `NEOPBX_HTTPS_PORT` and `NEOPBX_HTTP_PORT` must differ.
6. The data folder is made (0750) whatever the database is, and its lock taken (`DATA_DIR/.lock`).
   A restore that waits for this start is swapped in ([backup.md](backup.md)). The store is opened
   and migrated, and after a restore every session ends. A warning names the data folder or the
   SQLite file when other accounts can open it.
7. The configuration is read again with the saved settings, which win over the environment. A
   standby server keeps the link to Asterisk off ([failover.md](failover.md)).
8. The secret, the language files, the web app, the metrics, the event bus, the jobs, the clock check,
   the prompt catalogue and the media folder: sound packs installed, recordings loaded, music on
   hold set up ([prompts.md](prompts.md)). A media folder that cannot be made ends the start.
9. The certificate is loaded (package `certs`): the chosen source's, else a self-signed one it
   makes, and a copy goes into Asterisk's folder. A data folder it cannot write stops the start.
10. The link to Asterisk starts in the background (package `pbx`, [pbx-link.md](pbx-link.md)): the
    first apply of Asterisk's configuration, the ARI connection with retries, the call engine. Only
    an ARI password file that cannot be read or made stops the start.
11. The console's handler, the listeners, the jobs start: `NEOPBX_PORT`, and with `NEOPBX_HTTPS` on
    the HTTPS port and the HTTP port for ACME and the redirect. A port that cannot be opened stops
    the start.
12. SIGHUP reads the saved settings, the certificates and the language files again. SIGINT and
    SIGTERM stop with status 0, a restart the server asked for stops with status 3.

The stop waits up to 15 seconds for requests, sockets and jobs, disconnects from Asterisk without
telling it anything (calls go on, new calls take the failsafe), then closes the store.

Commands: `neopbx-server version`, `help`, `migrate [--status]`, `config check`, `cert ...`,
`env template`, `env add-missing FILE`, `reset-password USERNAME`, `console-allow-from show|clear`,
`forget-directory-entry USERNAME [--dn DN]` ([identity.md](identity.md)),
`api-token create|revoke` ([accounts.md](accounts.md)),
`realnet run|probe|status` ([real-network-test.md](real-network-test.md)),
`backup`, `backup list`, `backup changes FILE`, `restore FILE`, `security list|show|unblock`,
`update check|install|status` ([updates.md](updates.md)),
and `cli ...`, the command line, which also runs when the binary is started as `neopbx`
([cli.md](cli.md)).

## The link to Asterisk

`kit.Deps.PBX` is the `*pbx.Service`, nil with `NEOPBX_ASTERISK` off; its methods answer as "off"
on nil. A part whose data goes into Asterisk's configuration adds a `pbx.Part` to the source and
calls `Changed` after each change; [pbx-link.md](pbx-link.md) shows how. The routes are
`GET /api/pbx/status`, `POST /api/pbx/apply` and `POST /api/pbx/restart`, and `GET /api/health`
names the link's state.

## The request pipeline

`console/pipeline.go`: body deadline, security headers, address list ([security.md](security.md)), CORS, sign-in (seam), CSRF token, access
(seam), rate limits, request language, no-store, CSRF gate, JSON rule, routes, web app,
404. Websocket upgrades to a registered path skip it.

A request body has 30 seconds to arrive, then the read fails and the connection closes; net/http
lifts the deadline once the body is read, so a route may run longer. A route that takes large
uploads sets a later deadline with `http.NewResponseController(w).SetReadDeadline`. A JSON body is
read only when a route takes the request, after the general rate limits, CSRF gate, JSON rule
and the route's sign-in and permission guards. On public routes the body is available to route
limiters, so a passkey answer counts against the limit for the correct sign-in step.

A rate limit that refuses a person or an address answers 429 with `Retry-After`, counts the refusal
in `neopbx_rate_limit_refusals_total{limit}` and writes a line to the server's log at most once a
minute per person or address: the limit, how many it refused since the last line and the route asked
most (`console/limits/refusals.go`). A console or caller whose start is refused says so with the
wait and starts again by itself after it.

The seams in `console.Seams` are where the sign-in part plugs in: `Identify` sets `kit.Who`,
`Access` checks the account, `CookieAuth` tells the CSRF gate a session cookie came,
`CSRFBinding` binds the CSRF token to the session, `Permitted` answers the permission guards,
`SocketSubject` names who opens a socket. With a store, `console/authn` fills them; a test may set
its own. [accounts.md](accounts.md) describes accounts, departments, permissions and how a table
scopes by department.

## Answers

Every JSON answer has the envelope `{"success":true,"data":...}` or
`{"success":false,"error":"...","code":"..."}`. `error` is a sentence for people in the request
language (`kit.T`), `code` a stable word for programs. Three answers are JSON without the envelope:
`GET /api/openapi.json` and the texts of a language (`GET /api/i18n/strings/{code}`,
`GET /api/console/strings/{lang}`). Times are `httpx.Time`, RFC 3339 UTC with
milliseconds and `Z`. Names with a unit end in it (`_ms`, `_seconds`, `_bytes`, `_percent`).
Lists answer `kit.Page` (`items`, `total`, and the `limit` and `offset` applied) and read
`?limit=` and `?offset=` with `kit.PageParams`; openapi.json describes a list page as `Page`
with its own `items`.

## How to add a route

1. Write the handler in the area's package under `console/routes/<area>` and add it in its
   `Register` with its guards first: `d.Router.Get("/api/extensions/{id}", h.get,
   d.RequirePermission("extension.view"))`. A new area also gets a line in `console/routes.go`.
2. Describe it in `neopbx-server/openapi/openapi.json` with its `operationId`, its
   `x-permission` and every answer, with the shared responses `SignInRequired`, `Forbidden` and
   `RateLimited` where they apply. `TestOpenAPIDescribesEveryRouteAndNothingElse` fails until
   the file and the routes agree.
3. Put every text a person reads into the language files and use `kit.T`.
4. Test it through the whole pipeline like `console/server_test.go` does, and give it a case in
   the contract suite, which holds its real answers against openapi.json
   ([contract-tests.md](contract-tests.md)).
5. Give it a command of the command line, or an exclusion with the reason, in
   `pbxcli/commands.json` ([cli.md](cli.md) says how).

## How to add a migration

1. Add `NNNN_name.sql` with the next number to both `console/store/migrations/sqlite` and
   `console/store/migrations/postgres`, with the same name. Never edit a merged migration: a
   change is a new file.
2. Write one statement per `;`. Time columns are `TEXT` on SQLite and `TIMESTAMPTZ` on
   PostgreSQL and take `store.TimeValue(t)`; read them into `httpx.Time`.
3. `TestBothDialectsEndWithTheSameTables` checks that both dialects end with the same tables,
   columns and NOT NULL flags; it runs on PostgreSQL in CI. Locally:

   ```sh
   docker run -d --name neopbx-dev-pg -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 postgres:17-alpine
   NEOPBX_TEST_POSTGRES_DSN="postgres://postgres:test@127.0.0.1:55432/postgres?sslmode=disable" go test ./console/store/...
   ```

A table of things that expire registers a rule with `d.Housekeeping.Add`.

## How to add a setting

A setting people change in the console is a row of `server_config`. Give it a key in lower case
with dots (`timesync.servers`), read it with `d.Store.GetConfig` and save it with
`d.Store.SetConfig`. When the setting also has a variable, name the key in the variable's row of
`config.Settings` (`Saved:`): the saved value then wins over the variable after the next start.
SIGHUP reads the settings again and applies the log settings, the time zone, the default
language and the clock check's NTP servers. It also refreshes the certificate and loads the
language files again. It publishes a settings event on the bus, on which the phone system writes
Asterisk's configuration again. `kit.Deps.Config` keeps the values of the start: a part that
reads its setting from there needs a restart to see a new value.

## How to add an environment variable

1. Add a row to `config.Settings` in `console/config/config.go` with its default and what it does.
2. Add the same row to the table in `console/config/doc.go`.
3. Read it in `config.Load` into a field of `Config`.
4. Put what it does into every language file under `server.parameters.<name>` (lower case, without
   `NEOPBX_`). The English text is the row's; `TestTheLanguageFilesNameEverySetting` compares them.

`TestTheDocNamesEverySetting` compares the table with `Settings`, and
`TestEveryVariableInTheCodeIsASetting` fails for a `NEOPBX_` variable the code reads that is not
in `Settings`. Every variable starts with `NEOPBX_`; there are no other names.

## Building

```sh
(cd web-ui && npx -y npm@11.6.2 ci && npx -y npm@11.6.2 run build)   # once the web app exists
cd neopbx-server && go run ./cmd/embed-webui                          # copies web-ui/build into the binary
CGO_ENABLED=0 go build -trimpath -ldflags "-X main.Commit=$(git rev-parse --short HEAD) -X main.BuildDate=$(date -u +%Y-%m-%dT%H:%M:%S.000Z)" .
```

Without the embed step the binary has no console and says so on `/`; set `NEOPBX_WEB_UI_DIR` to
a build folder to serve one from disk.

`docker/Dockerfile` runs the same steps for the container image ([install.md](install.md)).
