// Package config reads the server's settings from the environment and
// from the settings saved in the store.
//
// # Settings
//
//	Variable                     Default             Meaning
//	NEOPBX_ENV_FILE              (none)              File of KEY=value lines read first thing at the start. A variable
//	                                                 that is set keeps its value. A start adds the settings of a newer
//	                                                 release the file lacks, as commented-out lines. A file that is
//	                                                 named but cannot be read ends the start and every command.
//	NEOPBX_SETTINGS_FILE         (none)              The settings file a backup with a passphrase holds, for a server
//	                                                 that gets its settings another way: the Docker install mounts its
//	                                                 .env read-only and names it here. The server never reads it for
//	                                                 its settings. NEOPBX_ENV_FILE wins.
//	NEOPBX_HOST                  127.0.0.1           Address of the one listener for the console, the API and the web
//	                                                 caller. The installers set 0.0.0.0.
//	NEOPBX_PORT                  3376                Its port.
//	NEOPBX_PLAIN_HOST            (NEOPBX_HOST)       Address of the plain HTTP listener on NEOPBX_PORT alone, when the
//	                                                 other listeners keep NEOPBX_HOST: 127.0.0.1 where the server
//	                                                 serves HTTPS itself and no proxy on another machine needs the
//	                                                 plain port. The VM image sets it.
//	NEOPBX_DATA_DIR              /var/lib/neopbx     Folder the server writes to: the SQLite file, the secret, later
//	                                                 recordings and voicemail. For a user other than root the default
//	                                                 is $XDG_DATA_HOME/neopbx or ~/.local/share/neopbx.
//	NEOPBX_DATABASE_URL          (SQLite file)       A postgres:// or postgresql:// address is PostgreSQL; anything
//	                                                 else is the path of a SQLite file (sqlite:// or sqlite: before it
//	                                                 is dropped). Without it: NEOPBX_DATA_DIR/neopbx.db.
//	NEOPBX_LOG_FORMAT            text                text or json; times are UTC, RFC 3339 with milliseconds.
//	NEOPBX_LOG_LEVEL             info                error, warn, info or debug.
//	NEOPBX_TRUST_PROXY           off                 Which proxies in front of the server may name the client and the
//	                                                 scheme: off, on (one hop), a hop count, or loopback, linklocal,
//	                                                 uniquelocal, addresses and ranges, comma separated.
//	NEOPBX_HSTS                  off                 On sends Strict-Transport-Security on answers to requests that
//	                                                 came over HTTPS.
//	NEOPBX_CORS_ORIGINS          (none)              Origins that may call /api from another site. They get no
//	                                                 credentials: such calls carry an API token.
//	NEOPBX_WS_ALLOWED_ORIGINS    (none)              Origins besides the server's own host whose pages may open its
//	                                                 sockets.
//	NEOPBX_BODY_LIMIT_BYTES      1048576             Largest JSON body a route takes; a route may set its own.
//	NEOPBX_SECRET                (file)              Signs the CSRF tokens. Without it the secret is read from
//	                                                 NEOPBX_DATA_DIR/secret, which is made on the first start.
//	NEOPBX_WEB_UI_DIR            (the binary's)      A build of the web app on disk, for development. A binary built
//	                                                 without cmd/embed-webui has no web app and says so on /.
//	NEOPBX_STATIC_DIR            (the binary's)      The console's own files on disk in the shape of
//	                                                 console/static/files (lang/, themes/), for development.
//	NEOPBX_DEFAULT_LANGUAGE      en                  Language of a request that names none. Saved: default_language.
//	NEOPBX_TIMEZONE              UTC                 The server's time zone, an IANA name such as Europe/Berlin.
//	                                                 Saved: timezone.
//	NEOPBX_TIMESYNC              on                  Off stops the hourly clock check against NTP.
//	NEOPBX_NTP_SERVERS           pool.ntp.org,...    NTP servers of the clock check, comma separated.
//	                                                 Saved: timesync.servers.
//	NEOPBX_NTP_MAX_SKEW_MS       2000                Largest clock offset that still counts as synced.
//	NEOPBX_METRICS               on                  Off removes GET /metrics.
//	NEOPBX_METRICS_PUBLIC        off                 On lets everyone read GET /metrics.
//	NEOPBX_METRICS_IP_ALLOWLIST  (none)              Addresses and ranges that may read GET /metrics without signing
//	                                                 in, comma separated.
//	NEOPBX_METRICS_TOKEN         (none)              Bearer token that may read GET /metrics without signing in.
//	NEOPBX_METRICS_RUNTIME       on                  go_* and process_* metrics.
//	NEOPBX_METRICS_HTTP          on                  neopbx_http_*: requests by route pattern and status class.
//	NEOPBX_METRICS_DB            on                  neopbx_db_* and neopbx_call_journal_*: the store's
//	                                                 connections and the call journal.
//	NEOPBX_METRICS_AUTH          on                  neopbx_auth_*: sign-ins.
//	NEOPBX_METRICS_EVENTS        on                  neopbx_events_*: the event bus.
//	NEOPBX_METRICS_JOBS          on                  neopbx_job_*: background jobs.
//	NEOPBX_METRICS_ASTERISK      on                  neopbx_asterisk_*: the link to Asterisk.
//	NEOPBX_METRICS_TLS           on                  neopbx_tls_* and neopbx_acme_*: the certificate in use and the
//	                                                 ACME orders.
//	NEOPBX_RATE_LIMIT_API        300                 Requests to /api per minute and address without a sign-in.
//	NEOPBX_RATE_LIMIT_READ       600                 Reads per minute and signed-in person.
//	NEOPBX_RATE_LIMIT_WRITE      120                 Writes per minute and signed-in person.
//	NEOPBX_RATE_LIMIT_LOGIN      10                  Sign-in attempts per 15 minutes and address.
//	NEOPBX_RATE_LIMIT_SECOND_FACTOR 10               Second factor codes and password confirmations per 5
//	                                                 minutes and address.
//	NEOPBX_ASTERISK              on                  Off runs the server without Asterisk: nothing is written to
//	                                                 Asterisk's folder and no link is made. For work on the console
//	                                                 and for tests. GET /api/pbx/status then says "off".
//	NEOPBX_ASTERISK_CONFIG_DIR   /etc/asterisk       Asterisk's configuration folder. The server writes every file in
//	                                                 it except custom/, and Asterisk reads them. Both must see the
//	                                                 folder under this path.
//	NEOPBX_ASTERISK_ARI_URL      http://127.0.0...   Asterisk's HTTP server for ARI, http://<IP address>:<port>. The
//	                                                 server writes this address into http.conf, so Asterisk listens
//	                                                 there. It must be a loopback address.
//	NEOPBX_ASTERISK_SPOOL_DIR    /var/spool/...      Asterisk's spool folder, where recordings and faxes land. Both
//	                                                 must see it under this path.
//	NEOPBX_ASTERISK_CONTROL      /run/asterisk/...   Asterisk's control socket (asterisk.ctl). The server restarts
//	                                                 Asterisk through it when a change needs a restart.
//	NEOPBX_ASTERISK_AMI_PORT     5038                Port of Asterisk's manager interface, on the address of
//	                                                 NEOPBX_ASTERISK_ARI_URL. Asterisk reports failed SIP requests
//	                                                 there and the server blocks the addresses they come from
//	                                                 (docs/security.md). Its one user may read security events and
//	                                                 send no command. 0 turns it off.
//	NEOPBX_ASTERISK_LOG_FILES    off                 On makes Asterisk write messages.log and security.log into its
//	                                                 log folder besides its output. Off, it logs to its output only,
//	                                                 which the journal or Docker's log driver keeps within a limit:
//	                                                 a SIP flood writes a line or two per packet (docs/install.md).
//	NEOPBX_ASTERISK_SIMULATED    off                 On runs the call engine against an Asterisk simulated in memory
//	                                                 (asterisk/simulated): every device and trunk is a phone that
//	                                                 answers after a few seconds, nothing reaches the network. For
//	                                                 the test stack, screenshots and demos, never for real calls.
//	                                                 Needs NEOPBX_ASTERISK on; the configuration files go into the
//	                                                 data folder instead of Asterisk's.
//	NEOPBX_MEDIA_DIR             DATA_DIR/media      Folder of the installed sound packs, the prompts admins upload and
//	                                                 music on hold. Asterisk plays from it, so it must read it under the
//	                                                 same path, through its group (docs/prompts.md).
//	NEOPBX_SOUND_PACKS_DIR       /usr/share/...      Folder of sound pack archives (*.tar.gz). At the start the server
//	                                                 installs each into the media folder and removes older versions.
//	                                                 Default /usr/share/neopbx/sounds, where the image keeps them.
//	NEOPBX_EMERGENCY_RING_SECONDS 30                 Seconds an emergency call rings on one line before it tries the
//	                                                 next line of its route, with the engine up and in the failsafe,
//	                                                 from 15 to 120. The last line rings on as any outside call. Saved:
//	                                                 calling.emergency_ring_seconds (the Emergency calls page).
//	NEOPBX_SIP_PORT              5060                Port of SIP over UDP and TCP. Saved: sip.port.
//	NEOPBX_SIP_TLS_PORT          5061                Port of SIP over TLS. Saved: sip.tls_port.
//	NEOPBX_SIP_IPV6              off                 SIP and audio over IPv6 next to IPv4: on, off, or auto, which is
//	                                                 on when the machine has a public IPv6 address (not a private
//	                                                 fc00::/7 or link-local one). Asterisk then gets an IPv6
//	                                                 transport per SIP listener; the NAT settings stay on IPv4.
//	                                                 Saved: sip.ipv6.
//	NEOPBX_SIP_FIREWALL          auto                Drop the SIP packets of blocked addresses in the firewall: auto,
//	                                                 where the firewall helper runs (the installer's
//	                                                 --sip-firewall; the server itself holds no right to the
//	                                                 firewall), or off. Elsewhere Asterisk's ACL rejects them
//	                                                 (docs/security.md).
//	NEOPBX_SIP_FIREWALL_SOCKET   /run/neopbx-sip-firewall/sock  The firewall helper's socket.
//	NEOPBX_INSTANCE              neopbx              This server's name on its host, 1 to 32 lower-case letters and
//	                                                 digits: the firewall table is neopbx_sip_<name>.
//	NEOPBX_SIP_BIND              (none)              Saved sip.bind_address. The one IP address SIP and audio listen
//	                                                 on, for a machine with several addresses; empty for every
//	                                                 address. It replaces the IPv6 transports. A change needs a
//	                                                 restart of Asterisk.
//	NEOPBX_SIP_TLS_CIPHERS       (none)              Saved sip.tls_ciphers. TLS 1.2 cipher suites of SIP over TLS in
//	                                                 OpenSSL's names, comma separated, for desk phones that know no
//	                                                 other; empty takes ECDHE with AEAD only, as HTTPS does.
//	NEOPBX_RTP_PORT_START        10082               First UDP port for audio and video. The range must not hold
//	                                                 10080, which browsers never send to; exactly 10000 to 10999,
//	                                                 the old default, becomes 10082 to 10999. Saved:
//	                                                 rtp.port_start.
//	NEOPBX_RTP_PORT_END          10999               Last UDP port for audio and video. Saved: rtp.port_end.
//	NEOPBX_EXTERNAL_ADDRESS      (none)              Public IP address or host name that phones outside the local
//	                                                 networks reach the server on, for NAT. Saved:
//	                                                 nat.external_address.
//	NEOPBX_LOCAL_NETWORKS        (none)              Networks in CIDR form, comma separated, whose phones reach the
//	                                                 server without NAT. Saved: nat.local_networks.
//	NEOPBX_PUSH_RELAY_NETWORKS   (none)              Private networks in CIDR form, comma separated, where an own
//	                                                 mobile push relay may be (Settings, General, Mobile push, Own
//	                                                 relay). Without it the server sends wakes to public addresses
//	                                                 only (docs/push-relay.md).
//	NEOPBX_SIP_TLS               on                  SIP over TLS on NEOPBX_SIP_TLS_PORT with the server's certificate,
//	                                                 which the server writes into Asterisk's folder. Saved: sip.tls.
//	NEOPBX_PUBLIC_HOST           (none)              The host name phones and browsers reach the server by, such as
//	                                                 pbx.example.com. The certificate must name it; ACME asks for it.
//	                                                 Without it, the host of NEOPBX_PUBLIC_URL when that is a name.
//	                                                 Saved: server.public_host.
//	NEOPBX_HTTPS                 off                 On serves the console, the API and the web caller over HTTPS on
//	                                                 NEOPBX_HTTPS_PORT too, with the server's certificate, and opens
//	                                                 NEOPBX_HTTP_PORT. NEOPBX_PORT stays plain HTTP for a reverse
//	                                                 proxy. The Docker install turns it on.
//	NEOPBX_HTTPS_PORT            443                 Port of the HTTPS listener (TLS 1.2 and 1.3).
//	NEOPBX_HTTP_PORT             80                  Port that answers ACME's HTTP-01 challenges and sends every other
//	                                                 request to HTTPS, with NEOPBX_HTTPS on; 0 for none.
//	NEOPBX_PROVISIONING_PORT     0                   HTTPS port for desk phones only (the paths under /provisioning/),
//	                                                 with the server's certificate. It asks for the phone's device
//	                                                 certificate, which a browser port must not do. The Docker and
//	                                                 native installs set 3377. 0 for none.
//	NEOPBX_PROVISIONING_HTTP_PORT 0                  Plain HTTP port for desk phones only; it serves the files
//	                                                 without secrets (the vendors' empty probes), never a file with a
//	                                                 password or a phone's URL. 0 for none.
//	NEOPBX_SITES_TUNNEL_PORT     443                 UDP port of the remote site gateways' tunnel over QUIC
//	                                                 (docs/sbc.md), with the server's certificate. 0 for none: the
//	                                                 gateways then use the WebSocket on the console's address. A
//	                                                 port that cannot be opened is logged and the start goes on.
//	NEOPBX_CERT_SOURCE           self_signed         Where the certificate comes from: acme, uploaded, files or
//	                                                 self_signed. Saved: certs.source.
//	NEOPBX_CERT_FILE             (none)              The certificate (PEM, leaf first, with its chain) of the source
//	                                                 files, read again when it changes. Saved: certs.cert_file.
//	NEOPBX_CERT_KEY_FILE         (none)              Its private key (PEM). Saved: certs.key_file.
//	NEOPBX_CERT_WARN_DAYS        21                  Days before its end that the certificate in use raises a warning;
//	                                                 0 never. Saved: certs.warn_days.
//	NEOPBX_ACME_DIRECTORY        letsencrypt         The ACME directory: letsencrypt, letsencrypt-staging or the
//	                                                 https:// address of any RFC 8555 directory. Saved: acme.directory.
//	NEOPBX_ACME_EMAIL            (none)              Mail address of the ACME account, for the directory's notices.
//	                                                 Saved: acme.email.
//	NEOPBX_ACME_CHALLENGE        auto                The challenge to answer: auto (http-01 when NEOPBX_HTTP_PORT is
//	                                                 open, else tls-alpn-01), http-01 or tls-alpn-01. Saved:
//	                                                 acme.challenge.
//	NEOPBX_ACME_CA_FILE          (none)              Authorities (PEM) to trust for the ACME directory besides the
//	                                                 system's, for a directory with a private authority.
//	NEOPBX_SESSION_IDLE_SECONDS  1800                Saved session.idle_seconds. A session without activity ends after
//	                                                 this many seconds (not a remember-me session); minimum 60, 0 never.
//	NEOPBX_SESSION_MAX_SECONDS   43200               Saved session.max_age_seconds. A session ends this long after
//	                                                 sign-in; minimum 3600, 0 never.
//	NEOPBX_REMEMBER_ME_SECONDS   2592000             Saved session.remember_seconds. A remember-me session ends this
//	                                                 long after sign-in.
//	NEOPBX_SESSIONS_PER_ACCOUNT  10                  Saved session.max_per_account. Sessions an account may hold; a new
//	                                                 one ends the oldest.
//	NEOPBX_LOGIN_MAX_FAILURES    10                  Saved login.max_failures. Failed sign-ins of one account from one
//	                                                 address that lock the account for that address.
//	NEOPBX_LOGIN_LOCKOUT_SECONDS 900                 Saved login.lockout_seconds. How long a lockout lasts, and the
//	                                                 window failures count in.
//	NEOPBX_ADDRESS_MAX_FAILURES  30                  Saved login.address_max_failures. Failed sign-ins from one address
//	                                                 within the window that block it for every account.
//	NEOPBX_OWN_DEVICES_MAX       10                  Browsers, desktop apps and phone apps one person may use at once,
//	                                                 each a device of their extension (docs/own-devices.md); 0 for no
//	                                                 limit. A client beyond it is refused until the person removes a
//	                                                 device under Your devices.
//	NEOPBX_OWN_DEVICES_UNSEEN_DAYS 30                Days after which a browser, desktop app or phone app that was not
//	                                                 seen stops counting towards NEOPBX_OWN_DEVICES_MAX; the devices of
//	                                                 browsers and desktop apps are then removed. 0 keeps them.
//	NEOPBX_REQUIRE_SECOND_FACTOR off                 Saved auth.require_second_factor. On makes a second factor
//	                                                 mandatory for every local account, so an install that faces the
//	                                                 internet can ask for it before anyone signs in.
//	NEOPBX_PUBLIC_URL            (each request's)    Saved server.public_url. The console's address as people reach it,
//	                                                 such as https://pbx.example.com, without a path. Links in mails
//	                                                 use it, and passkeys are bound to its host. Without it both use
//	                                                 the address of the request, read with NEOPBX_TRUST_PROXY. With
//	                                                 NEOPBX_HTTPS on it defaults to https:// on NEOPBX_PUBLIC_HOST,
//	                                                 and an https:// address must name that host.
//	NEOPBX_MAIL_SINK_DIR         (none)              For tests only: every mail is written as a JSON file into this
//	                                                 folder instead of going to the mail server.
//	NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS off             On makes mail to fax read every Authentication-Results header
//	                                                 of the trusted mail server instead of its top one, for a
//	                                                 server that writes one header per filter. Only for a mail
//	                                                 server that removes all headers with its own name from
//	                                                 incoming mail (docs/fax.md, Who may send).
//	NEOPBX_BACKUP_DIR            DATA_DIR/backups    Folder of the server's backups: the ones made in the console, by
//	                                                 the schedule and by "neopbx-server backup", and uploads. An
//	                                                 absolute path.
//	NEOPBX_POSTGRES_BIN_DIR      (PATH)              Folder with pg_dump, which backs up a PostgreSQL database.
//	                                                 Its major version must be at least the server's.
//	                                                 The Docker image has it; natively install the
//	                                                 PostgreSQL client package.
//	NEOPBX_BACKUP_UPLOAD_MAX_BYTES 21474836480       Largest backup file the console takes as an upload (20 GiB).
//	NEOPBX_UPDATE_SOURCE         https://api.gi...   The GitHub API address of the repository releases come from,
//	                                                 https://api.github.com/repos/neo-stk/neopbx. https only.
//	NEOPBX_UPDATE_CHANNEL        stable              Saved updates.channel. stable offers releases, prerelease also
//	                                                 release candidates.
//	NEOPBX_UPDATE_CHECK          on                  Saved updates.check. Off stops the daily look for a release; the
//	                                                 Updates page still looks when asked.
//	NEOPBX_DISK_EVENTS           on                  Off keeps the disk watcher from writing storage.low, storage.full
//	                                                 and storage.ok, so no disk notification goes out either. The
//	                                                 System page still shows each disk's state. For test servers on
//	                                                 a shared disk whose fill level is not theirs.
//	NEOPBX_STATUS_SCHEDULE       on                  Off stops the status schedule: no entry changes a status, so a
//	                                                 status changes only by hand. Temporary statuses still end. For
//	                                                 test servers that must answer the same at every hour.
//	NEOPBX_BACKUP_SCHEDULE       on                  Off makes no backup at the times the backup schedule names. The
//	                                                 schedule and its next run still show, and backups by hand still
//	                                                 work. For test servers that must answer the same at every hour.
//	NEOPBX_PLUGINS               on                  Off stops the plugin helper process and keeps all plugins disabled,
//	                                                 even when they have not been switched off via the plugins command.
//	NEOPBX_INSTALL_KIND          auto                How the server is updated: binary (it replaces its own binary),
//	                                                 native (neopbx.sh's root unit replaces it), docker (its manager
//	                                                 pulls the image), appliance (the VM image's root unit installs
//	                                                 the whole appliance, docs/vm-image.md). auto is docker in a
//	                                                 container, else binary.
//	NEOPBX_SETUP_CODE_FILE       (none)              File with the code the first-run setup asks for. The VM image
//	                                                 writes it and shows the code on the VM's console, so nobody else
//	                                                 on the network makes the owner first. A missing file keeps the
//	                                                 setup closed. Empty: the setup asks for no code.
//	NEOPBX_MEETINGS              off                 On runs video meetings through the SFU (LiveKit) next to the
//	                                                 server (docs/meetings.md). Off answers the meeting routes that
//	                                                 need it with meetings_off.
//	NEOPBX_MEETINGS_SFU_URL      http://127.0.0...   The SFU's HTTP address, http://127.0.0.1:7880 by default. It must
//	                                                 be a loopback address; browsers reach its signalling through the
//	                                                 server's /sfu socket.
//	NEOPBX_MEETINGS_EVENTS_PORT  3378                Port on 127.0.0.1 where the server takes the SFU's events
//	                                                 (webhooks), outside the console.
//	NEOPBX_MEETINGS_CONFIG_DIR   DATA_DIR/meetings   Folder the server writes the configuration of LiveKit, LiveKit
//	                                                 SIP, Egress and Valkey to, which those processes read.
//	NEOPBX_MEETINGS_RTC_PORT_START 50000             First UDP port of the meetings' audio and video. The range must
//	                                                 not overlap Asterisk's RTP ports.
//	NEOPBX_MEETINGS_RTC_PORT_END 50999               Last UDP port of the meetings' audio and video.
//	NEOPBX_MEETINGS_RTC_TCP_PORT 7881                TCP port of the meetings' media, for networks that block UDP.
//	NEOPBX_MEETINGS_NODE_IP      (none)              IP address browsers reach the media ports by, such as the public
//	                                                 address; empty offers every address of the machine.
//	NEOPBX_MEETINGS_DIAL_IN      off                 On runs LiveKit SIP for dial-in and dial-out by phone; Asterisk
//	                                                 bridges callers to it on 127.0.0.1.
//	NEOPBX_MEETINGS_NATIVE_DIAL_IN off               On: the native install runs LiveKit SIP and Valkey as units of their
//	                                                 own; neopbx.sh sets it in the server's unit. Without it a native
//	                                                 server refuses NEOPBX_MEETINGS_DIAL_IN.
//	NEOPBX_MEETINGS_SIP_PORT     5070                LiveKit SIP's port on 127.0.0.1.
//	NEOPBX_MEETINGS_BUS_ADDRESS  127.0.0.1:6390      Valkey's address on the loopback; LiveKit SIP and Egress need it.
//	NEOPBX_MEETINGS_RECORDING    off                 On runs Egress, which records meetings.
//	NEOPBX_MEETINGS_RECORDINGS_DIR DATA_DIR/meet...  Folder the recordings are written to, by default
//	                                                 DATA_DIR/meetings/recordings, under the same path for Egress and
//	                                                 the server.
//
// A setting marked "Saved" can be saved in the console: the saved value
// (a row of server_config under that key) wins over the variable. The
// variable is then only the first default.
//
// On and off are 1/0, true/false, yes/no, y/n and on/off in any letter
// case (envvar.Switch). A value that does not read is named in the error
// of Load, and the start stops: a typo never turns a setting off
// silently.
//
// The command line flags of the server (main.go) set the same values and
// win over the variables.
package config
