package numbering

import "testing"

// An emergency number after the digits an outbound rule takes off is an
// emergency number (P152): "9112" with an outside-line 9, "8 0049 112"
// with an 8, "99112" with a two-digit prefix. Without such a rule it is
// none, and a rule that takes nothing off adds nothing.
func TestEmergencyAfterAnOutsideLine(t *testing.T) {
	p, err := Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	lines := []OutsideLine{{Strip: "9"}, {Strip: "8"}, {Strip: "99"}, {Strip: "7", Prepend: "0"}}
	for in, want := range map[string]string{
		"112": "112", "0112": "112", "9112": "112", "9 110": "110", "90112": "112", "9+49112": "112",
		"8 0049 112": "112", "99112": "112", "#31#9112": "112", "*31# 9 112": "112", "7112": "112", "9#31#112": "112",
	} {
		got, ok := p.EmergencyVia(in, lines)
		if want == "" {
			if ok {
				t.Errorf("EmergencyVia(%q) = %q, want none", in, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("EmergencyVia(%q) = %q %v, want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"9112", "99112", "8112"} {
		if n, ok := p.EmergencyVia(in, nil); ok {
			t.Errorf("without a rule %q is %s", in, n)
		}
	}
	// The failsafe's forms are the engine's: every form of
	// EmergencyFormsVia reads as the same number through EmergencyVia.
	forms := p.EmergencyFormsVia(lines)
	if len(forms) <= len(p.EmergencyForms()) {
		t.Fatalf("%d forms with the lines, %d without", len(forms), len(p.EmergencyForms()))
	}
	for f, n := range forms {
		if got, ok := p.EmergencyVia(f, lines); !ok || got != n {
			t.Errorf("form %q is %s in the failsafe, %q %v in the engine", f, n, got, ok)
		}
	}
}
