# The server and Asterisk

`neopbx-server` and Asterisk are two processes. Asterisk carries SIP and audio; the server writes
Asterisk's configuration, drives every call through ARI and serves the console. The part of the
server that owns the link is the package `neopbx-server/pbx`. This page describes how the two live
together, what each setting does, what happens when either one stops, and how a later part plugs
its data in.

## Two processes

The server never starts Asterisk. In Docker they are two containers; natively two systemd units.
Asterisk keeps running when the server stops or restarts, because its failsafe dialplan only helps
then: emergency calls from devices still go out through the emergency trunk, and inbound calls ring
the fallback destination.

They share these folders, and both must see each one under the same path:

| Folder | Setting | Who writes | What is in it |
|---|---|---|---|
| `/etc/asterisk` | `NEOPBX_ASTERISK_CONFIG_DIR` | the server | Asterisk's configuration; `keys/neopbx-tls.pem`, the certificate for SIP over TLS; `custom/` for local additions, never touched by the server |
| `/var/spool/asterisk` | `NEOPBX_ASTERISK_SPOOL_DIR` | Asterisk | recordings and faxes |
| `/var/lib/asterisk` | | Asterisk | Asterisk's own database, music on hold |
| `/run/asterisk` | `NEOPBX_ASTERISK_CONTROL` | Asterisk | the control socket `asterisk.ctl` |

The configuration files have mode 0640 and the control socket mode 0660, so the server must be a
member of Asterisk's group (uid and gid 5060 in the image). In Docker, Asterisk runs on the host's
network and the server shares that network namespace, so ARI on `127.0.0.1:8088` reaches it.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `NEOPBX_ASTERISK` | `on` | `off` runs the server without Asterisk: nothing is written, no link is made, `GET /api/pbx/status` says `"enabled": false`. For work on the console and for tests. |
| `NEOPBX_ASTERISK_CONFIG_DIR` | `/etc/asterisk` | Asterisk's configuration folder. Written into `asterisk.conf` as `astetcdir`. |
| `NEOPBX_ASTERISK_ARI_URL` | `http://127.0.0.1:8088` | Asterisk's HTTP server, `http://<IP address>:<port>`. The server connects to ARI there and writes the same address into `http.conf`, so Asterisk listens on it. It must be a loopback address: ARI speaks plain HTTP. |
| `NEOPBX_ASTERISK_SPOOL_DIR` | `/var/spool/asterisk` | Written into `asterisk.conf` as `astspooldir`. |
| `NEOPBX_ASTERISK_CONTROL` | `/run/asterisk/asterisk.ctl` | The control socket. Its folder becomes `astrundir` and its name `astctl`. |
| `NEOPBX_SIP_PORT` | `5060` | SIP over UDP and TCP. Saved: `sip.port`. |
| `NEOPBX_SIP_TLS_PORT` | `5061` | SIP over TLS. Saved: `sip.tls_port`. |
| `NEOPBX_SIP_TLS` | `on` | The TLS transport with the server's certificate ([certificates.md](certificates.md)). Saved: `sip.tls`. |
| `NEOPBX_SIP_IPV6` | `off` | `on` adds an IPv6 transport on `[::]` next to each SIP listener, at the same port, and lets devices send audio over IPv6; `off` keeps SIP on IPv4. `auto` is on when the machine has a public IPv6 address (not `fc00::/7`, not link-local). The NAT settings stay on the IPv4 transports. A line runs over IPv6, with its audio, when its next hop (outbound proxy, or else host) is an IPv6 address, or a name that has only IPv6 addresses, or when the line says so ([lines.md](lines.md#ipv4-or-ipv6)); a line at an IPv6 address or set to IPv6 stays out of Asterisk, with a warning in the log, while this is `off`. It is off by default. With one fixed listening address (`NEOPBX_SIP_BIND`) it does nothing, and the settings refuse to turn it on (400 `sip_ipv6_one_address`). They also refuse to turn it off while a line or bridge in use has an IPv6 address or is set to IPv6, and name those (409 `sip_ipv6_lines`). A change needs a restart of Asterisk. Saved: `sip.ipv6`. |
| `NEOPBX_RTP_PORT_START`, `NEOPBX_RTP_PORT_END` | `10082`, `10999` | The UDP ports for audio and video. A new range must not hold 10080, which browsers never send to; exactly 10000 to 10999, the old default, becomes 10082 to 10999 when the settings load. A call through the PBX has two legs, each with an even RTP port and the odd RTCP port above it, so the range carries a quarter of its ports in calls (10082 to 10999: 229). A new range must carry the call limits of the enabled trunks and bridges added up (400 `rtp_range_too_small`), a new range must stay apart from the meetings' media ports and, with dial-in, LiveKit SIP's RTP ports (400 `rtp_range_meetings_overlap`), and a trunk's or bridge's new limit must fit the range (400 `call_limit_past_rtp_range`); a range already too small is kept and named under Needs attention on Admin Home (`rtp_too_small`, decision P96), on the Updates page and by the install scripts at install, update and `status` (docs/updates.md). Saved: `rtp.port_start`, `rtp.port_end`. |
| `NEOPBX_EXTERNAL_ADDRESS` | | The public IPv4 address or host name with an IPv4 address for peers outside the local networks. The server looks a host name up every minute and writes its address, so calls after a change name the new one ([below](#a-host-name-as-the-external-address)). Saved: `nat.external_address`. |
| `NEOPBX_LOCAL_NETWORKS` | | Networks in CIDR form, comma separated, that reach the server without NAT. Saved: `nat.local_networks`. |
| `NEOPBX_ASTERISK_AMI_PORT` | `5038` | The port of Asterisk's manager interface on the address of `NEOPBX_ASTERISK_ARI_URL`. Asterisk reports failed SIP requests there and the server blocks their addresses ([security.md](security.md)); 0 turns it off. The port check refuses a listener on it. |
| `NEOPBX_ASTERISK_LOG_FILES` | `off` | `on` makes Asterisk write `messages.log` and `security.log` into its log folder besides its output. Off, Asterisk logs to its output only, which the installs keep within a limit ([asterisk-config.md](asterisk-config.md#logs)). In the Docker install the files lie in the container and nothing rotates them; the native install rotates them every 15 minutes. |
| `NEOPBX_METRICS_ASTERISK` | `on` | The `neopbx_asterisk_*` metrics. |

A value saved in the console (a row of `server_config` under the key after "Saved") wins over the
variable. Settings › Network saves the SIP, RTP and NAT keys (`GET` and `PATCH /api/settings/network`,
server.config, `neopbx settings network-set`; a browser session needs a step-up, an API token
does not). A save checks the values with `astconf.Validate`,
writes only the keys that changed, applies Asterisk's configuration at once and answers whether
Asterisk needs a restart (`apply.restart_needed`, `apply.restart_files`). The SIP ports and SIP over
IPv6 are in the transports and need one; the NAT settings, in the same file, and the RTP range reload. The ARI password is not a setting: the server makes it on the first start (64 hex
characters) and keeps it in `DATA_DIR/ari-password` with mode 0600. It goes into `ari.conf` and
nowhere else; no log, answer or error names it. Remove the file to get a new one.

With an external address set, NeoPBX adds an IPv4 host route for each of its private, shared
(100.64.0.0/10), loopback and link-local addresses. Asterisk needs these routes in `local_net`
before it can replace its own private SDP address with the external address on calls outside
the local networks. The server reads interfaces in the network namespace it shares with
Asterisk. The Docker install uses the host network, so this includes any eligible address on a
host bridge. A specific `NEOPBX_SIP_BIND` limits the automatic list to that address. Public
interface addresses need no translation. The IPv6 transports use their own addresses directly.
Use IPv4 for a SIP bind when you set an external address.

List the peer networks that reach the server directly in `NEOPBX_LOCAL_NETWORKS` or Settings ›
Network. NeoPBX keeps that list as entered. Settings › Network and `neopbx settings network`
show eligible host routes that the list does not already cover in `automatic_local_networks`.

Contact, Via and the SDP name the external address towards everybody outside the local networks
and the server's own address inside them. From and P-Asserted-Identity name it to every phone, and
to a line's provider when the line has no From domain of its own and the provider is not in the
local networks. A server with a public address of its own needs no external address: From then names
the public address the server sends from, also when it has a private one too
(`astconf.WithPublicAddress`). A provider at a private address gets the one Asterisk picks.

What is wrong with the two settings is on Admin Home (`nat_address`) and in the line's connection
test ([lines.md](lines.md#test-connection)). The server reads it from the names, its own routes
(`astconf.Source` connects a UDP socket, which sends nothing) and the addresses phones registered
from, at most once a minute (`pbx.Service.NATProblems`):

| Problem | When |
|---|---|
| `external_unresolved` | the external address is a name the server never got a public IPv4 address for, and a line needs it (Admin Home only; the connection test says `external_unknown`) |
| `external_unknown` | the external address is a name without an IPv4 address |
| `external_private` | the external address is a private one and a line's provider a public one |
| `external_wrong` | the server reaches a provider from a public address of its own, and the external address is neither that nor another of its addresses; behind a NAT only the connection test can tell |
| `provider_local` | the local networks hold a provider's public address |
| `external_missing` | the server reaches a provider on a public address from a private one, and no external address is set |
| `phones_not_local` | phones registered from private addresses outside the local networks |

No outside service is asked for the public address, and nothing sets it by itself.

### A host name as the external address

The server looks the name up, not Asterisk, and writes the address into the transports
(`pbx/external.go`, #2980). Asterisk would ask at each reload of its SIP configuration, wait for a
name server that is silent (48 s measured) and forget the address it had. So:

- The name is looked up every minute. Another address is written and reloaded, without a restart, and
  the lines that register sign in again. Of several addresses the server keeps the one it has. After
  six changes in an hour it looks every 15 minutes only, so a name that never settles does not reload
  Asterisk all the time.
- Only a public address counts. A private or loopback one, as from a resolver inside or a dynamic DNS
  service whose router is offline, is never written: calls keep the last address. A server that has no
  other names its own address, as without an external address, and Admin Home says `external_private`.
- Without an answer, or when the name is gone, calls keep the last address: over any reload, a restart
  of Asterisk and one of the server, which reads it back from `pjsip_transports.conf`. A new name
  without an answer keeps the address of the setting before it.
- A server whose name never gave an address, such as a new one without DNS, names none. Calls inside work. A
  line that would tell its provider a private address takes emergency calls only: other calls out are
  refused before the provider hears of them, and Admin Home says why. An emergency call goes out with
  the server's own address and may have no sound. Calls that come in ring. Phones outside may have no
  sound. The name is then looked up every 15 seconds.

A line whose provider is a name is resolved by the server, which writes the addresses for Asterisk
(`neopbx_names.conf`): with the Asterisk image of build level 11, Asterisk asks no name server for a
line's name, so a line's calls keep working while DNS is away as the external address does (#2991).

The port check at the start refuses a `NEOPBX_PORT` that is also the SIP, SIP over TLS or ARI port.

## What the server does

At the start, in the background, while the console already serves:

1. It builds the model: `astconf.Config` from the settings, plus the data of every part (see
   below). It renders the files, writes those that differ from the ones on disk and reloads the
   modules that read them (`docs/asterisk-config.md`).
2. It connects to ARI and keeps trying while Asterisk is not there, with a pause that grows from
   0.5 s to 2 s. Until it is connected, Asterisk sends calls between devices to its failsafe,
   which refuses them while the devices register and show as ready, so the server is back within
   2 s of Asterisk. The log says the first failure, then once a minute how long it has lasted.
3. It runs the call engine on the connection, with a directory made from the same model.

After that it follows changes. A part calls `Service.Changed`, and a change of the saved settings
on the event bus counts as one too. The service waits 500 ms for more changes, at most 5 s under a
stream of them, and applies them together. One apply runs at a time.

- **Reloads** go over ARI while the connection is up, else through the control socket. When
  Asterisk does not run at all, the modules are noted as pending and reload at the next connect,
  unless Asterisk started after the files were written and read them then.
- **A refused model** (it fails `astconf.Validate`) writes nothing. The old files stay, and the
  status names the fields. **A failed write** leaves the old files too. **A failed reload** keeps
  the new files and reports the module.
- **Files changed by hand** show in the status as drift: which files differ from the applied
  revision, or are missing. The next apply writes them back and logs that it did. Local additions
  belong in `custom/`.

### Restarts

Some files take effect only when Asterisk starts: `asterisk.conf`, `modules.conf` and the static
files. The server compares their times with Asterisk's start time (ARI `GET /asterisk/info`) after
every connect and every apply. A file newer than Asterisk's start means a restart is needed; the
status names the files. `pjsip_transports.conf` reloads with `res_pjsip`, which brings up a
transport new in the file, but keeps a changed transport as it was and leaves a removed one
listening: such a change owes a restart for that file until Asterisk starts again. The server
also compares the transports Asterisk lists (`pjsip show transports`) with the file: one it runs
with another protocol or address, or one the file no longer has, owes the restart, even when the
record of what is owed is lost.

The server never restarts Asterisk by itself, because a restart drops calls. `POST
/api/pbx/restart` does it on request:

| `when` | Console command | What happens |
|---|---|---|
| `idle` | `core restart when convenient` | Asterisk keeps taking calls and restarts once none is up. |
| `now` | `core restart now` | Asterisk restarts at once and ends every call. A browser session needs a step-up first (403 `step_up_required`); an API token does not (decision P26). |

The command goes over Asterisk's control socket, the way `asterisk -rx` sends it: Asterisk greets
with `host/pid/version`, the server sends `cli quit after <command>` and a NUL. Asterisk restarts in
place, in its own process, so this works the same in a container and under systemd, and neither
needs the other's process manager. Unloading and loading modules over ARI was tried against the
image and cannot do it: `res_pjsip` refuses to unload while it is in use (ARI answers 409), and
`modules.conf` and `asterisk.conf` are read only when the process starts. A restart takes about
ten seconds: Asterisk waits that long for the ARI application's task processor on the way down.

### Open files

Every call needs files and sockets of Asterisk's: a call of two about ten, and about 18 when it is recorded.
systemd lets it have 65,536 (`LimitNOFILE`), a container often only 1,024 at first, which 55 to 100 calls use
up. So the server writes `maxfiles = 65536` into `asterisk.conf`, and Asterisk raises its limit to it when it
starts. When the machine allows the server's own container less than that, it writes that number instead:
Asterisk would stay at 1,024 when it asks for more than it may have. `asterisk -rx "core show settings"` says
what it has. The other containers need nothing: the server, the SIP keeper, the meetings' fence and LiveKit's
programs are written in Go, which raises the limit by itself, and Valkey does so too.

The calls at once also need ports for sound, two for each side of a call: the default range
10082 to 10999 is enough for about 229 calls of two ([install.md](install.md), `NEOPBX_RTP_PORT_END`).

### The control socket

Everything in the server that runs a console command shares one `pbx.Control` (`pbx.NewControl`). Asterisk
keeps three connections waiting and turns the next one away, so the server has at most three that Asterisk
has not greeted yet: two for everybody, and one kept for the commands of emergency calls, which so stand
behind no other. A greeted connection counts no more, as Asterisk runs its command in a thread of its own: a
command that takes long holds up no other. `asterisk -rx` and the container's health check use the
socket too, and a command given up on while Asterisk stands still leaves its closed connection waiting there
until Asterisk goes on. So a connection that is turned away is tried again until the command's time is over.

An error or a timeout says nothing about a line, a phone or a fax: what was known stays, or the server asks
again. A list without its last line ("Objects found", "results found") is an error too, and so is an empty
answer to `core show version`, for an Asterisk that stops closes the connection as after an answer. A
`pjsip send register` that went out and got no answer counts as a sign-in sent.

## When one of them stops

| What stops | What happens |
|---|---|
| Asterisk | The link drops; the status says since when and why. The console keeps working. The server keeps applying changes to the files (reloads are pending) and reconnects when Asterisk is back; the engine then checks its calls against Asterisk. |
| The server | It closes the ARI socket with a close frame and sends Asterisk nothing else. Calls that are up stay up. New calls cannot enter Stasis and take the failsafe dialplan. When a server connects again, the engine clears what the old one left behind. |
| Both | Asterisk refuses to start without `asterisk.conf` (exit status 78 in the image). On a fresh install it starts once the server wrote the files; a restart policy or systemd's `Restart=` brings it back. |

## Status, health and metrics

`GET /api/pbx/status` answers the link's state: `link` (connected, since, reconnects, error),
`asterisk` (version, start, uptime), `config` (folder, revision, applied at, `matches_disk`,
`drift`, `last_error`, `reload_pending`, `login_changes_pending`), `restart` (needed, files, since, scheduled),
`registered_devices` and `active_calls`. The Phone engine settings page and `neopbx pbx status`
show the `config.nat_media_warning` message when calls may still advertise a private audio address.
`POST /api/pbx/apply` applies at once and answers what changed. The OpenAPI file describes every member.

`config.login_changes_pending` counts devices whose login change is still waiting for Asterisk.
It is absent when there are none. A configuration can be on disk while the previous registration
still rings or the replacement cannot register yet. Apply returns `login_change_pending` in that
case. The server retries after one second, doubling the delay up to 30 seconds, and on reconnect.
It resumes unfinished changes after a restart. Check the control socket if the warning stays.
The **Phones** list marks a phone or base as soon as one of its logins is waiting. After five
minutes **Needs attention** on the Admin home also points to the phone engine. If the engine is
off or unreachable, its existing notice takes precedence.

All three routes ask for the permission `server.config`, which the owner and system admins hold.
The console shows the status on **Admin › Settings › Network and certificates**, part Phone engine (`/admin/settings/network#phone-engine`), loaded again when the live events say the link changed (`pbx.link`) and every few seconds while a restart or login change is pending, with
Apply now and the two restarts.
Changes go into the audit log with the actions `pbx.config_applied`, `pbx.config_apply_failed` and
`pbx.restart_requested`.

`GET /api/health` gains `"asterisk"`: `connected`, `disconnected` or `off`. It does not change the
health status: the server serves without Asterisk.

The metrics: `neopbx_asterisk_connected`, `neopbx_asterisk_reconnects_total`,
`neopbx_asterisk_config_applies_total`, `neopbx_asterisk_config_apply_failures_total` and
`neopbx_asterisk_restarts_total`.

## Plugging data in

The model is `pbx.Model`: the `astconf.Config` and the users and devices the call engine knows.
The server's source is a `pbx.SettingsSource`; a part adds itself with `Add` and calls
`Service.Changed` after its data changed:

```go
type extensions struct{ db *store.DB }

func (p extensions) Fill(ctx context.Context, m *pbx.Model) error {
	rows, err := p.load(ctx) // extensions with their devices
	if err != nil {
		return err // the apply fails with source_failed; the old files stay
	}
	for _, u := range rows {
		m.Extensions = append(m.Extensions, engine.Extension{ID: u.ID, Number: u.Number, Name: u.Name})
		for _, d := range u.Devices {
			m.Devices = append(m.Devices, engine.Device{ID: d.ID, ExtensionID: u.ID, Name: d.Name})
			m.Asterisk.Devices = append(m.Asterisk.Devices, astconf.Device{ID: d.ID, Extension: u.Number /* ... */})
		}
	}
	return nil
}

source.Add(extensions{db})
// after a change in a route:
svc.Changed()
```

The certificate is the first part the server adds: `pbx.TLSPart` with the certificate manager
(package `certs`) turns the TLS transport on with the file the manager wrote. A new certificate
changes only its id in `pjsip.conf`, so `res_pjsip.so` reloads and reads the file again.

What the running Asterisk serves is not always what is written. The service reads Asterisk's
transports through the control socket (`pjsip show transports`) before its first apply, after every
connect and after every reload of `res_pjsip.so`, and hands a part's `Fill` whether Asterisk has the
TLS transport (`pbx.ServesTLS(ctx)`). When that changes, it applies again. `Service.OnApplied` runs a
function after each apply that wrote the files and reloaded what they touch, with the model it
applied; a failed apply does not run it. Core calling uses both: devices set to TLS run on TLS only
while the configuration writes the listener and Asterisk has it, and the store takes the transports
of a model (`Model.DeviceOffer`) only once it was applied (docs/media.md).

Parts run in the order they were added and see what the earlier ones filled in, so the trunks part
can set `m.Asterisk.Emergency.TrunkID` after the extensions part added the devices. A part must
answer from the store's current state, quickly, and must not keep the model.

The address list is the part after the music on hold (`security.Part`): it writes the SIP ACL and
turns the manager interface on ([security.md](security.md)).

Presence is the part after core calling's (`presence.Part`): it moves the hints into departments
and gives every device its subscribe scope ([presence.md](presence.md)). Parts that set states in
Asterisk while it runs use `Service.Port()`, and `Service.OnlineDevices()` names the registered
devices; `Options.Observe` sees every event of Asterisk before the engine does, and
`Options.Pickup` gives the engine its pickup codes.

The server gives the service the store's journal, directory and routing data
(`pbx.Options.Journal`, `Directory`, `Routing`, from package `calling`); without them the journal
keeps the newest 1000 calls in memory and the directory follows the model. `pbx.Options.Sink`
takes the live events for the push service. The service polls Asterisk's outbound registrations
every 15 seconds over the control socket, so the engine skips a trunk whose registration is down.
While one is down it asks every 2 seconds for the first minute, so calls go out on it soon after it is
back.

## Tests

```sh
cd neopbx-server
go test ./pbx/                                        # the service against the fake Asterisk
go test -tags asterisk -run TestRealAsterisk ./pbx/   # against neopbx-asterisk:dev in Docker
```

CI runs the tag test in the job "calls through Asterisk" (`.github/test-stack/run.sh`).

The tag test starts the image on an empty folder (it refuses to start), starts the service, starts
Asterisk on the files, and checks that the link connects, a settings change is applied by a reload,
a transport change is brought in by a restart over the control socket, and that after the
service's stop Asterisk still runs and sends 110 from a device out through the failsafe.
