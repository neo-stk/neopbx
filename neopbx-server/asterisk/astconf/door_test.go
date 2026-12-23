package astconf

import (
	"strings"
	"testing"
)

// Every call the failsafe connects with a door station takes the tones off
// it first: the calls it rings as a fallback, with an outside number beside
// it or without, and its emergency calls on both routes (#2783). A server
// without door stations writes no step of it.
func TestTheFailsafeKeepsTonesFromDoorStations(t *testing.T) {
	const step = "Set(PJSIP_DTMF_MODE()=none)"
	text := func(w *confWriter) string {
		b, err := w.bytes()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	render := func(door, number bool) string {
		cfg := sampleConfig()
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == "d1a2" {
				cfg.Devices[i].DoorStation = door
			}
		}
		if !number {
			cfg.InboundFallback.Number, cfg.InboundFallback.TrunkID, cfg.InboundFallback.Mark = "", "", ""
		}
		if err := Validate(cfg); err != nil {
			t.Fatal(err)
		}
		if set := strings.Contains(text(renderDevices(cfg)), "\nset_var = "+DoorStationVar+"=1\n"); set != door {
			t.Errorf("the endpoint of a door station is marked: %v, want %v", set, door)
		}
		return text(renderExtensions(cfg))
	}
	for _, number := range []bool{false, true} {
		if got := render(false, number); strings.Contains(got, step) || strings.Contains(got, FailsafeDoorContext) {
			t.Error("the dialplan of a server without door stations takes tones off")
		}
		got := render(true, number)
		if door := contextOf(t, got, FailsafeDoorContext); !strings.Contains(door, step) || !strings.Contains(door, ",Hangup()") {
			t.Errorf("no step takes the tones off, or a station that keeps them still rings:\n%s", door)
		}
		for _, l := range strings.Split(contextOf(t, got, FailsafeInboundContext), "\n") {
			if strings.Contains(l, ",Dial(") && !strings.Contains(l, "b("+FailsafeDoorContext+"^s^1)") && !strings.Contains(l, "b("+FailsafeLoopContext+"^mark^1)") {
				t.Errorf("rings a door station with its tones: %s", l)
			}
		}
		if number {
			loop := contextOf(t, got, FailsafeLoopContext)
			if mark := loop[strings.Index(loop, "exten => mark"):]; !strings.Contains(mark, "Gosub("+FailsafeDoorContext+",s,1)") {
				t.Errorf("the calls that go out beside an outside number keep the tones:\n%s", mark)
			}
		}
		for _, e := range extensionsIn(contextOf(t, got, FailsafeEmergencyContext)) {
			all := strings.Join(e, "\n")
			route, off, dial := strings.Index(all, "n(route)"), strings.Index(all, step), strings.Index(all, ",Dial(")
			if route < 0 || off < route || dial < off {
				t.Errorf("an emergency call of a door station keeps the tones:\n%s", all)
			}
		}
	}
}
