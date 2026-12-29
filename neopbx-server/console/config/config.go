package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/envfile"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/envvar"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// Setting is one row of the settings table: a variable, its default as
// text, what it does, and the server_config key under which the console
// can save it ("" for a setting only the environment gives).
type Setting struct {
	Env     string
	Default string
	About   string
	// Saved is the server_config key whose value wins over the variable.
	Saved string
}

// Settings is every variable the server reads, in the order of the table
// in the package comment. TestTheDocNamesEverySetting keeps the two in
// step; the env file template is made from it.
var Settings = []Setting{
	{Env: "NEOPBX_ENV_FILE", About: "File of KEY=value lines read at the start; set variables win."},
	{Env: "NEOPBX_SETTINGS_FILE", About: "Settings file a backup with a passphrase holds, when the server gets its settings another way (the Docker install's .env, mounted read-only); NEOPBX_ENV_FILE wins."},
	{Env: "NEOPBX_HOST", Default: "127.0.0.1", About: "Address the console, API and web caller listen on."},
	{Env: "NEOPBX_PORT", Default: "3376", About: "Port of that listener."},
	{Env: "NEOPBX_PLAIN_HOST", About: "Address of the plain HTTP listener on NEOPBX_PORT when it is not NEOPBX_HOST."},
	{Env: "NEOPBX_DATA_DIR", Default: "/var/lib/neopbx", About: "Folder the server writes to (as root; else ~/.local/share/neopbx)."},
	{Env: envvar.DatabaseVar, About: "postgres:// address for PostgreSQL, else a SQLite file (default DATA_DIR/neopbx.db)."},
	{Env: "NEOPBX_LOG_FORMAT", Default: "text", About: "text or json."},
	{Env: "NEOPBX_LOG_LEVEL", Default: "info", About: "error, warn, info or debug."},
	{Env: "NEOPBX_TRUST_PROXY", Default: "off", About: "Proxies that may name the client: off, on, a hop count, or addresses and ranges."},
	{Env: "NEOPBX_HSTS", Default: "off", About: "On sends Strict-Transport-Security on answers that went over HTTPS."},
	{Env: "NEOPBX_CORS_ORIGINS", About: "Comma-separated origins that may call /api from another site, without cookies."},
	{Env: "NEOPBX_WS_ALLOWED_ORIGINS", About: "Comma-separated origins besides the server's own that may open its sockets."},
	{Env: "NEOPBX_BODY_LIMIT_BYTES", Default: "1048576", About: "Largest JSON body a route takes."},
	{Env: "NEOPBX_SECRET", About: "Signs the CSRF tokens; without it DATA_DIR/secret is made and used."},
	{Env: "NEOPBX_WEB_UI_DIR", About: "A web app build on disk, served instead of the one in the binary."},
	{Env: "NEOPBX_STATIC_DIR", About: "The console's own files on disk (lang/, themes/) instead of the binary's."},
	{Env: "NEOPBX_DEFAULT_LANGUAGE", Default: "en", About: "Language of a request that names none.", Saved: "default_language"},
	{Env: serverzone.EnvVar, Default: "UTC", About: "The server's time zone, an IANA name.", Saved: "timezone"},
	{Env: "NEOPBX_TIMESYNC", Default: "on", About: "Off stops the clock check against NTP."},
	{Env: "NEOPBX_NTP_SERVERS", Default: "pool.ntp.org,time.google.com,time.cloudflare.com", About: "NTP servers of the clock check.", Saved: "timesync.servers"},
	{Env: "NEOPBX_NTP_MAX_SKEW_MS", Default: "2000", About: "Largest clock offset that still counts as synced."},
	{Env: "NEOPBX_METRICS", Default: "on", About: "Off removes GET /metrics."},
	{Env: "NEOPBX_METRICS_PUBLIC", Default: "off", About: "On lets everyone read GET /metrics."},
	{Env: "NEOPBX_METRICS_IP_ALLOWLIST", About: "Addresses and ranges that may read GET /metrics without signing in."},
	{Env: "NEOPBX_METRICS_TOKEN", About: "Bearer token that may read GET /metrics without signing in."},
	{Env: "NEOPBX_METRICS_RUNTIME", Default: "on", About: "Go runtime and process metrics (go_*, process_*)."},
	{Env: "NEOPBX_METRICS_HTTP", Default: "on", About: "Requests by route and status (neopbx_http_*)."},
	{Env: "NEOPBX_METRICS_DB", Default: "on", About: "The store's connections and the call journal (neopbx_db_*, neopbx_call_journal_*)."},
	{Env: "NEOPBX_METRICS_AUTH", Default: "on", About: "Sign-ins (neopbx_auth_*)."},
	{Env: "NEOPBX_METRICS_EVENTS", Default: "on", About: "The event bus (neopbx_events_*)."},
	{Env: "NEOPBX_METRICS_JOBS", Default: "on", About: "Background jobs (neopbx_job_*)."},
	{Env: "NEOPBX_METRICS_ASTERISK", Default: "on", About: "The link to Asterisk (neopbx_asterisk_*)."},
	{Env: "NEOPBX_METRICS_TLS", Default: "on", About: "The certificate in use and the ACME orders (neopbx_tls_*, neopbx_acme_*)."},
	{Env: "NEOPBX_RATE_LIMIT_API", Default: "300", About: "API requests per minute and address without a sign-in."},
	{Env: "NEOPBX_RATE_LIMIT_READ", Default: "600", About: "Reads per minute and signed-in person."},
	{Env: "NEOPBX_RATE_LIMIT_WRITE", Default: "120", About: "Writes per minute and signed-in person."},
	{Env: "NEOPBX_RATE_LIMIT_LOGIN", Default: "10", About: "Sign-in attempts per 15 minutes and address."},
	{Env: "NEOPBX_RATE_LIMIT_SECOND_FACTOR", Default: "10", About: "Second factor codes and password confirmations per 5 minutes and address."},
	{Env: "NEOPBX_ASTERISK", Default: "on", About: "Off runs the server without Asterisk, for work on the console and for tests."},
	{Env: "NEOPBX_ASTERISK_CONFIG_DIR", Default: "/etc/asterisk", About: "Asterisk's configuration folder, which the server writes."},
	{Env: "NEOPBX_ASTERISK_ARI_URL", Default: "http://127.0.0.1:8088", About: "Asterisk's HTTP server for ARI; Asterisk is set to listen there."},
	{Env: "NEOPBX_ASTERISK_SPOOL_DIR", Default: "/var/spool/asterisk", About: "Asterisk's spool folder (recordings, fax), shared with the server."},
	{Env: "NEOPBX_ASTERISK_CONTROL", Default: "/run/asterisk/asterisk.ctl", About: "Asterisk's control socket, for reloads and restarts."},
	{Env: "NEOPBX_ASTERISK_AMI_PORT", Default: "5038", About: "Port of Asterisk's manager interface on the ARI address, which reports SIP attacks to the server; 0 turns it off."},
	{Env: "NEOPBX_ASTERISK_LOG_FILES", Default: "off", About: "On makes Asterisk write messages.log and security.log into its log folder too; off it logs to its output only."},
	{Env: "NEOPBX_ASTERISK_SIMULATED", Default: "off", About: "On runs the call engine against an Asterisk simulated in memory, for the test stack and demos; never for real calls."},
	{Env: "NEOPBX_MEDIA_DIR", Default: "DATA_DIR/media", About: "Folder of sound packs, custom prompts and music on hold, which Asterisk reads."},
	{Env: "NEOPBX_SOUND_PACKS_DIR", Default: "/usr/share/neopbx/sounds", About: "Folder of sound pack archives the server installs at the start."},
	{Env: "NEOPBX_EMERGENCY_RING_SECONDS", Default: "30", About: "Seconds an emergency call rings on one line before it tries the next, 15 to 120; the last line rings on.", Saved: "calling.emergency_ring_seconds"},
	{Env: "NEOPBX_SIP_PORT", Default: "5060", About: "Port of SIP over UDP and TCP.", Saved: "sip.port"},
	{Env: "NEOPBX_SIP_TLS_PORT", Default: "5061", About: "Port of SIP over TLS.", Saved: "sip.tls_port"},
	{Env: "NEOPBX_SIP_IPV6", Default: "off", About: "SIP and audio over IPv6 too: on, off, or auto (on when the machine has a public IPv6 address).", Saved: "sip.ipv6"},
	{Env: "NEOPBX_SIP_FIREWALL", Default: "auto", About: "Drop SIP packets of blocked addresses in the firewall (nftables): auto (where the firewall helper runs: the installer's --sip-firewall) or off."},
	{Env: "NEOPBX_SIP_FIREWALL_SOCKET", Default: "/run/neopbx-sip-firewall/sock", About: "The firewall helper's socket."},
	{Env: "NEOPBX_INSTANCE", Default: "neopbx", About: "The name of this server on its host, 1 to 32 lower-case letters and digits: the firewall table is neopbx_sip_<name>."},
	{Env: "NEOPBX_SIP_BIND", About: "The one IP address SIP and audio listen on; empty for every address.", Saved: "sip.bind_address"},
	{Env: "NEOPBX_SIP_TLS_CIPHERS", About: "TLS 1.2 cipher suites of SIP over TLS in OpenSSL's names, comma separated; empty for ECDHE with AEAD only.", Saved: "sip.tls_ciphers"},
	{Env: "NEOPBX_RTP_PORT_START", Default: "10082", About: "First UDP port for audio and video; the range must not hold 10080, which browsers never send to.", Saved: "rtp.port_start"},
	{Env: "NEOPBX_RTP_PORT_END", Default: "10999", About: "Last UDP port for audio and video.", Saved: "rtp.port_end"},
	{Env: "NEOPBX_EXTERNAL_ADDRESS", About: "Public IP address or host name for phones outside the local networks.", Saved: "nat.external_address"},
	{Env: "NEOPBX_LOCAL_NETWORKS", About: "Networks (CIDR, comma separated) whose phones reach the server without NAT.", Saved: "nat.local_networks"},
	{Env: "NEOPBX_PUSH_RELAY_NETWORKS", About: "Private networks (CIDR, comma separated) where an own push relay may be; the server reaches no private address for push otherwise."},
	{Env: "NEOPBX_SIP_TLS", Default: "on", About: "SIP over TLS on NEOPBX_SIP_TLS_PORT with the server's certificate.", Saved: "sip.tls"},
	{Env: "NEOPBX_PUBLIC_HOST", About: "The host name phones and browsers reach the server by; the certificate is made for it.", Saved: "server.public_host"},
	{Env: "NEOPBX_HTTPS", Default: "off", About: "On serves the console, the API and the web caller over HTTPS with the server's certificate."},
	{Env: "NEOPBX_HTTPS_PORT", Default: "443", About: "Port of the HTTPS listener."},
	{Env: "NEOPBX_HTTP_PORT", Default: "80", About: "Port that answers ACME's challenges and sends the rest to HTTPS; 0 for none."},
	{Env: "NEOPBX_PROVISIONING_PORT", Default: "0", About: "HTTPS port for desk phones only, which asks for their device certificates; 0 for none."},
	{Env: "NEOPBX_PROVISIONING_HTTP_PORT", Default: "0", About: "Plain HTTP port for desk phones only, for the files without secrets; 0 for none."},
	{Env: "NEOPBX_SITES_TUNNEL_PORT", Default: "443", About: "UDP port of the remote site gateways' QUIC tunnel; 0 for none (gateways then use the WebSocket)."},
	{Env: "NEOPBX_CERT_SOURCE", Default: "self_signed", About: "Where the certificate comes from: acme, uploaded, files or self_signed.", Saved: "certs.source"},
	{Env: "NEOPBX_CERT_FILE", About: "Certificate file (PEM, with its chain) of the source files.", Saved: "certs.cert_file"},
	{Env: "NEOPBX_CERT_KEY_FILE", About: "Private key file (PEM) of the source files.", Saved: "certs.key_file"},
	{Env: "NEOPBX_CERT_WARN_DAYS", Default: "21", About: "Days before its end that the certificate in use raises a warning; 0 never.", Saved: "certs.warn_days"},
	{Env: "NEOPBX_ACME_DIRECTORY", Default: "letsencrypt", About: "ACME directory: letsencrypt, letsencrypt-staging or an https:// address.", Saved: "acme.directory"},
	{Env: "NEOPBX_ACME_EMAIL", About: "Mail address of the ACME account, for the directory's notices.", Saved: "acme.email"},
	{Env: "NEOPBX_ACME_CHALLENGE", Default: "auto", About: "ACME challenge: auto, http-01 (port 80) or tls-alpn-01 (port 443).", Saved: "acme.challenge"},
	{Env: "NEOPBX_ACME_CA_FILE", About: "Extra authorities (PEM) to trust for the ACME directory, for a private directory."},
	{Env: "NEOPBX_SESSION_IDLE_SECONDS", Default: "1800", About: "Seconds without activity before sign-out. Minimum 60; 0 disables the limit.", Saved: "session.idle_seconds"},
	{Env: "NEOPBX_SESSION_MAX_SECONDS", Default: "43200", About: "Seconds after sign-in before the session ends. Minimum 3600; 0 disables the limit.", Saved: "session.max_age_seconds"},
	{Env: "NEOPBX_REMEMBER_ME_SECONDS", Default: "2592000", About: "A remember-me session ends this long after sign-in.", Saved: "session.remember_seconds"},
	{Env: "NEOPBX_SESSIONS_PER_ACCOUNT", Default: "10", About: "Sessions an account may hold; a new one ends the oldest.", Saved: "session.max_per_account"},
	{Env: "NEOPBX_LOGIN_MAX_FAILURES", Default: "10", About: "Failed sign-ins that lock an account for one address.", Saved: "login.max_failures"},
	{Env: "NEOPBX_LOGIN_LOCKOUT_SECONDS", Default: "900", About: "How long a lockout lasts, and the window failures count in.", Saved: "login.lockout_seconds"},
	{Env: "NEOPBX_ADDRESS_MAX_FAILURES", Default: "30", About: "Failed sign-ins that block an address for every account.", Saved: "login.address_max_failures"},
	{Env: "NEOPBX_OWN_DEVICES_MAX", Default: "10", About: "Browsers, desktop apps and phone apps one person may use at once; 0 for no limit."},
	{Env: "NEOPBX_OWN_DEVICES_UNSEEN_DAYS", Default: "30", About: "Days after which a browser or app not seen stops counting towards the device limit; devices of browsers and desktop apps are then removed. 0 keeps them."},
	{Env: "NEOPBX_REQUIRE_SECOND_FACTOR", Default: "off", About: "On makes a second factor mandatory for every local account.", Saved: "auth.require_second_factor"},
	{Env: "NEOPBX_PUBLIC_URL", About: "The console's address as people reach it (https://pbx.example.com), for links in mails and passkeys behind a proxy.", Saved: "server.public_url"},
	{Env: "NEOPBX_MAIL_SINK_DIR", About: "For tests: mails are written as files into this folder instead of going to the mail server."},
	{Env: "NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS", Default: "off", About: "On makes mail to fax read every Authentication-Results header of the trusted mail server instead of its top one; only for a mail server that removes all headers with its own name from incoming mail."},
	{Env: "NEOPBX_BACKUP_DIR", About: "Folder of the server's backups (default DATA_DIR/backups)."},
	{Env: "NEOPBX_POSTGRES_BIN_DIR", About: "Folder with pg_dump for backups of a PostgreSQL database (default: PATH)."},
	{Env: "NEOPBX_BACKUP_UPLOAD_MAX_BYTES", Default: "21474836480", About: "Largest backup file the console takes as an upload."},
	{Env: "NEOPBX_UPDATE_SOURCE", Default: "https://api.github.com/repos/neo-stk/neopbx", About: "GitHub API address of the repository releases come from."},
	{Env: "NEOPBX_UPDATE_CHANNEL", Default: "stable", About: "Releases to offer: stable, or prerelease for release candidates too.", Saved: "updates.channel"},
	{Env: "NEOPBX_UPDATE_CHECK", Default: "on", About: "Off stops the daily look for a new release.", Saved: "updates.check"},
	{Env: "NEOPBX_DISK_EVENTS", Default: "on", About: "Off keeps the disk watcher from writing storage.low, storage.full and storage.ok, for test servers on a shared disk."},
	{Env: "NEOPBX_STATUS_SCHEDULE", Default: "on", About: "Off stops the status schedule, so statuses change only by hand, for test servers that must answer the same at every hour."},
	{Env: "NEOPBX_BACKUP_SCHEDULE", Default: "on", About: "Off makes no backup at the times the backup schedule names, for test servers that must answer the same at every hour."},
	{Env: "NEOPBX_PLUGINS", Default: "on", About: "Off stops the plugin helper process and keeps all plugins disabled."},
	{Env: "NEOPBX_INSTALL_KIND", Default: "auto", About: "How this server is installed and updated: auto, binary, native, docker or appliance."},
	{Env: "NEOPBX_SETUP_CODE_FILE", About: "File with the code the first-run setup asks for, which the VM image shows on its console; empty asks for no code."},
	{Env: "NEOPBX_MEETINGS", Default: "off", About: "On runs video meetings through the SFU next to the server (docs/meetings.md)."},
	{Env: "NEOPBX_MEETINGS_SFU_URL", Default: "http://127.0.0.1:7880", About: "The SFU's HTTP address, on a loopback address; browsers reach it through the server."},
	{Env: "NEOPBX_MEETINGS_EVENTS_PORT", Default: "3378", About: "Port on 127.0.0.1 where the server takes the SFU's events."},
	{Env: "NEOPBX_MEETINGS_CONFIG_DIR", Default: "DATA_DIR/meetings", About: "Folder the server writes the SFU's configuration to."},
	{Env: "NEOPBX_MEETINGS_RTC_PORT_START", Default: "50000", About: "First UDP port of the meetings' audio and video."},
	{Env: "NEOPBX_MEETINGS_RTC_PORT_END", Default: "50999", About: "Last UDP port of the meetings' audio and video."},
	{Env: "NEOPBX_MEETINGS_RTC_TCP_PORT", Default: "7881", About: "TCP port of the meetings' media for networks that block UDP."},
	{Env: "NEOPBX_MEETINGS_NODE_IP", About: "IP address browsers reach the meetings' media ports by; empty offers every address of the machine."},
	{Env: "NEOPBX_MEETINGS_DIAL_IN", Default: "off", About: "On runs LiveKit SIP, for dial-in and dial-out by phone."},
	{Env: "NEOPBX_MEETINGS_NATIVE_DIAL_IN", Default: "off", About: "On: the native install runs LiveKit SIP and Valkey as units; neopbx.sh sets it in the server's unit."},
	{Env: "NEOPBX_MEETINGS_SIP_PORT", Default: "5070", About: "LiveKit SIP's port on 127.0.0.1."},
	{Env: "NEOPBX_MEETINGS_BUS_ADDRESS", Default: "127.0.0.1:6390", About: "Valkey's address on the loopback, for LiveKit SIP and Egress."},
	{Env: "NEOPBX_MEETINGS_RECORDING", Default: "off", About: "On runs Egress, which records meetings."},
	{Env: "NEOPBX_MEETINGS_RECORDINGS_DIR", Default: "DATA_DIR/meetings/recordings", About: "Folder meeting recordings are written to."},
}

// Config is the server's configuration for one start.
type Config struct {
	Host string
	Port int
	// PlainHost is the address of the plain HTTP listener on Port when it
	// is not Host, "" for Host (NEOPBX_PLAIN_HOST, #839). The HTTPS, ACME,
	// provisioning and tunnel listeners stay on Host.
	PlainHost string
	// DataDir is the folder the server writes to.
	DataDir string
	// Database is NEOPBX_DATABASE_URL read; DatabasePath is the SQLite
	// file used when it names none.
	Database     envvar.Database
	DatabasePath string
	LogFormat    string
	LogLevel     string
	TrustProxy   httpx.TrustProxy
	HSTS         bool
	// CORSOrigins may call /api from another site; WSAllowedOrigins may
	// open the server's sockets besides its own host.
	CORSOrigins      []string
	WSAllowedOrigins []string
	BodyLimitBytes   int64
	// Secret is NEOPBX_SECRET, "" when it is not set (LoadSecret then
	// reads or makes the file).
	Secret    string
	WebUIDir  string
	StaticDir string

	DefaultLanguage string
	TimeZone        *time.Location

	TimeSync     bool
	NTPServers   []string
	NTPMaxSkewMS int64

	Metrics          bool
	MetricsPublic    bool
	MetricsAllowlist []string
	MetricsToken     string
	MetricsRuntime   bool
	MetricsHTTP      bool
	MetricsDB        bool
	MetricsAuth      bool
	MetricsEvents    bool
	MetricsJobs      bool
	MetricsAsterisk  bool
	MetricsTLS       bool

	RateLimitAPI   int64
	RateLimitRead  int64
	RateLimitWrite int64
	RateLimitLogin int64
	// RateLimitSecondFactor counts second factor codes and step-ups.
	RateLimitSecondFactor int64

	// Asterisk is false when NEOPBX_ASTERISK is off: the server then runs
	// without any link to Asterisk.
	Asterisk bool
	// AsteriskWaits says that Asterisk is off only until this standby server
	// takes over. Backups and restores treat its files as with Asterisk on.
	AsteriskWaits bool
	// AsteriskSimulated replaces Asterisk with a simulation in memory
	// (asterisk/simulated) while Asterisk is on.
	AsteriskSimulated bool
	// AsteriskConfigDir, AsteriskSpoolDir and AsteriskControl are paths
	// the server and Asterisk share; both see them under the same names.
	AsteriskConfigDir string
	AsteriskSpoolDir  string
	AsteriskControl   string
	// AsteriskAMIPort is the port of Asterisk's manager interface on
	// ARIHost, which reports security events; 0 is off.
	AsteriskAMIPort int
	// AsteriskLogFiles makes Asterisk write its own log files besides its
	// output (NEOPBX_ASTERISK_LOG_FILES).
	AsteriskLogFiles bool
	// MediaDir is where the sound packs are installed and custom prompts
	// and music on hold are kept; Asterisk reads it. SoundPacksDir holds
	// the pack archives to install.
	MediaDir      string
	SoundPacksDir string
	// AsteriskARIURL is Asterisk's HTTP server, http://<IP>:<port>
	// without a path. ARIHost and ARIPort are its parts.
	AsteriskARIURL string
	ARIHost        string
	ARIPort        int

	// EmergencyRingSeconds is how long an emergency call rings on one
	// line before it tries the next (NEOPBX_EMERGENCY_RING_SECONDS, #2264).
	// The Emergency calls page saves it, which wins without a restart.
	EmergencyRingSeconds int

	SIPPort    int
	SIPTLSPort int
	// SIPIPv6 is "on", "off" or "auto" (NEOPBX_SIP_IPV6).
	SIPIPv6 string
	// SIPFirewall is "auto" or "off" (NEOPBX_SIP_FIREWALL): whether the
	// server drops blocked addresses' SIP packets in the firewall where it
	// may (decision P154).
	SIPFirewall string
	// SIPFirewallSocket is the firewall helper's socket and Instance this
	// server's name on its host (NEOPBX_SIP_FIREWALL_SOCKET,
	// NEOPBX_INSTANCE, decision P154b).
	SIPFirewallSocket string
	Instance          string
	// SIPBind is the one address SIP and audio listen on, "" for every
	// address (NEOPBX_SIP_BIND, #278); SIPTLSCiphers the TLS 1.2 suites of
	// SIP over TLS, "" for astconf's AEAD list (NEOPBX_SIP_TLS_CIPHERS,
	// #300).
	SIPBind         string
	SIPTLSCiphers   string
	RTPPortStart    int
	RTPPortEnd      int
	ExternalAddress string
	LocalNetworks   []string
	// PushRelayNetworks are the private networks an own mobile push relay
	// may be in (docs/push-relay.md).
	PushRelayNetworks []string
	// SIPTLS turns on Asterisk's TLS transport with the certificate.
	SIPTLS bool

	// Certificates and HTTPS (package certs). PublicHost is "" or a
	// checked host name in lower case; ACMEDirectory is a URL.
	PublicHost string
	HTTPS      bool
	HTTPSPort  int
	HTTPPort   int
	// ProvisioningPort and ProvisioningHTTPPort are the listeners for
	// desk phones only, 0 for none.
	ProvisioningPort     int
	ProvisioningHTTPPort int
	// SitesTunnelPort is the UDP port of the gateways' QUIC tunnel
	// (docs/sbc.md), 0 for none.
	SitesTunnelPort int
	CertSource      string
	CertFile        string
	CertKeyFile     string
	CertWarnDays    int
	ACMEDirectory   string
	ACMEEmail       string
	ACMEChallenge   string
	ACMECAFile      string
	// Sign-in and sessions (console/authn reads the saved values again
	// at use, so a change in the console applies at once).
	SessionIdleSeconds    int64
	SessionLimitsAdjusted bool
	// RequireSecondFactor is NEOPBX_REQUIRE_SECOND_FACTOR; a saved
	// auth.require_second_factor wins over it.
	RequireSecondFactor     bool
	SessionMaxAgeSeconds    int64
	SessionRememberSeconds  int64
	SessionMaxPerAccount    int64
	LoginMaxFailures        int64
	LoginLockoutSeconds     int64
	LoginAddressMaxFailures int64
	// OwnDevicesMax is how many devices a person's clients (browsers,
	// desktop apps, phone apps) may have; 0 for no limit.
	OwnDevicesMax int
	// OwnDevicesUnseenDays is after how many days unseen a client's
	// device stops counting towards OwnDevicesMax and is removed; 0
	// keeps them.
	OwnDevicesUnseenDays int

	// PublicURL is the console's address as people reach it: scheme, host
	// and port, no path. "" uses the address of each request. Mails and
	// passkeys read the saved value again at use. With HTTPS on and no
	// address set, it is made from PublicHost (PublicURLDerived).
	PublicURL        string
	PublicURLDerived bool
	// MailSinkDir, when set, makes the mail service write each mail into
	// this folder instead of sending it, for the test stack.
	MailSinkDir string
	// FaxMailAllAuthHeaders makes mail to fax read every
	// Authentication-Results header of the trusted mail server.
	FaxMailAllAuthHeaders bool

	// EnvFile is NEOPBX_ENV_FILE, "" for none. A backup with a passphrase
	// holds it.
	EnvFile string
	// SettingsFile is NEOPBX_SETTINGS_FILE: the settings file a backup
	// holds when EnvFile is "" (#254)
	SettingsFile string
	// BackupDir holds the server's backups; PostgresBinDir has pg_dump, "" to find it on PATH.
	BackupDir            string
	PostgresBinDir       string
	BackupUploadMaxBytes int64
	// Meetings are the settings of video meetings (meetings.go).
	Meetings Meetings

	// UpdateSource is the releases' API address, UpdateChannel stable or
	// prerelease, UpdateCheck the daily look for a release, InstallKind
	// auto, binary, native, docker or appliance (package updater).
	UpdateSource  string
	UpdateChannel string
	UpdateCheck   bool
	InstallKind   string
	// SetupCodeFile holds the code the first-run setup asks for, "" for
	// none (docs/vm-image.md).
	SetupCodeFile string
	// DiskEvents lets the disk watcher write its event log entries
	// (package storage).
	DiskEvents bool
	// StatusSchedule lets the status schedule change statuses at the
	// times its entries name (package forwarding).
	StatusSchedule bool
	// BackupScheduleOff keeps the backup schedule from making backups
	// (NEOPBX_BACKUP_SCHEDULE=off, package backup). Off rather than on, so
	// a Config made by hand runs the schedule.
	BackupScheduleOff bool
	// Plugins runs the isolated plugin helper process (NEOPBX_PLUGINS,
	// package pluginhost).
	Plugins bool

	// getenv is the environment Load read, for Reload.
	getenv func(string) string
}

// CheckConsoleAddress answers ErrConsoleAddress when the saved settings
// would put the console address and the certificate's host name on two
// hosts, which Load refuses at the next start; nil otherwise.
func (c *Config) CheckConsoleAddress(saved map[string]string) error {
	if _, err := c.Reload(saved); errors.Is(err, ErrConsoleAddress) {
		return ErrConsoleAddress
	}
	return nil
}

// Reload reads the configuration again from the same environment with
// other saved settings: what the server runs with after a change in the
// console.
func (c *Config) Reload(saved map[string]string) (*Config, error) {
	getenv := c.getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	return Load(getenv, saved)
}

// reader reads settings: a saved value first, where the setting can be
// saved, then the environment, then the default. It collects every error
// so a start names all wrong values at once.
type reader struct {
	getenv func(string) string
	saved  map[string]string
	errs   []error
}

func setting(env string) Setting {
	for _, s := range Settings {
		if s.Env == env {
			return s
		}
	}
	panic("config: no setting " + env)
}

func (r *reader) text(env string) string {
	s := setting(env)
	if s.Saved != "" {
		if v, ok := r.saved[s.Saved]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if v := strings.TrimSpace(r.getenv(env)); v != "" {
		return v
	}
	return s.Default
}

func (r *reader) fail(env, format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf("%s: "+format, append([]any{env}, args...)...))
}

func (r *reader) on(env string) bool {
	v := r.text(env)
	on, ok := envvar.Switch(v)
	if !ok {
		r.fail(env, "%q is not an on/off value: use %s", v, envvar.SwitchValues)
		on, _ = envvar.Switch(setting(env).Default)
	}
	return on
}

// oneOf reads a value that must be one of the words given.
func (r *reader) oneOf(env string, words ...string) string {
	v := strings.ToLower(r.text(env))
	for _, w := range words {
		if v == w {
			return v
		}
	}
	r.fail(env, "%q is not one of %s", v, strings.Join(words, ", "))
	return setting(env).Default
}

const (
	MinIdleSeconds       = 60
	MinSessionAgeSeconds = 3600
)

func SessionLimit(seconds, minimum int64) int64 {
	if seconds > 0 && seconds < minimum {
		return minimum
	}
	return seconds
}

func (r *reader) number(env string, min, max int64) int64 {
	v := r.text(env)
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < min || n > max {
		r.fail(env, "%q is not a whole number from %d to %d", v, min, max)
		n, _ = strconv.ParseInt(setting(env).Default, 10, 64)
	}
	return n
}

// instance reads a name of 1 to 32 lower-case letters and digits.
func (r *reader) instance(env string) string {
	v := r.text(env)
	if !instanceName.MatchString(v) {
		r.fail(env, "%q is not 1 to 32 lower-case letters and digits", v)
		return setting(env).Default
	}
	return v
}

var instanceName = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// absPath reads an absolute path.
func (r *reader) absPath(env string) string {
	v := r.text(env)
	if !filepath.IsAbs(v) {
		r.fail(env, "%q is not an absolute path", v)
		return setting(env).Default
	}
	return filepath.Clean(v)
}

// networks reads a comma-separated list of CIDR networks.
func (r *reader) networks(env string) []string {
	var out []string
	for _, n := range list(r.text(env)) {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			r.fail(env, "%q is not a network such as 192.168.1.0/24", n)
			continue
		}
		out = append(out, p.Masked().String())
	}
	return out
}

// ariURL reads Asterisk's HTTP address: http://<IP address>:<port>, with
// no path, user or query. ARI and the WebSocket transport run on it, and
// the server writes the same address into http.conf, so it must be an IP
// address Asterisk can bind to, not a host name.
func (r *reader) ariURL(env string) (string, string, int) {
	v := strings.TrimRight(r.text(env), "/")
	bad := func() (string, string, int) {
		r.fail(env, "%q is not http://<IP address>:<port>", v)
		return "http://127.0.0.1:8088", "127.0.0.1", 8088
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "http" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return bad()
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || ip.Zone() != "" {
		return bad()
	}
	if !ip.IsLoopback() {
		// Asterisk listens on this address with ARI over plain HTTP.
		r.fail(env, "%q is not a loopback address: Asterisk's HTTP server and ARI stay on this machine", v)
		return "http://127.0.0.1:8088", "127.0.0.1", 8088
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return bad()
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)), ip.String(), port
}

// certSettings reads the certificate settings that need more than a
// number or a switch.
func (r *reader) certSettings(c *Config) {
	var err error
	if c.PublicHost, err = certs.CheckHost(r.text("NEOPBX_PUBLIC_HOST")); err != nil {
		r.fail("NEOPBX_PUBLIC_HOST", "%v", err)
	}
	c.CertSource = r.text("NEOPBX_CERT_SOURCE")
	if !certs.Source(c.CertSource).Valid() {
		r.fail("NEOPBX_CERT_SOURCE", "%q is none of acme, uploaded, files and self_signed", c.CertSource)
		c.CertSource = string(certs.SourceSelfSigned)
	}
	for _, p := range []struct {
		env string
		to  *string
	}{{"NEOPBX_CERT_FILE", &c.CertFile}, {"NEOPBX_CERT_KEY_FILE", &c.CertKeyFile}} {
		v := r.text(p.env)
		if v != "" && !filepath.IsAbs(v) {
			r.fail(p.env, "%q is not an absolute path", v)
			v = ""
		}
		if v != "" {
			v = filepath.Clean(v)
		}
		*p.to = v
	}
	if c.ACMEDirectory, err = certs.DirectoryURL(r.text("NEOPBX_ACME_DIRECTORY")); err != nil {
		r.fail("NEOPBX_ACME_DIRECTORY", "%v", err)
		c.ACMEDirectory = certs.LetsEncryptURL
	}
	if c.ACMEEmail != "" {
		if a, err := mail.ParseAddress(c.ACMEEmail); err != nil || a.Address != c.ACMEEmail {
			r.fail("NEOPBX_ACME_EMAIL", "%q is not a mail address such as admin@example.com", c.ACMEEmail)
			c.ACMEEmail = ""
		}
	}
	c.ACMEChallenge = strings.ToLower(r.text("NEOPBX_ACME_CHALLENGE"))
	if err := certs.CheckChallenge(c.ACMEChallenge); err != nil {
		r.fail("NEOPBX_ACME_CHALLENGE", "%v", err)
		c.ACMEChallenge = certs.ChallengeAuto
	}
	if c.ACMECAFile != "" && !filepath.IsAbs(c.ACMECAFile) {
		r.fail("NEOPBX_ACME_CA_FILE", "%q is not an absolute path", c.ACMECAFile)
		c.ACMECAFile = ""
	}
	if c.HTTPS && c.HTTPPort == c.HTTPSPort {
		r.fail("NEOPBX_HTTP_PORT", "%d is also NEOPBX_HTTPS_PORT", c.HTTPPort)
	}
}

// CertSettings are the certificate settings in the form package certs
// takes them.
func (c *Config) CertSettings() certs.Settings {
	return certs.Settings{
		Source: certs.Source(c.CertSource), PublicHost: c.PublicHost,
		CertFile: c.CertFile, KeyFile: c.CertKeyFile, WarnDays: c.CertWarnDays,
		ACMEDirectory: c.ACMEDirectory, ACMEEmail: c.ACMEEmail, ACMEChallenge: c.ACMEChallenge,
		SIPTLS: c.SIPTLS,
	}
}

func list(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// Load reads the configuration from the environment (getenv) and the
// settings saved in the store (saved, the server_config rows; nil before
// the store is open). A saved value wins over the variable. Every value
// that is wrong is named in the error; the Config then holds the defaults
// in their place.
func Load(getenv func(string) string, saved map[string]string) (*Config, error) {
	r := &reader{getenv: getenv, saved: saved}
	c := &Config{
		getenv:                getenv,
		Host:                  r.text("NEOPBX_HOST"),
		Port:                  int(r.number("NEOPBX_PORT", 1, 65535)),
		PlainHost:             r.text("NEOPBX_PLAIN_HOST"),
		DataDir:               r.text("NEOPBX_DATA_DIR"),
		Database:              envvar.DatabaseFrom(getenv),
		LogFormat:             strings.ToLower(r.text("NEOPBX_LOG_FORMAT")),
		LogLevel:              strings.ToLower(r.text("NEOPBX_LOG_LEVEL")),
		HSTS:                  r.on("NEOPBX_HSTS"),
		CORSOrigins:           list(r.text("NEOPBX_CORS_ORIGINS")),
		WSAllowedOrigins:      list(r.text("NEOPBX_WS_ALLOWED_ORIGINS")),
		BodyLimitBytes:        r.number("NEOPBX_BODY_LIMIT_BYTES", 1024, 1<<30),
		Secret:                r.text("NEOPBX_SECRET"),
		WebUIDir:              r.text("NEOPBX_WEB_UI_DIR"),
		StaticDir:             r.text("NEOPBX_STATIC_DIR"),
		DefaultLanguage:       r.text("NEOPBX_DEFAULT_LANGUAGE"),
		TimeSync:              r.on("NEOPBX_TIMESYNC"),
		NTPServers:            list(r.text("NEOPBX_NTP_SERVERS")),
		NTPMaxSkewMS:          r.number("NEOPBX_NTP_MAX_SKEW_MS", 1, 600000),
		Metrics:               r.on("NEOPBX_METRICS"),
		MetricsPublic:         r.on("NEOPBX_METRICS_PUBLIC"),
		MetricsAllowlist:      list(r.text("NEOPBX_METRICS_IP_ALLOWLIST")),
		MetricsToken:          r.text("NEOPBX_METRICS_TOKEN"),
		MetricsRuntime:        r.on("NEOPBX_METRICS_RUNTIME"),
		MetricsHTTP:           r.on("NEOPBX_METRICS_HTTP"),
		MetricsDB:             r.on("NEOPBX_METRICS_DB"),
		MetricsAuth:           r.on("NEOPBX_METRICS_AUTH"),
		MetricsEvents:         r.on("NEOPBX_METRICS_EVENTS"),
		MetricsJobs:           r.on("NEOPBX_METRICS_JOBS"),
		MetricsAsterisk:       r.on("NEOPBX_METRICS_ASTERISK"),
		MetricsTLS:            r.on("NEOPBX_METRICS_TLS"),
		RateLimitAPI:          r.number("NEOPBX_RATE_LIMIT_API", 1, 1_000_000),
		RateLimitRead:         r.number("NEOPBX_RATE_LIMIT_READ", 1, 1_000_000),
		RateLimitWrite:        r.number("NEOPBX_RATE_LIMIT_WRITE", 1, 1_000_000),
		RateLimitLogin:        r.number("NEOPBX_RATE_LIMIT_LOGIN", 1, 1_000_000),
		RateLimitSecondFactor: r.number("NEOPBX_RATE_LIMIT_SECOND_FACTOR", 1, 1_000_000),

		Asterisk:          r.on("NEOPBX_ASTERISK"),
		AsteriskSimulated: r.on("NEOPBX_ASTERISK_SIMULATED"),
		AsteriskConfigDir: r.absPath("NEOPBX_ASTERISK_CONFIG_DIR"),
		AsteriskSpoolDir:  r.absPath("NEOPBX_ASTERISK_SPOOL_DIR"),
		AsteriskControl:   r.absPath("NEOPBX_ASTERISK_CONTROL"),
		AsteriskAMIPort:   int(r.number("NEOPBX_ASTERISK_AMI_PORT", 0, 65535)),
		AsteriskLogFiles:  r.on("NEOPBX_ASTERISK_LOG_FILES"),
		MediaDir:          r.text("NEOPBX_MEDIA_DIR"),
		SoundPacksDir:     r.absPath("NEOPBX_SOUND_PACKS_DIR"),
		SIPPort:           int(r.number("NEOPBX_SIP_PORT", 1, 65535)),
		EmergencyRingSeconds: int(r.number("NEOPBX_EMERGENCY_RING_SECONDS",
			astconf.MinEmergencyRingSeconds, astconf.MaxEmergencyRingSeconds)),
		SIPTLSPort:        int(r.number("NEOPBX_SIP_TLS_PORT", 1, 65535)),
		SIPIPv6:           r.oneOf("NEOPBX_SIP_IPV6", "on", "off", "auto"),
		SIPFirewall:       r.oneOf("NEOPBX_SIP_FIREWALL", "auto", "off"),
		SIPFirewallSocket: r.absPath("NEOPBX_SIP_FIREWALL_SOCKET"),
		Instance:          r.instance("NEOPBX_INSTANCE"),
		SIPBind:           r.text("NEOPBX_SIP_BIND"),
		SIPTLSCiphers:     r.text("NEOPBX_SIP_TLS_CIPHERS"),
		RTPPortStart:      int(r.number("NEOPBX_RTP_PORT_START", 1024, 65535)),
		RTPPortEnd:        int(r.number("NEOPBX_RTP_PORT_END", 1024, 65535)),
		ExternalAddress:   r.text("NEOPBX_EXTERNAL_ADDRESS"),
		LocalNetworks:     r.networks("NEOPBX_LOCAL_NETWORKS"),
		PushRelayNetworks: r.networks("NEOPBX_PUSH_RELAY_NETWORKS"),
		SIPTLS:            r.on("NEOPBX_SIP_TLS"),

		HTTPS:     r.on("NEOPBX_HTTPS"),
		HTTPSPort: int(r.number("NEOPBX_HTTPS_PORT", 1, 65535)),
		HTTPPort:  int(r.number("NEOPBX_HTTP_PORT", 0, 65535)),

		ProvisioningPort:     int(r.number("NEOPBX_PROVISIONING_PORT", 0, 65535)),
		ProvisioningHTTPPort: int(r.number("NEOPBX_PROVISIONING_HTTP_PORT", 0, 65535)),
		SitesTunnelPort:      int(r.number("NEOPBX_SITES_TUNNEL_PORT", 0, 65535)),
		CertWarnDays:         int(r.number("NEOPBX_CERT_WARN_DAYS", 0, 365)),
		ACMEEmail:            r.text("NEOPBX_ACME_EMAIL"),
		ACMECAFile:           r.text("NEOPBX_ACME_CA_FILE"),

		SessionIdleSeconds:      r.number("NEOPBX_SESSION_IDLE_SECONDS", 0, 366*86400),
		RequireSecondFactor:     r.on("NEOPBX_REQUIRE_SECOND_FACTOR"),
		SessionMaxAgeSeconds:    r.number("NEOPBX_SESSION_MAX_SECONDS", 0, 366*86400),
		SessionRememberSeconds:  r.number("NEOPBX_REMEMBER_ME_SECONDS", 60, 366*86400),
		SessionMaxPerAccount:    r.number("NEOPBX_SESSIONS_PER_ACCOUNT", 1, 1000),
		LoginMaxFailures:        r.number("NEOPBX_LOGIN_MAX_FAILURES", 1, 1000),
		LoginLockoutSeconds:     r.number("NEOPBX_LOGIN_LOCKOUT_SECONDS", 1, 86400),
		LoginAddressMaxFailures: r.number("NEOPBX_ADDRESS_MAX_FAILURES", 1, 100000),
		OwnDevicesMax:           int(r.number("NEOPBX_OWN_DEVICES_MAX", 0, 1000)),
		OwnDevicesUnseenDays:    int(r.number("NEOPBX_OWN_DEVICES_UNSEEN_DAYS", 0, 3650)),
		MailSinkDir:             r.text("NEOPBX_MAIL_SINK_DIR"),
		FaxMailAllAuthHeaders:   r.on("NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS"),

		EnvFile:              r.text("NEOPBX_ENV_FILE"),
		SettingsFile:         r.text("NEOPBX_SETTINGS_FILE"),
		BackupUploadMaxBytes: r.number("NEOPBX_BACKUP_UPLOAD_MAX_BYTES", 1<<20, 1<<42),
		UpdateSource:         r.text("NEOPBX_UPDATE_SOURCE"),
		UpdateChannel:        r.oneOf("NEOPBX_UPDATE_CHANNEL", "stable", "prerelease"),
		UpdateCheck:          r.on("NEOPBX_UPDATE_CHECK"),
		InstallKind:          r.oneOf("NEOPBX_INSTALL_KIND", "auto", "binary", "native", "docker", "appliance"),
		SetupCodeFile:        r.text("NEOPBX_SETUP_CODE_FILE"),
		DiskEvents:           r.on("NEOPBX_DISK_EVENTS"),
		StatusSchedule:       r.on("NEOPBX_STATUS_SCHEDULE"),
		BackupScheduleOff:    !r.on("NEOPBX_BACKUP_SCHEDULE"),
		Plugins:              r.on("NEOPBX_PLUGINS"),
	}
	idle := SessionLimit(c.SessionIdleSeconds, MinIdleSeconds)
	age := SessionLimit(c.SessionMaxAgeSeconds, MinSessionAgeSeconds)
	c.SessionLimitsAdjusted = idle != c.SessionIdleSeconds || age != c.SessionMaxAgeSeconds
	c.SessionIdleSeconds, c.SessionMaxAgeSeconds = idle, age
	c.AsteriskARIURL, c.ARIHost, c.ARIPort = r.ariURL("NEOPBX_ASTERISK_ARI_URL")
	r.certSettings(c)
	if c.RTPPortStart == OldRTPPortStart && c.RTPPortEnd == OldRTPPortEnd {
		// The default before 10080 left it, as installers and saved
		// settings still hold it: it moves to the new default by itself.
		c.RTPPortStart = RTPPortStartDefault
	}
	if c.RTPPortStart >= c.RTPPortEnd {
		r.fail("NEOPBX_RTP_PORT_START", "%d is not below NEOPBX_RTP_PORT_END (%d)", c.RTPPortStart, c.RTPPortEnd)
	}
	if c.SIPBind != "" {
		if ip, err := netip.ParseAddr(c.SIPBind); err != nil || ip.Zone() != "" || ip.IsUnspecified() {
			r.fail("NEOPBX_SIP_BIND", "%q is not one IP address", c.SIPBind)
		}
	}
	if c.SIPTLSCiphers != "" && strings.ContainsAny(c.SIPTLSCiphers, " \t\n\"=;#") {
		r.fail("NEOPBX_SIP_TLS_CIPHERS", "must be OpenSSL cipher names, comma separated")
	}
	if c.SIPPort == c.SIPTLSPort {
		r.fail("NEOPBX_SIP_TLS_PORT", "%d is also NEOPBX_SIP_PORT: SIP over TLS needs a port of its own", c.SIPTLSPort)
	}
	if strings.TrimSpace(getenv("NEOPBX_DATA_DIR")) == "" {
		c.DataDir = defaultDataDir(os.Geteuid(), getenv, os.UserHomeDir)
	}
	c.DatabasePath = filepath.Join(c.DataDir, "neopbx.db")
	if c.MediaDir == "" || c.MediaDir == "DATA_DIR/media" {
		c.MediaDir = filepath.Join(c.DataDir, "media")
	} else if !filepath.IsAbs(c.MediaDir) {
		r.fail("NEOPBX_MEDIA_DIR", "%q is not an absolute path", c.MediaDir)
		c.MediaDir = filepath.Join(c.DataDir, "media")
	}
	c.BackupDir = filepath.Join(c.DataDir, "backups")
	if r.text("NEOPBX_BACKUP_DIR") != "" {
		c.BackupDir = r.absPath("NEOPBX_BACKUP_DIR")
	}
	if r.text("NEOPBX_POSTGRES_BIN_DIR") != "" {
		c.PostgresBinDir = r.absPath("NEOPBX_POSTGRES_BIN_DIR")
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		r.fail("NEOPBX_LOG_FORMAT", "%q is neither text nor json", c.LogFormat)
		c.LogFormat = "text"
	}
	switch c.LogLevel {
	case "error", "warn", "info", "debug":
	default:
		r.fail("NEOPBX_LOG_LEVEL", "%q is none of error, warn, info and debug", c.LogLevel)
		c.LogLevel = "info"
	}
	var err error
	if c.TrustProxy, err = httpx.ParseTrustProxy(r.text("NEOPBX_TRUST_PROXY")); err != nil {
		r.fail("NEOPBX_TRUST_PROXY", "%v", err)
	}
	if c.TimeZone, err = serverzone.Load(r.text(serverzone.EnvVar)); err != nil {
		r.errs = append(r.errs, err)
		c.TimeZone = time.UTC
	}
	if c.PublicURL, err = ParsePublicURL(r.text("NEOPBX_PUBLIC_URL")); err != nil {
		r.fail("NEOPBX_PUBLIC_URL", "%v", err)
	}
	r.consoleAddress(c)
	r.meetings(c)
	if strings.TrimSpace(c.DefaultLanguage) == "" {
		c.DefaultLanguage = "en"
	}
	return c, errors.Join(r.errs...)
}

// defaultDataDir is /var/lib/neopbx for root and the user's data folder
// for anyone else, so a developer can start the server without root.
func defaultDataDir(euid int, getenv func(string) string, home func() (string, error)) string {
	if euid == 0 {
		return "/var/lib/neopbx"
	}
	if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "neopbx")
	}
	if h, err := home(); err == nil && h != "" {
		return filepath.Join(h, ".local", "share", "neopbx")
	}
	return "/var/lib/neopbx"
}

// Addr is the plain HTTP listener's address: PlainHost, or Host without
// one, and Port.
func (c *Config) Addr() string {
	host := c.Host
	if c.PlainHost != "" {
		host = c.PlainHost
	}
	return net.JoinHostPort(host, strconv.Itoa(c.Port))
}

// Template is the env file template: every setting with its explanation
// and default, for "neopbx-server env template" and for the lines a new
// release adds to an existing env file.
func Template() []envfile.Entry {
	var out []envfile.Entry
	for _, s := range Settings {
		if s.Env == "NEOPBX_ENV_FILE" {
			continue
		}
		about := []string{s.About}
		if s.Saved != "" {
			about = append(about, "A value saved in the console wins over this one.")
		}
		out = append(out, envfile.Entry{Key: s.Env, Default: s.Default, About: about})
	}
	return out
}

// SecretFile is the file in DataDir that holds the secret when
// NEOPBX_SECRET is not set.
const SecretFile = "secret"

// LoadSecret is the secret that signs the CSRF tokens: NEOPBX_SECRET, or
// the one in DataDir/secret, which is made (64 hex characters, mode 0600)
// when it does not exist yet. The data folder must exist.
func (c *Config) LoadSecret() (string, error) {
	if c.Secret != "" {
		return c.Secret, nil
	}
	path := filepath.Join(c.DataDir, SecretFile)
	if b, err := os.ReadFile(path); err == nil {
		if s := strings.TrimSpace(string(b)); len(s) >= 32 {
			return s, nil
		}
		return "", fmt.Errorf("%s holds less than 32 characters: remove it and a new secret is made", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	secret := hex.EncodeToString(raw)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return c.LoadSecret()
		}
		return "", err
	}
	if _, err := f.WriteString(secret + "\n"); err != nil {
		f.Close()
		return "", err
	}
	return secret, f.Close()
}

// ErrConsoleAddress is a console address (NEOPBX_PUBLIC_URL) on another
// host than the certificate's (NEOPBX_PUBLIC_HOST) while the server
// serves the console over HTTPS itself.
var ErrConsoleAddress = errors.New("NEOPBX_PUBLIC_URL and NEOPBX_PUBLIC_HOST name different hosts")

// consoleAddress makes the console address and the certificate's host
// name one address:
//
//   - with HTTPS on and no console address, the console address is
//     https:// on the public host name and the HTTPS port;
//   - without a public host name, a console address on a host name (not
//     an IP address) gives the certificate that name;
//   - with HTTPS on and an https:// console address, both must name the
//     same host. Behind a proxy (HTTPS off) the proxy's name and the
//     certificate's, which phones use for SIP over TLS, may differ.
func (r *reader) consoleAddress(c *Config) {
	urlHost := ""
	if u, err := url.Parse(c.PublicURL); err == nil && c.PublicURL != "" {
		urlHost = u.Hostname()
	}
	switch {
	case c.PublicURL == "" && c.PublicHost != "" && c.HTTPS:
		c.PublicURL, c.PublicURLDerived = HTTPSURL(c.PublicHost, c.HTTPSPort), true
	case c.PublicHost == "" && urlHost != "" && net.ParseIP(urlHost) == nil:
		if h, err := certs.CheckHost(urlHost); err == nil {
			c.PublicHost = h
		}
	case c.HTTPS && strings.HasPrefix(c.PublicURL, "https://") && c.PublicHost != "" && urlHost != c.PublicHost:
		r.errs = append(r.errs, fmt.Errorf("%w: %s is on %s, the certificate is for %s", ErrConsoleAddress, c.PublicURL, urlHost, c.PublicHost))
	}
}

// HTTPSURL is the console address of the server's own HTTPS listener on
// a host name and port.
func HTTPSURL(host string, port int) string {
	if port == 443 {
		if strings.Contains(host, ":") {
			return "https://[" + host + "]"
		}
		return "https://" + host
	}
	return "https://" + net.JoinHostPort(host, strconv.Itoa(port))
}

// CheckPublicHost reads a public host name as NEOPBX_PUBLIC_HOST takes it.
func CheckPublicHost(v string) (string, error) { return certs.CheckHost(v) }

// ErrPublicURL is a console address that is not http:// or https:// with
// a host and nothing after the port.
var ErrPublicURL = errors.New("not an http:// or https:// address with a host and no path")

// ParsePublicURL reads a console address: "" stays "", anything else must
// be http:// or https:// with a host, an optional port and no path, query
// or fragment. A trailing slash is dropped; the scheme and host come back
// in lower case.
func ParsePublicURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", ErrPublicURL
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", ErrPublicURL
		}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}

// BrowserBlockedPort is the UDP port Chromium and Firefox never send to
// (their lists of restricted ports, NAT slipstreaming). An Asterisk that
// takes it for a call's audio leaves a browser on that call without sound,
// so no RTP range may hold it.
const BrowserBlockedPort = 10080

// RTPPortStartDefault is the first RTP port by default: above 10080 and
// 10081, its RTCP pair, and inside the old range 10000 to 10999, so the
// firewall rules and port forwards of that range still fit.
const RTPPortStartDefault = 10082

// OldRTPPortStart and OldRTPPortEnd are the default range before it left
// 10080. A range that is exactly this one, saved or in the environment,
// becomes RTPPortStartDefault to 10999 when the settings load.
const (
	OldRTPPortStart = 10000
	OldRTPPortEnd   = 10999
)

// RTPCallsCarried is how many calls through the PBX the RTP range start to
// end carries at once (decision P96): Asterisk gives each call leg an even
// port for RTP and keeps the odd one above it for RTCP, and a call has two
// legs (a phone and a trunk, or a phone and a browser).
func RTPCallsCarried(start, end int) int {
	if start%2 != 0 {
		start++
	}
	if end <= start {
		return 0
	}
	// Even ports p from start with p+1 still in the range
	pairs := (end - start + 1) / 2
	return pairs / 2
}

// RTPRangeHoldsBlockedPort reports whether the RTP range start to end holds
// BrowserBlockedPort.
func RTPRangeHoldsBlockedPort(start, end int) bool {
	return start <= BrowserBlockedPort && BrowserBlockedPort <= end
}
