package astconf

import (
	"strings"
	"testing"
)

// The failsafe plays its prompts before it refuses, as early media, and
// then ends with cause 34 as before: emergency.failsafe to a call it does
// not put through, emergency.no_route to an emergency call no line took.
// Without sounds it refuses at once, as before (#232).
func TestTheFailsafePlaysItsPromptsBeforeItRefuses(t *testing.T) {
	refused := []string{"/var/lib/neopbx/media/sounds/de/emergency/failsafe-1", "/var/lib/neopbx/media/sounds/de/emergency/failsafe-2"}
	noRoute := []string{"/var/lib/neopbx/media/sounds/de/emergency/no_route"}
	cfg := sampleConfig()
	cfg.Emergency.Sounds = FailsafeSounds{Refused: refused, NoRoute: noRoute}
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	got := extensionsOf(t, cfg)
	device := got[strings.Index(got, "["+FailsafeDeviceContext+"]"):]
	device = device[:strings.Index(device[1:], "\n[")+1]
	want := " same => n(refuse),Progress()\n same => n,Playback(" + strings.Join(refused, "&") + ",noanswer)\n same => n,Hangup(34)"
	if !strings.Contains(device, want) {
		t.Errorf("a refused call does not hear the failsafe's prompt first:\n%s", device)
	}
	emergency := got[strings.Index(got, "["+FailsafeEmergencyContext+"]"):]
	want = " same => n(none),Progress()\n same => n,Playback(" + noRoute[0] + ",noanswer)\n same => n,Hangup(34)"
	if !strings.Contains(emergency, want) {
		t.Errorf("an emergency call no line took does not hear its prompt:\n%s", emergency)
	}
	if strings.Contains(device, "Answer(") || strings.Contains(emergency[:strings.Index(emergency, "n(done)")], "Answer(") {
		t.Error("the failsafe answers a call it refuses")
	}

	plain := extensionsOf(t, sampleConfig())
	if strings.Contains(plain, "Playback(") || !strings.Contains(plain, " same => n(refuse),Hangup(34)") {
		t.Error("without sounds the failsafe does not refuse at once as before")
	}

	for _, bad := range []string{"sounds/failsafe", "/a b", "/a,b", "/a&b", "/../etc/passwd", "/a(b)"} {
		cfg := sampleConfig()
		cfg.Emergency.Sounds.Refused = []string{bad}
		if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "emergency.sounds.refused[0]") {
			t.Errorf("%q: Validate = %v, want it refused", bad, err)
		}
	}
}
