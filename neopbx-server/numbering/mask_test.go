package numbering

import "testing"

func TestMaskKeepsTheLastThreeDigits(t *testing.T) {
	for in, want := range map[string]string{"+493023125010": "...010", "030 231 250 11": "...011", "12": "...12", "": "..."} {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q", in, got)
		}
	}
}
