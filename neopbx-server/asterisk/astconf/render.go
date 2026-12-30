package astconf

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"
)

// The files Render writes. They are all of NeoPBX's files in Asterisk's
// configuration folder; anything else there is left alone.
const (
	FileAsterisk       = "asterisk.conf"
	FileModules        = "modules.conf"
	FileLogger         = "logger.conf"
	FilePJSIP          = "pjsip.conf"
	FilePJSIPTransport = "pjsip_transports.conf"
	FilePJSIPDevices   = "pjsip_devices.conf"
	FilePJSIPTrunks    = "pjsip_trunks.conf"
	FileRTP            = "rtp.conf"
	FileHTTP           = "http.conf"
	FileARI            = "ari.conf"
	FileExtensions     = "extensions.conf"
	FileMusicOnHold    = "musiconhold.conf"
	FileCDR            = "cdr.conf"
	FileCEL            = "cel.conf"
	FileIndications    = "indications.conf"
	FilePJSIPACL       = "pjsip_acl.conf"
	FileManager        = "manager.conf"
	FileLimits         = "neopbx_limits.conf"
	FileNames          = "neopbx_names.conf"
)

// staticFiles are written so that every module NeoPBX's Asterisk build
// loads finds its file and starts without a warning. Their content does not
// depend on the config; most of them only keep Asterisk's defaults.
var staticFiles = map[string]struct {
	comment  string
	sections []staticSection
}{
	"acl.conf":            {comment: "No named ACLs. Endpoints and ARI carry their own rules."},
	"ccss.conf":           {comment: "Call completion keeps Asterisk's defaults.", sections: []staticSection{{name: "general"}}},
	"chan_websocket.conf": {comment: "No WebSocket media channels are configured."},
	"features.conf":       {comment: "The call engine does transfers, parking and pickup; Asterisk's feature codes keep their defaults.", sections: []staticSection{{name: "general"}}},
	"geolocation.conf":    {comment: "The location of an emergency call comes with the call (docs/calling.md, Emergency calls)."},
	"pjproject.conf": {comment: "pjproject's errors (level 1) go to the log as warnings: any packet from the internet can make its SIP parser fail.", sections: []staticSection{{name: "log_mappings", options: [][2]string{
		{"type", "log_mappings"}, {"asterisk_error", "0"}, {"asterisk_warning", "1,2"}}}}},
	"pjsip_notify.conf": {comment: "NOTIFY types for desk phones (docs/provisioning.md).", sections: []staticSection{
		{name: "neopbx-check-sync", options: [][2]string{{"Event", "check-sync;reboot=false"}}},
		{name: "neopbx-reboot", options: [][2]string{{"Event", "check-sync;reboot=true"}}},
	}},
	"res_fax.conf":          {comment: "Fax keeps Asterisk's defaults.", sections: []staticSection{{name: "general"}}},
	"res_stun_monitor.conf": {comment: "No STUN monitor. The STUN server for ICE is in rtp.conf.", sections: []staticSection{{name: "general"}}},
	"stasis.conf":           {comment: "Stasis keeps Asterisk's defaults."},
	"udptl.conf":            {comment: "T.38 fax ports.", sections: []staticSection{{name: "general", options: [][2]string{{"udptlstart", "4000"}, {"udptlend", "4999"}}}}},
	"websocket_client.conf": {comment: "No outbound WebSocket connections. The server connects to ARI itself."},
}

type staticSection struct {
	name    string
	options [][2]string
}

// CustomDir is the folder for hand-written additions, relative to the
// configuration folder. Apply creates it when it is missing and never
// changes it otherwise.
const CustomDir = "custom"

// Files maps a file name in Asterisk's configuration folder to its content.
type Files map[string][]byte

// Names returns the file names in sorted order.
func (f Files) Names() []string {
	out := make([]string, 0, len(f))
	for n := range f {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Render checks the config and writes every configuration file. The output
// depends only on the config: no timestamps, and lists come out in a fixed
// order.
func Render(cfg Config) (Files, error) {
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	out := Files{}
	for name, fn := range map[string]func(Config) *confWriter{
		FileAsterisk:       renderAsterisk,
		FileModules:        renderModules,
		FileLogger:         renderLogger,
		FilePJSIP:          renderPJSIP,
		FilePJSIPTransport: renderTransports,
		FilePJSIPDevices:   renderDevices,
		FilePJSIPTrunks:    renderTrunks,
		FilePJSIPMeetings:  renderMeetings,
		FileRTP:            renderRTP,
		FileHTTP:           renderHTTP,
		FileARI:            renderARI,
		FileExtensions:     renderExtensions,
		FileMusicOnHold:    renderMusicOnHold,
		FileCDR:            renderCDR,
		FileCEL:            renderCEL,
		FileIndications:    renderIndications,
		FilePJSIPACL:       renderACL,
		FileManager:        renderManager,
		FileLimits:         renderLimits,
		FileNames:          renderNames,
	} {
		b, err := fn(cfg).bytes()
		if err != nil {
			return nil, err
		}
		out[name] = b
	}
	for name, f := range staticFiles {
		w := newConfWriter(name)
		w.comment("", f.comment)
		for _, s := range f.sections {
			w.section(s.name)
			for _, o := range s.options {
				w.set(o[0], o[1])
			}
		}
		b, err := w.bytes()
		if err != nil {
			return nil, err
		}
		out[name] = b
	}
	return out, nil
}

// renderIndications writes the call progress tones of the server's zone.
func renderIndications(cfg Config) *confWriter {
	w := newConfWriter(FileIndications)
	zone := cfg.System.ToneZone
	w.section("general")
	w.set("country", zone)
	w.section(zone)
	tones := toneZones[zone]
	for _, k := range toneKeys {
		if v := tones[k]; v != "" {
			w.set(k, v)
		}
	}
	return w
}

func renderAsterisk(cfg Config) *confWriter {
	w := newConfWriter(FileAsterisk)
	w.comment("", "Read once when Asterisk starts. A change here needs a restart.")
	d := cfg.System.Directories
	dirs := []struct{ name, value string }{
		{"astetcdir", d.Config}, {"astmoddir", d.Modules}, {"astvarlibdir", d.VarLib},
		{"astdbdir", d.DB}, {"astkeydir", d.Keys}, {"astdatadir", d.Data},
		{"astagidir", d.AGI}, {"astspooldir", d.Spool}, {"astrundir", d.Run},
		{"astlogdir", d.Log}, {"astsbindir", d.Sbin}, {"astcachedir", d.Cache},
	}
	started := false
	for _, dir := range dirs {
		if dir.value == "" {
			continue
		}
		if !started {
			w.section("directories")
			started = true
		}
		w.obj(dir.name, dir.value)
	}
	w.section("files")
	// The server reaches the remote console through the control socket
	// as a member of Asterisk's group.
	w.set("astctlpermissions", "0660")
	w.set("astctl", orDefault(cfg.System.ControlSocket, "asterisk.ctl"))
	w.section("options")
	w.set("documentation_language", "en_US")
	if cfg.System.MaxFiles > 0 {
		w.setInt("maxfiles", cfg.System.MaxFiles)
	}
	// No dialplan functions that run shell commands or read files from
	// outside the configuration folder through ARI.
	w.setBool("live_dangerously", false)
	// No shell commands from the remote console.
	w.setBool("disable_remote_console_shell", true)
	if cfg.System.RunUser != "" {
		w.set("runuser", cfg.System.RunUser)
	}
	if cfg.System.RunGroup != "" {
		w.set("rungroup", cfg.System.RunGroup)
	}
	return w
}

func renderModules(cfg Config) *confWriter {
	w := newConfWriter(FileModules)
	w.comment("", "Only the modules listed here load. Read when Asterisk starts.")
	w.section("modules")
	w.setBool("autoload", false)
	required := map[string]bool{}
	for _, m := range requiredModules(cfg) {
		required[m] = true
	}
	names := make([]string, 0, len(cfg.Modules))
	for _, m := range cfg.Modules {
		m = strings.TrimSuffix(m, ".so")
		if slices.Contains(LocationModules, m) && !SendsLocations(cfg) {
			continue
		}
		names = append(names, m)
	}
	sort.Strings(names)
	for _, n := range names {
		if required[n] {
			w.set("require", n+".so")
		} else {
			w.set("load", n+".so")
		}
	}
	w.blank()
	w.comment("Lines in these files continue the [modules] section above.")
	w.directive("tryinclude", CustomDir+"/modules*.conf")
	return w
}

func renderLogger(cfg Config) *confWriter {
	w := newConfWriter(FileLogger)
	w.section("general")
	// RFC 3339 with milliseconds. Asterisk writes local time, so it runs
	// with TZ=UTC and the Z is true.
	w.set("dateformat", "%FT%T.%3qZ")
	w.setBool("use_callids", true)
	w.setBool("appendhostname", false)
	w.setBool("queue_log", false)
	w.section("logfiles")
	// The console is the output Asterisk runs with (-f): the journal or
	// the container log, which keep it within a limit. The files only on
	// request (System.LogFiles).
	w.obj("console", "notice,warning,error")
	if cfg.System.LogFiles {
		w.obj("messages.log", "notice,warning,error")
		w.obj("security.log", "security")
	}
	w.blank()
	w.comment("Lines in these files continue the [logfiles] section above.")
	w.directive("tryinclude", CustomDir+"/logger*.conf")
	return w
}

func renderPJSIP(cfg Config) *confWriter {
	w := newConfWriter(FilePJSIP)
	s := cfg.System
	w.section("global")
	w.set("type", "global")
	w.set("user_agent", orDefault(s.UserAgent, "NeoPBX"))
	w.set("default_realm", orDefault(s.Realm, "neopbx"))
	// A dialled number ends at a semicolon: "112;phone-context=+49"
	// reaches the engine and the failsafe as 112 (numbering.NumberEnds).
	w.setBool("ignore_uri_user_options", true)
	// A request whose From user names a device is that device's and gets
	// a challenge, even when it comes from a trunk's address. Only then
	// does the address count. Asterisk sorts its identifiers when their
	// modules load, so a change here takes a restart.
	w.set("endpoint_identifier_order", "username,ip")
	// After a start Asterisk checks every registered phone and line within
	// this many seconds, spread at random, not within qualify_frequency: a
	// phone counts as offline until then (#3064).
	w.setInt("max_initial_qualify_time", 10)
	if ka := keepAlive(cfg); ka > 0 {
		// CRLF keep-alives on every TCP and TLS connection. Asterisk has
		// one interval for all of them; the trunk that asks for the
		// shortest sets it.
		w.setInt("keep_alive_interval", ka)
	}
	if s.TLSCertID != "" {
		w.blank()
		w.comment("The TLS transport's certificate. A new one changes this line, and the",
			"reload of res_pjsip reads the certificate and key files again.",
			"sha256 "+s.TLSCertID)
	}
	w.blank()
	w.directive("include", FilePJSIPTransport)
	w.directive("include", FilePJSIPACL)
	w.directive("include", FilePJSIPDevices)
	w.directive("include", FilePJSIPTrunks)
	w.directive("include", FilePJSIPMeetings)
	w.blank()
	w.comment("Sections in these files add PJSIP objects. They must not use the names above",
		"(global, dev-, trk-, transport-); custom/README says why.")
	w.directive("tryinclude", CustomDir+"/pjsip*.conf")
	return w
}

func renderTransports(cfg Config) *confWriter {
	w := newConfWriter(FilePJSIPTransport)
	w.comment("", "A reload starts a new transport and takes new external addresses and local",
		"networks. Everything else of a changed or removed transport stays as before",
		"until a restart; a new certificate under the same file name needs none.")
	s := cfg.System
	if about := externalComment(s); about != nil {
		w.comment(about...)
	}
	nat := func() {
		nets := make([]string, 0, len(s.LocalNetworks))
		for _, n := range s.LocalNetworks {
			p := netip.MustParsePrefix(n) // checked by Validate
			nets = append(nets, p.Masked().String())
		}
		nets = append(nets, s.AutomaticLocalNetworks()...)
		sort.Strings(nets)
		for i, n := range nets {
			if i == 0 || nets[i-1] != n {
				w.set("local_net", n)
			}
		}
		if external := s.externalAddress(); external != "" {
			w.set("external_media_address", external)
			w.set("external_signaling_address", external)
		}
	}
	tlsOptions := func(t Transport) {
		if t != TransportTLS {
			return
		}
		w.set("cert_file", s.TLSCertFile)
		w.set("priv_key_file", s.TLSKeyFile)
		// Without a method pjproject speaks TLS 1.0 only. "sslv23" takes
		// every version OpenSSL allows, and the bundled OpenSSL's
		// configuration sets TLS 1.2 as the lowest (decision P27), so the
		// transport speaks TLS 1.2 and 1.3.
		w.set("method", "sslv23")
		// Only ECDHE suites with AEAD for TLS 1.2, the same the server's
		// HTTPS listener takes; OpenSSL's defaults would add CBC suites
		// (#300).
		w.set("cipher", orDefault(s.TLSCiphers, DefaultTLSCiphers))
		// Asterisk checks the certificate of every server it connects to,
		// a trunk's provider above all, against this list and the name it
		// connects to.
		w.setBool("verify_server", true)
		w.set("ca_list_file", orDefault(s.TLSCAFile, DefaultCAFile))
	}
	listener := func(t Transport, l Listener) {
		w.section(TransportName(t))
		w.set("type", "transport")
		w.set("protocol", string(t))
		w.set("bind", net.JoinHostPort(l.Address, fmt.Sprint(l.Port)))
		tlsOptions(t)
		nat()
		if s.IPv6Address != "" {
			// The same listener on IPv6, without the NAT settings: they
			// name IPv4 addresses and would go into Contact and SDP.
			w.section(TransportName6(t))
			w.set("type", "transport")
			w.set("protocol", string(t))
			w.set("bind", net.JoinHostPort(s.IPv6Address, fmt.Sprint(l.Port)))
			tlsOptions(t)
		}
	}
	if s.UDP.Enabled {
		listener(TransportUDP, s.UDP)
	}
	if s.TCP.Enabled {
		listener(TransportTCP, s.TCP)
	}
	if s.TLS.Enabled {
		listener(TransportTLS, s.TLS)
	}
	if s.WebSocket {
		// The WebSocket transport runs on Asterisk's HTTP server; its bind
		// only tells Asterisk the address family.
		w.section(TransportName(TransportWS))
		w.set("type", "transport")
		w.set("protocol", "ws")
		w.set("bind", s.HTTP.Address)
		nat()
	}
	return w
}

func renderDevices(cfg Config) *confWriter {
	w := newConfWriter(FilePJSIPDevices)
	moh := map[string]bool{}
	for _, m := range cfg.MusicOnHold {
		moh[m.Name] = true
	}
	devices := append([]Device(nil), cfg.Devices...)
	sort.Slice(devices, func(i, j int) bool { return devices[i].ID < devices[j].ID })
	for _, d := range devices {
		name := DeviceEndpoint(d.ID)

		w.section(name)
		w.set("type", "endpoint")
		if d.EmergencyOnly {
			// Calls from it never reach the engine: the failsafe passes
			// emergency numbers and refuses the rest.
			w.set("context", FailsafeDeviceContext)
		} else {
			w.set("context", DeviceContext)
		}
		// SIP MESSAGE would otherwise run the call dialplan of "context".
		w.set("message_context", MessageContext)
		if d.WatchesNobody {
			// The empty context: every subscription is refused
			w.set("subscribe_context", MessageContext)
			// and Asterisk ends the ones it had (end-subscriptions.patch)
			w.setBool("allow_subscribe", false)
		} else if d.SubscribeScope != "" {
			w.set("subscribe_context", SubscribeScopeContext(d.SubscribeScope))
		} else {
			w.set("subscribe_context", HintContext)
		}
		// A BLF key of an extension that rings while it is in a call
		// blinks: dialog-info says "early" for in use and ringing.
		w.setBool("notify_early_inuse_ringing", true)
		if s := cfg.System; !d.WebRTC && (s.IPv6Address == "" || d.Transport == TransportWS) {
			w.set("transport", TransportName(d.Transport))
		}
		// A web caller's connection is the WebSocket it registered over;
		// Asterisk finds it from the contact. Forcing the ws transport
		// object instead makes every request Asterisk starts (a call, a
		// qualify OPTIONS) fail. With IPv6 the transport is not named
		// either: pjproject then picks the one of the contact's protocol and
		// address family, so a phone on IPv6 is reached on the IPv6
		// transport.
		w.set("aors", name)
		w.set("auth", name)
		w.set("identify_by", "username")
		if d.DisplayName != "" {
			w.set("callerid", `"`+d.DisplayName+`" <`+d.Extension+`>`)
		} else {
			w.set("callerid", "<"+d.Extension+">")
		}
		w.set("disallow", "all")
		codecs := d.Codecs
		if d.Video && d.WebRTC {
			codecs = append(slices.Clone(codecs), VideoCodecs...)
		}
		w.set("allow", strings.Join(codecs, ","))
		w.set("dtmf_mode", orDefault(d.DTMF, "rfc4733"))
		// Media always runs through Asterisk, so the engine can record,
		// listen in and move calls.
		w.setBool("direct_media", false)
		w.setBool("allow_overlap", false)
		if cfg.System.IPv6Address != "" {
			// RTP on "::", which takes IPv4 and IPv6.
			w.setBool("rtp_ipv6", true)
		}
		mediaAddress(w, cfg.System)
		if d.WebRTC {
			w.setBool("webrtc", true)
			// Without it Asterisk puts its host name into the From of the
			// requests it sends the browser (a qualify OPTIONS, a call). A
			// host name that starts with a digit, as a container's does, is
			// no valid SIP host, and JsSIP drops the request unanswered.
			w.set("from_domain", WebRTCFromDomain)
			// A call whose browser went away for good ends after this long
			// without audio; a network change is over well before.
			w.setInt("rtp_timeout", WebRTCRTPTimeoutSeconds)
			w.setInt("rtp_timeout_hold", WebRTCRTPTimeoutHoldSeconds)
			// The web caller never asks for session timers. Without them
			// Asterisk sends no refresh re-INVITE on its own, which would end
			// the call when it met a socket that is reconnecting.
			w.set("timers", "no")
			// The browser and the apps receive this login. It works only
			// over the server's own socket, which checks their session,
			// not from a SIP client anywhere on the network.
			socketPeersOnly(w, cfg.System.HTTP)
		} else {
			w.setBool("rtp_symmetric", !d.NATOff)
			w.setBool("force_rport", !d.NATOff)
			// A phone on TLS is always reached over the connection it opened,
			// whose server certificate it checked. Asterisk would check the
			// certificate of a phone it connects to itself, and a phone's is
			// signed by its maker or by itself (#110)
			w.setBool("rewrite_contact", d.RewritesContact())
			if d.ICE {
				w.setBool("ice_support", true)
			}
			if from := cfg.System.fromAddress(); from != "" {
				// Contact and Via carry the external address (res_pjsip_nat),
				// From would carry the machine's own: phones show it and
				// call it back (#277).
				w.set("from_domain", from)
			}
		}
		if d.SRTP || d.SRTPOptional {
			w.set("media_encryption", "sdes")
			w.setBool("media_encryption_optimistic", d.SRTPOptional)
		}
		if d.T38 {
			w.setBool("t38_udptl", true)
			w.set("t38_udptl_ec", "redundancy")
			w.setBool("t38_udptl_nat", !d.WebRTC)
		}
		w.set("moh_suggest", orDefault(d.MusicOnHold, "default"))
		// After a transfer the engine tells the phone who it talks to now
		// (CONNECTEDLINE); Asterisk sends that only with P-Asserted-Identity.
		w.setBool("send_pai", true)
		if d.Mailbox != "" {
			w.set("mailboxes", d.Mailbox)
			w.setBool("mwi_subscribe_replaces_unsolicited", true)
		}
		if d.EmergencyOnly {
			w.set("set_var", EmergencyOnlyVar+"=1")
		}
		if d.DoorStation {
			w.set("set_var", DoorStationVar+"=1")
		}
		if d.EmergencyCountry != "" {
			w.set("set_var", fmt.Sprintf("%s=%s", EmergencyCountryVar, d.EmergencyCountry))
		}
		for i, hop := range d.EmergencyRoute {
			w.set("set_var", fmt.Sprintf("%s%d=%s", EmergencyTrunkVar, i+1, hop.Endpoint()))
			if hop.CallerID != "" {
				w.set("set_var", fmt.Sprintf("%s%d=%s", EmergencyCallerIDVar, i+1, hop.CallerID))
			}
		}

		w.section(name)
		w.set("type", "aor")
		max := d.MaxContacts
		if max == 0 {
			max = 1
		}
		if d.PauseRegistration {
			max = 0
		}
		w.setInt("max_contacts", max)
		if d.Transport == TransportTCP || d.Transport == TransportTLS {
			w.setInt("maximum_expiration", StreamRegisterSeconds)
		}
		w.setBool("remove_existing", true)
		w.setBool("remove_unavailable", true)
		w.setInt("qualify_frequency", 60)
		if d.Mailbox != "" {
			w.set("mailboxes", d.Mailbox)
		}

		w.section(name)
		w.set("type", "auth")
		w.set("auth_type", "digest")
		w.set("username", name)
		w.set("password", d.Password)
	}
	renderGuests(w, cfg)
	return w
}

func renderTrunks(cfg Config) *confWriter {
	w := newConfWriter(FilePJSIPTrunks)
	trunks := append([]Trunk(nil), cfg.Trunks...)
	sort.Slice(trunks, func(i, j int) bool { return trunks[i].ID < trunks[j].ID })
	for _, t := range trunks {
		name := TrunkEndpoint(t.ID)
		hasAuth := t.Password != ""

		peer := t.Mode == TrunkPeer

		w.section(name)
		w.set("type", "endpoint")
		w.set("context", TrunkContext)
		w.set("message_context", MessageContext)
		w.set("transport", trunkTransport(cfg.System, t))
		w.set("aors", name)
		if peer {
			// The other system registers and calls with the endpoint's
			// name and the password, like a device: the From user finds
			// the endpoint, and every request is challenged.
			w.set("auth", name)
			w.set("identify_by", "username")
		} else {
			if hasAuth {
				w.set("outbound_auth", name)
			}
			// Only the address (or the registration's line) identifies a
			// trunk. A From user that names the trunk is not enough.
			w.set("identify_by", "ip")
		}
		w.set("disallow", "all")
		w.set("allow", strings.Join(t.Codecs, ","))
		w.set("dtmf_mode", orDefault(t.DTMF, "rfc4733"))
		w.setBool("direct_media", false)
		w.setBool("allow_overlap", false)
		w.setBool("rtp_symmetric", !t.NATOff)
		mediaAddress(w, cfg.System)
		if t.IPv6() {
			// Audio goes the way signalling goes: RTP on "::".
			w.setBool("rtp_ipv6", true)
		}
		w.setBool("force_rport", !t.NATOff)
		w.setBool("rewrite_contact", !t.NATOff)
		// A line hands no call on: the engine declines a provider's transfer
		// (docs/transfers.md). Asterisk refuses it itself with this, also
		// with the server down, and so it does a new connection that asks
		// for the place of a call (refuse-replaces.patch, #2940).
		w.setBool("allow_transfer", false)
		w.setBool("trust_id_inbound", true)
		lineIdentity(w, t)
		if t.OutboundProxy != "" {
			w.set("outbound_proxy", proxyURI(t))
		}
		if t.SendPAI {
			w.setBool("send_pai", true)
			w.setBool("trust_id_outbound", true)
		}
		if t.FromUser != "" {
			w.set("from_user", t.FromUser)
		}
		if d := trunkFromDomain(cfg.System, t); d != "" {
			w.set("from_domain", d)
		}
		if t.SRTP || t.SRTPOptional {
			w.set("media_encryption", "sdes")
			w.setBool("media_encryption_optimistic", t.SRTPOptional)
		}
		if t.T38 {
			w.setBool("t38_udptl", true)
			w.set("t38_udptl_ec", "redundancy")
			w.setBool("t38_udptl_nat", !t.NATOff)
		}
		if t.SessionTimers != "" {
			w.set("timers", t.SessionTimers)
		}
		if t.SessionMinSeconds != 0 {
			w.setInt("timers_min_se", t.SessionMinSeconds)
		}
		if t.SessionExpiresSeconds != 0 {
			w.setInt("timers_sess_expires", t.SessionExpiresSeconds)
		}

		w.section(name)
		w.set("type", "aor")
		if peer {
			// Calls go to where the other system registered from.
			w.setInt("max_contacts", 1)
			w.setBool("remove_existing", true)
			w.setBool("remove_unavailable", true)
		} else {
			w.set("contact", sipURI("", t.Host, t.Port, t.Transport))
		}
		switch {
		case t.QualifySeconds < 0:
			w.setInt("qualify_frequency", 0)
		case t.QualifySeconds > 0:
			w.setInt("qualify_frequency", t.QualifySeconds)
		default:
			w.setInt("qualify_frequency", 60)
		}
		if t.OutboundProxy != "" {
			w.set("outbound_proxy", proxyURI(t))
		}
		if t.SendsLocation {
			renderLocationEndpoint(w, cfg, t, t, name)
		}
		if t.Second != nil && !peer {
			renderSecondEndpoint(w, cfg, t)
		}
		if t.hasForeignEndpoint() {
			out := t
			out.FromUser = ""
			renderOutEndpoint(w, cfg, out, out, ForeignEndpoint(t.ID, false), name, false)
			if t.Second != nil {
				renderOutEndpoint(w, cfg, out, out.atSecond(), ForeignEndpoint(t.ID, true), SecondEndpoint(t.ID), false)
			}
		}

		if peer {
			w.section(name)
			w.set("type", "auth")
			w.set("auth_type", "digest")
			w.set("username", name)
			w.set("password", t.Password)
			// A peer has no address to identify it by.
			continue
		}
		if hasAuth {
			w.section(name)
			w.set("type", "auth")
			w.set("auth_type", "digest")
			w.set("username", orDefault(t.AuthUsername, t.Username))
			w.set("password", t.Password)
			if t.Realm != "" {
				w.set("realm", t.Realm)
			}
		}

		if t.Mode == TrunkRegister {
			w.section(name)
			w.set("type", "registration")
			w.set("transport", trunkTransport(cfg.System, t))
			w.set("outbound_auth", name)
			w.set("server_uri", sipURI(t.ServerUser, t.Host, t.Port, t.Transport))
			w.set("client_uri", sipURI(t.Username, orDefault(t.ClientDomain, orDefault(t.FromDomain, t.Host)), t.ClientPort, ""))
			if t.OutboundProxy != "" {
				w.set("outbound_proxy", proxyURI(t))
			}
			if t.ContactUser != "" {
				w.set("contact_user", t.ContactUser)
			}
			if t.BulkRegistration {
				w.setBool("bulk_number_contact", true)
			}
			if t.RegistrationSeconds != 0 {
				w.setInt("expiration", t.RegistrationSeconds)
			}
			// Keep trying for good: a provider that refuses the login today
			// may take it tomorrow. A timeout or a server error is tried
			// again after a minute. A refused password (401 or 407 to the
			// REGISTER with it) counts as fatal, so it waits five minutes
			// like a 403: some providers block an address after a few
			// refusals (#922).
			w.setInt("retry_interval", 60)
			w.setInt("forbidden_retry_interval", 300)
			w.setInt("fatal_retry_interval", 300)
			w.setBool("auth_rejection_permanent", true)
			w.setInt("max_retries", 1000000)
			// Calls to the registered contact carry the line parameter,
			// which identifies the trunk whatever address they come from.
			w.setBool("line", true)
			w.set("endpoint", name)
			if t.Second != nil && t.SecondRegisters {
				// The same sign-in at the second server, for the same
				// endpoint (#213)
				sec := *t.Second
				at := t.atSecond()
				var since []string
				if !t.SecondSince.IsZero() {
					since = []string{secondSinceComment + t.SecondSince.UTC().Format(time.RFC3339)}
				}
				w.section(SecondRegistration(t.ID), since...)
				w.set("type", "registration")
				w.set("transport", trunkTransport(cfg.System, at))
				w.set("outbound_auth", name)
				w.set("server_uri", sipURI(t.ServerUser, sec.Host, sec.Port, t.Transport))
				w.set("client_uri", sipURI(t.Username, orDefault(t.ClientDomain, orDefault(t.FromDomain, t.Host)), t.ClientPort, ""))
				if sec.OutboundProxy != "" {
					w.set("outbound_proxy", sipURI("", sec.OutboundProxy, sec.OutboundProxyPort, t.Transport)+";lr")
				}
				if t.ContactUser != "" {
					w.set("contact_user", t.ContactUser)
				}
				if t.BulkRegistration {
					w.setBool("bulk_number_contact", true)
				}
				if t.RegistrationSeconds != 0 {
					w.setInt("expiration", t.RegistrationSeconds)
				}
				w.setInt("retry_interval", 60)
				w.setInt("forbidden_retry_interval", 300)
				w.setInt("fatal_retry_interval", 300)
				w.setBool("auth_rejection_permanent", true)
				w.setInt("max_retries", 1000000)
				w.setBool("line", true)
				w.set("endpoint", name)
			}
		}

		for i, matches := range trunkSources(cfg, t) {
			section := name
			if i > 0 {
				section = fmt.Sprintf("%s-match%d", name, i+1)
			}
			w.section(section)
			w.set("type", "identify")
			w.set("endpoint", name)
			for _, m := range matches {
				w.set("match", m)
			}
		}
	}
	return w
}

// trunkSources are the addresses, networks and host names a trunk's calls
// come from, one group per identify object: the host, the outbound proxy,
// the same of the second server, whose calls are the line's also before
// any failover, since providers send from either (#213), and the match
// entries. A host name stands for the addresses it gave (Config.Names), so
// Asterisk asks no name server for them (#2991). A name nobody looked up is an
// object of its own, since Asterisk drops a whole object when
// one name in it has no DNS records (#2656).
func trunkSources(cfg Config, t Trunk) [][]string {
	s := cfg.System
	servers := []string{t.Host}
	if proxySource(s, t.OutboundProxy) {
		servers = append(servers, t.OutboundProxy)
	}
	if t.Second != nil {
		servers = append(servers, t.Second.Host)
		if proxySource(s, t.Second.OutboundProxy) {
			servers = append(servers, t.Second.OutboundProxy)
		}
	}
	seen := map[string]bool{}
	var first, rest []string
	for i, h := range append(servers, t.Match...) {
		if slices.Contains(t.NoSource, h) {
			continue
		}
		from := []string{h}
		if r, ok := cfg.Names[nameKey(h)]; ok {
			from = nil
			for _, a := range r.Sources {
				from = append(from, a.String())
			}
		}
		for _, m := range from {
			if p, err := netip.ParsePrefix(m); err == nil {
				m = p.Masked().String()
			}
			if m == "" || seen[m] || slices.Contains(t.NoSource, m) {
				continue
			}
			seen[m] = true
			if i == 0 {
				first = append(first, m)
			} else {
				rest = append(rest, m)
			}
		}
	}
	sort.Strings(rest)
	rest = append(first, rest...)
	var out [][]string
	addresses := -1
	for _, m := range rest {
		_, notAddr := netip.ParseAddr(m)
		_, notNet := netip.ParsePrefix(m)
		switch {
		case notAddr != nil && notNet != nil:
			out = append(out, []string{m})
		case addresses < 0:
			addresses = len(out)
			out = append(out, []string{m})
		default:
			out[addresses] = append(out[addresses], m)
		}
	}
	return out
}

// proxySource reports whether calls may come from an outbound proxy: not
// from one on this server itself, whose address other requests have too
// (trunkSource). Such a proxy still takes the line's requests.
func proxySource(s System, proxy string) bool {
	var c checker
	c.trunkSource("", proxy, s.HTTP)
	return proxy != "" && len(c.errs) == 0
}

// secondSinceComment starts the comment over a second registration that
// says since when the line runs on its second server.
const secondSinceComment = "on the second server since "

// SecondServersSince reads, from a written pjsip_trunks.conf, the lines
// that run on their second server because the first failed, with since
// when (Trunk.SecondSince), by trunk id.
func SecondServersSince(conf []byte) map[string]time.Time {
	out := map[string]time.Time{}
	var since time.Time
	for _, line := range strings.Split(string(conf), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "; "+secondSinceComment):
			since, _ = time.Parse(time.RFC3339, strings.TrimPrefix(line, "; "+secondSinceComment))
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			name := line[1 : len(line)-1]
			if id, ok := strings.CutPrefix(name, "trk-"); ok && !since.IsZero() {
				if id, ok = strings.CutSuffix(id, "-2"); ok {
					out[id] = since
				}
			}
			since = time.Time{}
		case line != "" && !strings.HasPrefix(line, ";"):
			since = time.Time{}
		}
	}
	return out
}

// lineIdentity writes who the other side of a line is told is on a call, and
// when a silent call is asked about. A bridge goes on telling the other server
// who is there, whose phones show it. A provider keeps the caller ID the call
// went out with, so a change of who is on it here sends it nothing (#2950).
func lineIdentity(w *confWriter, t Trunk) {
	if t.Bridge {
		w.set("set_var", BridgeVar+"=1")
	} else {
		w.set("set_var", NumberKeptVar+"=1")
		w.setBool("send_connected_line", false)
	}
	silence := t.SilenceSeconds
	if silence == 0 && AskSilentLines {
		silence = LineSilenceSeconds
	}
	if silence > 0 {
		w.set("set_var", fmt.Sprintf("%s=%d", LineSilenceVar, silence))
	}
}

// renderSecondEndpoint writes the endpoint and AOR calls out to a line's
// second server take (#213), SecondEndpoint(id): the line's endpoint with
// the second server's address and proxy and the line's own login. Calls
// in from the second server stay the line's own endpoint's (identify).
func renderSecondEndpoint(w *confWriter, cfg Config, t Trunk) {
	name := SecondEndpoint(t.ID)
	at := t.atSecond()
	renderOutEndpoint(w, cfg, t, at, name, name, t.SendPAI)
	if t.SendsLocation {
		renderLocationEndpoint(w, cfg, t, at, name)
	}

	w.section(name)
	w.set("type", "aor")
	w.set("contact", sipURI("", at.Host, at.Port, at.Transport))
	switch {
	case t.QualifySeconds < 0:
		w.setInt("qualify_frequency", 0)
	case t.QualifySeconds > 0:
		w.setInt("qualify_frequency", t.QualifySeconds)
	default:
		w.setInt("qualify_frequency", 60)
	}
	if at.OutboundProxy != "" {
		w.set("outbound_proxy", proxyURI(at))
	}
}

// renderLocationEndpoint writes the endpoint an emergency call that carries the
// caller's location takes to the server of the endpoint called name (#2696).
// Asterisk leaves out an endpoint with this option while its module for
// locations is not loaded, so the line's own endpoints never have it. The
// option names no profile of ours: the location comes with each call. Its
// counterpart geoloc_incoming_call_profile is never written, so Asterisk reads
// no location a caller sends.
func renderLocationEndpoint(w *confWriter, cfg Config, t, at Trunk, name string) {
	renderOutEndpoint(w, cfg, t, at, name+LocationSuffix, name, t.SendPAI)
	w.set("geoloc_outgoing_call_profile", "<prefer_incoming>")
}

// renderOutEndpoint writes an endpoint only calls out take: the line t as it
// reaches its server at, with the contacts of aor.
func renderOutEndpoint(w *confWriter, cfg Config, t, at Trunk, name, aor string, pai bool) {
	w.section(name)
	w.set("type", "endpoint")
	w.set("context", TrunkContext)
	w.set("message_context", MessageContext)
	w.set("transport", trunkTransport(cfg.System, at))
	w.set("aors", aor)
	if t.Password != "" {
		w.set("outbound_auth", TrunkEndpoint(t.ID))
	}
	// Nothing comes in on it: identify points the servers' requests at the
	// line's own endpoint
	w.set("identify_by", "ip")
	w.set("disallow", "all")
	w.set("allow", strings.Join(t.Codecs, ","))
	w.set("dtmf_mode", orDefault(t.DTMF, "rfc4733"))
	w.setBool("direct_media", false)
	w.setBool("allow_overlap", false)
	w.setBool("rtp_symmetric", !t.NATOff)
	mediaAddress(w, cfg.System)
	if at.IPv6() {
		w.setBool("rtp_ipv6", true)
	}
	w.setBool("force_rport", !t.NATOff)
	w.setBool("rewrite_contact", !t.NATOff)
	w.setBool("allow_transfer", false)
	w.setBool("trust_id_inbound", true)
	lineIdentity(w, t)
	if at.OutboundProxy != "" {
		w.set("outbound_proxy", proxyURI(at))
	}
	if pai {
		w.setBool("send_pai", true)
		w.setBool("trust_id_outbound", true)
	}
	if t.FromUser != "" {
		w.set("from_user", t.FromUser)
	}
	if d := trunkFromDomain(cfg.System, at); d != "" {
		w.set("from_domain", d)
	}
	if t.SRTP || t.SRTPOptional {
		w.set("media_encryption", "sdes")
		w.setBool("media_encryption_optimistic", t.SRTPOptional)
	}
	if t.T38 {
		w.setBool("t38_udptl", true)
		w.set("t38_udptl_ec", "redundancy")
		w.setBool("t38_udptl_nat", !t.NATOff)
	}
	if t.SessionTimers != "" {
		w.set("timers", t.SessionTimers)
	}
	if t.SessionMinSeconds != 0 {
		w.setInt("timers_min_se", t.SessionMinSeconds)
	}
	if t.SessionExpiresSeconds != 0 {
		w.setInt("timers_sess_expires", t.SessionExpiresSeconds)
	}
}

// trunkFromDomain is the domain in From and P-Asserted-Identity of what a
// line sends. A line without one of its own gets the external address, or
// the server's own public one (fromAddress): the
// NAT settings change Contact, Via and the SDP, and Asterisk would put the
// machine's private address into these two (#277 for phones, #156 for
// lines). A provider in the local networks, a bridge and a line over IPv6
// keep what they had.
func trunkFromDomain(s System, t Trunk) string {
	if t.FromDomain != "" || t.Bridge || t.Mode == TrunkPeer || t.IPv6() || t.NameLocal || s.local(t.nextHop()) {
		return t.FromDomain
	}
	return s.fromAddress()
}

// trunkTransport names the transport a trunk's requests leave on: the
// IPv6 one when it reaches its next hop over IPv6 and the IPv6 transports
// exist. A listener bound to one IPv6 address (no IPv6Address) is itself
// the IPv6 transport.
func trunkTransport(s System, t Trunk) string {
	if t.IPv6() && s.IPv6Address != "" {
		return TransportName6(t.Transport)
	}
	return TransportName(t.Transport)
}

// proxyURI is the trunk's outbound proxy as a loose-routing SIP URI.
func proxyURI(t Trunk) string {
	return sipURI("", t.OutboundProxy, t.OutboundProxyPort, t.Transport) + ";lr"
}

// Address is where calls go out to over the line, or over its second server: the
// contact its endpoint has. "" for a line whose other side signs in here.
func (t Trunk) Address(second bool) string {
	if second {
		if t.Second == nil {
			return ""
		}
		t = t.atSecond()
	}
	if t.Mode == TrunkPeer || t.Host == "" {
		return ""
	}
	return sipURI("", t.Host, t.Port, t.Transport)
}

// sipURI builds "sip:[user@]host[:port][;transport=x]".
func sipURI(user, host string, port int, t Transport) string {
	h := host
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		h = "[" + host + "]"
	}
	if port != 0 {
		h = net.JoinHostPort(host, fmt.Sprint(port))
	}
	u := "sip:"
	if user != "" {
		u += user + "@"
	}
	u += h
	if t == TransportTCP || t == TransportTLS {
		u += ";transport=" + string(t)
	}
	return u
}

func renderRTP(cfg Config) *confWriter {
	w := newConfWriter(FileRTP)
	s := cfg.System
	w.section("general")
	w.setInt("rtpstart", s.RTPPortStart)
	w.setInt("rtpend", s.RTPPortEnd)
	w.setBool("strictrtp", true)
	w.setBool("icesupport", true)
	for _, ip := range s.notOffered() {
		w.set("ice_deny", netip.PrefixFrom(ip, ip.BitLen()).String())
	}
	if s.STUNServer != "" {
		w.set("stunaddr", s.STUNServer)
	}
	if s.TURNServer != "" {
		w.set("turnaddr", s.TURNServer)
		w.set("turnusername", s.TURNUsername)
		w.set("turnpassword", s.TURNPassword)
	}
	if len(s.ICEHostCandidates) > 0 {
		// Asterisk offers the public address in place of the local one in
		// its ICE candidates.
		w.section("ice_host_candidates")
		for _, h := range s.ICEHostCandidates {
			v := h.Public
			if h.KeepLocal {
				v += ",include_local_address"
			}
			w.obj(h.Local, v)
		}
	}
	return w
}

// notOffered are the closed addresses that no setting names. Asterisk checks a
// pair of ICEHostCandidates by its public address.
func (s System) notOffered() []netip.Addr {
	named := []string{s.MediaAddress, s.ExternalAddress}
	for _, h := range s.ICEHostCandidates {
		named = append(named, h.Local, h.Public)
	}
	return slices.DeleteFunc(slices.Clone(s.ClosedAddresses), func(ip netip.Addr) bool {
		return ip == s.PublicAddress || ip == s.ExternalIP || slices.ContainsFunc(named, func(n string) bool {
			a, err := netip.ParseAddr(n)
			return err == nil && a.Unmap() == ip
		})
	})
}

// renderACL writes the address list of every SIP request. Asterisk reads
// the rules in order and the last that holds the address decides, so the
// networks to permit come after those to deny.
func renderACL(cfg Config) *confWriter {
	w := newConfWriter(FilePJSIPACL)
	w.comment("", "Addresses whose SIP requests Asterisk refuses with 403 before anything else,",
		"from NeoPBX's address list (docs/security.md). The last rule that holds an",
		"address decides, so the permitted networks come last.")
	if len(cfg.ACL.Deny) == 0 {
		return w
	}
	w.section(ACLName)
	w.set("type", "acl")
	for _, n := range sortedNetworks(cfg.ACL.Deny) {
		w.set("deny", n)
	}
	for _, n := range sortedNetworks(cfg.ACL.Permit) {
		w.set("permit", n)
	}
	return w
}

// sortedNetworks returns the networks in canonical form, sorted, without
// duplicates.
func sortedNetworks(list []string) []string {
	seen := map[netip.Prefix]bool{}
	var ps []netip.Prefix
	for _, s := range list {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		p = p.Masked()
		if !seen[p] {
			seen[p] = true
			ps = append(ps, p)
		}
	}
	sort.Slice(ps, func(i, j int) bool {
		if c := ps[i].Addr().Compare(ps[j].Addr()); c != 0 {
			return c < 0
		}
		return ps[i].Bits() < ps[j].Bits()
	})
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return out
}

// renderManager writes the manager interface: off, or on the HTTP
// server's address with one user that reads the security events and may
// send the actions of the call class, of which FAXSessions and FAXSession
// tell how far a running fax got.
func renderManager(cfg Config) *confWriter {
	w := newConfWriter(FileManager)
	s := cfg.System
	w.section("general")
	if s.AMI.Port == 0 {
		w.comment("The manager interface (AMI) is off. NeoPBX uses ARI.")
		w.setBool("enabled", false)
		w.setBool("webenabled", false)
		return w
	}
	w.comment("Only NeoPBX's server reads Asterisk's security events and the state of running faxes here.",
		"Calls go through ARI.")
	w.setBool("enabled", true)
	w.setBool("webenabled", false)
	w.set("bindaddr", s.HTTP.Address)
	w.setInt("port", s.AMI.Port)
	w.setBool("displayconnects", false)
	// A server that starts again logs in while Asterisk may still hold
	// the old connection.
	w.setBool("allowmultiplelogin", true)
	w.setInt("authtimeout", 5)
	w.setInt("authlimit", 5)
	w.section(AMIUser)
	w.set("secret", s.AMI.Secret)
	w.set("read", "security")
	// The user may send Login, Logoff and Ping, which need no class, and
	// the actions of the call class: res_fax's FAXSessions and FAXSession
	// need it, and they are the only place a running fax's page is known
	// (docs/fax.md). Asterisk lets a user run an action when it holds any
	// one of the action's classes, so the class also allows Hangup,
	// Redirect, Setvar and Getvar on channels; Originate, Command and the
	// other classes stay refused (docs/security.md). The server's ARI user
	// can do all of that already, from the same address.
	w.set("write", "call")
	return w
}

func renderHTTP(cfg Config) *confWriter {
	w := newConfWriter(FileHTTP)
	s := cfg.System
	w.comment("", "Carries ARI and the WebSocket transport. NeoPBX's server is its only client.")
	w.section("general")
	w.setBool("enabled", true)
	w.set("bindaddr", s.HTTP.Address)
	w.setInt("bindport", s.HTTP.Port)
	w.set("servername", "NeoPBX")
	w.setBool("enable_static", false)
	w.setBool("enable_status", false)
	return w
}

func renderARI(cfg Config) *confWriter {
	w := newConfWriter(FileARI)
	w.section("general")
	w.setBool("enabled", true)
	w.setBool("pretty", false)
	w.section(ARIUser)
	w.set("type", "user")
	w.setBool("read_only", false)
	w.set("password", cfg.System.ARIPassword)
	w.set("password_format", "plain")
	return w
}

func renderMusicOnHold(cfg Config) *confWriter {
	w := newConfWriter(FileMusicOnHold)
	classes := append([]MusicOnHoldClass(nil), cfg.MusicOnHold...)
	sort.Slice(classes, func(i, j int) bool { return classes[i].Name < classes[j].Name })
	for _, m := range classes {
		w.section(m.Name)
		if m.Revision != "" {
			w.comment("files " + m.Revision)
		}
		w.set("mode", "files")
		w.set("directory", m.Directory)
		w.set("sort", orDefault(m.Sort, "random"))
	}
	w.blank()
	w.comment("Sections in these files add classes.")
	w.directive("tryinclude", CustomDir+"/musiconhold*.conf")
	return w
}

// renderCDR turns Asterisk's call records off: the call engine keeps its own
// call journal.
func renderCDR(Config) *confWriter {
	w := newConfWriter(FileCDR)
	w.comment("", "The call engine keeps its own call journal, so Asterisk's is off.")
	w.section("general")
	w.setBool("enable", false)
	return w
}

// renderCEL turns Asterisk's channel event log off for the same reason.
func renderCEL(Config) *confWriter {
	w := newConfWriter(FileCEL)
	w.comment("", "The call engine keeps its own call journal, so Asterisk's event log is off.")
	w.section("general")
	w.setBool("enable", false)
	return w
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// keepAlive is the shortest CRLF keep-alive interval a trunk asks for, 0
// for none.
func keepAlive(cfg Config) int {
	ka := 0
	for _, t := range cfg.Trunks {
		if t.KeepAliveSeconds > 0 && (ka == 0 || t.KeepAliveSeconds < ka) {
			ka = t.KeepAliveSeconds
		}
	}
	return ka
}

// DefaultTLSCiphers are the TLS 1.2 suites of the TLS transport: ECDHE
// with AEAD, for RSA and ECDSA keys, the suites Go's HTTPS listener takes
// (#300).
const DefaultTLSCiphers = "ECDHE-ECDSA-AES128-GCM-SHA256,ECDHE-RSA-AES128-GCM-SHA256,ECDHE-ECDSA-AES256-GCM-SHA384," +
	"ECDHE-RSA-AES256-GCM-SHA384,ECDHE-ECDSA-CHACHA20-POLY1305,ECDHE-RSA-CHACHA20-POLY1305"

// mediaAddress binds an endpoint's audio to System.MediaAddress when one
// is set (#278).
func mediaAddress(w *confWriter, s System) {
	if s.MediaAddress == "" {
		return
	}
	w.set("media_address", s.MediaAddress)
	w.setBool("bind_rtp_to_media_address", true)
	if ip, err := netip.ParseAddr(s.MediaAddress); err == nil && ip.Is6() {
		w.setBool("rtp_ipv6", true)
	}
}
