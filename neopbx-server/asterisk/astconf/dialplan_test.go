package astconf

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func extensionsOf(t *testing.T, cfg Config) string {
	t.Helper()
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(files[FileExtensions])
}

func TestFailsafeWithoutEmergencyRouteRefusesEverything(t *testing.T) {
	cfg := sampleConfig()
	cfg.Emergency.Route = nil
	for i := range cfg.Devices {
		cfg.Devices[i].EmergencyRoute = nil
	}
	got := extensionsOf(t, cfg)
	if strings.Contains(got, "["+FailsafeEmergencyContext+"]") {
		t.Error("an emergency context without an emergency route")
	}
	if !strings.Contains(got, "exten => 112,1,NoOp(no emergency route)\n same => n,Hangup(34)") {
		t.Error("112 is not refused at once without an emergency route")
	}
	if !strings.Contains(got, "exten => "+deviceNumber+",1,Set("+failsafeVar) || !strings.Contains(got, waitStep("refuse")+"\n same => n,Hangup(34)") {
		t.Error("the failsafe does not refuse other numbers")
	}
}

// A department's own emergency route is enough for the failsafe: the
// server needs no emergency trunk for it (#238).
func TestFailsafeEmergencyWithOnlyADevicesRoute(t *testing.T) {
	cfg := sampleConfig()
	cfg.Emergency.Route = nil
	cfg.Devices[0].EmergencyRoute, cfg.Devices[1].EmergencyRoute = nil, nil
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	got := extensionsOf(t, cfg)
	if !strings.Contains(got, "exten => 112,1,Goto("+FailsafeEmergencyContext+",112,1)") {
		t.Fatal("112 does not reach the emergency context")
	}
	i := strings.Index(got, "["+FailsafeEmergencyContext+"]")
	if strings.Contains(got[i:], "Set("+EmergencyTrunkVar+"1=") {
		t.Error("a server route without trunks sets a trunk")
	}
}

func TestFailsafeEmergencyNumbersComeFromTheCountries(t *testing.T) {
	cfg := sampleConfig()
	cfg.Emergency.Numbers = []string{"19222"}
	got := extensionsOf(t, cfg)
	for _, n := range []string{"110", "112", "19222"} {
		if !strings.Contains(got, "exten => "+n+",1,Goto("+FailsafeEmergencyContext+","+n+",1)") {
			t.Errorf("%s does not reach the emergency context", n)
		}
		if !strings.Contains(got, "exten => "+n+`,1,GotoIf($["${`+EmergencyTrunkVar+`1}" != ""]?route)`) {
			t.Errorf("%s has no emergency route", n)
		}
	}
	// Every form of the number plan, none kept here by hand.
	for alias, n := range map[string]string{"0110": "110", "0112": "112", "+49112": "112", "+490112": "112",
		"0049110": "110", "00490112": "112", "+112": "112", "00112": "112", "#31#112": "112", "*31#+49110": "110"} {
		if !strings.Contains(got, "exten => "+alias+",1,Goto("+FailsafeEmergencyContext+","+n+",1)") {
			t.Errorf("%s does not reach %s", alias, n)
		}
	}
	if strings.Contains(got, "exten => 49112,") {
		t.Error("49112, a local number with an area code, reaches the emergency context")
	}
}

// failsafeDevices reads the failsafe's device context of a rendered
// dialplan: the literal extensions with the number each goes out as, and
// every other line.
func failsafeDevices(t *testing.T, conf string) (map[string]string, []string) {
	t.Helper()
	return failsafeContext(t, conf, FailsafeDeviceContext)
}

// failsafeContext is failsafeDevices for any failsafe device context.
func failsafeContext(t *testing.T, conf, context string) (map[string]string, []string) {
	t.Helper()
	i := strings.Index(conf, "["+context+"]")
	if i < 0 {
		t.Fatalf("no context %s", context)
	}
	sec := conf[i+len(context)+2:]
	if j := strings.Index(sec, "\n["); j >= 0 {
		sec = sec[:j]
	}
	lit := map[string]string{}
	var rest []string
	for _, l := range strings.Split(sec, "\n") {
		ext, action, ok := strings.Cut(strings.TrimPrefix(l, "exten => "), ",1,Goto("+FailsafeEmergencyContext+",")
		if !ok || !strings.HasPrefix(l, "exten => ") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, ";") {
				rest = append(rest, l)
			}
			continue
		}
		n := strings.TrimSuffix(action, ",1)")
		if n == "${EXTEN}" {
			n = ext
		}
		if _, dup := lit[ext]; dup {
			t.Errorf("%s twice", ext)
		}
		lit[ext] = n
	}
	return lit, rest
}

// decodeFilter reads FILTER's list of allowed characters as filterChars
// writes it.
func decodeFilter(t *testing.T, s string) string {
	t.Helper()
	var b strings.Builder
	for s != "" {
		if len(s) < 4 || s[:2] != `\x` {
			t.Fatalf("FILTER list %q is not \\xHH only", s)
		}
		v, err := strconv.ParseUint(s[2:4], 16, 8)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteByte(byte(v))
		s = s[4:]
	}
	return b.String()
}

// The failsafe takes exactly the strings the engine takes for an
// emergency number, for every country with a number plan. Not by samples:
// its literal extensions are the plan's forms, each to the same number,
// and its second try drops exactly the bytes numbering.EmergencyKey drops
// and refuses every string with a byte EmergencyKey refuses. Asterisk
// prefers a literal extension to a pattern, and the only pattern is the
// refusing one, so no ordinary pattern can win over a form.
func TestFailsafeTakesExactlyTheEnginesEmergencyNumbers(t *testing.T) {
	for _, country := range numbering.Countries() {
		plan, err := numbering.Get(country)
		if err != nil {
			t.Fatal(err)
		}
		cfg := sampleConfig()
		cfg.Emergency.Countries = []string{country}
		cfg.Emergency.Numbers, cfg.Emergency.Aliases = nil, nil
		lit, rest := failsafeDevices(t, extensionsOf(t, cfg))
		if want := plan.EmergencyForms(); !maps.Equal(lit, want) {
			for f, n := range want {
				if lit[f] != n {
					t.Errorf("%s: the engine sends %q as %s, the failsafe as %q", country, f, n, lit[f])
				}
			}
			for f, n := range lit {
				if _, ok := want[f]; !ok {
					t.Errorf("%s: the failsafe takes %q (as %s), the engine does not", country, f, n)
				}
			}
		}
		// Every form sends the number it reads, never the string as
		// dialled: Asterisk skips a hyphen while matching, EXTEN keeps it
		// (P158a)
		if strings.Contains(extensionsOf(t, cfg), "Goto("+FailsafeEmergencyContext+",${EXTEN},1)") {
			t.Errorf("%s: a form of the failsafe sends the string as dialled", country)
		}
		for f := range lit {
			if !regexp.MustCompile(`^[0-9*#+]`).MatchString(f) {
				t.Errorf("%s: %q does not reach the device context's pattern %s", country, f, deviceNumber)
			}
		}
		digits := filterChars(numbering.EmergencyDigits)
		seps := filterChars(numbering.EmergencySeparators)
		raw := "${" + failsafeVar + "}"
		num := "${" + dialledVar + "}"
		// A string that starts with a separator sets the variable the
		// reading reads and goes on at its next step, so it never goes
		// into a Goto, which would cut it at 79 bytes (#1957)
		var want []string
		for _, p := range []string{"_[ ]!", "_[\u00a0\u2010\u3000]!"} {
			want = append(want, "exten => "+p+",1,Set("+failsafeVar+"=${REPLACE(EXTEN,\\,:X,x)})",
				"same => n,Goto("+FailsafeDeviceContext+",(,read)")
		}
		want = append(want,
			"exten => "+deviceNumber+",1,Set("+failsafeVar+"=${REPLACE(EXTEN,\\,:X,x)})",
			"same => n(read),Set("+dialledVar+"="+raw+")",
			"same => n,Set("+dialledVar+"=${TOLOWER("+num+")})",
		)
		// The dashes and spaces text carries go, each as a whole character
		for _, t := range numbering.TypographicSeparators {
			want = append(want, "same => n,Set("+dialledVar+"=${STRREPLACE("+dialledVar+","+t+",)})")
		}
		want = append(want,
			"same => n,Set("+dialledVar+"=${STRREPLACE("+dialledVar+",ext,x)})",
			"same => n,Set("+dialledVar+"=${REPLACE("+dialledVar+",pw,x)})",
			"same => n,Set("+dialledVar+"=${SHIFT("+dialledVar+",x)})",
			"same => n,GotoIf($[${LEN(${FILTER("+digits+seps+","+num+")})} != ${LEN("+num+")}]?refuse)",
			"same => n,Set("+dialledVar+"=${FILTER("+digits+","+num+")})",
			`same => n(send),Set(`+dialledVar+`=${`+dialledVar+`:0:$[${LEN(`+num+`)} - ${REGEX("[0-9]#+$" `+num+`)}]})`,
			`same => n,GotoIf($[${REGEX("[0-9]#+$" `+num+`)}]?send)`,
			"same => n,GotoIf($[${LEN("+num+")} = 0]?refuse)",
			"same => n,GotoIf($[${LEN("+num+")} != ${LEN("+raw+")}]?"+FailsafeDeviceContext+","+num+",1)",
		)
		// Any number of codes before the number: one off, the rest again
		for _, c := range presentationCodes(cfg.Emergency.Countries) {
			want = append(want, fmt.Sprintf(`same => n,GotoIf($["${%s:0:%d}" = "%s" & ${LEN(%s)} > %d]?%s,${%s:%d},1)`,
				dialledVar, len(c), c, num, len(c), FailsafeDeviceContext, dialledVar, len(c)))
		}
		want = append(want,
			strings.TrimPrefix(waitStep("refuse"), " "),
			"same => n,Hangup(34)",
		)
		if !slices.Equal(rest, want) {
			t.Errorf("%s: the failsafe's second try is\n%s\nwant\n%s", country, strings.Join(rest, "\n"), strings.Join(want, "\n"))
		}
		// A comma or colon would split Goto's arguments ("112,1" to 112):
		// both become an x, as does an X, and the failsafe ends the number
		// at the first x. Asterisk drops what follows a semicolon
		// (ignore_uri_user_options). So the number ends at exactly the
		// bytes where the engine ends it (numbering.NumberEnds).
		if strings.ContainsAny(numbering.EmergencyDigits+numbering.EmergencySeparators, "x,:X;") ||
			!strings.Contains(extensionsOf(t, cfg), " same => n,Goto("+FailsafeDeviceContext+",${REPLACE(EXTEN,\\,:X,x)},1)") {
			t.Errorf("%s: the device context hands a dialled string with a comma to the failsafe as it is", country)
		}
		if ends := ",:X" + "x" + ";" + "pPwW"; len(ends) != len(numbering.NumberEnds) || strings.Trim(numbering.NumberEnds, ends) != "" {
			t.Errorf("the engine ends a number at %q, the failsafe at %q", numbering.NumberEnds, ends)
		}
		if !strings.Contains(renderPJSIP(cfg).b.String(), "\nignore_uri_user_options = yes\n") {
			t.Error("Asterisk keeps URI parameters after a semicolon in the dialled number")
		}
		if decodeFilter(t, digits) != numbering.EmergencyDigits || decodeFilter(t, seps) != numbering.EmergencySeparators {
			t.Errorf("%s: FILTER keeps other bytes than numbering", country)
		}
		// What the second try does, byte by byte, is what EmergencyKey
		// does.
		for c := 0; c < 256; c++ {
			b := byte(c)
			kept := strings.IndexByte(numbering.EmergencyDigits, b) >= 0
			dropped := strings.IndexByte(numbering.EmergencySeparators, b) >= 0
			ends := strings.IndexByte(numbering.NumberEnds, b) >= 0
			key, ok := numbering.EmergencyKey("1" + string([]byte{b}) + "2")
			switch {
			case kept && (!ok || key != "1"+string([]byte{b})+"2"):
				t.Errorf("byte %#x is kept by FILTER, not by EmergencyKey", b)
			case dropped && (!ok || key != "12"):
				t.Errorf("byte %#x is dropped by the failsafe, not by EmergencyKey", b)
			case ends && (!ok || key != "1"):
				t.Errorf("byte %#x ends the number in the failsafe, not in EmergencyKey", b)
			case !kept && !dropped && !ends && ok:
				t.Errorf("byte %#x is refused by the failsafe, not by EmergencyKey", b)
			}
		}
		// The failsafe drops the # after the last digit, a run of them one
		// per pass, and only there, as EmergencyKey does.
		for in, want := range map[string]string{
			"12#": "12", "12##": "12", "12###": "12", "*#": "*#", "*##": "*##", "#": "#", "##": "##",
			"1#2": "1#2", "1#2##": "1#2", "#31#112##": "#31#112", "1*#": "1*#",
			"112" + strings.Repeat("#", 20): "112",
		} {
			if key, ok := numbering.EmergencyKey(in); !ok || key != want {
				t.Errorf("EmergencyKey(%q) = %q, want %q", in, key, want)
			}
			if got := failsafeSendKey(in); got != want {
				t.Errorf("the failsafe reads %q as %q, want %q", in, got, want)
			}
		}
		// A pause, a wait and "ext" end the number in both (P158)
		for _, in := range []string{"112p4", "112P4", "112w", "112W5", "112ext5", "112 EXT 5", "112Ext.5", "11p2",
			"112 e5", "112e", "1ex12", "11E2", "112,p", "112x5p"} {
			key, ok := numbering.EmergencyKey(in)
			got, gok := failsafeClean(in)
			if key != got || ok != gok {
				t.Errorf("%q: EmergencyKey %q %v, the failsafe %q %v", in, key, ok, got, gok)
			}
		}
	}
}

// failsafeClean is the failsafe's second try on a dialled string, step by
// step as the dialplan writes it: an x for a comma, colon or X, small
// letters, an x for "ext", p and w, the part before the first x, the
// separators and the send key off; false when a byte FILTER does not keep
// is left.
func failsafeClean(dialled string) (string, bool) {
	s := strings.NewReplacer(",", "x", ":", "x", "X", "x").Replace(dialled)
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ext", "x")
	s = strings.NewReplacer("p", "x", "w", "x").Replace(s)
	s, _, _ = strings.Cut(s, "x")
	s, _, _ = strings.Cut(s, ";")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case strings.IndexByte(numbering.EmergencyDigits, s[i]) >= 0:
			b.WriteByte(s[i])
		case strings.IndexByte(numbering.EmergencySeparators, s[i]) >= 0:
		default:
			return "", false
		}
	}
	return failsafeSendKey(b.String()), true
}

// failsafeSendKey runs the failsafe's send key passes on a clean string:
// while REGEX [0-9]#+$ matches, the last byte goes.
func failsafeSendKey(s string) string {
	re := regexp.MustCompile(`[0-9]#+$`)
	for re.MatchString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// The server's route is the default of every device without its own, and
// the failsafe tries its trunks in turn until one answers.
func TestFailsafeEmergencyTriesEveryTrunkOfTheRoute(t *testing.T) {
	got := extensionsOf(t, sampleConfig())
	i := strings.Index(got, "exten => 112,1,")
	if i < 0 {
		t.Fatal("no emergency route for 112")
	}
	route := got[i:]
	route = route[:strings.Index(route, "(done),Hangup()")]
	for _, want := range []string{
		"Set(" + EmergencyTrunkVar + "1=trk-t1)",
		"Set(" + EmergencyCallerIDVar + "1=+493023125100)",
		"Set(" + EmergencyTrunkVar + "2=trk-t2)",
		"(route),Set(NPBX_HOP=1)",
		"Set(NPBX_TRUNK=${" + EmergencyTrunkVar + "${NPBX_HOP}})",
		`GotoIf($["${NPBX_TRUNK}" = ""]?none)`,
		`Set(NPBX_LAST=${IF($["${` + EmergencyTrunkVar + `2}" = ""]?1:0)})`,
		`Set(NPBX_RING=${IF($["${NPBX_LAST}" = "1"]?600:30)})`,
		"Set(CALLERID(num)=${" + EmergencyCallerIDVar + "${NPBX_HOP}})",
		"Set(CALLERID(num-pres)=allowed)",
		"Set(NPBX_START=${EPOCH})",
		"Dial(PJSIP/${EXTEN}@${NPBX_TRUNK},${NPBX_RING},i)",
		`GotoIf($["${DIALSTATUS}" = "ANSWER"]?done)`,
		"Gosub(" + FailsafeEmergencyNextContext + ",s,1)",
		`GotoIf($["${NPBX_TRUNK}" = ""]?none:hop)`,
		"(none),Hangup(34)",
	} {
		if !strings.Contains(route, want) {
			t.Errorf("the route of 112 lacks %s:\n%s", want, route)
		}
	}
	// The second trunk has no caller ID of its own: none is set for it.
	if strings.Contains(route, EmergencyCallerIDVar+"2=") {
		t.Error("a caller ID for a hop without one")
	}
}

// The next hop of the failsafe's emergency route (#2264): a hop that rang
// until its ring time ran out (NOANSWER, a ring time, and that long since
// the Dial began) is left, one that refused or failed is not, whatever its
// status; the next hop of the route rings for the ring time while another
// hop or a hop left follows; once the route is through the hops left are
// dialled again in their order, and a round over them leaves the ones that
// only rang for the next round; with none left, or once the last one rang
// out its ten minutes (#3476), NPBX_TRUNK is empty and the call ends.
func TestFailsafeEmergencyGoesBackToHopsLeftAtTheRingTime(t *testing.T) {
	got := extensionsOf(t, sampleConfig())
	next := strings.Join(sectionOf(t, got, FailsafeEmergencyNextContext), "\n")
	want := []string{
		`exten => s,1,GotoIf($[("${DIALSTATUS}" = "NOANSWER") & ("${NPBX_RING}" != "") & ("${NPBX_START}" != "") & (0${EPOCH} - 0${NPBX_START} >= 0${NPBX_RING} - 1)]?left)`,
		`(next),GotoIf($["${NPBX_PASS}" != ""]?again)`,
		"Set(NPBX_HOP=$[${NPBX_HOP} + 1])",
		"Set(NPBX_TRUNK=${" + EmergencyTrunkVar + "${NPBX_HOP}})",
		`GotoIf($["${NPBX_TRUNK}" = ""]?again)`,
		`Set(NPBX_LAST=${IF($["${` + EmergencyTrunkVar + `$[${NPBX_HOP} + 1]}${NPBX_LEFT}" = ""]?1:0)})`,
		`Set(NPBX_RING=${IF($["${NPBX_LAST}" = "1"]?600:30)})`,
		"Return()",
		`(again),GotoIf($["${NPBX_AGAIN}" != ""]?shift)`,
		`GotoIf($["${NPBX_LEFT}" = ""]?end)`,
		"Set(NPBX_AGAIN=${NPBX_LEFT})",
		"Set(NPBX_LEFT=)",
		"Set(NPBX_PASS=1)",
		"(shift),Set(NPBX_HOP=${SHIFT(NPBX_AGAIN)})",
		"Set(NPBX_TRUNK=${" + EmergencyTrunkVar + "${NPBX_HOP}})",
		`Set(NPBX_LAST=${IF($["${NPBX_AGAIN}" = ""]?1:0)})`,
		`Set(NPBX_RING=${IF($["${NPBX_LAST}" = "1"]?600:30)})`,
		"Return()",
		"(end),Set(NPBX_TRUNK=)",
		"Return()",
		`(left),GotoIf($["${NPBX_LAST}" = "1"]?end)`,
		"Set(PUSH(NPBX_LEFT)=${NPBX_HOP})",
		"Goto(next)",
	}
	at := 0
	for _, w := range want {
		i := strings.Index(next[at:], w)
		if i < 0 {
			t.Fatalf("%s lacks %s after position %d:\n%s", FailsafeEmergencyNextContext, w, at, next)
		}
		at += i + len(w)
	}
}

// A hop of the failsafe's emergency route rings for the emergency ring
// time when another hop follows, the last one for ten minutes (#2264, #3476);
// the time is the configuration's, and Validate refuses one out of range.
func TestFailsafeEmergencyRingTime(t *testing.T) {
	cfg := sampleConfig()
	cfg.Emergency.RingSeconds = 45
	got := extensionsOf(t, cfg)
	if !strings.Contains(got, `" = "1"]?600:45)})`) || strings.Contains(got, `?600:30)})`) {
		t.Errorf("the ring time of 45 s is not in the emergency route:\n%s", got)
	}
	for _, bad := range []int{MinEmergencyRingSeconds - 1, MaxEmergencyRingSeconds + 1, -5} {
		cfg.Emergency.RingSeconds = bad
		if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "emergency.ring_seconds") {
			t.Errorf("ring seconds %d: %v, want a refusal", bad, err)
		}
	}
	for _, ok := range []int{0, MinEmergencyRingSeconds, MaxEmergencyRingSeconds} {
		cfg.Emergency.RingSeconds = ok
		if err := Validate(cfg); err != nil {
			t.Errorf("ring seconds %d: %v", ok, err)
		}
	}
}

func TestFailsafeWithoutFallbackRefusesInbound(t *testing.T) {
	cfg := sampleConfig()
	cfg.InboundFallback = InboundFallback{}
	got := extensionsOf(t, cfg)
	i := strings.Index(got, "["+FailsafeInboundContext+"]")
	if i < 0 {
		t.Fatal("no inbound failsafe context")
	}
	// At once, as before: a caller from outside never waits for the
	// server (#2357), a waiting call would hold one of the line's channels
	if ctx := contextOf(t, got, FailsafeInboundContext); !strings.Contains(ctx, "exten => s,1,Hangup(34)") || strings.Contains(ctx, ServerWaitContext) {
		t.Errorf("inbound failsafe without a fallback:\n%s", ctx)
	}
}

func TestDevicesWithTheirOwnEmergencyRouteSetIt(t *testing.T) {
	vars := func(cfg Config) map[string][]string {
		files, err := Render(cfg)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, l := range parseConf(t, files[FilePJSIPDevices]) {
			if l.Name == "set_var" {
				out[l.Section] = append(out[l.Section], l.Value)
			}
		}
		return out
	}
	// d2b3's department has its own trunk first, then the server's.
	got := vars(sampleConfig())["dev-d2b3"]
	want := []string{EmergencyTrunkVar + "1=trk-t4", EmergencyCallerIDVar + "1=+493023125001",
		EmergencyTrunkVar + "2=trk-t1", EmergencyCallerIDVar + "2=+493023125001"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("dev-d2b3 set_var: %v, want %v", got, want)
	}
	// Without a route of its own a device sets nothing and takes the
	// server's in the dialplan.
	cfg := sampleConfig()
	cfg.Devices[2].EmergencyRoute = nil
	if got := vars(cfg)["dev-d2b3"]; len(got) != 0 {
		t.Fatalf("dev-d2b3 set_var without a route: %v", got)
	}
}

func TestHintsGoIntoTheirDepartmentAndScopesIncludeOnlyTheirs(t *testing.T) {
	cfg := sampleConfig()
	cfg.Hints = append(cfg.Hints, Hint{Extension: "300", DeviceIDs: []string{"d2b3"}, Department: "3"})
	cfg.SubscribeScopes = append(cfg.SubscribeScopes, SubscribeScope{ID: "s2", Departments: []string{"3"}})
	got := extensionsOf(t, cfg)
	section := func(name string) string {
		i := strings.Index(got, "["+name+"]\n")
		if i < 0 {
			t.Fatalf("no context %s in:\n%s", name, got)
		}
		rest := got[i+len(name)+3:]
		if j := strings.Index(rest, "\n["); j >= 0 {
			rest = rest[:j]
		}
		return rest
	}
	if s := section("neopbx-hints-d3"); !strings.Contains(s, "exten => 300,hint,PJSIP/dev-d2b3") || strings.Contains(s, "exten => 100,") {
		t.Errorf("department 3 holds:\n%s", s)
	}
	if s := section("neopbx-hints-d2"); !strings.Contains(s, "exten => 100,hint,PJSIP/dev-d1a2&PJSIP/dev-w9c8&Stasis:ext-100,CustomPresence:100") {
		t.Errorf("department 2 holds:\n%s", s)
	}
	if s := section("neopbx-blf-s2"); !strings.Contains(s, "include => neopbx-hints-d3") || strings.Contains(s, "neopbx-hints-d2") {
		t.Errorf("scope s2 includes:\n%s", s)
	}
	if s := section("neopbx-blf-s1"); !strings.Contains(s, "include => neopbx-hints-d2") || !strings.Contains(s, "include => neopbx-hints-d3") {
		t.Errorf("scope s1 includes:\n%s", s)
	}
	if s := section(HintContext); strings.Contains(s, "exten => 300,") || strings.Contains(s, "exten => 100,") {
		t.Errorf("the general hint context holds department hints:\n%s", s)
	}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	devs := string(files[FilePJSIPDevices])
	if !strings.Contains(devs, "subscribe_context = neopbx-blf-s1") || !strings.Contains(devs, "subscribe_context = "+HintContext) {
		t.Errorf("devices subscribe in the wrong contexts:\n%s", devs)
	}
}

func TestADeviceNeedsAKnownSubscribeScope(t *testing.T) {
	cfg := sampleConfig()
	cfg.Devices[0].SubscribeScope = "nope"
	cfg.SubscribeScopes = append(cfg.SubscribeScopes, SubscribeScope{ID: "s1"}, SubscribeScope{ID: "Bad", Departments: []string{"2", "2"}})
	err := Validate(cfg)
	for _, want := range []string{"devices[0].subscribe_scope", "subscribe_scopes[1].id", "subscribe_scopes[2].id", "subscribe_scopes[2].departments[1]"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Validate did not refuse %s: %v", want, err)
		}
	}
}

func TestAHintWithoutDevicesFollowsTheCustomState(t *testing.T) {
	cfg := sampleConfig()
	cfg.Hints = append(cfg.Hints, Hint{Extension: "205", CustomState: true, Presence: true, Department: "2"})
	if got := extensionsOf(t, cfg); !strings.Contains(got, "exten => 205,hint,Stasis:ext-205,CustomPresence:205") {
		t.Errorf("no hint for 205 in:\n%s", got)
	}
	cfg.Hints[len(cfg.Hints)-1].CustomState = false
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "device_ids") {
		t.Errorf("a hint without devices and custom state passed: %v", err)
	}
}

// sectionOf returns the lines of a context of extensions.conf.
func sectionOf(t *testing.T, conf, context string) []string {
	t.Helper()
	i := strings.Index(conf, "["+context+"]\n")
	if i < 0 {
		t.Fatalf("no context %s", context)
	}
	sec := conf[i+len(context)+3:]
	if j := strings.Index(sec, "\n["); j >= 0 {
		sec = sec[:j]
	}
	var out []string
	for _, l := range strings.Split(sec, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, ";") {
			out = append(out, l)
		}
	}
	return out
}

// With outbound rules that take an outside line off, the failsafe holds
// the plain forms once and one step per line, in the rules' order, that
// takes the line off and tries the rest, then the rest after the line's
// prepend, as a form (P152, P153a). Its size is the number of lines, the
// same in every country, and the device context lists no form twice.
func TestFailsafeReadsTheOutsideLinesInOneSmallContext(t *testing.T) {
	lines := []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8", Prepend: "030"}, {Digits: 2}, {Prefix: "*7", Digits: 1}}
	render := func(country string, lines []numbering.OutsideLine) string {
		cfg := sampleConfig()
		cfg.Emergency.Countries = []string{country}
		cfg.Emergency.Numbers, cfg.Emergency.Aliases = nil, nil
		cfg.Emergency.OutsideLines = lines
		return extensionsOf(t, cfg)
	}
	var size int
	for _, country := range numbering.Countries() {
		plain, _ := failsafeDevices(t, render(country, nil))
		conf := render(country, lines)
		lit, _ := failsafeDevices(t, conf)
		if !maps.Equal(lit, plain) {
			t.Errorf("%s: the device context has %d forms with lines, %d without", country, len(lit), len(plain))
		}
		steps := sectionOf(t, conf, FailsafeLinesContext)
		// The steps up to the codes that hide or show the number, which
		// are the country's own (France adds 3651).
		lineSteps := slices.IndexFunc(steps, func(l string) bool { return strings.Contains(l, "(codes)") })
		if size == 0 {
			size = lineSteps
		} else if lineSteps != size {
			t.Errorf("%s: %d lines of steps, %d elsewhere", country, lineSteps, size)
		}
		for _, want := range []string{
			`same => n(s1),Set(NPBX_LINE_NEXT=s2)`,
			`same => n,GotoIf($["${EXTEN:0:1}" = "9" & ${LEN(${EXTEN})} > 1]?neopbx-failsafe-devices,${EXTEN:1},1)`,
			`same => n,GotoIf($["${EXTEN:0:1}" = "8" & ${LEN(${EXTEN})} > 1]?neopbx-failsafe-devices,${EXTEN:1},1)`,
			`same => n,GotoIf($["${EXTEN:0:1}" = "8" & ${LEN(${EXTEN})} > 1]?neopbx-failsafe-devices,030${EXTEN:1},1)`,
			`same => n,GotoIf($[${LEN(${FILTER(0123456789,${EXTEN:0:2})})} = 2 & ${LEN(${EXTEN})} > 2]?neopbx-failsafe-devices,${EXTEN:2},1)`,
			`same => n,GotoIf($["${EXTEN:0:2}" = "*7" & ${LEN(${FILTER(0123456789,${EXTEN:2:1})})} = 1 & ${LEN(${EXTEN})} > 3]?neopbx-failsafe-devices,${EXTEN:3},1)`,
			`same => n(s5),Set(NPBX_LINE_NEXT=codes)`,
			`same => n(codes),NoOp(no line took it)`,
			// No line took it: one code off, the rest from the start (P158a)
			`same => n,GotoIf($["${EXTEN:0:4}" = "#31#" & ${LEN(${EXTEN})} > 4]?code1)`,
			`same => n(code1),Set(NPBX_LINE_NEXT=)`,
			`same => n,Goto(neopbx-failsafe-devices,${EXTEN:4},1)`,
		} {
			if !slices.Contains(steps, want) {
				t.Errorf("%s: no %q in\n%s", country, want, strings.Join(steps, "\n"))
			}
		}
		// The device context hands a clean string that is no form to the
		// lines, and comes back to the step after the last one tried.
		devices := strings.Join(sectionOf(t, conf, FailsafeDeviceContext), "\n")
		// Inside a line's rest the codes come off there, any number of
		// them; before any line the lines are read first (P158a).
		for _, want := range []string{
			`same => n,GotoIf($["${NPBX_LINE_NEXT}" = ""]?lines)
same => n,GotoIf($["${NPBX_DIALLED:0:4}" = "#31#" & ${LEN(${NPBX_DIALLED})} > 4]?neopbx-failsafe-devices,${NPBX_DIALLED:4},1)
same => n,GotoIf($["${NPBX_DIALLED:0:4}" = "*31#" & ${LEN(${NPBX_DIALLED})} > 4]?neopbx-failsafe-devices,${NPBX_DIALLED:4},1)`,
			`same => n,Goto(neopbx-failsafe-lines,${NPBX_LINE_REST},${NPBX_LINE_NEXT})
same => n(lines),NoOp(the outside lines)`,
			`same => n,Goto(neopbx-failsafe-lines,${EXTEN},1)`,
		} {
			if !strings.Contains(devices, want) {
				t.Errorf("%s: no %q in the device context:\n%s", country, want, devices)
			}
		}
	}
	// The plan with the most forms and the cap of different lines: the
	// file stays small. The cap is this test's own number, no limit of
	// Asterisk: the file was 70 KB in December 2026, and 96 KB leaves
	// room for the steps the failsafe gains now and then (a few hundred
	// bytes to 2 KB each) while a file that grows with lines times forms
	// by mistake, which at least doubles it, still fails here.
	var many []numbering.OutsideLine
	for i := 0; i < MaxOutsideLines; i++ {
		many = append(many, numbering.OutsideLine{Prefix: fmt.Sprint(10 + i), Digits: i % 3, Prepend: "0"})
	}
	if conf := render("FR", many); len(conf) > 96<<10 {
		t.Errorf("extensions.conf with %d lines in France: %d bytes", MaxOutsideLines, len(conf))
	}
}

// Without an outside line the failsafe is as it always was: no context of
// lines, and the device context refuses a clean string that is no form.
func TestFailsafeWithoutOutsideLinesHasNoLineContext(t *testing.T) {
	cfg := sampleConfig()
	conf := extensionsOf(t, cfg)
	if strings.Contains(conf, "["+FailsafeLinesContext+"]") || strings.Contains(conf, lineRestVar) || strings.Contains(conf, lineNextVar) {
		t.Errorf("a failsafe without lines:\n%s", conf)
	}
}

// With one country the failsafe holds no pass of its own country; with
// Germany and Austria a form only one of them has is taken on the first
// pass only from a device of that country, the other country being the
// only one named in its condition, and the device carries its country
// (P156a). A form both have (112) stays as it was.
func TestFailsafeReadsTheDevicesOwnCountryFirst(t *testing.T) {
	cfg := sampleConfig()
	if conf := extensionsOf(t, cfg); strings.Contains(conf, FailsafeOtherContext) || strings.Contains(conf, "NPBX_EMERGENCY_PASS") {
		t.Fatalf("one country:\n%s", conf)
	}
	cfg.Emergency.Countries = []string{"DE", "AT"}
	cfg.Devices[0].EmergencyCountry = "AT"
	conf := extensionsOf(t, cfg)
	for _, want := range []string{
		`exten => 133,1,GotoIf($["${NPBX_EMERGENCY_PASS}" != "all" & ("${NPBX_EMERGENCY_COUNTRY}" = "DE")]?other)`,
		`exten => 110,1,GotoIf($["${NPBX_EMERGENCY_PASS}" != "all" & ("${NPBX_EMERGENCY_COUNTRY}" = "AT")]?other)`,
		"exten => 112,1,Goto(" + FailsafeEmergencyContext + ",112,1)",
		"[" + FailsafeOtherContext + "]",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("missing %q in\n%s", want, conf)
		}
	}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["pjsip_devices.conf"]), "set_var = NPBX_EMERGENCY_COUNTRY=AT") {
		t.Errorf("the device's country is not on its endpoint")
	}
	cfg.Devices[0].EmergencyCountry = "at"
	if _, err := Render(cfg); err == nil {
		t.Error("a country in small letters was taken")
	}
}

// A string that is no form on the device's own pass is read again over
// every country once the lines and codes are read: the lines' last step
// goes to the other countries' context on the own pass only, and that
// context's s starts the dialled string from scratch with no line or code
// taken off (P156a). Without it a Swiss phone loses 110 and 9110 with the
// server down, and a head office phone every site's number.
func TestFailsafeReadsAgainOverEveryCountryAfterTheOwnPass(t *testing.T) {
	cfg := sampleConfig()
	cfg.Emergency.Countries = []string{"DE", "CH"}
	cfg.Devices[0].EmergencyCountry = "CH"
	for _, lines := range []bool{false, true} {
		cfg.Emergency.OutsideLines = nil
		if lines {
			cfg.Emergency.OutsideLines = []numbering.OutsideLine{{Prefix: "9"}}
		}
		conf := extensionsOf(t, cfg)
		other := conf[strings.Index(conf, "["+FailsafeOtherContext+"]"):]
		if i := strings.Index(other[1:], "\n["); i >= 0 {
			other = other[:i+1]
		}
		want := []string{
			"exten => s,1,Set(" + passVar + "=all)",
			" same => n,Set(" + lineNextVar + "=)",
			" same => n,Goto(" + FailsafeDeviceContext + ",${" + origVar + "},1)",
		}
		if !strings.Contains(other, strings.Join(want, "\n")) {
			t.Errorf("lines %v: the pass over every country does not start afresh:\n%s", lines, other)
		}
		if lines {
			step := ` same => n(none),GotoIf($["${` + passVar + `}" = "own"]?` + FailsafeOtherContext + ",s,1)"
			linesCtx := conf[strings.Index(conf, "["+FailsafeLinesContext+"]"):]
			if !strings.Contains(linesCtx, step+"\n"+waitStep("")+"\n same => n,Hangup(34)") {
				t.Errorf("the lines' last step does not read again over every country:\n%s", linesCtx)
			}
		} else if !strings.Contains(other, " same => n(go),Goto("+FailsafeOtherContext+",s,1)") {
			t.Errorf("without lines the other countries' context does not read again:\n%s", other)
		}
	}
}

// waitStep is the first step of a refusal: back to the engine through
// ServerWaitContext while it may be on its way back (#2357).
func waitStep(label string) string {
	step := " same => n"
	if label != "" {
		step += "(" + label + ")"
	}
	return fmt.Sprintf(`%s,GotoIf($[${LEN(${%s})} > 0 & ${LEN(${FILTER(%s,${%s})})} = ${LEN(${%s})} & 0${%s} < %d]?%s,s,1)`,
		step, serverExtenVar, filterChars(waitable), serverExtenVar, serverExtenVar, serverTriesVar, ServerWaitTries, ServerWaitContext)
}
