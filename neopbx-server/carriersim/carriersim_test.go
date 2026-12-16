package carriersim

import (
	"strings"
	"testing"
	"time"
)

func TestParseRecordsJoinsTheLinesOfACall(t *testing.T) {
	log := `[2026-12-05T10:00:00.100Z] VERBOSE[1] pbx.c: Executing [112@carrier-from-pbx:1] Gosub(...)
[2026-12-05T10:00:00.120Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC call|1796.7|pbx|address|neopbx-addr|112|+49305550101|allowed_not_screened|Alice|"Alice" <sip:+49305550101@pbx>;tag=x|<sip:+49305550101@pbx>||
[2026-12-05T10:00:00.125Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC sink|1796.7
[2026-12-05T10:00:00.130Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC answer|1796.7
[2026-12-05T10:00:01.000Z] NOTICE[86][C-00000002] app_verbose.c: SIMREC call|simcall-1|test|registration|neopbx-reg-pai|+49305550207|0305557042|prohib|Outside||||
[2026-12-05T10:00:02.500Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC end|1796.7|16|
[2026-12-05T10:00:03.000Z] NOTICE[86][C-00000002] app_verbose.c: SIMREC end|simcall-1|17|BUSY
`
	recs, err := ParseRecords(log)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("%d records", len(recs))
	}
	e := recs[0]
	if !e.Emergency() || e.Trunk != Address || e.CallerNumber != "+49305550101" || e.Source != "pbx" ||
		!strings.Contains(e.FromHeader, `"Alice"`) || e.PAI != "<sip:+49305550101@pbx>" || e.Privacy != "" {
		t.Errorf("emergency record %+v", e)
	}
	if !e.Answered() || !e.Ended() || e.Cause != 16 || e.EndedAt.Sub(e.At) != 2380*time.Millisecond {
		t.Errorf("emergency record times %+v", e)
	}
	p := recs[1]
	if p.Emergency() {
		t.Error("a call that did not reach the sink is an emergency call")
	}
	if p.Key != "simcall-1" || p.Trunk != Registration || p.Presentation != "prohib" || p.Answered() || p.DialStatus != "BUSY" || p.Cause != 17 {
		t.Errorf("placed call %+v", p)
	}
}

func TestParseRecordsRefusesBrokenLines(t *testing.T) {
	for _, log := range []string{
		"[2026-12-05T10:00:00.120Z] NOTICE: SIMREC call|1|pbx\n",
		"no time SIMREC answer|1\n",
		"[2026-12-05T10:00:00.120Z] NOTICE: SIMREC hello|1\n",
	} {
		if _, err := ParseRecords(log); err == nil {
			t.Errorf("%q passed", log)
		}
	}
}

func TestNumberPlan(t *testing.T) {
	for got, want := range map[string]string{
		ToneNumber(1900):         "+493055511900",
		RingingNumber(7):         "+49305552007",
		BusyNumber(1):            "+49305553001",
		FailingNumber(503):       "+49305554503",
		AddressDID(3):            "+49305550103",
		RegistrationDID(42):      "+49305550242",
		PhoneNumber(1):           "+49305557001",
		National("+49305557001"): "0305557001",
		WithoutPlus("+493055"):   "493055",
	} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestAnExtraNumberUsesOnlyTheRegistrationTrunk(t *testing.T) {
	const number = "+493023125100"
	sim := &Sim{data: templateData{RegistrationUser: RegistrationUser, ExtraRegistrationDID: number}}
	files, err := sim.render()
	if err != nil {
		t.Fatal(err)
	}
	route := "exten => " + number + ",1,Set(SIM_VIA=" + RegistrationUser + ")\n same => n,Goto(carrier-to-pbx,${EXTEN},1)"
	if !strings.Contains(string(files["extensions.conf"]), route) {
		t.Error("no registration route for the extra number")
	}
	sim.data.ExtraRegistrationDID = "not a number"
	if _, err := sim.render(); err == nil {
		t.Error("accepted an invalid number")
	}
}

func TestRenderFillsInTheOptions(t *testing.T) {
	s := &Sim{data: templateData{
		RegistrationUser: RegistrationUser, RegistrationPassword: "test-only-r", ARIPassword: "test-only-a",
		Network:       "192.168.48.0/20",
		EmergencyTone: 2800, Tones: []int{1550, 2800},
		Phones: []Phone{{User: "operator", Password: "test-only-p", Number: PhoneNumber(1)}},
	}}
	files, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	ext, pj := string(files["extensions.conf"]), string(files["pjsip.conf"])
	if sink := sinkOf(ext); !strings.Contains(sink, "MusicOnHold(tone-2800)") || strings.Contains(sink, "Dial(") {
		t.Errorf("without an operator the sink must play its tone:\n%s", sink)
	}
	// The address-based trunk takes calls from the start, from the
	// network; it has no contact before NeoPBX's address is known.
	if !strings.Contains(pj, "match = 192.168.48.0/20") || strings.Contains(pj, "\ncontact = ") {
		t.Error("the address-based trunk must take calls from the network and have no contact yet")
	}
	if !strings.Contains(string(files["musiconhold.conf"]), "[tone-1550]") {
		t.Error("no class for a tone")
	}
	s.data.EmergencyOperator = "operator"
	s.data.PBXHost, s.data.PBXPort = "192.168.48.2", 5060
	files, err = s.render()
	if err != nil {
		t.Fatal(err)
	}
	ext, pj = string(files["extensions.conf"]), string(files["pjsip.conf"])
	sink := sinkOf(ext)
	if !strings.Contains(sink, "Dial(PJSIP/operator,120)") || strings.Contains(sink, "MusicOnHold") {
		t.Errorf("with an operator the sink must ring it:\n%s", sink)
	}
	if !strings.Contains(pj, "contact = sip:192.168.48.2:5060") {
		t.Error("the address-based trunk does not point at NeoPBX")
	}
	if !strings.Contains(ext, "exten => +49305557001,1,Dial(PJSIP/operator,120)") {
		t.Error("the phone's number does not ring it")
	}
}

// sinkOf returns the emergency sink's context of a dialplan.
func sinkOf(ext string) string {
	return ext[strings.Index(ext, "[carrier-emergency]"):strings.Index(ext, "[carrier-to-pbx]")]
}

func TestTheProviderTrunkIsChecked(t *testing.T) {
	good := ProviderTrunk{User: "plusnet-login", Numbers: []string{"+493023125010", "+493023125011"},
		CallerIDHeader: "pai", CallerIDFormat: "national", CalledHeader: "P-Called-Party-ID"}
	d, err := provider(good)
	if err != nil {
		t.Fatal(err)
	}
	if d.Domain != ProviderDomain || d.HeaderName != "P-Asserted-Identity" || d.Main != "+493023125010" ||
		len(d.Accepted) != 2 || d.Accepted[1].Form != "03023125011" || d.Accepted[1].E164 != "+493023125011" || d.Password == "" {
		t.Errorf("%+v", d)
	}
	for name, change := range map[string]func(*ProviderTrunk){
		"no numbers":                       func(p *ProviderTrunk) { p.Numbers = nil },
		"a national number":                func(p *ProviderTrunk) { p.Numbers = []string{"03023125010"} },
		"an unknown header":                func(p *ProviderTrunk) { p.CallerIDHeader = "contact" },
		"an unknown format":                func(p *ProviderTrunk) { p.CallerIDFormat = "local" },
		"a login with spaces":              func(p *ProviderTrunk) { p.User = "a b" },
		"a broken header":                  func(p *ProviderTrunk) { p.CalledHeader = "X: y" },
		"a domain with a dot":              func(p *ProviderTrunk) { p.Domain = "provider" },
		"a request user that is no digits": func(p *ProviderTrunk) { p.RequestUser = "login" },
		"a request user without a header":  func(p *ProviderTrunk) { p.RequestUser, p.CalledHeader = "4711", "" },
	} {
		p := good
		change(&p)
		if _, err := provider(p); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	// The templates render with it
	s := &Sim{data: templateData{RegistrationUser: RegistrationUser, Network: "172.30.0.0/16", Provider: d}}
	files, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	pj, ext := string(files["pjsip.conf"]), string(files["extensions.conf"])
	for _, want := range []string{"[plusnet-login@sip.provider.invalid](aor-registered)", "aors = plusnet-login@sip.provider.invalid"} {
		if !strings.Contains(pj, want) {
			t.Errorf("pjsip.conf lacks %q", want)
		}
	}
	if strings.Contains(pj, "match = 172.30.0.0/16") {
		t.Error("the address-based trunk still takes calls from the whole network")
	}
	for _, want := range []string{
		`PJSIP_HEADER(read,P-Asserted-Identity)`, `GotoIf($[${REGEX("sips?:03023125011@" ${SIM_CLI_RAW})}]?ok-1)`,
		"exten => +493023125011,1,Goto(carrier-to-provider,${EXTEN},1)",
		"Set(PJSIP_HEADER(add,P-Called-Party-ID)=<sip:${ARG1}@sip.provider.invalid>)",
	} {
		if !strings.Contains(ext, want) {
			t.Errorf("extensions.conf lacks %q", want)
		}
	}
}

func TestTheProviderSendsItsRequestUserWithTheNumberInAHeader(t *testing.T) {
	d, err := provider(ProviderTrunk{User: "plusnet-login", Numbers: []string{"+493023125010"}, CallerIDHeader: "pai",
		CallerIDFormat: "national", CalledHeader: "P-Called-Party-ID", RequestUser: "4711"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Sim{data: templateData{RegistrationUser: RegistrationUser, Network: "172.30.0.0/16", Provider: d}}
	files, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	if want := "Dial(PJSIP/4711@plusnet-login,120,b(carrier-provider-called^s^1(${EXTEN})))"; !strings.Contains(string(files["extensions.conf"]), want) {
		t.Errorf("extensions.conf lacks %q", want)
	}
}
