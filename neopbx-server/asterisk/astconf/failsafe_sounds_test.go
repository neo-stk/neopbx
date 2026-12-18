package astconf

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

var (
	testRefused = []string{"/var/lib/neopbx/media/sounds/de/emergency/failsafe-1", "/var/lib/neopbx/media/sounds/de/emergency/failsafe-2"}
	testNoRoute = []string{"/var/lib/neopbx/media/sounds/de/emergency/no_route"}
)

// soundConfig is the sample configuration with both failsafe prompts.
func soundConfig(t *testing.T) Config {
	t.Helper()
	cfg := sampleConfig()
	cfg.Emergency.Sounds = FailsafeSounds{Refused: testRefused, NoRoute: testNoRoute}
	// The Asterisk build has it (pbx/modules.txt)
	cfg.Modules = append(cfg.Modules, "app_playback")
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// contextOf is one context of the dialplan, its header line to the next
// context.
func contextOf(t *testing.T, dialplan, name string) string {
	t.Helper()
	i := strings.Index(dialplan, "\n["+name+"]\n")
	if i < 0 {
		t.Fatalf("no context %s", name)
	}
	s := dialplan[i+1:]
	if j := strings.Index(s, "\n["); j >= 0 {
		s = s[:j]
	}
	return s
}

// extensionsIn splits a context into its extensions, each its lines from
// "exten =>" on.
func extensionsIn(context string) [][]string {
	var out [][]string
	for _, l := range strings.Split(context, "\n") {
		switch {
		case strings.HasPrefix(l, "exten => "):
			out = append(out, []string{l})
		case strings.HasPrefix(l, " same => ") && len(out) > 0:
			out[len(out)-1] = append(out[len(out)-1], l)
		}
	}
	return out
}

func refusal(label string, quiet bool, sounds []string) string {
	step := " same => n"
	if label != "" {
		step += "(" + label + ")"
	}
	end := " same => n,Hangup(34)"
	var b strings.Builder
	if quiet {
		b.WriteString(step + `,GotoIf($["${` + EmergencyOnlyVar + `}" != ""]?quiet)` + "\n")
		step = " same => n"
		end = " same => n(quiet),Hangup(34)"
	}
	b.WriteString(step + ",Progress()\n same => n,Playback(" + strings.Join(sounds, "&") + ",noanswer)\n" + end)
	return b.String()
}

// The failsafe plays its prompts before it refuses, as early media, and
// then ends with cause 34 as before: emergency.failsafe to a call it does
// not put through, emergency.no_route to an emergency call no line took.
// Without sounds it refuses at once, as before (#232).
func TestTheFailsafePlaysItsPromptsBeforeItRefuses(t *testing.T) {
	got := extensionsOf(t, soundConfig(t))
	device := contextOf(t, got, FailsafeDeviceContext)
	if want := waitStep("refuse") + "\n" + refusal("", true, testRefused); !strings.Contains(device, want) {
		t.Errorf("a refused call does not hear the failsafe's prompt first:\n%s", device)
	}
	emergency := contextOf(t, got, FailsafeEmergencyContext)
	if want := refusal("none", false, testNoRoute); !strings.Contains(emergency, want) {
		t.Errorf("an emergency call no line took does not hear its prompt:\n%s", emergency)
	}
	if strings.Contains(device, "Answer(") || strings.Contains(emergency[:strings.Index(emergency, "n(done)")], "Answer(") {
		t.Error("the failsafe answers a call it refuses")
	}

	plain := extensionsOf(t, sampleConfig())
	if strings.Contains(plain, "Playback(") || !strings.Contains(plain, waitStep("refuse")+"\n same => n,Hangup(34)") {
		t.Error("without sounds the failsafe does not refuse at once as before")
	}

	for _, bad := range []string{"sounds/failsafe", "/a b", "/a,b", "/a&b", "/../etc/passwd", "/a(b)", "/srv/neopbx+lab/x", "/home/ops@site/x"} {
		cfg := sampleConfig()
		cfg.Emergency.Sounds.Refused = []string{bad}
		if FailsafeSoundOK(bad) {
			t.Errorf("%q: FailsafeSoundOK says yes", bad)
		}
		if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "emergency.sounds.refused[0]") {
			t.Errorf("%q: Validate = %v, want it refused", bad, err)
		}
	}
}

// No prompt and no time limit before or between the Dials of an emergency
// call: the no route prompt comes only after the last line, at n(none).
func TestTheFailsafePlaysNothingBeforeAnEmergencyCallsLastLine(t *testing.T) {
	cfg := soundConfig(t)
	cfg.Emergency.Sounds.Refused = nil
	exts := extensionsIn(contextOf(t, extensionsOf(t, cfg), FailsafeEmergencyContext))
	n := 0
	for _, ext := range exts {
		if strings.HasPrefix(ext[0], "exten => T,") {
			continue
		}
		n++
		dialled := false
		for _, l := range ext {
			switch {
			case strings.Contains(l, "Dial("):
				dialled = true
			case strings.Contains(l, "n(none)"):
				dialled = true
			case strings.Contains(l, "Progress(") || strings.Contains(l, "Playback("):
				if !dialled {
					t.Errorf("%s: %q comes before the first Dial", ext[0], l)
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no emergency number in the failsafe")
	}
}

// Without an emergency route (no line offered, or every line left out at
// apply time) an emergency number hears that no line took it, and every
// other number is refused at once, as without sounds: the emergency mode
// prompt would say that emergency calls are possible.
func TestWithoutAnEmergencyRouteTheFailsafeSaysNoLineTookIt(t *testing.T) {
	cfg := soundConfig(t)
	cfg.Emergency.Route = nil
	for i := range cfg.Devices {
		cfg.Devices[i].EmergencyRoute = nil
	}
	got := extensionsOf(t, cfg)
	if strings.Contains(got, "["+FailsafeEmergencyContext+"]") {
		t.Fatal("an emergency context without a route")
	}
	if strings.Contains(got, testRefused[0]) {
		t.Error("the emergency mode prompt plays without an emergency route")
	}
	device := contextOf(t, got, FailsafeDeviceContext)
	if !strings.Contains(device, waitStep("refuse")+"\n same => n,Hangup(34)") {
		t.Errorf("another number is not refused at once:\n%s", device)
	}
	for _, n := range emergencyNumberSet(cfg.Emergency) {
		want := "exten => " + n + ",1,NoOp(no emergency route)\n" + refusal("", false, testNoRoute)
		if !strings.Contains(device, want) {
			t.Errorf("%s does not hear that no line took it:\n%s", n, device)
		}
	}
}

// A device that may only make emergency calls runs in the failsafe's
// context while the server runs too: a number it may not call is refused
// without the emergency mode prompt, as before (#232).
func TestAnEmergencyOnlyDeviceIsRefusedWithoutTheEmergencyModePrompt(t *testing.T) {
	cfg := soundConfig(t)
	cfg.Devices[0].EmergencyOnly = true
	// The outside lines and a second country add the refusals of the
	// lines' context
	cfg.Emergency.Countries = []string{"DE", "AT"}
	cfg.Emergency.OutsideLines = []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8", Prepend: "030"}}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pjsip := string(files[FilePJSIPDevices])
	section := pjsip[strings.Index(pjsip, "["+DeviceEndpoint(cfg.Devices[0].ID)+"]"):]
	section = section[:strings.Index(section, "\n\n")]
	if !strings.Contains(section, "set_var = "+EmergencyOnlyVar+"=1") {
		t.Errorf("the emergency only device does not carry %s:\n%s", EmergencyOnlyVar, section)
	}
	if n := strings.Count(pjsip, EmergencyOnlyVar); n != 1 {
		t.Errorf("%d devices carry %s, want the one", n, EmergencyOnlyVar)
	}
	// Every refusal with the emergency mode prompt first ends the call of
	// such a device
	dialplan := string(files[FileExtensions])
	plays, quiet := strings.Count(dialplan, "Playback("+strings.Join(testRefused, "&")), strings.Count(dialplan, `GotoIf($["${`+EmergencyOnlyVar+`}" != ""]?quiet)`)
	if plays < 2 || plays != quiet {
		t.Errorf("%d refusals with the emergency mode prompt, %d of them end an emergency only device's call first", plays, quiet)
	}
}

// The prompts play through Playback, so Asterisk must load its module;
// without sounds the failsafe needs none.
func TestTheFailsafesPromptsNeedPlayback(t *testing.T) {
	if !slices.Contains(requiredModules(soundConfig(t)), "app_playback") {
		t.Error("app_playback is not required with sounds")
	}
	if slices.Contains(requiredModules(sampleConfig()), "app_playback") {
		t.Error("app_playback is required without sounds")
	}
}

// While the engine is away for a moment (an update, the seconds after
// Asterisk came back), a device's call the failsafe would refuse goes back
// to the engine first, a second at a time, ringing, ServerWaitTries times
// (#2357). Emergency numbers never wait: with a route no path to their
// first Dial goes through ServerWaitContext, without one every number and
// every form of it (the plans' forms, the aliases, after an outside line)
// has its own extension that refuses it at once. Only a refusal's first
// step waits, and only for a call whose failed Stasis marked it with its
// dialled string of waitable characters. The wait takes the mark off on
// its way back, so a call the engine took on a try and sent to the
// failsafe itself is refused at once. Calls from lines never wait.
func TestTheFailsafeWaitsForTheServerOnlyBeforeARefusal(t *testing.T) {
	lines := []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8", Prepend: "030"}}
	for _, c := range []struct {
		name    string
		noRoute bool
		change  func(cfg *Config)
	}{
		{"one country", false, nil},
		{"outside lines and countries", false, func(cfg *Config) {
			cfg.Emergency.Countries = []string{"DE", "AT"}
			cfg.Emergency.OutsideLines = lines
		}},
		{"no route", true, func(cfg *Config) {
			cfg.Emergency.Countries = []string{"DE", "AT"}
			cfg.Emergency.OutsideLines = lines
			cfg.Emergency.Route = nil
			for i := range cfg.Devices {
				cfg.Devices[i].EmergencyRoute = nil
			}
		}},
		{"no route, no sounds, no fallback", true, func(cfg *Config) {
			cfg.Emergency.Countries = []string{"DE", "AT"}
			cfg.Emergency.OutsideLines = lines
			cfg.Emergency.Sounds = FailsafeSounds{}
			cfg.InboundFallback = InboundFallback{}
			cfg.Emergency.Route = nil
			for i := range cfg.Devices {
				cfg.Devices[i].EmergencyRoute = nil
			}
		}},
	} {
		cfg := soundConfig(t)
		if c.change != nil {
			c.change(&cfg)
		}
		got := extensionsOf(t, cfg)
		jump := "?" + ServerWaitContext + ","
		if strings.Contains(got, "\n["+FailsafeEmergencyContext+"]\n") && strings.Contains(contextOf(t, got, FailsafeEmergencyContext), ServerWaitContext) {
			t.Errorf("%s: the emergency context waits for the server", c.name)
		}
		forms := map[string]bool{}
		for _, n := range emergencyNumberSet(cfg.Emergency) {
			forms[n] = true
		}
		for a := range emergencyAliases(cfg.Emergency) {
			forms[a] = true
		}
		device := extensionsIn(contextOf(t, got, FailsafeDeviceContext))
		own := map[string][]string{}
		for _, ext := range device {
			own[strings.SplitN(strings.TrimPrefix(ext[0], "exten => "), ",", 2)[0]] = ext
		}
		for f := range forms {
			ext, ok := own[f]
			switch {
			case !ok:
				t.Errorf("%s: the emergency form %s has no extension of its own", c.name, f)
			case strings.Contains(strings.Join(ext, "\n"), ServerWaitContext):
				t.Errorf("%s: the emergency form %s can wait for the server: %v", c.name, f, ext)
			case c.noRoute && !strings.HasSuffix(ext[len(ext)-1], ",Hangup(34)"):
				t.Errorf("%s: without a route %s is not refused on its own extension: %v", c.name, f, ext)
			}
		}
		// After an outside line the number reaches its own extension
		if c.change != nil && !strings.Contains(contextOf(t, got, FailsafeLinesContext), `"${EXTEN:0:1}" = "9"`) {
			t.Errorf("%s: the failsafe does not read the outside lines", c.name)
		}
		gate := ""
		for _, name := range []string{FailsafeDeviceContext, FailsafeOtherContext, FailsafeLinesContext} {
			if !strings.Contains(got, "\n["+name+"]\n") {
				continue
			}
			for _, ext := range extensionsIn(contextOf(t, got, name)) {
				for i, l := range ext {
					if !strings.Contains(l, jump) {
						continue
					}
					// Only a refusal starts with it: the next step is the
					// refusal's (the quiet check, the prompt or the hang-up)
					if i+1 >= len(ext) || !(strings.HasSuffix(ext[i+1], ",Hangup(34)") || strings.Contains(ext[i+1], EmergencyOnlyVar)) {
						t.Errorf("%s, %s: the wait is not the first step of a refusal: %v", c.name, name, ext[i:])
					}
					gate = l
				}
			}
		}
		// The gate: the mark is there, holds only waitable characters,
		// and the tries are not used up
		cond := fmt.Sprintf(`GotoIf($[${LEN(${%s})} > 0 & ${LEN(${FILTER(%s,${%s})})} = ${LEN(${%s})} & 0${%s} < %d]?%s,s,1)`,
			serverExtenVar, filterChars(waitable), serverExtenVar, serverExtenVar, serverTriesVar, ServerWaitTries, ServerWaitContext)
		if gate == "" || !strings.HasSuffix(gate, ","+cond) {
			t.Errorf("%s: the gate is %q, want %q", c.name, gate, cond)
		}
		// The wait rings, waits a second, takes the mark off and goes back
		// to the device entry's Stasis with the string it carried
		want := fmt.Sprintf("exten => s,1,Set(%s=$[0${%s} + 1])\n same => n,Ringing()\n same => n,Wait(1)\n"+
			" same => n,Set(%s=${%s})\n same => n,Set(%s=)\n same => n,Goto(%s,${%s},enter)",
			serverTriesVar, serverTriesVar, serverBackVar, serverExtenVar, serverExtenVar, DeviceContext, serverBackVar)
		if wait := contextOf(t, got, ServerWaitContext); !strings.Contains(wait, want) || len(extensionsIn(wait)) != 1 {
			t.Errorf("%s: the wait is not\n%s\nalone in\n%s", c.name, want, wait)
		}
		// The device entry marks a call only when Stasis failed, never on
		// the path that refuses a bad string, and ends a call the engine
		// had; the line entry marks nothing
		for _, ext := range extensionsIn(contextOf(t, got, DeviceContext)) {
			joined := strings.Join(ext, "\n")
			if !strings.Contains(joined, "(enter),Stasis(") {
				continue
			}
			if !strings.Contains(joined, "Stasis("+ARIApplication+",device)\n"+` same => n,GotoIf($["${STASISSTATUS}" = "FAILED"]?failed)`+"\n same => n,Hangup()") {
				t.Errorf("%s: the device entry does not end a call the engine had:\n%s", c.name, joined)
			}
			marked := 0
			for i, l := range ext {
				if strings.Contains(l, serverExtenVar) {
					marked++
					if !strings.HasPrefix(l, " same => n(failed),Set("+serverExtenVar+"=${EXTEN})") || i == 0 || !strings.Contains(ext[i-1], "Goto(") {
						t.Errorf("%s: the device entry marks a call outside its failed step: %q", c.name, l)
					}
				}
			}
			if marked != 1 {
				t.Errorf("%s: the device entry marks a call %d times:\n%s", c.name, marked, joined)
			}
		}
		if strings.Contains(contextOf(t, got, TrunkContext), serverExtenVar) || strings.Contains(contextOf(t, got, FailsafeInboundContext), ServerWaitContext) {
			t.Errorf("%s: a call from a line waits for the server", c.name)
		}
	}
}

// Every Dial the dialplan writes ignores a forward the far end asks for
// (302): Asterisk never follows a redirect on its own, past the outbound
// rules, the caller ID rules and the call records.
func TestNoDialFollowsARedirect(t *testing.T) {
	cfg := soundConfig(t)
	cfg.Trunks[0].SendPPI = true
	got := extensionsOf(t, cfg)
	dials := 0
	for _, l := range strings.Split(got, "\n") {
		i := strings.Index(l, ",Dial(")
		if i < 0 {
			continue
		}
		dials++
		// The arguments at the top level: destination, timeout, options
		args, depth, cur := []string{}, 0, ""
		for _, r := range l[i+len(",Dial(") : strings.LastIndex(l, ")")] {
			switch {
			case r == '(' || r == '{':
				depth++
			case r == ')' || r == '}':
				depth--
			case r == ',' && depth == 0:
				args, cur = append(args, cur), ""
				continue
			}
			cur += string(r)
		}
		args = append(args, cur)
		// The option letters come before any option's own arguments
		if len(args) < 3 || !strings.Contains(strings.SplitN(args[2], "(", 2)[0], "i") {
			t.Errorf("a Dial follows a redirect: %s", l)
		}
	}
	if dials < 3 {
		t.Errorf("%d Dials, want those of the emergency route, its PPI variant and the inbound fallback", dials)
	}
}

// The inbound failsafe's calls to the fallback number carry its mark, and
// a call that comes in with it (the fallback number forwarded back here)
// is refused at once with 34, before the block check and the ring, so the
// failsafe does not dial out again and again (#111). Without a fallback
// number nothing is marked or read.
func TestTheInboundFailsafeRefusesACallItsFallbackNumberSendsBack(t *testing.T) {
	cfg := sampleConfig()
	if cfg.InboundFallback.Number == "" {
		t.Fatal("the sample has no fallback number")
	}
	inbound := contextOf(t, extensionsOf(t, cfg), FailsafeInboundContext)
	ext := extensionsIn(inbound)[0]
	if want := `exten => s,1,GotoIf($["${PJSIP_HEADER(read,` + FailsafeMarkHeader + `)}" != ""]?looped)`; ext[0] != want {
		t.Errorf("the first step is %q, want %q", ext[0], want)
	}
	joined := strings.Join(ext, "\n")
	if !strings.Contains(joined, ",ib("+FailsafeMarkContext+"^s^1))") ||
		!strings.Contains(joined, " same => n(looped),Log(NOTICE,") || !strings.HasSuffix(joined, " same => n,Hangup(34)") {
		t.Errorf("the fallback is not marked or the marked call not refused:\n%s", joined)
	}
	mark := contextOf(t, extensionsOf(t, cfg), FailsafeMarkContext)
	if !strings.Contains(mark, "exten => s,1,Set(PJSIP_HEADER(add,"+FailsafeMarkHeader+")=1)\n same => n,Return()") {
		t.Errorf("the mark:\n%s", mark)
	}
	devicesOnly := sampleConfig()
	devicesOnly.InboundFallback.Number, devicesOnly.InboundFallback.TrunkID = "", ""
	got := extensionsOf(t, devicesOnly)
	if strings.Contains(got, FailsafeMarkHeader) || strings.Contains(got, "["+FailsafeMarkContext+"]") {
		t.Error("the failsafe marks or reads calls without a fallback number")
	}
}

// The inbound failsafe rings the fallback's outside number at most once
// per ring time and 15 s (#111): a call its number forwards back, without
// the mark, rings only the devices, or is refused with 34 when the
// fallback has none. The time ages out by itself in Asterisk's database.
// Nothing of it is on an emergency number's path.
func TestTheInboundFailsafeRingsTheOutsideNumberOncePerWindow(t *testing.T) {
	window := func(ring int) string {
		// Only digits of the stored time count, and a time in the future
		// rings the number too
		return fmt.Sprintf(" same => n(ring),Set(NPBX_FS_LAST=0${FILTER(0123456789,${DB(%[1]s)})})\n"+
			" same => n,GotoIf($[${EPOCH} - ${NPBX_FS_LAST} >= 0 & ${EPOCH} - ${NPBX_FS_LAST} < %[2]d]?recent)\n"+
			" same => n,Set(DB(%[1]s)=${EPOCH})\n same => n,Dial(", fallbackKey, ring+fallbackWindowExtra)
	}
	for _, c := range []struct {
		name   string
		change func(fb *InboundFallback)
		want   []string
		absent []string
	}{
		{"devices and a number", nil,
			[]string{window(45), " same => n(recent),Dial(PJSIP/dev-d1a2&PJSIP/dev-w9c8,45,i)"}, nil},
		{"a number alone", func(fb *InboundFallback) { fb.DeviceIDs = nil },
			[]string{window(45), " same => n(recent),Log(NOTICE,", " same => n,Hangup(34)"}, []string{"n(recent),Dial("}},
		{"devices alone", func(fb *InboundFallback) { fb.Number, fb.TrunkID = "", "" },
			[]string{" same => n(ring),Dial(PJSIP/dev-d1a2&PJSIP/dev-w9c8,45,i)"}, []string{"DB(", "?recent"}},
	} {
		cfg := sampleConfig()
		if c.change != nil {
			c.change(&cfg.InboundFallback)
		}
		got := extensionsOf(t, cfg)
		inbound := contextOf(t, got, FailsafeInboundContext)
		for _, w := range c.want {
			if !strings.Contains(inbound, w) {
				t.Errorf("%s: the inbound failsafe lacks %q:\n%s", c.name, w, inbound)
			}
		}
		for _, a := range c.absent {
			if strings.Contains(inbound, a) {
				t.Errorf("%s: the inbound failsafe has %q:\n%s", c.name, a, inbound)
			}
		}
		for _, name := range []string{FailsafeDeviceContext, FailsafeEmergencyContext, ServerWaitContext} {
			if strings.Contains(got, "\n["+name+"]\n") && strings.Contains(contextOf(t, got, name), "DB(") {
				t.Errorf("%s: %s reads or writes the database", c.name, name)
			}
		}
	}
}
