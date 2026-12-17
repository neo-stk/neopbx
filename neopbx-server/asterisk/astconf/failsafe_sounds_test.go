package astconf

import (
	"fmt"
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
	var b strings.Builder
	if quiet {
		b.WriteString(step + `,ExecIf($["${` + EmergencyOnlyVar + `}" != ""]?Hangup(34))` + "\n")
		step = " same => n"
	}
	fmt.Fprintf(&b, "%s,Set(TIMEOUT(absolute)=%d)\n", step, FailsafeRefusalLimit)
	b.WriteString(" same => n,Progress()\n same => n,Playback(" + strings.Join(sounds, "&") + ",noanswer)\n same => n,Hangup(34)")
	return b.String()
}

// The failsafe plays its prompts before it refuses, as early media, and
// then ends with cause 34 as before: emergency.failsafe to a call it does
// not put through, emergency.no_route to an emergency call no line took.
// Without sounds it refuses at once, as before (#232).
func TestTheFailsafePlaysItsPromptsBeforeItRefuses(t *testing.T) {
	got := extensionsOf(t, soundConfig(t))
	device := contextOf(t, got, FailsafeDeviceContext)
	if want := refusal("refuse", true, testRefused); !strings.Contains(device, want) {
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
	if strings.Contains(plain, "Playback(") || strings.Contains(plain, "TIMEOUT(") || strings.Contains(plain, "exten => T,") ||
		!strings.Contains(plain, " same => n(refuse),Hangup(34)") {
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
			case strings.Contains(l, "Progress(") || strings.Contains(l, "Playback(") || strings.Contains(l, "TIMEOUT("):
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
	if !strings.Contains(device, " same => n(refuse),Hangup(34)") {
		t.Errorf("another number is not refused at once:\n%s", device)
	}
	for _, n := range emergencyNumberSet(cfg.Emergency) {
		want := "exten => " + n + ",1,NoOp(no emergency route)\n" + refusal("", false, testNoRoute)
		if !strings.Contains(device, want) {
			t.Errorf("%s does not hear that no line took it:\n%s", n, device)
		}
	}
	if !strings.Contains(device, "exten => T,1,Hangup(34)") {
		t.Error("the no route prompt has no time limit")
	}
}

// A device that may only make emergency calls runs in the failsafe's
// context while the server runs too: a number it may not call is refused
// without the emergency mode prompt, as before (#232).
func TestAnEmergencyOnlyDeviceIsRefusedWithoutTheEmergencyModePrompt(t *testing.T) {
	cfg := soundConfig(t)
	cfg.Devices[0].EmergencyOnly = true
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
	plays, quiet := strings.Count(dialplan, "Playback("+strings.Join(testRefused, "&")), strings.Count(dialplan, `ExecIf($["${`+EmergencyOnlyVar+`}" != ""]?Hangup(34))`)
	if plays == 0 || plays != quiet {
		t.Errorf("%d refusals with the emergency mode prompt, %d of them end an emergency only device's call first", plays, quiet)
	}
}

// A refused call hears its prompt for at most FailsafeRefusalLimit
// seconds, then ends with cause 34; the limit is never set on a path that
// dials.
func TestTheFailsafeLimitsTheRefusal(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(cfg *Config)
	}{
		{"one country", nil},
		{"outside lines and countries", func(cfg *Config) {
			cfg.Emergency.Countries = []string{"DE", "AT"}
			cfg.Emergency.OutsideLines = []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8", Prepend: "030"}}
		}},
		{"no route", func(cfg *Config) {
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
		for _, name := range []string{FailsafeDeviceContext, FailsafeEmergencyContext, FailsafeLinesContext} {
			if !strings.Contains(got, "\n["+name+"]\n") {
				continue
			}
			ctx := contextOf(t, got, name)
			limited := false
			for _, ext := range extensionsIn(ctx) {
				for i, l := range ext {
					if !strings.Contains(l, "TIMEOUT(absolute)") {
						continue
					}
					limited = true
					// Nothing between the limit and the end of the call: it
					// never sits on a path that dials
					if !strings.Contains(l, fmt.Sprintf("Set(TIMEOUT(absolute)=%d)", FailsafeRefusalLimit)) || i+3 >= len(ext) ||
						!strings.HasSuffix(ext[i+1], ",Progress()") || !strings.Contains(ext[i+2], ",Playback(") || !strings.HasSuffix(ext[i+3], ",Hangup(34)") {
						t.Errorf("%s, %s: the limit is not right before the prompt and the end: %v", c.name, name, ext)
					}
				}
			}
			if limited != strings.Contains(ctx, "exten => T,1,Hangup(34)") {
				t.Errorf("%s, %s: a limit without a T extension that ends with cause 34, or the other way round:\n%s", c.name, name, ctx)
			}
		}
	}
}
