# Asterisk's configuration

NeoPBX writes all of Asterisk's configuration itself, from its own settings. The package that does
it is `neopbx-server/asterisk/astconf`. Nobody edits the files by hand: the next write replaces
them. For the rare case that needs something NeoPBX does not write, the files include a `custom/`
folder at fixed places.

## How a change reaches Asterisk

1. The store fills an `astconf.Config`: system settings, devices, trunks, emergency numbers, the
   inbound fallback, hints, music on hold classes and the module list.
2. `astconf.Render` checks every field (`astconf.Validate`) and writes the files in memory. The
   output depends only on the settings: no timestamps, and every list comes out sorted, so the same
   settings always give the same bytes.
3. `astconf.Apply` compares each file with the one on disk. Changed files are written next to their
   targets (`.<name>.neopbx-tmp`, mode 0640), flushed to disk, and renamed into place. If a write
   fails, nothing has been renamed and the old set stays. If a rename fails, the files already
   replaced get their old content back.
4. Then Apply reloads each module whose files changed, once, in a fixed order, through the
   `Reloader` the port to Asterisk provides. Files that Asterisk reads only at start set
   `RestartNeeded` instead; the server restarts Asterisk when it suits.

### What Apply still owes

Before the first file is renamed into place, Apply writes what it owes Asterisk into
`.neopbx-pending` next to the files: the modules to reload and the files that need a restart
(`astconf.PendingFile`, JSON, mode 0640, names only). Each part has its own time: `written_at` for
the reloads and `restart_written_at` for the restart. While the files are being renamed both times
say 9999-12-31, so an Asterisk that starts in that moment, and may have read some old files, ends
nothing; once every file is in place Apply writes the real time. An Apply that writes only files
that reload leaves the restart's time alone. It takes each module off the list only once its
reload succeeded, and removes the file when nothing is owed.

- A reload that failed, or never ran because the context ended or the folder could not be synced,
  stays owed. The next Apply reloads it even when no file changed, also after the server restarted.
  `Result.Pending` names the modules still owed after an Apply.
- A restart stays owed until the server says Asterisk started after the files were written:
  `astconf.AsteriskStarted(dir, startedAt)` clears the restart when the start is after
  `restart_written_at`, and the reloads when it is after `written_at`. Until that, every Apply
  reports `RestartNeeded` with the files.
- Apply without a `Reloader` means Asterisk does not run. It owes nothing then, because Asterisk
  reads every file when it starts, and it removes the list.
- A list that does not read counts as owing every reload and a restart.

`astconf.ReadPending` reads the list; `astconf.Plan` includes what is owed in `Reloaded` and
`RestartNeeded`. The server's status (`GET /api/pbx/status`, `restart.files`) names the files from
the list too, so a restart owed for an option Asterisk reads only at start shows there, such as
`endpoint_identifier_order` in `pjsip.conf`, a file that otherwise reloads.

When the `Reloader` can also list the PJSIP endpoints Asterisk runs (`astconf.EndpointLister`),
Apply checks after reloading `res_pjsip.so` that the `dev-` and `trk-` endpoints are exactly the
ones in the files. Asterisk keeps its old objects and still reports success when it refuses
`pjsip.conf`, for example for an object defined twice; Apply then returns an error and the reload
stays owed. The server's control socket is such a lister (`pjsip list endpoints`, one line per
endpoint); the server then reports the apply as a failed reload and tries again, every 2 seconds at
first and up to a minute apart. ARI's `GET /endpoints/PJSIP` is no use for it: it still lists an
endpoint a reload removed.

`astconf.Plan` (or `Apply` with `DryRun`) reports what would change and what would reload, without
writing anything. The result names files, never their content, because the files hold passwords.

## The files

All files are written with mode 0640. Asterisk reads them through its group; give the configuration
folder the group Asterisk runs with and the setgid bit, so new files get that group.

| File | What it holds | Who reads it | A change takes |
|---|---|---|---|
| `asterisk.conf` | folders, the user Asterisk runs as, how many files it may have open, no shell from the remote console | Asterisk at start | restart |
| `modules.conf` | autoload off and the exact module list; the modules the files need are `require` | Asterisk at start | restart |
| `logger.conf` | log format; the console channel (Asterisk's output), and with `System.LogFiles` also `messages.log` and `security.log` (see below) | `logger` | reload |
| `pjsip.conf` | global PJSIP settings and the includes below | `res_pjsip.so` | reload |
| `pjsip_transports.conf` | the UDP, TCP, TLS and WebSocket transports, NAT settings, TLS files; with `System.IPv6Address` an IPv6 transport per SIP listener (`transport-udp6`, `-tcp6`, `-tls6`) without the NAT settings | `res_pjsip.so` | reload for a transport new in the file and for the NAT settings; restart for any other change of a transport or a removed one |
| `pjsip_acl.conf` | the address list of every SIP request: the blocked networks, then the allowed ones and the trunks' addresses ([security.md](security.md)) | `res_pjsip.so` | reload |
| `pjsip_devices.conf` | one endpoint, aor and auth per device (`dev-<id>`); with IPv6 the endpoints of phones name no transport, so pjproject picks the one of the contact's address family, and send audio on `::` (`rtp_ipv6`) | `res_pjsip.so` | reload |
| `pjsip_trunks.conf` | endpoint, aor, auth, registration and identify per trunk (`trk-<id>`); a trunk that reaches its outbound proxy, or else host, over IPv6 (an IPv6 address, or a name by `Trunk.IPVersion` and `WithTrunkFamilies`) uses the IPv6 transport (`transport-udp6` and so on) and `rtp_ipv6`, and needs `System.IPv6Address` or a listener bound to an IPv6 address | `res_pjsip.so` | reload |
| `rtp.conf` | RTP port range, ICE, STUN | `res_rtp_asterisk.so` | reload |
| `http.conf` | Asterisk's HTTP server for ARI and the WebSocket transport, on 127.0.0.1:8088 (see below) | `http` | reload |
| `ari.conf` | the ARI user `neopbx` and its password | `res_ari.so` | reload |
| `extensions.conf` | the dialplan: entry into Stasis, hints, failsafe | `pbx_config.so` | reload |
| `musiconhold.conf` | music on hold classes | `res_musiconhold.so` | reload |
| `cdr.conf`, `cel.conf` | Asterisk's own call records, turned off | `cdr`, `cel` | reload |
| `indications.conf` | call progress tones (dial tone, busy, ringing) of the server's tone zone | `indications` | reload |
| `manager.conf` | the manager interface (AMI): off, or with `System.AMI` on the HTTP server's address with one user, `neopbx-security`, that reads the security events and sends no command ([security.md](security.md)) | `manager` | reload |
| `acl.conf`, `ccss.conf`, `chan_websocket.conf`, `features.conf`, `pjproject.conf`, `pjsip_notify.conf`, `res_fax.conf`, `res_stun_monitor.conf`, `stasis.conf`, `udptl.conf`, `websocket_client.conf` | Asterisk's defaults (T.38 on UDP 4000 to 4999), except that `pjproject.conf` logs pjproject's errors as warnings, because any packet from the internet can make its SIP parser fail | their modules | restart |

The last row does not depend on the settings. They exist because every module the
NeoPBX build loads looks for its file, and Asterisk logs a warning or an error, or refuses to load
the module, when the file is missing. They change only with a new NeoPBX version.

A music on hold class plays the files in its folder. Asterisk skips a class whose folder is empty,
and warns when no class is left, so every folder needs at least one sound file.

Asterisk's HTTP server has no TLS and carries ARI, which controls every call. Validate takes only a
loopback address for it. Tests and setups where the server reaches Asterisk over a private network
of their own set `HTTPServer.AllowPrivateAddress`, which also takes a private address (10/8,
172.16/12, 192.168/16, fc00::/7), never the unspecified or a public one. The Asterisk image does not
expose the port.

Passwords appear only where Asterisk needs them: device and trunk passwords in
`pjsip_devices.conf` and `pjsip_trunks.conf`, the ARI password in `ari.conf`.

Asterisk writes local time into its logs. It runs with `TZ=UTC`, so the timestamps in its log
are RFC 3339 UTC with milliseconds, like every other timestamp in NeoPBX.

### Logs

Asterisk logs notices, warnings and errors to its output (the `console` channel), and the installs
keep that output within a limit: the Docker install through Docker's log driver (five files of
10 MB), the native install through the journal with a rate limit on the Asterisk unit
([install.md](install.md)). `messages.log` (notices, warnings and errors) and `security.log` (the
security events) are written only when `System.LogFiles` is on, which is
`NEOPBX_ASTERISK_LOG_FILES` ([pbx-link.md](pbx-link.md)); a change reloads `logger`. NeoPBX itself
reads no log file: the attack protection gets the security events over AMI
([security.md](security.md)).

The files are off by default because nothing limits them in the Docker image, and on a server with
public SIP the scanners make them grow fast: each request the address list refuses writes two
lines, a warning of `res_pjsip_acl.c` and a notice of `acl.c`, and on the colo test instance that
was about 1.7 GB an hour (#576). Asterisk's logger chooses lines by level only, not by module, so
these two lines cannot be kept out of a channel without losing every other warning and notice. To
keep them from reaching Asterisk at all, the host's firewall has to drop the packets
([security.md](security.md#where-it-is-enforced)).

`pjproject.conf` maps pjproject's own levels: its errors (level 1) and warnings (level 2) go to
Asterisk's warning level, only a fatal error (level 0) is an Asterisk error. A packet from the
internet that pjproject's SIP parser cannot read logs a warning, never an `ERROR` (#153).

### Names

The names the call engine relies on (decision P8):

| What | Name |
|---|---|
| A device's endpoint, aor and auth | `dev-<device id>`; this is also the SIP user name the device registers with |
| A trunk's endpoint, aor, auth, registration and identify | `trk-<trunk id>` (more identify sections: `trk-<trunk id>-match2` and so on) |
| Transports | `transport-udp`, `transport-tcp`, `transport-tls`, `transport-ws` |
| Context of device endpoints | `neopbx-devices`, which runs `Stasis(neopbx,device)` |
| Context of trunk endpoints | `neopbx-trunks`, which runs `Stasis(neopbx,trunk)` |
| Context phones subscribe to for BLF | `neopbx-blf-<scope id>` (a device's subscribe scope), else `neopbx-hints` |
| Context of a department's hints | `neopbx-hints-d<department id>` |
| Device state the server sets for an extension | `Stasis:ext-<extension>` |
| Context of SIP MESSAGE from every endpoint | `neopbx-messages`, which has no extensions |
| ARI application and ARI user | `neopbx` |
| Mailboxes for the message lamp | `<extension>@neopbx` |
| Presence the engine sets | `CustomPresence:<extension>` |

### Devices and trunks

- Every device is its own endpoint with its own password. Devices are found by the user name in the
  From header (`identify_by = username`). Media always runs through Asterisk (`direct_media = no`),
  so the engine can record, listen in and move calls.
- WebRTC devices use the WebSocket transport with `webrtc = yes` (ICE, DTLS-SRTP, AVPF, RTCP
  multiplexing). The server proxies the browser's secure WebSocket to Asterisk's plain one on the
  loopback address ([web-caller.md](web-caller.md)). Their endpoint names no `transport`: the
  connection is the WebSocket the device registered over, which Asterisk finds from the contact.
  Forcing `transport-ws` makes every request Asterisk starts towards the browser fail. They set
  `from_domain = neopbx.invalid`, because Asterisk's host name, which it would put there instead,
  is not a valid SIP host when it starts with a digit, and the browser drops such requests. Other devices can use SDES-SRTP, but only over TLS, because the keys travel in
  the SDP.
- With an external address, or a public address of the server's own (`WithPublicAddress`), a trunk
  without a From domain gets it as `from_domain`, as devices do:
  Asterisk would put the machine's private address into From and P-Asserted-Identity. Not a bridge, a
  trunk over IPv6 and one whose provider is in the local networks, by address or by name (`WithLocalTrunks`).
- A device holds one registration by default; a newer one replaces it.
- Trunks get `allow_transfer = no`: a line hands no call on and moves none to a new connection
  ([transfers.md](transfers.md#how-a-phones-refer-reaches-the-engine)).
- Devices get `send_pai = yes`: after a transfer the engine sets the connected line of the phone's
  channel, and Asterisk sends it to the phone (re-INVITE or UPDATE with P-Asserted-Identity) only
  with it (transfers.md).
- Every SIP listener binds to `Listener.Address`, `0.0.0.0` by default. `System.MediaAddress`
  (`NEOPBX_SIP_BIND`, which sets the listeners too) binds the audio of every device and trunk to one
  address (`media_address` with `bind_rtp_to_media_address`) and leaves out the IPv6 transports, so
  an instance listens on one address only (#278).
- The TLS transport speaks TLS 1.2 and 1.3 (`method = sslv23`), as server for phones and as client
  towards providers. `sslv23` takes every version OpenSSL allows, and the OpenSSL configuration of
  the Asterisk build sets TLS 1.2 as the lowest (see asterisk-build.md). Without a method pjproject
  would speak TLS 1.0 only. For TLS 1.2 it takes only ECDHE suites with AEAD (AES-GCM and
  ChaCha20-Poly1305, for RSA and ECDSA keys; `cipher`, `astconf.DefaultTLSCiphers`), the suites of
  the HTTPS listener, so a client that knows only CBC suites is refused (#300). TLS 1.3 has only
  AEAD suites. `NEOPBX_SIP_TLS_CIPHERS` (`System.TLSCiphers`) names others for a desk phone whose
  firmware knows none of them.
- The certificate and key of the TLS transport are one file the server writes,
  `keys/neopbx-tls.pem` (`System.TLSCertFile` and `TLSKeyFile`, the same path). `System.TLSCertID`,
  the certificate's SHA-256, goes into `pjsip.conf` as a comment: a new certificate changes that
  file, its reload reloads `res_pjsip.so`, and Asterisk reads the certificate and key again when
  their file's time changed and its name did not. Everything else of a transport takes a restart.
- Asterisk checks the certificate of every server it connects to over TLS (`verify_server = yes`):
  it must chain to a trusted authority and name the host the trunk connects to. The trusted list is
  `System.TLSCAFile`, else the system's `/etc/ssl/certs/ca-certificates.crt`. This covers every
  connection Asterisk opens on the TLS transport, also one to a device; a TLS phone keeps its own
  connection open with its registration, so Asterisk reaches it without opening a new one.
- Trunks are found only by address (`identify_by = ip`, with identify sections for the host, the
  outbound proxy, those of the second server and any extra addresses) or, for registration trunks, by the line parameter in the contact. A From
  header that names a trunk is not enough, so nobody can call in as a trunk. Registration trunks
  keep retrying for good, also after the provider refused the login. Every host name has an identify
  section of its own (`trk-<id>`, `trk-<id>-match2` and so on), because Asterisk drops a whole section
  when one name in it has no DNS records. Before every apply the server looks the names up: the
  registrar of a trunk behind an outbound proxy is left out while it has no address and no SRV record
  (a SIP domain such as `sip-trunk.telekom.de`), and a proxy that is this server itself is never a
  source of calls (#2656).
- A trunk can also have an outbound proxy (on the endpoint, the AoR and the registration, as a
  loose-routing URI), a registration identity of its own (`ClientDomain`, `ClientPort`,
  `ServerUser`), a digest realm, T.38 over UDPTL, a DTMF mode, optional SRTP, session timers, a
  qualify interval (or none) and CRLF keep-alives. Asterisk has one keep-alive interval for every
  TCP and TLS connection, so `pjsip.conf` gets the shortest one a trunk asks for. [provider-templates.md](provider-templates.md)
  says which template setting goes where.
- Every request from a trunk's address is that trunk's, without a password, so a trunk's host and
  match entries must name one provider. Validate refuses loopback, unspecified, link-local,
  multicast and reserved addresses, IPv4-mapped IPv6 addresses, networks wider than /16 (IPv4) or
  /32 (IPv6), `localhost`, and any network that holds the address of Asterisk's HTTP server: the
  server proxies the web callers' WebSocket from there. Host names are resolved when a trunk is
  saved and again before every apply. At the save, a name with one of those addresses is refused
  (`trunk_host_is_local`). A host in a short form of an IPv4 address, such as `10.1` for 10.0.0.1, is
  refused too (`trunk_host_short`, `bridge_host_short`); a line that had one before keeps it. At an apply, the trunk is left out (no endpoint, registration, DIDs,
  emergency hop or inbound fallback number) and everything else applies; the line shows as down
  with the reason `host_is_local` ([lines.md](lines.md)) and comes back at the first apply that
  finds the name right again. A name without an answer within three seconds passes: the line is
  written and works once the name has an address. The server looks such a name up again every 15
  seconds, beside the applies, and applies again once an answer comes, so a line whose name leads to
  this server is taken out then (#2810). A line that is out for a name stays out while that name gets
  no answer.
- The server resolves a line's host names itself and writes the addresses (of the host and of the
  servers of its SRV records) into `neopbx_names.conf`; NeoPBX's Asterisk module
  `res_neopbx_names` answers Asterisk's lookups for those names from that file and asks no name
  server, so a line's requests go only to addresses the server looked up and checked, and no reload
  or restart of Asterisk waits for a name server (#2991, needs the Asterisk image of build level 11).
  Every address is checked when it is written, whichever of the name's records a line goes by
  (#3011). Only addresses of the IP version the line runs over are written, so Asterisk does not try
  one its transport cannot send to (#3008); a name that lines of both versions share has both.
  Lookups for any other name wait in a queue with a bound of 400; one that finds it full has the
  answer that the name server failed.
  The host name stays in the Request-URI, the From and To domain and in the TLS server name and
  certificate check. The server keeps a name's last addresses while its answer is gone, follows a
  change within about a minute, and on a cold start without DNS writes a line's first addresses as
  soon as they resolve. A server the provider took out of its records gets no more requests from
  then on. A line that Asterisk holds for unreachable when its addresses change is asked again at
  once instead of at its next check, up to a minute later (#3024): once on Asterisk's build level 15,
  which goes on by itself, up to six times within 17 seconds on an older one. The file has at most 20,000
  lines. When the names lead to more, those with the most addresses get fewer, the first servers of
  their records before the others, and the log and Admin Home (`line_addresses_cut`) name the lines;
  their calls still come in from all addresses (#3031). Asterisk follows its own SRV order and fails over to the next server as
  before. Asterisk no longer asks for a line's NAPTR records, so a line's IP version never differs
  from where its calls go (#2998). An older Asterisk image ignores the file and resolves the names
  itself as before.
- Asterisk checks every registered phone and every line within 10 seconds of its start, spread at
  random (`max_initial_qualify_time` in `pjsip.conf`), not within the 60 seconds of
  `qualify_frequency`: a phone counts as offline until it answered (#3064). After every connection
  the server also has the phones checked that Asterisk has not checked yet, 100 a second (package
  `pbx`, `reach.go`), and shows them as registered until then. The inbound fallback dials a phone
  Asterisk has not checked, so it needs neither.
- A device on TCP or TLS gets a registration of 90 seconds at most (`maximum_expiration` of its AOR),
  whatever it asks for or its provisioning sets. Asterisk forgets such a device when it restarts,
  because its connection is gone, and the phone is back with its next registration at the latest
  (#3077). Devices on UDP keep the time they ask for: Asterisk remembers them.
  Admin Home counts the phones that were registered before a restart and are not back
  (`phones_not_back`, #3149), names them after five minutes and gives up after a day. Apps and browsers
  don't count. The server keeps who was registered over its own restart too, in `.neopbx-phones` next
  to Asterisk's files (`pbx/away.go`).
- The From user is looked at before the address (`endpoint_identifier_order = username,ip` in
  `pjsip.conf`). A request that names a device gets that device's challenge, also when it comes
  from a trunk's address. Asterisk sorts its identifiers when their modules load, so this order
  takes effect at start: Apply reloads `res_pjsip.so` for any change of `pjsip.conf`, and owes a
  restart for `pjsip.conf` too when this option changed (or the file is new).

### A line that sends the caller's place

A line with **Send the place with emergency calls** gets one more endpoint, `trk-<id>-loc`, and
`trk-<id>-2-loc` for its second server. It has the line's own settings, address of record and
credentials, and `geoloc_outgoing_call_profile = <prefer_incoming>`: the place comes with each call,
as channel variables the engine sets. Nothing comes in on it. The line's own endpoints never have the
option, because Asterisk leaves out an endpoint that has it while `res_geolocation` is not loaded.

`modules.conf` loads `res_geolocation` and `res_pjsip_geolocation` only while a line sends the place,
and never with `require`. Turning the setting on needs no restart: the server loads both before it
reloads `res_pjsip.so`. Once loaded they stay until Asterisk starts again.

No file ever has `geoloc_incoming_call_profile`. Without it Asterisk does not read a location that
comes in with a call, so no XML from outside reaches its parser
(`TestOnlyEndpointsForLocationsNeedTheModule`).

## The dialplan

The dialplan is small. The call engine decides what happens to every call; the dialplan only hands
calls to it.

- `neopbx-devices` and `neopbx-trunks` match every dialled string that starts with a digit, `*`, `#`,
  `+` or `(` (and `s` for trunks) and run `Stasis(neopbx,device)` or `Stasis(neopbx,trunk)`. The
  device entry (`_[()*+#.-9]!`) takes the brackets, `*`, `+`, `#` and the range from `.` to `9`,
  which holds `.`, `/` and the digits without writing a `/` (it starts the caller ID part of an
  extension name). Asterisk skips a `-` in the dialled string while it matches, so a string that
  starts with one is matched by the rest. It also takes a string that starts with a space, a
  no-break space or one of the dashes and spaces text carries (a pasted " 112"). A string that
  starts with `,` gets 404: it is no number to the engine either. One that starts with a tab, a
  line break or another control character gets 404 too: the configuration writer refuses control
  characters in the dialplan. No pattern matches Asterisk's special extensions such as `h`.
- Before `Stasis` they check that the dialled string is valid UTF-8 and the SIP Call-ID is ASCII,
  which is all SIP allows in it (#1933, a fault in Asterisk, details with the lead). In an ordinary
  call both are ASCII: a `FILTER` of the bytes above 0x7F finds none, and the call reaches `Stasis`
  after two steps (the dialled string with the channel type, then the Call-ID) without setting
  anything, so nothing is logged. A Call-ID with a byte above 0x7F is refused. A dialled string
  with one is read by a quick `REGEX("^.*$")` in the same first step, which refuses it at once where
  Asterisk reads UTF-8, and otherwise by the letter check in the shared `neopbx-utf8-check` context
  (each byte becomes the letter of its class with `REPLACE` and `\\xNN` escapes, and `REGEX` reads
  the letters), which holds in every locale. The check reads the dialled string as Asterisk keeps
  it, at most 79 bytes. A refused call is refused in the fewest steps the dialplan allows: every step
  of such a channel makes Asterisk log errors. The device side goes through its failsafe (an
  emergency number in it is still one, and the rest is refused), the trunk side hangs up (an
  inbound call needs no emergency reading). The server writes one line per refused call, naming
  the channel only. The Call-ID is read on PJSIP channels only; a Local channel of a transfer has
  none. Caller name and number, connected line and redirecting number are not checked.
- The trunk entry then cuts the caller number at its first byte that is not ASCII, in the shared
  `neopbx-caller-number` context, one byte a step up to 79 (#1944). Asterisk hands the engine no
  caller number at all when it holds such a byte, so a blocked number with one added would reach
  the engine as an anonymous caller; cut, it is the number, and the engine checks it against the
  block list. The phones, the call log and webhooks show that number in front of the byte, where
  they showed no number before. An ASCII caller number takes one step (the same `FILTER` test), so an ordinary
  inbound call reaches `Stasis` after three steps and still sets nothing.
- A provider sends calls to the contact a registration trunk registered, so they arrive with its
  contact user as the extension. `neopbx-trunks` has an entry for each contact user the pattern
  does not match, such as sipgate's `inbound-calls`. Asterisk ignores dashes when it compares
  extension names, so users that differ only in dashes share one entry.
- `neopbx-messages` is the `message_context` of every device and trunk endpoint. It has no
  extensions, so Asterisk answers every SIP MESSAGE with 404. Without it a MESSAGE would run the
  call dialplan of the endpoint's `context` on a message channel, and with the server down the
  failsafe would dial an emergency number or the inbound fallback for it. Chat over SIP MESSAGE
  will route here once it is built.
- `neopbx-hints` holds the hints that name no department. With departments
  (`Hint.Department`), each department's hints are in `neopbx-hints-d<id>`, and each subscribe
  scope (`Config.SubscribeScopes`) is a context `neopbx-blf-<id>` that includes the hint contexts
  of its departments. A device subscribes in its scope's context (`Device.SubscribeScope`), so a
  phone cannot subscribe to an extension outside it. A hint holds the state of the extension's
  devices, `Stasis:ext-<extension>` when the server adds its own state (`Hint.CustomState`; such a
  hint may have no device), and `CustomPresence:<extension>` for presence. Device endpoints send
  `early` for an extension that rings during a call (`notify_early_inuse_ringing`).
  [presence.md](presence.md) describes the rules.
- When the engine hands a call back without sending it somewhere, the call ends.

### Failsafe

When the server is down, no application is connected to ARI. `Stasis` then fails at once and sets
`STASISSTATUS` to `FAILED`, and the call goes to the failsafe contexts. Every `Dial` they write has
the option `i`: Asterisk never follows a forward (302) the far end asks for, so a call goes only
where the dialplan sends it.

- From a device (`neopbx-failsafe-devices`): an emergency number goes to
  `neopbx-failsafe-emergency`, which tries the trunks of an emergency route in turn and moves on
  to the next after any failure, busy and refused included, and after the emergency ring time per
  line (`Emergency.RingSeconds`, 30 s by default) on a trunk that rings without an answer (#2264).
  The subroutine `neopbx-failsafe-emergency-next` picks the next trunk: a trunk whose `Dial` ended
  `NOANSWER` with a ring time is remembered in `NPBX_LEFT`, a failed one is not; once the route is
  through it goes back to the trunks in `NPBX_LEFT`, in their order. The last of them rings for ten
  minutes, as the last trunk of the route does (`LastEmergencyRingSeconds`), and the call ends when
  nobody answers there (#3476): a phone may wait an hour by itself. Ten and not two, since the call may
  stand in the emergency centre's queue, whose announcement before the answer Dial takes for ringing;
  who calls again is that queue's last. Each trunk of the route has the caller
  ID that goes out on it, in that trunk's format, made visible. A device with a route of its own
  (`Device.EmergencyRoute`: its department's emergency trunk first, in multi-company mode its
  company's own trunks before other companies', or its own emergency caller ID) names it on its
  endpoint in the channel variables `NPBX_EMERGENCY_TRUNK_1`, `NPBX_EMERGENCY_CALLERID_1`,
  `NPBX_EMERGENCY_TRUNK_2` and so on; the others take the server's
  route (`Emergency.Route`), which the dialplan sets. A route names at most 256 trunks, more than
  any server has lines, so the failsafe tries every line the engine would. When no trunk answers
  the call hears `emergency.no_route` and is refused with cause 34. The other forms of an emergency number, those of
  the countries' number plans (`0112`, `+49112`, `0049112` and the rest of calling.md's list) and
  any in `Emergency.Aliases`, go out as the number itself. A comma, colon or `X` in the dialled
  string becomes an `x` before it is handed to the failsafe, since Goto would split at a comma or
  colon. The failsafe then reads the number as the engine does (`numbering.EmergencyKey`): it ends
  at the first `x` (SHIFT), the separators the engine drops (`numbering.EmergencySeparators`:
  spaces, hyphens, dots, slashes, brackets) are taken out, then a `#` after the last digit, and
  the result is tried once more. A number with any other character is not, so the failsafe takes
  exactly the strings the engine takes. The reading runs under the device entry's pattern, so a
  string that starts with `(`, `)`, `.` or `/` is read there as it is, and one that starts with
  `-` too once Asterisk has skipped the dash while it matched. One that starts with a
  space or a typographic separator sets the string the reading reads and goes on at the reading's
  next step, so the failsafe reads all of it, as the engine does. URI parameters never reach it:
  `ignore_uri_user_options = yes` in `pjsip.conf` ends the dialled number at a semicolon. These
  string functions make `func_strings` a required module. Every other number hears
  `emergency.failsafe` ("The phone system is in emergency mode. Only emergency calls are possible
  at the moment.") and is refused with cause 34 (no circuit available).
  The failsafe plays both prompts as early media (`Progress`, then `Playback(...,noanswer)`), so
  the call is never answered. The files are the server's language's (`NEOPBX_DEFAULT_LANGUAGE`):
  an admin's recording first, then the installed sound pack, then English, resolved as calls
  hear them (`prompts.FailsafePart`, `Emergency.Sounds`) and written with every apply; a new pack
  or recording applies the configuration again. A prompt that does not resolve leaves its list
  empty, and the failsafe refuses at once, as it did before. So does a prompt the failsafe
  cannot take: a path with a character other than `A-Z a-z 0-9 . _ / -` (a media folder with a
  `+` or `@`), more than 20 files, or more than a minute of sound (a pack's length from its
  manifest, a recording's from its `.ulaw` file); the server logs which prompt it left out and
  why, and the rest of the configuration applies. `Validate` keeps the path check as the last
  guard. With sounds, `app_playback` is a required module.
  Without an emergency route (no line offered, or every line left out at apply time) an
  emergency number, and every form of it (the plans' forms, the aliases, after an outside line),
  has its own extension: it hears `emergency.no_route` when that prompt is there and is refused at
  once. Every other number is refused without `emergency.failsafe`, which would say that
  emergency calls are possible. A device that may
  only make emergency calls runs in this context while the server runs too; its endpoint sets
  `NPBX_EMERGENCY_ONLY`, and a number it may not call is refused without `emergency.failsafe`.
  Before a refusal the call waits for the server, which may only be on its way back (an update,
  the seconds after Asterisk came back, #2357). When `Stasis` fails, the entry keeps the dialled
  string in `NPBX_SERVER_EXTEN` before it hands the call to the failsafe. A refusal's first step
  sends such a call to `neopbx-server-wait`, which indicates ringing (`Ringing`, nothing is played,
  the call is not answered), waits a second, takes `NPBX_SERVER_EXTEN` off and goes back to the
  entry's `Stasis` with the dialled string. Stasis either takes the call, which then goes on as
  any call and ends with the engine, or fails at once, marks the call again, and the call comes
  back through the failsafe, which counts the tries in `NPBX_SERVER_TRIES`. After five tries,
  about five seconds, the call is refused as above. Emergency numbers never wait: they go out, or
  without a route are refused on their own extension, before any refusal. Nor do calls without
  the mark: one that never entered the engine (an emergency-only device, a dialled string the
  entry refused) and one the engine took on a try and sent to the failsafe itself. Nor does a
  dialled string with a character other than digits, `*`, `#`, `+`, `-` and `.`, which Goto
  would not take as it is. `neopbx-server-wait` is no failsafe
  context, so a call waiting there holds no reload as an emergency call in the failsafe does.
- From a device while the engine is connected but has no directory to route with (the store
  could not be read since the start): the engine sends the call to `neopbx-failsafe-devices`
  itself, so emergency calls go out the same way.
- From a trunk (`neopbx-failsafe-inbound`): the call rings the fallback destination, the listed
  devices together and an outside number through a trunk, for the set time. Without a fallback the
  call is refused with cause 34 at once: a call from outside never waits for the server, since
  a ringing call holds one of the line's channels. The configuration can name an outside number for
  the fallback; nothing in the console, the API or the command line sets one yet. Such a number may
  forward back here (a mobile that forwards to the office), so a call to it goes through a guard first
  (`neopbx-failsafe-loop`, #111):
  - A call that carries this server's mark, the header `X-NeoPBX-Failsafe` it puts on the calls it
    places, is its own call coming back and is refused as busy (cause 17). The mark only ever refuses.
    It is 20 random digits, made once per server and kept in `server_config` under
    `calling.failsafe_mark`; the configuration writes it into `extensions.conf`, where Asterisk has it
    while the server is down. It says nothing about the server.
  - Another server's mark, or a header with anything else in it, says nothing here (#2778): the call is
    treated as one without a mark, so it rings the fallback like any caller. Two servers that are both
    down and forward to each other are held apart by the next two rules.
  - A call from a number the failsafe is ringing the outside number for right now may be its own call
    from a provider that drops the mark, or a second person who calls from the same number. It does not
    go out again: it rings the fallback's devices only, or is busy when the fallback has none. The called
    number does not count, since the outside number forwards to whichever number of yours it was given.
    A caller with a number is never held back by somebody else's calls.
  - Callers without a number cannot be told apart. One is never held back for another, but at most five
    of them ring the outside number at once; one more rings the devices only, or is busy without any.

  The calls up are entries in Asterisk's database (family `neopbx-failsafe`), removed when the call
  ends and void after the ring time and 15 seconds, so a caller who tries again and a person who calls
  back go out as ever, and a crash leaves nothing that holds anybody. No emergency number and no call
  from a device goes through the guard. A control room that calls back while the server is down is held
  only while an earlier call from its own number still rings the same fallback.

  Before it rings, the failsafe checks the server's blocks of inbound
  callers (`InboundFallback.Blocks`, the blocks without a department whose direction is inbound or
  both). A blocked caller gets one NOTICE line in the log, without the number, and is refused with
  cause 21, as the engine refuses one. The failsafe reads the caller number Asterisk took for the
  call: the number at the start of it, up to the first byte that is neither a digit, a separator nor
  a plus with only separators before it, without its separators. A caller without a digit is
  anonymous. One with digits is read into E.164 with the server's number plan: with a plus, with the
  international or the national prefix, as dialled where the plan has no national prefix, as a whole
  national number where the prefix may be left out (ten digits in the United States, #2673), and
  without the plus on a trunk whose provider leaves it out (`TrunksWithoutPlus`). A caller with
  digits the failsafe cannot read so is never anonymous: it rings. Each block is a `REGEX` on the
  E.164 number in the forms that can match one (`numbering.Plan.E164Patterns`), in steps of the
  context `neopbx-failsafe-blocks`, each small enough for Asterisk's 4,095 bytes of function
  arguments with the longest number the failsafe can read.

  Where the failsafe and the engine differ:

  - A department's blocks are not applied: the failsafe does not know the DID's department, and
    must never refuse a caller for a department that did not block them.
  - The failsafe checks no length. A number the engine cannot read (too long or too short for
    the plan) is refused when a block's prefix, end or part matches it.
  - A number with digits the failsafe cannot read into E.164 (a short number or a help line
    without a prefix, a local number) rings, also with an `anonymous` block, where the engine
    reads it or calls it anonymous.
  - A caller who hides a number the line passes on is hidden on the phones (the trunk entry does
    that for every call, see [calling.md](calling.md)) and checked against the blocks by that number. An
    `anonymous` block does not refuse them: the failsafe does not know of an emergency call in the
    last hour, and the caller may be the emergency service.

  A dialplan reload while a call is in the failsafe does not move the call: the inbound failsafe
  has the same steps whatever the blocks, the plan and the trunks are, so a call in Dial goes on
  to its hang-up. The block steps are extensions of `neopbx-failsafe-blocks`, and a reload in the
  middle of them starts the check again: the check notes the version of the steps it started
  with.

Every call that takes the failsafe makes Asterisk 24 log two warnings, and they are expected while
the server is down:

```
WARNING ari/ari_websockets.c: PJSIP/trk-reg-00000000: Failed to find outbound websocket per-call config for app 'neopbx'
WARNING app_stasis.c: PJSIP/trk-reg-00000000: Stasis app 'neopbx' doesn't exist
```

When no client is connected, `Stasis()` looks for an outbound per-call WebSocket for the application
in `ari.conf` (`ast_ari_create_per_call_websocket` in `res/ari/ari_websockets.c`) and logs both
lines when there is none. No setting turns that lookup or its warnings off, and the dialplan has no
function that tells whether the application is connected before it calls `Stasis()`.

What Validate refuses so the failsafe keeps working:

- More than 100 fallback devices, or more than 100 devices in one hint. The fallback and each hint
  are one dialplan line, and Asterisk skips a line longer than 8190 bytes with only a warning. The
  writer also refuses any line longer than 8000 bytes.
- A fallback number that is one of the trunks' own numbers, written as `+49...`, `0049...`,
  `49...` or nationally with a leading 0: the provider would send the call straight back, and the
  failsafe would dial out again until the channels run out. A number that forwards back to the
  server, such as a mobile phone with call forwarding, loops the same way, and Validate cannot see
  that.
- An emergency trunk an admin chose (`EmergencyHop.Chosen`: the server's or a department's) that
  sets `from_user` without `send_pai` or P-Preferred-Identity. With `from_user`, the From header carries the account's
  user instead of the caller ID, so the emergency caller ID reaches the provider only in
  P-Asserted-Identity. A trunk the route adds by itself is never refused: `calling.Part` puts such
  trunks after those that carry the caller ID, and they are tried last (decision P42). A trunk whose
  provider reads the caller ID from P-Preferred-Identity carries it: the engine adds that header,
  and the failsafe's emergency calls add it too, through the pre-dial handler
  `neopbx-failsafe-ppi`. The API refuses a new choice of a line that does not carry the caller ID
  as the server's or a department's emergency line, and a change that turns a chosen line that
  carries it into one that does not (`emergency_line_hides_caller_id`); other saves go on. A chosen
  line that does not carry it anyway (chosen before that check, or changed by a template or a
  restore) stays first in the order, in the engine and the failsafe, since where the call lands
  comes before the caller ID (P42a). It is not marked chosen, so the rest of the configuration still
  applies; its emergency calls show the line's own number, and the server logs one warning per line
  and read, with the line's name.
  `astconf.FirstHopWithoutCallerID` tells the status when the first trunk of a route is one.
- A route that names an unknown trunk, a trunk twice or more than 256 trunks.
- A trunk contact user that starts with `_`, is only dashes, or is one of Asterisk's special
  extensions `a e h i o t T`. Calls to the registered contact carry it as the extension, and
  `neopbx-trunks` gets an entry for each contact user its number pattern does not match.

The tones are data too, per zone, in `astconf/tone_zones.json` (Germany first, values from
Asterisk's sample file; Ireland, Liechtenstein and Luxembourg, which the sample lacks, from the ITU's list of national tones,
the annex to Operational Bulletin 955).

The emergency numbers come from the countries' number plans (`numbering/countries/<country>.json`), the same list the engine uses. A config names its countries and can add more numbers. Without a route,
neither the server's nor a device's, the failsafe has no emergency route.

Caller IDs are written in the format the trunk expects; the store converts them before they reach
the config writer.

## Checks against injection

Every value is either refused or written so that Asterisk reads it back unchanged:

- Names, numbers, addresses, paths and codecs must match a strict pattern.
- Free text (passwords, display names) may not hold line breaks or other control characters, or
  start or end with white space, which Asterisk would strip. Display names may not hold `"`, `<`,
  `>` or `\`, because they go between quotes in the caller ID.
- Every `;` is written as `\;`, so it cannot start a comment.
- The writer checks again: section names, option names, include targets and dialplan lines that do
  not fit refuse the whole file.

The tests set every text field to a list of injection attempts and check that each one is refused
or comes back intact with the files' structure unchanged.

## The custom folder

`custom/` sits next to the files. Apply creates it with a README when it is missing and never
writes to it otherwise. Its files are included with `#tryinclude`, so a missing file is not an error:

| Files | Included | What they may hold |
|---|---|---|
| `custom/modules*.conf` | at the end of `modules.conf`, inside `[modules]` | `load`, `noload` and `require` lines |
| `custom/logger*.conf` | at the end of `logger.conf`, inside `[logfiles]` | more log files; nothing rotates them in the Docker install |
| `custom/pjsip*.conf` | at the end of `pjsip.conf` | new PJSIP objects |
| `custom/extensions*.conf` | at the end of `extensions.conf` | new contexts |
| `custom/musiconhold*.conf` | at the end of `musiconhold.conf` | new classes |

Files in `custom/` must not use the names NeoPBX writes into the same configuration:

- In `custom/pjsip*.conf`: `global` and anything that starts with `dev-`, `trk-` or `transport-`.
  Asterisk refuses the whole of `pjsip.conf` when an object is defined twice, keeps the objects it
  had and still reports the reload as a success, so no later device or trunk change would take
  effect. `[dev-x](+)` would add options to NeoPBX's own endpoint.
- In `custom/extensions*.conf`: `general` and every context that starts with `neopbx-`. A context
  with a NeoPBX name merges into NeoPBX's context, so it could add numbers to the failsafe.

Apply and Plan refuse to go on while such a section exists, also in a file one of them includes,
and name the file, the line and the section. Nothing is written then. Other sections are fine: new
PJSIP objects, new contexts, `[globals]`.

Give a sign-in in `custom/pjsip*.conf` a long random password. Automatic blocks count wrong
passwords over TCP and TLS ([security.md](security.md#sip)).

The other files take no additions: `asterisk.conf`, `rtp.conf`, `http.conf` and `ari.conf` guard
the server's own access to Asterisk, and the rest only keep Asterisk's defaults. NeoPBX reloads a
module only when one of its own files changed or a reload is owed; after changing a file in
`custom/`, reload its module by hand (`asterisk -rx "module reload res_pjsip.so"`).

## Tests

```sh
cd neopbx-server
go test ./asterisk/astconf/
go test ./asterisk/astconf/ -run TestRenderMatchesGolden -update   # after a deliberate change
go test -tags asterisk -run TestRealAsterisk ./asterisk/astconf/   # needs Docker and neopbx-asterisk:dev
```

CI runs the test behind the tag in the job "calls through Asterisk" ([call-tests.md](call-tests.md)).
The container's only network is an internal Docker network, so nothing it sends can leave the host.

The golden files in `astconf/testdata/golden` are rendered from a sample with every kind of device
and trunk, and were reviewed line by line against Asterisk 24's documentation. The test behind the
`asterisk` tag loads the files into the real Asterisk image on internal Docker networks, which have
no route outside. The providers and a phone are containers too, running the small SIP peer in
`astconf/testdata/sippeer`, which the test builds. It checks that:

- Asterisk starts without a warning or an error, and every module of the image's list runs;
- the endpoints, transports, registration, identifies, hints, contexts and music on hold classes
  exist, and the ARI user signs in with its password and not with another;
- with no application on ARI, 110 from a device goes out through the emergency trunk with the
  emergency caller ID, and an inbound call rings the fallback; the fake provider receives both
  INVITEs and answers them busy;
- a SIP MESSAGE to 110 from a device and one from a trunk's address get 404 and make no call, and a
  request from a trunk's address that names a device in From gets a challenge;
- the TLS listener takes TLS 1.2 and 1.3 and refuses 1.0 and 1.1, a registration over TLS 1.3
  reaches a provider whose certificate the test's authority signed, and a server with a
  self-signed certificate gets no request;
- a change reloads only the modules it touches, without a warning, and takes effect: after a
  reload only the new ARI password works, and the longest inbound fallback still loads;
- a custom section with a device's name stops Apply before it writes, and once it is gone a
  removed device's endpoint is gone from Asterisk.
