package astconf

import (
	"fmt"
	"strings"
	"testing"
)

// endpointOptions returns the values of one option in every endpoint
// section of a PJSIP file, keyed by section name. An endpoint without the
// option is there with no values.
func endpointOptions(t *testing.T, file []byte, option string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	section, isEndpoint := "", false
	for _, l := range parseConf(t, file) {
		switch {
		case l.Name == "[]":
			section, isEndpoint = l.Section, false
		case l.Name == "type":
			isEndpoint = l.Value == "endpoint"
			if isEndpoint {
				out[section] = out[section][:0:0]
			}
		case isEndpoint && l.Name == option:
			out[section] = append(out[section], l.Value)
		}
	}
	return out
}

// TestMessagesNeverReachTheCallDialplan checks #57: every endpoint sends
// SIP MESSAGE to a context without extensions, never to its call context.
func TestMessagesNeverReachTheCallDialplan(t *testing.T) {
	files := renderSample(t, nil)
	for _, f := range []string{FilePJSIPDevices, FilePJSIPTrunks} {
		got := endpointOptions(t, files[f], "message_context")
		if len(got) == 0 {
			t.Fatalf("%s: no endpoints", f)
		}
		for ep, v := range got {
			if len(v) != 1 || v[0] != MessageContext {
				t.Errorf("%s: endpoint %s has message_context %v, want %s", f, ep, v, MessageContext)
			}
		}
	}
	ext := string(files[FileExtensions])
	i := strings.Index(ext, "["+MessageContext+"]")
	if i < 0 {
		t.Fatalf("extensions.conf has no [%s]", MessageContext)
	}
	rest := ext[i+len(MessageContext)+2:]
	if j := strings.Index(rest, "\n["); j >= 0 {
		rest = rest[:j]
	}
	for _, l := range parseConf(t, []byte(rest)) {
		if l.Name != "#" {
			t.Errorf("[%s] holds %q; it must stay empty", MessageContext, l.Name+" "+l.Value)
		}
	}
}

// sectionOptions returns the options of the first section with the name,
// as name to values.
func sectionOptions(t *testing.T, file []byte, name string) map[string][]string {
	t.Helper()
	var out map[string][]string
	section := ""
	for _, l := range parseConf(t, file) {
		if l.Name == "[]" {
			if out != nil && section == name {
				break
			}
			section = l.Section
			if section == name {
				out = map[string][]string{}
			}
			continue
		}
		if out != nil && section == name {
			out[l.Name] = append(out[l.Name], l.Value)
		}
	}
	return out
}

// TestTLSTransportSpeaksTLS12AndVerifiesServers checks #58 and #59: the
// TLS transport names method sslv23, which with the bundled OpenSSL's
// configuration means TLS 1.2 and 1.3 (pjproject's default is TLS 1.0 only),
// checks the certificate of every server it connects to, and always has a
// list of certificate authorities.
func TestTLSTransportSpeaksTLS12AndVerifiesServers(t *testing.T) {
	for _, tc := range []struct {
		name, caFile, want string
	}{
		{"system list", "", DefaultCAFile},
		{"own list", "/etc/neopbx/tls/ca.pem", "/etc/neopbx/tls/ca.pem"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := renderSample(t, func(c *Config) { c.System.TLSCAFile = tc.caFile })
			o := sectionOptions(t, files[FilePJSIPTransport], TransportName(TransportTLS))
			if o == nil {
				t.Fatal("no TLS transport")
			}
			for opt, want := range map[string]string{
				"method":        "sslv23",
				"verify_server": "yes",
				"ca_list_file":  tc.want,
			} {
				if v := o[opt]; len(v) != 1 || v[0] != want {
					t.Errorf("%s = %v, want %s", opt, v, want)
				}
			}
		})
	}
}

// fieldErrors returns the fields Validate complains about.
func fieldErrors(t *testing.T, cfg Config) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := Validate(cfg)
	if err == nil {
		return out
	}
	ve, ok := err.(ValidationError)
	if !ok {
		t.Fatalf("got %v, want a ValidationError", err)
	}
	for _, e := range ve {
		out[e.Field] = e.Problem
	}
	return out
}

// TestHTTPServerStaysOnLoopback checks #62: ARI's HTTP server binds to a
// loopback address, or to a private one only when that is asked for.
func TestHTTPServerStaysOnLoopback(t *testing.T) {
	for _, tc := range []struct {
		addr    string
		private bool
		ok      bool
	}{
		{"127.0.0.1", false, true},
		{"127.0.0.2", false, true},
		{"::1", false, true},
		{"0.0.0.0", false, false},
		{"::", false, false},
		{"203.0.113.10", false, false},
		{"192.168.1.10", false, false},
		{"::ffff:127.0.0.1", false, true},
		{"192.168.1.10", true, true},
		{"10.0.0.5", true, true},
		{"fd00::5", true, true},
		{"0.0.0.0", true, false},
		{"::", true, false},
		{"203.0.113.10", true, false},
		{"169.254.1.1", true, false},
	} {
		cfg := sampleConfig()
		cfg.System.HTTP.Address = tc.addr
		cfg.System.HTTP.AllowPrivateAddress = tc.private
		_, refused := fieldErrors(t, cfg)["system.http.address"]
		if refused == tc.ok {
			t.Errorf("address %s, private allowed %v: refused %v", tc.addr, tc.private, refused)
		}
	}
}

// TestTrunkSourcesNameOneProvider checks #63: a trunk's host and match
// entries cannot cover the loopback address the web callers come from,
// catch-all or very wide networks, or addresses no provider sends from.
func TestTrunkSourcesNameOneProvider(t *testing.T) {
	refused := []string{
		"127.0.0.1", "127.0.0.0/8", "127.1.2.3", "::1", "0.0.0.0", "::", "0.0.0.0/0", "::/0",
		"10.0.0.0/8", "198.51.0.0/15", "2001:db8::/31", "169.254.10.1", "fe80::1", "224.0.0.1",
		"ff02::1", "255.255.255.255", "::ffff:198.51.100.7", "localhost", "pbx.localhost",
		"LOCALHOST.",
	}
	accepted := []string{
		"198.51.100.7", "198.51.0.0/16", "2001:db8::/32", "2001:db8::7", "sip.example.com",
		"10.1.2.3", "192.168.1.0/24",
	}
	for _, v := range refused {
		for _, where := range []string{"host", "match"} {
			cfg := sampleConfig()
			field := "trunks[0].host"
			if where == "host" {
				if strings.Contains(v, "/") {
					continue // a host is never a network
				}
				cfg.Trunks[0].Host = v
			} else {
				cfg.Trunks[0].Match = []string{v}
				field = "trunks[0].match[0]"
			}
			if _, ok := fieldErrors(t, cfg)[field]; !ok {
				t.Errorf("%s %q was accepted", where, v)
			}
		}
	}
	for _, v := range accepted {
		cfg := sampleConfig()
		cfg.Trunks[0].Match = []string{v}
		if errs := fieldErrors(t, cfg); len(errs) > 0 {
			t.Errorf("match %q was refused: %v", v, errs)
		}
	}
	// A private HTTP address must not be inside a trunk's networks.
	cfg := sampleConfig()
	cfg.System.HTTP.Address, cfg.System.HTTP.AllowPrivateAddress = "192.168.1.10", true
	cfg.Trunks[0].Match = []string{"192.168.0.0/16"}
	if _, ok := fieldErrors(t, cfg)["trunks[0].match[0]"]; !ok {
		t.Error("a trunk network that holds the HTTP server's address was accepted")
	}
}

// TestDevicesAreFoundBeforeTrunks checks the second half of #63: the From
// user is looked at before the address, so a request that names a device is
// challenged even when it comes from a trunk's address.
func TestDevicesAreFoundBeforeTrunks(t *testing.T) {
	o := sectionOptions(t, renderSample(t, nil)[FilePJSIP], "global")
	if v := o["endpoint_identifier_order"]; len(v) != 1 || v[0] != "username,ip" {
		t.Errorf("endpoint_identifier_order = %v", v)
	}
}

// manyDevices adds n devices with 40-character ids and returns their ids.
func manyDevices(cfg *Config, n int) []string {
	ids := make([]string, n)
	for i := range ids {
		id := fmt.Sprintf("%040d", i)
		ids[i] = id
		cfg.Devices = append(cfg.Devices, Device{ID: id, Extension: "200", Password: "test-only-device-password",
			Transport: TransportUDP, Codecs: []string{"alaw"}})
	}
	return ids
}

// TestRingListsStayShortEnoughForAsterisk checks #64: Validate refuses more
// fallback or hint devices than one dialplan line holds, the most it takes
// renders lines Asterisk reads, and the writer refuses any longer line.
func TestRingListsStayShortEnoughForAsterisk(t *testing.T) {
	cfg := sampleConfig()
	ids := manyDevices(&cfg, MaxRingDevices+1)
	cfg.InboundFallback.DeviceIDs = ids
	cfg.Hints = append(cfg.Hints, Hint{Extension: "200", DeviceIDs: ids, Presence: true})
	errs := fieldErrors(t, cfg)
	for _, f := range []string{"inbound_fallback.device_ids", "hints[2].device_ids"} {
		if _, ok := errs[f]; !ok {
			t.Errorf("%d devices on %s were accepted", len(ids), f)
		}
	}

	cfg.InboundFallback.DeviceIDs = ids[:MaxRingDevices]
	cfg.Hints[2].DeviceIDs = ids[:MaxRingDevices]
	cfg.InboundFallback.Number = "+491713920023"
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files.Names() {
		for i, l := range strings.Split(string(files[name]), "\n") {
			// Asterisk reads a line of at most 8190 bytes with its newline.
			if len(l)+1 > 8190 {
				t.Errorf("%s line %d has %d bytes", name, i+1, len(l))
			}
		}
	}

	w := newConfWriter("test.conf")
	w.dialplan("exten => s,1,Dial(" + strings.Repeat("PJSIP/x&", 1100) + ")")
	if _, err := w.bytes(); err == nil {
		t.Error("the writer took a dialplan line longer than Asterisk reads")
	}
	w = newConfWriter("test.conf")
	w.set("match", strings.Repeat("a", 8200))
	if _, err := w.bytes(); err == nil {
		t.Error("the writer took an option line longer than Asterisk reads")
	}
}

// TestFallbackNumberIsNotAnOwnNumber checks #65: the inbound fallback may
// not dial one of the trunks' own numbers, in any of its usual forms.
func TestFallbackNumberIsNotAnOwnNumber(t *testing.T) {
	for _, n := range []string{"+493023125100", "00493023125100", "493023125100", "03023125100", "+493023125200", "03023125200"} {
		cfg := sampleConfig()
		cfg.InboundFallback.Number = n
		if _, ok := fieldErrors(t, cfg)["inbound_fallback.number"]; !ok {
			t.Errorf("fallback number %s, a trunk's own number, was accepted", n)
		}
	}
	for _, n := range []string{"+491713920023", "01713920023", "23125100", "+493023125199", "+49302312510"} {
		cfg := sampleConfig()
		cfg.InboundFallback.Number = n
		if errs := fieldErrors(t, cfg); len(errs) > 0 {
			t.Errorf("fallback number %s was refused: %v", n, errs)
		}
	}
}

// entryCheck begins every entry into the engine: the dialled string's
// ASCII test, the first step of its UTF-8 check (#1933).
var entryCheck = "GotoIf(" + utf8ASCII("${EXTEN}") + "?" + pjsipNext + ":"

// TestEveryEngineEntryChecksUTF8 (review #1935 finding 4): every entry that
// runs Stasis for a device or a trunk calls the UTF-8 check first, so a
// re-recorded golden cannot drop it from one entry unseen.
func TestEveryEngineEntryChecksUTF8(t *testing.T) {
	ext := string(renderSample(t, nil)[FileExtensions])
	gosub := "Gosub(" + UTF8CheckContext + ",s,1)"
	entries := 0
	// Walk each extension block (exten => ... up to the next exten => or
	// section header) and check that one running a device or trunk Stasis
	// also calls the check.
	var block strings.Builder
	check := func(b string) {
		if !strings.Contains(b, "Stasis("+ARIApplication+",device)") && !strings.Contains(b, "Stasis("+ARIApplication+",trunk)") {
			return
		}
		entries++
		if !strings.Contains(b, gosub) {
			t.Errorf("an entry runs Stasis for the engine without %s:\n%s", gosub, b)
		}
	}
	for _, line := range strings.Split(ext, "\n") {
		if strings.HasPrefix(line, "exten => ") || strings.HasPrefix(line, "[") {
			check(block.String())
			block.Reset()
		}
		block.WriteString(line + "\n")
	}
	check(block.String())
	if entries < 2 {
		t.Errorf("checked %d device/trunk entries, want at least the device and trunk patterns", entries)
	}
	// A bad string on the trunk entry is refused at once, never handed to
	// the inbound failsafe, which rings the fallback (#1935 review).
	trunks := ext[strings.Index(ext, "["+TrunkContext+"]"):]
	trunks = trunks[:strings.Index(trunks[1:], "\n[")+1]
	if strings.Count(trunks, "n(bad),Log(") == 0 || strings.Contains(trunks, "n(bad),Log(NOTICE,"+refusalLog+")\n same => n,Goto(") {
		t.Errorf("the trunk entry does not hang up a bad string at once:\n%s", trunks)
	}
	if !strings.Contains(trunks, "Log(NOTICE,"+refusalLog+")\n same => n,Hangup(1)") {
		t.Errorf("the trunk entry's bad path is not Hangup(1):\n%s", trunks)
	}
	// The tests read every byte above 0x7F, from 0x80 on: a string whose
	// only high byte is 0x80 must not pass as ASCII. The dialled string's
	// first step goes to bad when the quick check finds it bad; a Call-ID
	// with any such byte goes to bad (#1935 recheck).
	dialled := "GotoIf($[${LEN(${FILTER(\\x80-\\xff,${EXTEN})})} = 0]?${IF($[\"${CHANNEL(channeltype)}\" = \"PJSIP\"]?callid:enter)}:${IF($[${REGEX(\"^.*$\" ${EXTEN})}]?letters:bad)})"
	callID := " same => n(callid),GotoIf($[${LEN(${FILTER(\\x80-\\xff,${CHANNEL(pjsip,call-id)})})} = 0]?%s:bad)"
	// A line's call goes on to who calls (#2909), a device's to Stasis
	next := map[string]string{DeviceContext: "enter", TrunkContext: "caller"}
	for _, ctx := range []string{DeviceContext, TrunkContext} {
		sec := ext[strings.Index(ext, "["+ctx+"]"):]
		sec = sec[:strings.Index(sec[1:], "\n[")+1]
		// The trunk entry cuts the caller number first (#1944), so its
		// Stasis step has its own label
		n := strings.Count(sec, "same => n(enter),Stasis(") + strings.Count(sec, "same => n(stasis),Stasis(")
		if n == 0 || strings.Count(sec, ",1,"+dialled+"\n") != n || strings.Count(sec, fmt.Sprintf(callID, next[ctx])+"\n") != n {
			t.Errorf("%s: not every entry reads the dialled string and the Call-ID from 0x80 on:\n%s", ctx, sec)
		}
	}
}

// TestContactUserReachesTheEngine checks #34: calls to a registered
// contact carry its user as the extension, so a contact user the number
// pattern does not match gets an entry of its own in the trunks' context.
func TestContactUserReachesTheEngine(t *testing.T) {
	for _, tc := range []struct {
		user  string
		entry bool // an entry of its own; false: the pattern matches it
	}{
		{"23125100", false}, {"+493023125100", false}, {"1234567e0", false},
		{"inbound-calls", true}, {"Line1", true}, {".1", true},
	} {
		files := renderSample(t, func(c *Config) { c.Trunks[1].ContactUser = tc.user })
		ext := string(files[FileExtensions])
		has := strings.Contains(ext, "exten => "+tc.user+",1,"+entryCheck)
		if has != tc.entry {
			t.Errorf("contact user %q: entry %v, want %v", tc.user, has, tc.entry)
		}
	}
	// "s" is the entry for calls without a number already.
	files := renderSample(t, func(c *Config) { c.Trunks[1].ContactUser = "s" })
	if n := strings.Count(string(files[FileExtensions]), "exten => s,1,"+entryCheck); n != 1 {
		t.Errorf("contact user s: %d entries", n)
	}
	// Two trunks whose users differ only in dashes share one entry, which
	// Asterisk would otherwise refuse as a duplicate.
	files = renderSample(t, func(c *Config) {
		c.Trunks[1].ContactUser = "inbound-calls"
		c.Trunks = append(c.Trunks, Trunk{ID: "t5", Mode: TrunkRegister, Host: "198.51.100.9", Transport: TransportUDP,
			Username: "u", Password: "test-only-secret", ContactUser: "inboundcalls", Codecs: []string{"alaw"}})
	})
	if n := strings.Count(string(files[FileExtensions]), " same => n(stasis),Stasis(neopbx,trunk)"); n != 3 {
		t.Errorf("%d trunk entries, want 3 (pattern, s, inbound-calls)", n)
	}
	for _, u := range []string{"_X.", "h", "t", "T", "i", "---"} {
		cfg := sampleConfig()
		cfg.Trunks[1].ContactUser = u
		if _, ok := fieldErrors(t, cfg)["trunks[1].contact_user"]; !ok {
			t.Errorf("contact user %q was accepted", u)
		}
	}
}

// TestEmergencyTrunkCarriesTheCallerID checks #35 as decision P42 has
// it: an emergency trunk an admin chose that replaces the From user needs
// P-Asserted-Identity for the caller ID; a trunk the route adds by itself
// never makes the configuration invalid, wherever it stands.
func TestEmergencyTrunkCarriesTheCallerID(t *testing.T) {
	cfg := sampleConfig()
	cfg.Trunks[1].SendPAI = false // t1, the chosen emergency trunk, sets from_user
	if _, ok := fieldErrors(t, cfg)["emergency.route[0].trunk_id"]; !ok {
		t.Error("a chosen emergency trunk with from_user and without send_pai was accepted")
	}
	cfg.Emergency.Route = []EmergencyHop{{TrunkID: "t2"}, {TrunkID: "t1", CallerID: "+493023125100", Chosen: true}}
	if _, ok := fieldErrors(t, cfg)["emergency.route[1].trunk_id"]; !ok {
		t.Error("a chosen emergency trunk later in the route with from_user and without send_pai was accepted")
	}
	cfg.Devices[2].EmergencyRoute = []EmergencyHop{{TrunkID: "t1", Chosen: true}}
	if _, ok := fieldErrors(t, cfg)["devices[2].emergency_route[0].trunk_id"]; !ok {
		t.Error("a department's chosen emergency trunk with from_user and without send_pai was accepted")
	}
	cfg.Trunks[1].FromUser = ""
	if errs := fieldErrors(t, cfg); len(errs) > 0 {
		t.Errorf("an emergency trunk without from_user was refused: %v", errs)
	}

	// The automatic route: the same trunk first and nothing chosen.
	cfg = sampleConfig()
	cfg.Trunks[1].SendPAI = false
	cfg.Emergency.Route = []EmergencyHop{{TrunkID: "t1", CallerID: "+493023125100"}, {TrunkID: "t2"}}
	cfg.Devices[2].EmergencyRoute = []EmergencyHop{{TrunkID: "t1"}}
	if errs := fieldErrors(t, cfg); len(errs) > 0 {
		t.Errorf("an automatic route through a trunk with from_user was refused: %v", errs)
	}
	if got := FirstHopWithoutCallerID(cfg.Emergency.Route, cfg.Trunks); got != "t1" {
		t.Errorf("the first trunk without the caller ID is %q, want t1", got)
	}
	if got := FirstHopWithoutCallerID(cfg.Emergency.Route[1:], cfg.Trunks); got != "" {
		t.Errorf("a route whose first trunk carries the caller ID warns about %q", got)
	}
}

// Every trunk entry cuts the caller number before Stasis, so the engine
// can read a number with bytes that are not ASCII after it (#1944); the
// device entry, whose caller number is the device's own, does not.
func TestEveryTrunkEntryCutsTheCallerNumber(t *testing.T) {
	files := renderSample(t, func(c *Config) { c.Trunks[1].ContactUser = "inbound-calls" })
	ext := string(files[FileExtensions])
	trunk, _, _ := strings.Cut(ext[strings.Index(ext, "["+TrunkContext+"]"):], "\n\n")
	device, _, _ := strings.Cut(ext[strings.Index(ext, "["+DeviceContext+"]"):], "\n\n")
	entries := strings.Count(trunk, " same => n(stasis),Stasis(neopbx,trunk)")
	if entries == 0 || strings.Count(trunk, " same => n,Gosub("+CallerNumberContext+",s,1)") != entries ||
		strings.Count(trunk, " same => n(enter),GotoIf("+utf8ASCII("${CALLERID(num)}")+"?stasis)") != entries {
		t.Errorf("not every trunk entry cuts the caller number:\n%s", trunk)
	}
	if strings.Contains(device, CallerNumberContext) {
		t.Errorf("the device entry cuts the caller number:\n%s", device)
	}
	if !strings.Contains(ext, "["+CallerNumberContext+"]") {
		t.Error("no caller number context")
	}
}

// A registration for a block of numbers has no user in its contact and
// belongs to a line that registers (#211).
func TestABlockRegistrationNeedsARegisteringLineWithoutContactUser(t *testing.T) {
	block := func(edit func(*Trunk)) map[string]string {
		cfg := sampleConfig()
		for i := range cfg.Trunks {
			if cfg.Trunks[i].BulkRegistration {
				cfg.Trunks = []Trunk{cfg.Trunks[i]}
				edit(&cfg.Trunks[0])
				return fieldErrors(t, cfg)
			}
		}
		t.Fatal("the sample has no line for a block of numbers")
		return nil
	}
	if _, ok := block(func(tr *Trunk) { tr.ContactUser = "block" })["trunks[0].contact_user"]; !ok {
		t.Error("a contact user next to a block registration passes")
	}
	if _, ok := block(func(tr *Trunk) { tr.Mode = TrunkAddress })["trunks[0].bulk_registration"]; !ok {
		t.Error("a block registration on a line that does not register passes")
	}
}
