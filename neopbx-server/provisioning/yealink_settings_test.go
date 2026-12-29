package provisioning

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// yealinkGuide is what Yealink's documents say each model takes, written
// down apart from the catalog and the driver: the account and line key
// ranges ("X is the account ID", "X is the line key ID"), the expansion
// module ranges ("X is the expansion module ID, Y is the EXT key ID"),
// the codecs ("Supported Audio Codecs" per phone model) and the name of
// the language parameter. Administrator's Guide V86.60 for every model it
// covers, V83.10 for the T54S and T52S and for the firmware 83 line of the
// T48G, T46G, T42G, T41P and T29G.
type yealinkGuideModel struct {
	accounts, lineKeys  int
	modules, moduleKeys int
	codecs              []string
	staticLang          bool
}

var (
	ylCodecsFull = []string{"g722", "pcma", "pcmu", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "opus", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}
	// T48G/T46G/T42G/T41P/T29G: no Opus
	ylCodecsG = []string{"g722", "pcma", "pcmu", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}
	// W70B: one iLBC setting, no G.723
	ylCodecsDECT = []string{"g722", "pcma", "pcmu", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "opus", "ilbc"}
	// T56A, T58V on firmware 83: one iLBC setting
	ylCodecs83Android = []string{"g722", "pcma", "pcmu", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "opus", "ilbc"}
	// T40P/T40G/T23P/T23G/T21(P) E2/T19(P) E2: no G.723
	ylCodecsE2 = []string{"g722", "pcma", "pcmu", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "opus", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}
)

var yealinkGuide = map[string]yealinkGuideModel{
	// The conference phones: one account; line keys on the CP925 and
	// CP935W only (V86.60, "X is the line key ID"); the CP920's codecs
	// include G.722.1C, which NeoPBX does not write
	"CP920":  {1, 0, 0, 0, ylCodecsFull, false},
	"CP925":  {1, 30, 0, 0, ylCodecsFull, false},
	"CP935W": {1, 30, 0, 0, ylCodecsFull, false},
	// The Android phones: V86.11 for the T58A, T58W and CP965, V83.25 for
	// the T56A and T58V
	"T58A":  {16, 27, 3, 60, ylCodecsFull, false},
	"T58W":  {16, 27, 3, 60, ylCodecsFull, false},
	"T58V":  {16, 27, 3, 60, ylCodecs83Android, false},
	"T56A":  {16, 27, 3, 60, ylCodecs83Android, false},
	"CP965": {1, 30, 0, 0, ylCodecsFull, false},
	"T57W":  {16, 29, 3, 60, ylCodecsFull, false},
	"T54W":  {16, 27, 3, 60, ylCodecsFull, false},
	"T53W":  {12, 21, 3, 60, ylCodecsFull, false},
	"T53":   {12, 21, 3, 60, ylCodecsFull, false},
	"T53C":  {12, 21, 3, 60, ylCodecsFull, false},
	// The datasheets of the T44U, T44W and T34W: no Opus
	"T44U": {12, 21, 3, 60, ylCodecsG, false},
	"T44W": {12, 21, 3, 60, ylCodecsG, false},
	"T34W": {4, 12, 0, 0, ylCodecsG, false},
	"T54S": {16, 27, 3, 60, ylCodecsFull, false},
	"T52S": {12, 21, 3, 60, ylCodecsFull, false},
	"T48U": {16, 29, 3, 60, ylCodecsFull, false},
	"T46U": {16, 27, 3, 60, ylCodecsFull, false},
	"T43U": {12, 21, 3, 60, ylCodecsFull, false},
	"T42U": {12, 15, 0, 0, ylCodecsFull, false},
	"T48S": {16, 29, 6, 40, ylCodecsFull, false},
	"T46S": {16, 27, 6, 40, ylCodecsFull, false},
	"T42S": {12, 15, 0, 0, ylCodecsFull, false},
	"T41S": {6, 15, 0, 0, ylCodecsFull, false},
	"T48G": {16, 29, 6, 40, ylCodecsG, true},
	"T46G": {16, 27, 6, 40, ylCodecsG, true},
	"T42G": {12, 15, 0, 0, ylCodecsG, true},
	"T41P": {6, 15, 0, 0, ylCodecsG, true},
	"T40P": {3, 3, 0, 0, ylCodecsE2, false},
	"T40G": {3, 3, 0, 0, ylCodecsE2, false},
	"T33G": {4, 12, 0, 0, ylCodecsFull, false},
	"T33P": {4, 12, 0, 0, ylCodecsFull, false},
	"T31G": {2, 2, 0, 0, ylCodecsFull, false},
	"T31P": {2, 2, 0, 0, ylCodecsFull, false},
	"T31":  {2, 2, 0, 0, ylCodecsFull, false},
	"T30P": {1, 0, 0, 0, ylCodecsFull, false},
	"T30":  {1, 0, 0, 0, ylCodecsFull, false},
	// Module keys 1-20 and 22-40: NeoPBX uses 1-20
	"T29G":    {16, 27, 6, 20, ylCodecsG, true},
	"T27G":    {6, 21, 6, 20, ylCodecsFull, false},
	"T23P":    {3, 3, 0, 0, ylCodecsE2, false},
	"T23G":    {3, 3, 0, 0, ylCodecsE2, false},
	"T21P E2": {2, 2, 0, 0, ylCodecsE2, false},
	"T19P E2": {1, 0, 0, 0, ylCodecsE2, false},
	// The W70B DECT base and its bundles (DECT guide V85.30): ten
	// accounts, no keys; one iLBC setting, no G.723
	"W70B": {10, 0, 0, 0, ylCodecsDECT, false},
	"W73P": {10, 0, 0, 0, ylCodecsDECT, false},
	"W76P": {10, 0, 0, 0, ylCodecsDECT, false},
	"W79P": {10, 0, 0, 0, ylCodecsDECT, false},
	// The multi-cell managers (W80 guide V85.10, Account Registration of
	// the W90DM): one account per handset, no keys. The W75's datasheet
	// has no Opus
	"W75DM": {20, 0, 0, 0, slices.DeleteFunc(slices.Clone(ylCodecsDECT), func(c string) bool { return c == "opus" }), false},
	"W80DM": {100, 0, 0, 0, ylCodecsDECT, false},
	"W90DM": {250, 0, 0, 0, ylCodecsDECT, false},
}

// ylCommon are the parameters every firmware line knows (the parameter
// tables of V83.10 and V86.60, "Supported Devices" all). N is a number.
var ylCommon = []string{
	"static.auto_provision.server.url", "static.auto_provision.power_on", "static.auto_provision.user_agent_mac.enable",
	"static.auto_provision.pnp_enable", "static.auto_provision.dhcp_option.enable",
	"static.auto_provision.repeat.enable", "static.auto_provision.repeat.minutes", "static.auto_provision.reboot_force.enable",
	"sip.notify_reboot_enable", "static.security.default_ssl_method", "static.security.trust_certificates",
	"static.security.cn_validation", "static.security.user_password",
	"local_time.time_zone", "local_time.time_zone_name", "local_time.summer_time", "local_time.ntp_server1",
	"local_time.ntp_server2", "local_time.interval", "voice.tone.country",
	"features.remote_phonebook.enable", "features.remote_phonebook.flash_time", "features.remote_phonebook.enter_update_enable", "remote_phonebook.data.N.url", "remote_phonebook.data.N.name",
	"static.firmware.url", "static.syslog.enable", "static.syslog.server", "static.syslog.server_port",
	"static.syslog.transport_type", "static.syslog.level",
	"static.network.vlan.internet_port_enable", "static.network.vlan.internet_port_vid",
	"static.network.vlan.internet_port_priority", "static.network.lldp.enable",
	"multicast.listen_address.N.ip_address", "multicast.listen_address.N.label",
	"account.N.enable", "account.N.label", "account.N.display_name", "account.N.auth_name", "account.N.user_name",
	"account.N.password", "account.N.sip_server.1.address", "account.N.sip_server.1.port",
	"account.N.sip_server.1.transport_type", "account.N.sip_server.1.expires", "account.N.srtp_encryption",
	"account.N.dtmf.type", "account.N.auto_answer", "account.N.subscribe_mwi", "account.N.subscribe_mwi_to_vm",
	"voice_mail.number.N", "transfer.dsskey_deal_type", "phone_setting.ringback_timeout", "features.save_call_history",
	"features.dnd.on_code", "features.dnd.off_code", "account.N.dnd.on_code", "account.N.dnd.off_code",
}

var ylNumber = regexp.MustCompile(`\.[0-9]+(\.|$)`)

// Yealink's files for TestFilesUseOnlyTheirFirmwaresSettings: the
// parameter names of "name = value" lines, every number between dots
// written as X, as the guides write them.
var _ = readsFirmwareSettings("yealink", func(t *testing.T, body []byte) []string {
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, ok := strings.Cut(line, " = ")
		if !ok {
			t.Fatalf("not a parameter line: %q", line)
		}
		out = append(out, ylNumber.ReplaceAllString(name, ".X$1"))
	}
	return out
})

// ylDECT are the DECT bases: handset settings (Number Assignment), no
// lang.gui and no account.X.auto_answer (DECT guide V85.30).
var ylDECT = map[string]bool{"W70B": true, "W73P": true, "W76P": true, "W79P": true}

// ylMultiCell are the managers of multi-cell systems: their accounts name a
// server template and their handsets register by IPUI (W80 guide V85.10).
var ylMultiCell = map[string]bool{"W75DM": true, "W80DM": true, "W90DM": true}

// ylAllowedFor checks a parameter of a model: the DECT rules, then the
// guide's tables.
func ylAllowedFor(model string, g yealinkGuideModel, param string) error {
	generic := param
	for ylNumber.MatchString(generic) {
		generic = ylNumber.ReplaceAllString(generic, ".N$1")
	}
	if ylMultiCell[model] {
		n, _ := strconv.Atoi(strings.Split(param, ".")[1])
		switch {
		case (generic == "handset.N.ipui" || generic == "handset.N.reg.enable" || generic == "account.N.sip_server.template") && n <= g.accounts:
			return nil
		case strings.HasPrefix(generic, "template.N.") && n <= 10 && slices.Contains([]string{"template.N.name", "template.N.sip_server.N.address",
			"template.N.sip_server.N.port", "template.N.sip_server.N.transport_type", "template.N.sip_server.N.expires"}, generic):
			return nil
		case strings.HasPrefix(generic, "account.N.sip_server.N."), generic == "account.N.auto_answer", generic == "lang.gui", strings.HasPrefix(generic, "multicast."):
			return fmt.Errorf("a multi-cell manager has no %s", generic)
		}
	} else if ylDECT[model] {
		switch generic {
		case "handset.N.name", "handset.N.incoming_lines", "handset.N.dial_out_lines", "handset.N.dial_out_default_line":
			return nil
		case "lang.gui", "account.N.auto_answer", "features.remote_phonebook.enter_update_enable":
			return fmt.Errorf("a DECT base has no %s", generic)
		}
	} else if strings.HasPrefix(generic, "handset.") {
		return fmt.Errorf("handset settings on a phone that is no DECT base")
	}
	if !strings.HasPrefix(model, "W") && (generic == "features.intercom.allow" || generic == "sip.trust_ctrl") {
		// "Incoming Intercom Configuration" and "Accept SIP Trust Server Only"
		return nil
	}
	return ylAllowed(g, param)
}

// ylAllowed reports whether the model's firmware knows the parameter,
// with the numbers in it inside the model's ranges.
func ylAllowed(g yealinkGuideModel, param string) error {
	nums := []int{}
	for _, m := range regexp.MustCompile(`\.([0-9]+)`).FindAllStringSubmatch(param, -1) {
		n, _ := strconv.Atoi(m[1])
		nums = append(nums, n)
	}
	generic := param
	for ylNumber.MatchString(generic) {
		generic = ylNumber.ReplaceAllString(generic, ".N$1")
	}
	generic = strings.Replace(generic, "sip_server.N.", "sip_server.1.", 1)
	lang := "lang."
	if g.staticLang {
		lang = "static.lang."
	}
	switch {
	case slices.Contains(ylCommon, generic):
		if strings.HasPrefix(param, "account.") || strings.HasPrefix(param, "voice_mail.number.") {
			if nums[0] > g.accounts {
				return fmt.Errorf("account %d past the model's %d", nums[0], g.accounts)
			}
		}
		return nil
	case generic == lang+"gui" || generic == lang+"wui":
		return nil
	case strings.HasPrefix(generic, "account.N.codec."):
		parts := strings.Split(param, ".")
		if nums[0] > g.accounts || !slices.Contains(g.codecs, parts[3]) || (parts[4] != "enable" && parts[4] != "priority") {
			return fmt.Errorf("codec setting not in the model's list")
		}
		return nil
	case strings.HasPrefix(generic, "linekey.N."):
		if g.lineKeys == 0 || nums[0] > g.lineKeys {
			return fmt.Errorf("line key %d past the model's %d", nums[0], g.lineKeys)
		}
		return nil
	case strings.HasPrefix(generic, "expansion_module.N.key.N."):
		if g.modules == 0 || nums[0] > g.modules || nums[1] > g.moduleKeys {
			return fmt.Errorf("module key %d.%d past the model's %dx%d", nums[0], nums[1], g.modules, g.moduleKeys)
		}
		return nil
	}
	return fmt.Errorf("not a parameter of this firmware")
}

// TestYealinkFilesUseOnlyTheModelsSettings renders every Yealink model
// with every part of a profile, every key filled, and checks that each
// parameter in its files is one the model's firmware knows.
func TestYealinkFilesUseOnlyTheModelsSettings(t *testing.T) {
	c, drivers := testDrivers(t)
	d := drivers["yealink"]
	seen := 0
	for _, m := range c.Vendor("yealink").Models {
		t.Run(m.ID, func(t *testing.T) {
			g, ok := yealinkGuide[m.Name]
			if !ok {
				t.Fatalf("the %s is not in the test's transcription of the guides", m.Name)
			}
			// The catalog says what the guide says
			if m.Lines != g.accounts || m.LineKeys != g.lineKeys {
				t.Errorf("lines %d, line keys %d; the guide says %d and %d", m.Lines, m.LineKeys, g.accounts, g.lineKeys)
			}
			mods, keys := 0, 0
			if m.Expansion != nil {
				mods, keys = m.Expansion.Modules, m.Expansion.Keys
			}
			if mods != g.modules || keys != g.moduleKeys {
				t.Errorf("modules %dx%d; the guide says %dx%d", mods, keys, g.modules, g.moduleKeys)
			}
			if m.Supports(CodecOpus) != slices.Contains(g.codecs, "opus") {
				t.Errorf("opus in the catalog: %v", m.Supports(CodecOpus))
			}
			p := sampleProfile(m.ID, "001565aabb01", min(2, m.Lines))
			p.Codecs = slices.Clone(m.Codecs)
			p.Language = "de"
			p.Keys = nil
			for i := 1; i <= m.KeyCapacity(); i++ {
				p.Keys = append(p.Keys, Key{Index: i, Kind: KeyBLF, Value: "202", Label: "Ben"})
			}
			for _, spec := range d.Files(m, "001565aabb01") {
				r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: "001565aabb01"})
				if err != nil {
					t.Fatalf("%s: %v", spec.Name, err)
				}
				for _, line := range strings.Split(string(r.Body), "\n") {
					if line == "" || strings.HasPrefix(line, "#") {
						continue
					}
					name, _, ok := strings.Cut(line, " = ")
					if !ok {
						t.Fatalf("%s: not a parameter line: %q", spec.Name, line)
					}
					if err := ylAllowedFor(m.Name, g, name); err != nil {
						t.Errorf("%s: %s: %v", spec.Name, name, err)
					}
				}
			}
			seen++
		})
	}
	if seen < 30 {
		t.Fatalf("only %d Yealink models", seen)
	}
}

// TestOlderYealinksKeepTheirLanguageWithoutCzech: the firmware 83 and 84
// lines have no Czech or Arabic menus (V86.60, lang.gui), so the file
// leaves the language out and says so.
func TestOlderYealinksKeepTheirLanguageWithoutCzech(t *testing.T) {
	c, drivers := testDrivers(t)
	for id, old := range map[string]bool{"yealink-t46g": true, "yealink-t23g": true, "yealink-t46s": false} {
		m := c.Model(id)
		p := sampleProfile(id, "001565aabb01", 1)
		p.Language = "cs"
		p.Keys = nil
		spec := drivers["yealink"].Files(m, "001565aabb01")[0]
		r, err := drivers["yealink"].Render(spec, RenderInput{Profile: &p, Model: m, MAC: "001565aabb01"})
		if err != nil {
			t.Fatal(err)
		}
		has := strings.Contains(string(r.Body), "lang.gui = Czech")
		if has == old || (old && !strings.Contains(strings.Join(r.Warnings, "\n"), "no Czech menus")) {
			t.Errorf("%s: Czech written %v, warnings %q", id, has, r.Warnings)
		}
	}
}

// TestYealinkUserAgentsOfTheOlderModels reads the headers the older
// models send, with the E2 models' underscore.
func TestYealinkUserAgentsOfTheOlderModels(t *testing.T) {
	_, drivers := testDrivers(t)
	d := drivers["yealink"]
	for ua, want := range map[string]UserAgent{
		"Yealink SIP-T46G 28.83.0.136 00:15:65:aa:bb:01":   {Model: "T46G", Firmware: "28.83.0.136", MAC: "001565aabb01"},
		"Yealink SIP-T21P_E2 52.84.0.15 00:15:65:aa:bb:02": {Model: "T21P_E2", Firmware: "52.84.0.15", MAC: "001565aabb02"},
		"Yealink SIP-T19P_E2 53.84.0.15":                   {Model: "T19P_E2", Firmware: "53.84.0.15"},
		"Yealink SIP-T23G 44.84.0.140":                     {Model: "T23G", Firmware: "44.84.0.140"},
		"Yealink CP920 78.86.0.15":                         {Model: "CP920", Firmware: "78.86.0.15"},
	} {
		got, ok := d.ParseUserAgent(ua)
		if !ok || got != want {
			t.Errorf("%s: %+v, want %+v", ua, got, want)
		}
	}
}

// TestFirmwareTooOld compares the firmware a phone names with the oldest
// one that fetches from NeoPBX.
func TestFirmwareTooOld(t *testing.T) {
	c, _ := testDrivers(t)
	t46g := c.Model("yealink-t46g")
	if t46g == nil || t46g.MinFirmware != "28.83.0.136" {
		t.Fatalf("the T46G needs 28.83.0.136: %+v", t46g)
	}
	for fw, old := range map[string]bool{
		"28.83.0.120": true, "28.81.0.70": true, "28.80.193.175": true, "28.83.0.136": false, "28.83.0.140": false, "": false,
	} {
		if got := t46g.FirmwareTooOld(fw); got != old {
			t.Errorf("%q: %v", fw, got)
		}
	}
	if c.Model("yealink-t54w").FirmwareTooOld("96.1.0.1") {
		t.Error("a model without a minimum")
	}
}

// TestAW70BHandsetRingsOnItsOwnAccountOnly: on a DECT base account N
// belongs to handset N. Handsets 1 and 3 have extensions; their accounts
// are 1 and 3, each handset rings on and calls out with its own account
// alone, and every other account is off, so handset 2 (no extension)
// keeps the base's name and can call with nobody's login.
func TestAW70BHandsetRingsOnItsOwnAccountOnly(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("yealink-w70b")
	if m == nil || m.DECTHandsets != 10 || m.Lines != 10 {
		t.Fatalf("the W70B: %+v", m)
	}
	p := sampleProfile(m.ID, "001565aabb70", 1)
	p.Keys = nil
	p.Lines = []Line{
		{Label: "Lager", DisplayName: "Lager", User: "dev-31", Password: "pw-31", Extension: "231", Handset: 3},
		{Label: "Anna", DisplayName: "Anna Fischer", User: "dev-17", Password: "pw-17", Extension: "201", Handset: 1},
	}
	d := drivers["yealink"]
	var body string
	for _, spec := range d.Files(m, "001565aabb70") {
		r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: "001565aabb70"})
		if err != nil {
			t.Fatalf("%s: %v", spec.Name, err)
		}
		body += string(r.Body)
	}
	lines := yealinkLines(t, []byte(body))
	for key, want := range map[string]string{
		"account.1.user_name": "dev-17", "account.3.user_name": "dev-31",
		"account.1.enable": "1", "account.2.enable": "0", "account.3.enable": "1", "account.10.enable": "0",
		"handset.1.incoming_lines": "1", "handset.1.dial_out_lines": "1", "handset.1.dial_out_default_line": "1",
		"handset.3.incoming_lines": "3", "handset.3.dial_out_default_line": "3", "handset.2.incoming_lines": "2",
		"handset.1.name": "Anna", "handset.3.name": "Lager", "handset.2.name": "",
	} {
		if got := one(t, lines, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	// A base keeps what a file leaves out: account 2's old login is emptied
	for _, key := range []string{"account.2.user_name", "account.2.auth_name", "account.2.password", "account.2.label"} {
		if got := one(t, lines, key); got != "%NULL%" {
			t.Errorf("%s = %q on a handset without an extension", key, got)
		}
	}
	if _, ok := lines["lang.gui"]; ok {
		t.Error("the base has no lang.gui")
	}
}

// TestAW70BRefusesTwoLinesOnOneAccount: a line without a handset takes
// the account of its place, and a handset line naming the same account
// is refused rather than written into the same account block.
func TestAW70BRefusesTwoLinesOnOneAccount(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("yealink-w70b")
	p := sampleProfile(m.ID, "001565aabb70", 1)
	p.Keys = nil
	p.Lines = []Line{
		{Label: "Anna", DisplayName: "Anna Fischer", User: "dev-17", Password: "pw-17", Extension: "201"},
		{Label: "Lager", DisplayName: "Lager", User: "dev-31", Password: "pw-31", Extension: "231", Handset: 1},
	}
	d := drivers["yealink"]
	for _, spec := range d.Files(m, "001565aabb70") {
		if spec.Kind != FileConfig || !spec.Secret {
			continue
		}
		if r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: "001565aabb70"}); err == nil {
			t.Errorf("%s written with two logins on account 1:\n%s", spec.Name, r.Body)
		}
	}
}

// A codec of the endpoint the model lacks is left out with a warning. A
// model that has none of them keeps its own codecs, so the phone still
// gets its file, and the warning says that its calls fail (#2572).
func TestCodecsTheModelLacksAreLeftOutWithAWarning(t *testing.T) {
	m := &Model{Name: "Desk 1", Codecs: []string{CodecG722, CodecPCMA}}
	for _, c := range []struct {
		endpoint, want []string
		warns          int
		says           string
	}{
		{[]string{CodecPCMA, CodecG722}, []string{CodecPCMA, CodecG722}, 0, ""},
		{[]string{CodecOpus, CodecGSM, CodecPCMA}, []string{CodecPCMA}, 2, "has no codec opus"},
		{[]string{CodecGSM}, []string{CodecG722, CodecPCMA}, 2, "its calls fail"},
	} {
		var said []string
		got := codecsFor(&Profile{Codecs: c.endpoint}, m, func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) })
		if !slices.Equal(got, c.want) || len(said) != c.warns || !strings.Contains(strings.Join(said, "\n"), c.says) {
			t.Errorf("endpoint %v: got %v, warnings %q", c.endpoint, got, said)
		}
	}
}

// yealinkFiles are the settings of all files of a model for a profile.
func yealinkFiles(t *testing.T, model string, change func(*Profile)) map[string][]string {
	t.Helper()
	c, drivers := testDrivers(t)
	m := c.Model(model)
	p := sampleProfile(model, "001565aabb01", 1)
	if m.DECTHandsets > 0 {
		p.Keys, p.Lines[0].Handset = nil, 1
	}
	change(&p)
	out := map[string][]string{}
	for _, spec := range drivers["yealink"].Files(m, p.MAC) {
		r, err := drivers["yealink"].Render(spec, RenderInput{Profile: &p, Model: m, MAC: p.MAC})
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range yealinkLines(t, r.Body) {
			out[k] = append(out[k], v...)
		}
	}
	return out
}

// A Yealink phone keeps what a file leaves out or blank. A paging group taken
// off the list is cleared by name, up to the last one a phone can have.
func TestAYealinkForgetsRemovedPagingGroups(t *testing.T) {
	groups := []PagingGroup{{Address: "239.1.1.1:5000", Label: "All"}, {Address: "239.1.1.2:5000"}}
	for n := range len(groups) + 1 {
		got := yealinkFiles(t, "yealink-t54w", func(p *Profile) { p.Paging = groups[:n] })
		for i := 1; i <= 31; i++ {
			address, label := "%NULL%", "%NULL%"
			if i <= n {
				address = groups[i-1].Address
				if groups[i-1].Label != "" {
					label = groups[i-1].Label
				}
			}
			key := fmt.Sprintf("multicast.listen_address.%d.", i)
			if a, l := one(t, got, key+"ip_address"), one(t, got, key+"label"); a != address || l != label {
				t.Errorf("%d groups, place %d: %q %q, want %q %q", n, i, a, l, address, label)
			}
		}
	}
}

// Without a voicemail number the phone forgets the one it had and stops
// watching the mailbox, on a desk phone and on every handset of a base.
func TestAYealinkForgetsItsMailbox(t *testing.T) {
	for _, model := range []string{"yealink-t54w", "yealink-w70b", "yealink-w80dm"} {
		for number, want := range map[string][3]string{"*97": {"*97", "1", "1"}, "": {"%NULL%", "0", "0"}} {
			got := yealinkFiles(t, model, func(p *Profile) { p.Lines[0].VoicemailNumber = number })
			if have := [3]string{one(t, got, "voice_mail.number.1"), one(t, got, "account.1.subscribe_mwi"), one(t, got, "account.1.subscribe_mwi_to_vm")}; have != want {
				t.Errorf("%s with the number %q: %q, want %q", model, number, have, want)
			}
		}
	}
}

// With one time server the phone keeps no second one: neither an old one nor
// its own pool.ntp.org, which it would ask when the first does not answer.
func TestAYealinkForgetsItsSecondTimeServer(t *testing.T) {
	for _, model := range []string{"yealink-t54w", "yealink-w80dm"} {
		for _, servers := range [][]string{{"ntp1.example.com", "ntp2.example.com"}, {"ntp1.example.com"}} {
			got := yealinkFiles(t, model, func(p *Profile) { p.NTPServers = servers })
			if first, second := one(t, got, "local_time.ntp_server1"), one(t, got, "local_time.ntp_server2"); first != servers[0] || second != servers[len(servers)-1] {
				t.Errorf("%s with %q: %q and %q", model, servers, first, second)
			}
		}
	}
}

// A removed phone book and the login of an account nobody has are cleared by
// name, and no line of a file clears by being blank, which a phone ignores.
func TestAYealinkForgetsPhoneBooksAndLogins(t *testing.T) {
	for _, model := range []string{"yealink-t54w", "yealink-w70b", "yealink-w80dm"} {
		got := yealinkFiles(t, model, func(p *Profile) { p.Phonebook = nil })
		keys := []string{"remote_phonebook.data.1.url", "remote_phonebook.data.1.name"}
		if model != "yealink-t54w" {
			keys = append(keys, "account.2.label", "account.2.display_name", "account.2.auth_name", "account.2.user_name", "account.2.password")
		}
		for _, k := range keys {
			if v := one(t, got, k); v != "%NULL%" {
				t.Errorf("%s: %s = %q", model, k, v)
			}
		}
	}
}
