# The test stack

The browser tests and the screenshots run against real NeoPBX servers on throwaway data: the
binary built from the checkout, a fresh database seeded with the sample company Fernhill IT, on a
free port of 127.0.0.1. `.github/test-stack/up.sh` starts and stops them, the same way on a
developer's machine and in CI. It builds nothing and needs no Asterisk: where the binary knows the
setting, it runs with `NEOPBX_ASTERISK=off`. To call through a seeded server, give it a real
Asterisk ([With a real Asterisk](#with-a-real-asterisk)).

## Build

The server must carry the web app, and the stack needs `devseed` next to it:

```sh
(cd web-ui && npx -y npm@11.6.2 ci && NEOPBX_KIT=1 npm run build)
cd neopbx-server
go run ./cmd/embed-webui
go build -o /tmp/neopbx-bin/neopbx-server .
go build -o /tmp/neopbx-bin/devseed ./cmd/devseed
```

`NEOPBX_KIT=1` keeps the component kit (`/kit`) in the build, which the fixture-server spec needs;
CI builds once this way for both runs. Leave it out for screenshots of a production build.

## Start and stop

```sh
.github/test-stack/up.sh start main /tmp/neopbx-bin       # prints http://127.0.0.1:<port>
.github/test-stack/up.sh url main
.github/test-stack/up.sh secrets main                     # the secrets folder
.github/test-stack/up.sh mail main                        # the folder its mails go to
.github/test-stack/up.sh logs main                        # the end of the logs, without secrets
.github/test-stack/up.sh restart main 3                   # stops the server as an update does, 3 s down
.github/test-stack/up.sh reset main                       # puts its data back to the seed (SQLite only)
.github/test-stack/up.sh stop main                        # stops it and removes its data
```

`restart` sends the server SIGTERM, as an update does, waits the given seconds (none by default)
and starts it again with the same settings, data and port, so apps and a SIP keeper find it
again. The desktop app's calling test uses it with a SIP keeper at `/run/neopbx-sip-keeper/sock`
to show that calls go on through a restart (#2311). Its update case starts a second keeper at
`sock-b`, drains the first and restarts the server, so the server moves the idle app to the second
keeper (#2319). A server moves nothing for an hour after its start; the stack sets
`NEOPBX_TEST_KEEPER_MOVE_CALM=20s` so the case fits in a run. A server without `NEOPBX_MAIL_SINK_DIR`,
which every test stack sets, refuses to start with it. CI runs those cases in the nightly run and in runs started by hand only.

Each instance has a name (lower-case letters, digits and dashes) and a folder
`${RUNNER_TEMP:-$TMPDIR}/neopbx-stack-<name>` with `data/`, `secrets/` (mode 0700), `mail/` (mode
0700), `logs/`, `env` (the server's settings) and `url`. Every instance runs with
`NEOPBX_MAIL_SINK_DIR` set to its `mail/` folder: each mail the server sends is a JSON file there,
and nothing goes to a mail server. `NEOPBX_PUBLIC_URL` is the instance's own address, so "Forgot
password" can build its links. Settings after the binary folder go to the server:

```sh
.github/test-stack/up.sh start idle /tmp/neopbx-bin NEOPBX_SESSION_IDLE_SECONDS=60
```

Environment of `start`:

| Variable                  | Effect                                                                                  |
| ------------------------- | --------------------------------------------------------------------------------------- |
| `STACK_DB=postgres`       | PostgreSQL 17 in a container `neopbx-<name>-pg` instead of SQLite; `stop` removes it    |
| `STACK_SEED=0`            | No seed: a new server, for the first-run setup                                          |
| `STACK_SESSION_LIMIT=off` | 1000 sessions per account instead of 10, for suites that sign one account in many times |
| `FAKEIDP_BROWSER_URL`     | The address browsers reach the fake provider at when a proxy is in front of it, such as a dev instance on a tailnet |
| `FAKEIDP_BEHAVIOUR`       | How the fake provider answers a request for a fresh sign-in: empty asks every time, `authentik` follows authentik's rules (`prompt=login` once per session, `max_age` above 0 when its sign-in is older), `never_again` never asks again. A browser test switches it with `POST <provider>/test/behaviour` and `behaviour=<value>`, which also ends its sessions; `auth_time=omit` leaves `auth_time` out of its ID tokens, as Microsoft Entra ID does without the optional claim, and `auth_time=send` puts it back |

Every instance runs with the rate limits and the per-address failure limit raised, because the
suites send everything from one address. The account lockout keeps its default (10 failures).

Each stack serves an empty release list on 127.0.0.1. Checking for updates finds no newer
release without contacting GitHub. Stopping the stack also stops the release server.
The Go test servers also default to an empty local release list. Tests for a particular
release set `NEOPBX_UPDATE_SOURCE` to their own test server.

## The seed

`neopbx-server/cmd/devseed` writes only into a database that carries the marker row
`('devseed_test_stack', '1')` in `server_config`. `devseed mark` writes the marker, and only into a
database without accounts; `devseed seed DIR` then runs every step once and writes the secrets into
`DIR`. `devseed steps` lists the steps. Later parts add their sample data as steps at the end of
`steps.go`.

| Account                          | Role                             | Department  |
| -------------------------------- | -------------------------------- | ----------- |
| `e2e_owner` (Clara Fernhill)     | owner                            | Fernhill IT |
| `e2e_system_admin` (Jonas Weber) | system admin                     | Fernhill IT |
| `e2e_manager` (Mira Novak)       | manager                          | Support     |
| `e2e_group_admin` (Tobias Lang)  | group admin                      | Sales       |
| `e2e_receptionist` (Lea Brandt)  | receptionist                     | Fernhill IT |
| `e2e_user` (Ben Schulz)          | user                             | Support     |
| `e2e_second_factor` (Ada Kim)    | user, signs in with TOTP         | Support     |
| `e2e_lockout` (Pia Krause)       | user, locked by the lockout test | Accounting  |

All of them share one password and have an address at `fernhill.example`. The seed also saves
mail settings for the made-up mail server `smtp.fernhill.example`, so the server writes every mail
into the folder. Its network for calls is the made-up office network (external address
203.0.113.10), unless the server's settings name an external address or local networks
(`NEOPBX_EXTERNAL_ADDRESS`, `NEOPBX_LOCAL_NETWORKS`): a saved network wins over the settings, so
the seed leaves it out then. Seven colleagues without a password (one of them disabled) fill
the lists, and `m.hoffmann` has an expired password link. The departments are Fernhill IT (the
default), Support, Sales and Accounting. The people are invented.

Core calling (calling.md): most of these people have an extension (200 to 203 in Fernhill IT,
300 to 302 in Support, 400 in Sales, 500 in Accounting) with a desk phone, a web caller or an app.
Two trunks from templates are there and off, with made-up logins: "Main line" for Fernhill
IT, Support and Accounting, and "Sales line" for Sales, each with ten DIDs from +49 30
23125 000 and 100. Some DIDs point at extensions, anonymous callers on the main number go to
Support, Sales has an outbound rule and an emergency caller ID of its own, one range is blocked,
the refused ranges of Germany are in, and the journal has four calls, plus 45 calls of every kind
on the five days before the seed, each with its legs and segments (step `call-log`). Five more calls show hold and
transfers (transfers.md): a call from outside that Lea holds and hands blind to Jonas, Mira's
attended transfer of Ben to Clara with its consultation call, and Jonas's conference of three. The
call handling settings have a transfer ring time of 25 seconds. Four people have a status
other than available (Mira Novak is on do not disturb, Ben Schulz at lunch until two hours after
the seed), and extension 200 has forwarding rules, a mobile number from +49 30 23125, two
exceptions and a status schedule (forwarding.md). The step `extension-pages`
adds extensions of rooms and things without a person (210 Meeting room, 211 Door phone switched
off that is a door Clara, Jonas and Mira may open ([doors.md](doors.md)), 212 Warehouse, 310 Support hotline desk) with call barring and devices of every kind, and gives
200, 202 and 400 an outbound caller ID from their DIDs. Desk phones (provisioning.md): a Yealink T54W on
Lea's desk phone and a Snom D385 on Clara's that fetched their files, a Fanvil X303 on Lukas's
waiting for its first fetch with its window open, and a Grandstream GRP2624 without a device; the
fetch log has their requests, one refusal and a scanner's guess, and the address for phones is
`https://pbx.fernhill.example`.

Ring groups (ring-groups.md): 600 "Support line" rings 300 to 302 at once and sends unanswered
calls to 202; 601 "Front desk" hunts 202, 203 and 200 in that order and then goes to the support
line; the paging group 650 "Workshop speakers" reaches 200, 201 and 203, and only 202 may page it.
The DID +49 30 23125 005 rings the support line.

Bridges (bridges.md): "Hamburg office" registers here (prefix 95, reaches 200 to 299, 8 calls at
once), "Munich branch" is by address 198.51.100.40 (prefix 76, off, Sales only). Media settings
(media.md): desk phones offer SRTP and TLS as optional, the STUN server is
`stun.example.net:3478` (left out for a real Asterisk, which would wait for it on every call), and
the first desk phone sends DTMF over SIP INFO. Music on hold: the
classes `fernhill-lobby` (in order, two files) and `fernhill-sales` (shuffled, one file), and
Sales plays `fernhill-sales`. The files go into the media folder only when the environment names
`NEOPBX_DATA_DIR` or `NEOPBX_MEDIA_DIR`, as up.sh does; otherwise the classes are rows without
sound.

Parking, conference rooms and hot
desking (parking.md, conferences.md, hot-desking.md): the slots 770 and 771 of Fernhill IT and 780
of Support (which returns calls to Mira, 300), the rooms 850 (with both PINs, Clara as moderator,
names announced), 851 and 852 (open for two hours tomorrow), and two shared desk phones of the
extension "Hot desk" (290) without an automatic logout, so a run in the evening finds the same
logins; Mira is logged in at the first, and Mira and Jonas may log in. The PINs devseed made are in the secrets folder (`dialled_pins`).

Supervisors (supervisor.md): Lukas Meyer (203) and Mira Novak (300) supervise the support queue
700, Mira also Sales 710; the wallboard "Support floor" shows 700 and has a kiosk link, "Sales
team" shows 710.

Trunks and call rules pages (trunks-and-call-rules.md): the step `calling-pages` adds "Fernhill
backup line", a generic trunk that is on (off when the server drives a real Asterisk, see
[With a real Asterisk](#with-a-real-asterisk)), outbound only and reached by address in the
documentation network 192.0.2.0/24; the server rule "Mobile numbers" (01, 11 to 12 digits) on the
main line and the backup line, so the outbound rules have three places; the backup line after the
main line in "Everyone else", so an outside number reaches a line that is on (a fax can be sent and
previewed without setting anything up); and a block of hidden callers for Sales.

Chat (chat.md): the step `chat` adds a direct conversation of Clara and Ben, the group "Project
Elbe" (Clara, Jonas, Mira and Ben), a line in Fernhill IT's department conversation, three quick
replies, and SMS through the test provider on +49 30 23125005, which goes to the support line
(600): one conversation that waits, one Ben took (Frieda Lorenz), one dealt with and a person who
sent STOP. Mails about missed messages go out after 60 minutes.

The secrets folder holds:

| File                           | What                                                                                       |
| ------------------------------ | ------------------------------------------------------------------------------------------ |
| `e2e_password`                 | The password of the e2e accounts. A file that is there before the seed keeps its password. |
| `second_factor_totp_secret`    | The TOTP secret of `e2e_second_factor`, base32                                             |
| `second_factor_recovery_codes` | Its eight recovery codes, one per line                                                     |
| `expired_password_link`        | The token of the expired link                                                              |
| `wallboard_kiosk_token`        | The token of the kiosk link of the wallboard "Support floor"                               |
| `fake_idp_client_secret`       | The client secret the fake OpenID Connect provider takes                                   |
| `fake_ldap_password`           | The password of the fake directory's people and its service account                       |
| `fake_ldap_ca.pem`             | The fake directory's certificate                                                           |
| `fake_discord_token`           | The bot token the fake Discord takes                                                       |
| `fake_ready`                   | Empty; `devseed fake-idp` writes it last, once its services listen and its files are there |

Nothing prints them. Don't copy them into the repository, an issue or a screenshot.

### The fake identity provider and directory

A seeded instance also runs `devseed fake-idp` on two free ports of 127.0.0.1: an OpenID Connect
provider and an LDAP directory with StartTLS (`internal/fakeoidc`, `internal/fakeldap`). The seed
step `identity` points the provider **Fernhill Login** and the directory settings at them, with
127.0.0.1 as their allowed network; `idp_url` in the instance's folder holds the provider's
address and `stop` ends it. up.sh seeds only after `fake_ready` is there: the provider answers
before the directory listens and before the directory's certificate is written. The provider's sign-in page has a button per invented person:
Nora Vogel (group `fernhill-support-leads`, so manager in Support) and Emil Hartmann. The
directory knows `lena.richter` (group `reception`, so receptionist) and `paul.schmitt`, with the
password in `fake_ldap_password`. Without `devseed fake-idp` the step seeds the same settings,
switched off. `web-ui/e2e/identity` signs them in.

### The fake Discord

`devseed fake-idp` also runs a fake Discord (`discord/discordfake`) on a third free port, and up.sh
gives the server its address in `NEOPBX_TEST_DISCORD_URL`, so no bot of a test stack talks to
discord.com. The setting is for tests only and comes from the environment alone. A server refuses to
start with it unless it has `NEOPBX_MAIL_SINK_DIR` and the address is a loopback IP address such as
127.0.0.1, and it logs a warning at the start. Its bots then follow no redirect and connect to
nothing beyond this machine, whatever addresses the fake names. The seed step `discord` connects "Fernhill bot" there and sets
up the channel "Support voice chat" (853); without the fake it adds nothing. The fake's server
"Fernhill IT" has the voice channels Support and Lounge, Staff (the bot may not connect) and
Management (the bot may not view it). `web-ui/e2e/discord` tests the pages against it.

### A simulated Asterisk

An instance started with `NEOPBX_ASTERISK=on NEOPBX_ASTERISK_SIMULATED=on` runs the real call
engine against an Asterisk in memory (`asterisk/simulated`): every seeded device that is on is a
phone (registered, except the web callers) that answers after three seconds, so calls made with
`POST /api/calls` go through the engine, the journal and the live events. A fax sent from the
console plays page by page, two seconds to negotiate and four seconds a page
([fax.md](fax.md#a-slow-fax-for-screenshots-and-browser-tests)):

```sh
STACK_SESSION_LIMIT=off .github/test-stack/up.sh start live /tmp/neopbx-bin NEOPBX_ASTERISK=on NEOPBX_ASTERISK_SIMULATED=on
```

The live calls' browser tests read its address from `E2E_LIVE_URL` and its secrets from
`E2E_LIVE_SECRETS_DIR`, and skip without them.

## With a real Asterisk

A seeded server can drive NeoPBX's Asterisk image the way the Docker install does
([pbx-link.md](pbx-link.md)): the server runs from `up.sh`, Asterisk in a container on the
host's network, and the two share Asterisk's folders. Settings after the binary folder come
after up.sh's own in the env file and win, so `NEOPBX_ASTERISK=on` turns the link on.

```sh
a=$HOME/neopbx-asterisk-main          # outside the instance's folder
sudo groupadd --system --gid 5060 neopbx-asterisk
sudo usermod -aG neopbx-asterisk "$USER"
mkdir -p "$a"
sudo install -d -m 2750 -o "$USER" -g 5060 "$a/etc"
sudo install -d -m 0750 -o 5060 -g 5060 "$a/spool" "$a/spool/recording" "$a/lib" "$a/run"
sudo install -d -m 2770 -o 5060 -g 5060 "$a/spool/fax"
sg neopbx-asterisk -c ".github/test-stack/up.sh start main /tmp/neopbx-bin NEOPBX_ASTERISK=on \
  NEOPBX_ASTERISK_CONFIG_DIR=$a/etc NEOPBX_ASTERISK_SPOOL_DIR=$a/spool \
  NEOPBX_ASTERISK_CONTROL=$a/run/asterisk.ctl \
  NEOPBX_EXTERNAL_ADDRESS=192.0.2.10 NEOPBX_LOCAL_NETWORKS=127.0.0.0/8"
until [ -f "$a/etc/pjsip_transports.conf" ]; do sleep 0.5; done
docker run -d --name neopbx-main-asterisk --network host --cap-drop ALL \
  --security-opt no-new-privileges:true \
  -v "$a/etc:/etc/asterisk:ro" -v "$a/etc:$a/etc:ro" -v "$a/spool:$a/spool" \
  -v "$a/run:$a/run" -v "$a/lib:/var/lib/asterisk" "$(docker/asterisk/get.sh)"
curl -s "$(.github/test-stack/up.sh url main)/api/health"      # "asterisk":"connected"
```

Why each piece is there:

- **The folders lie outside the instance's folder.** `stop` removes that folder as your user, and
  Asterisk's files in `spool`, `lib` and `run` belong to uid 5060. Remove them with
  `sudo rm -rf "$a"` after `stop` and `docker rm -f neopbx-main-asterisk`.
- **Asterisk makes neither `spool/recording` nor `spool/fax`.** Without them voicemail and call
  recordings fail ("No such file or directory" in Asterisk's log) and no fax arrives. `fax` is
  setgid with group write, so the server can read and remove what Asterisk received.
- **The server runs in Asterisk's group** (gid 5060): it reaches the control socket (mode 0660)
  and the spool through it, and the setgid bit of `etc` gives Asterisk's group every file the
  server writes there. A shell opened before `usermod` lacks the group; `sg` gives it from
  `/etc/group`.
- **The container sees each folder under the host's path.** `asterisk.conf` names the server's
  folders (`astetcdir`, `astspooldir`, `astrundir`), so they must be the same paths inside. The
  configuration is mounted at `/etc/asterisk` too, where the image's entrypoint looks for
  `asterisk.conf`.
- **Asterisk starts after the server wrote its files**; without `asterisk.conf` the image stops
  with status 78.
- **The network:** `NEOPBX_EXTERNAL_ADDRESS` is the address phones reach the machine at, and
  `NEOPBX_LOCAL_NETWORKS` the networks that reach it directly. With either set the seed leaves
  its made-up network out (see [The seed](#the-seed)). The transports bind every address on
  `NEOPBX_SIP_PORT` (5060), 5061 for TLS and the RTP range (10082 to 10999 by default); a
  firewall decides who reaches them. Pick other ports with `NEOPBX_SIP_PORT`,
  `NEOPBX_RTP_PORT_START` and `NEOPBX_RTP_PORT_END` when the host's are taken.
- **SIP over TLS** needs a certificate that names the public host: `NEOPBX_CERT_SOURCE=files`
  with `NEOPBX_CERT_FILE` and `NEOPBX_CERT_KEY_FILE` ([certificates.md](certificates.md)). Without
  one the self-signed certificate is used.
- **ARI** listens on `127.0.0.1:8088` (`NEOPBX_ASTERISK_ARI_URL`); only one such instance runs on
  a host unless each gets its own port.

The seeded trunks stay off (the backup line too, when `NEOPBX_ASTERISK` is on and not simulated
while the seed runs), so Asterisk gets no trunk and nothing leaves the machine: an outside
number ends with 404 (Q.850 cause 3) and 110 or 112 with 503 (cause 34). A phone signs in with a
device's SIP user (`dev-<id>`) and password: `POST /api/devices/{id}/password/reveal` as
`e2e_owner` after a step-up, or `neopbx devices password <id>` with an API token. Web and app
devices use the WebSocket transport on ARI's loopback port; a desk phone's device takes UDP.

## Browser tests

`web-ui/e2e` runs Playwright against four instances: `main` (seeded, every flow), `fresh` (no seed,
the first-run setup), `idle` (seeded, sessions end after a minute without activity) and `live`
(seeded, with the simulated Asterisk, for the live calls).

```sh
s=.github/test-stack/up.sh
STACK_SESSION_LIMIT=off $s start main /tmp/neopbx-bin
STACK_SEED=0 $s start fresh /tmp/neopbx-bin
$s start idle /tmp/neopbx-bin NEOPBX_SESSION_IDLE_SECONDS=60
STACK_SESSION_LIMIT=off $s start live /tmp/neopbx-bin NEOPBX_ASTERISK=on NEOPBX_ASTERISK_SIMULATED=on
cd web-ui
export NEOPBX_URL=$(../$s url main) E2E_SECRETS_DIR=$(../$s secrets main)
export E2E_FRESH_URL=$(../$s url fresh)
export E2E_IDLE_URL=$(../$s url idle) E2E_IDLE_SECRETS_DIR=$(../$s secrets idle)
export E2E_LIVE_URL=$(../$s url live) E2E_LIVE_SECRETS_DIR=$(../$s secrets live)
npx playwright test --project chromium
```

- `e2e/global-setup.ts` signs each role's account in through the API once and keeps its session in
  `e2e/.auth/<role>.json`; a test picks one with `test.use({ role: 'manager' })`, or
  `role: 'anonymous'` for a page without a session.
- `e2e/stack.ts` has what tests need besides the browser: an API session, accounts and password
  links made as the owner, TOTP codes (a code works once, so `freshTotp` waits for the next one),
  and `readMails()`, the mails of the instance from the folder next to `E2E_SECRETS_DIR`.
- `expectNoAxeViolations(page)` from `e2e/fixtures.ts` runs axe with the WCAG 2.2 AA rules; every
  page a test opens is checked with it. Every test also fails on a console error, a failed request
  or an HTTP error, unless it allows the pattern (`test.use({ allowProblems: /.../ })`).
- The first-run spec uses its new server once: start `fresh` again before running it again.
- Without the variables the specs that need them skip. `NEOPBX_FIXTURES=1` runs the kit's spec
  and the console pages' specs (`e2e/people`) against the fixture server instead (see
  `web-ui/README.md`); CI runs both before the stack's flows.
- On a machine where other containers come and go, Chromium can abort a request with
  `ERR_NETWORK_CHANGED`; run the test again. CI does not see it.

On main CI runs the same in the three jobs "browser tests against a seeded server (n of 3)", each
with its own servers and a third of the specs (`--shard`). A pull request runs sign-in, the frame,
one call and the specs of the areas it touches, in Chromium (`.github/ci/areas.py`, where a new spec
gets its place). Both keep the screenshots of failed tests (not the traces, which hold the
sign-ins) as the artifacts `e2e-report-<n>` and `screens-report-<n>`. The server and the web app
are built once per run, by the static checks.

## Screenshots

`web-ui/scripts/shots.ts` takes each page at 390, 768 and 1440 px, light and dark:

```sh
cd web-ui
node scripts/shots.ts --url "$NEOPBX_URL" --out /tmp/shots --pages /login,/set-password
node scripts/shots.ts --url "$NEOPBX_URL" --out /tmp/shots --pages / --role manager --secrets "$E2E_SECRETS_DIR"
node scripts/shots.ts --url "$NEOPBX_URL" --out /tmp/shots --pages /login --lang ar --widths 1440
```

`--role` signs that e2e account in first, `--lang` sets the language cookie, `--full` takes the
whole page. The pages show Fernhill IT, so the pictures carry no real data; the address under the
sign-in heading is the local one.
