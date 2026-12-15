package voicemail

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPINRulesRefuseShortLettersAndTrivialPINs(t *testing.T) {
	for _, tc := range []struct {
		pin  string
		want error
	}{
		{"4826", nil},
		{"90417", nil},
		{"482", ErrPINLength},
		{"1234567890123", ErrPINLength},
		{"48a6", ErrPINDigits},
		{"0000", ErrPINTrivial},
		{"1234", ErrPINTrivial},
		{"4321", ErrPINTrivial},
		{"7890", ErrPINTrivial},
		{"1212", ErrPINTrivial},
		{"123123", ErrPINTrivial},
		{"2020", ErrPINTrivial},
		{"202", ErrPINLength},
		{"5202", ErrPINTrivial}, // holds the box's number
		{"2025", ErrPINTrivial},
	} {
		if got := CheckPIN(tc.pin, 4, "202"); !errors.Is(got, tc.want) && got != tc.want {
			t.Errorf("CheckPIN(%q) = %v, want %v", tc.pin, got, tc.want)
		}
	}
	if err := CheckPIN("48265", 6, ""); !errors.Is(err, ErrPINLength) {
		t.Errorf("the minimum length was not applied: %v", err)
	}
}

func TestPINHashesNeedTheServerSecret(t *testing.T) {
	a, _ := NewPINs(testSecret)
	b, _ := NewPINs(strings.Repeat("x", 32))
	h1, err := a.Hash("4826")
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := a.Hash("4826")
	if h1 == h2 || strings.Contains(h1, "4826") {
		t.Fatal("hashes are not salted or hold the PIN")
	}
	if !a.Match(h1, "4826") || a.Match(h1, "4827") {
		t.Fatal("the hash does not check the PIN")
	}
	if b.Match(h1, "4826") {
		t.Fatal("another server's secret opened the hash")
	}
	if a.Match("", "4826") || a.Match("v1$broken", "4826") {
		t.Fatal("a broken hash matched")
	}
}

func TestWAVCompleteAndDuration(t *testing.T) {
	full := toneWAV(3 * time.Second)
	if !wavComplete(full) {
		t.Fatal("a finished WAV reads as incomplete")
	}
	if d, ok := wavDuration(full); !ok || d != 3*time.Second {
		t.Fatalf("duration %v %v", d, ok)
	}
	// While Asterisk writes, the header's sizes are still 0.
	open := append([]byte(nil), full...)
	copy(open[40:44], []byte{0, 0, 0, 0})
	if wavComplete(open) {
		t.Fatal("a WAV with a zero data size reads as complete")
	}
	if wavComplete(full[:1000]) {
		t.Fatal("a cut WAV reads as complete")
	}
	if wavComplete([]byte("not a wav")) {
		t.Fatal("text reads as a WAV")
	}
}

func TestSettingsCheckRefusesWhatCannotWork(t *testing.T) {
	ok := DefaultSettings()
	if _, err := ok.Check(); err != nil {
		t.Fatalf("the defaults are refused: %v", err)
	}
	for name, change := range map[string]func(*Settings){
		"max length":   func(s *Settings) { s.MaxMessageSeconds = 5 },
		"min over max": func(s *Settings) { s.MinMessageSeconds = 30; s.MaxMessageSeconds = 20 },
		"pin length":   func(s *Settings) { s.PINMinLength = 3 },
		"delivery":     func(s *Settings) { s.DefaultDelivery = "fax" },
		"silence":      func(s *Settings) { s.SilenceSeconds = 61 },
		"attachment":   func(s *Settings) { s.AttachMaxBytes = 26 << 20 },
		"quota":        func(s *Settings) { s.QuotaBytes = -1 },
		"retention":    func(s *Settings) { s.RetentionDays = -1 },
	} {
		s := DefaultSettings()
		change(&s)
		if _, err := s.Check(); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestWAVTrimCutsAtTheMaximumAndLeavesShorterFilesAlone(t *testing.T) {
	long := toneWAV(11020 * time.Millisecond)
	cut := wavTrim(long, 10*time.Second)
	if d, ok := wavDuration(cut); !ok || d != 10*time.Second || !wavComplete(cut) {
		t.Fatalf("cut to %v (%v), complete %v", d, ok, wavComplete(cut))
	}
	if riff := int(binary.LittleEndian.Uint32(cut[4:8])); riff != len(cut)-8 {
		t.Fatalf("the RIFF size says %d, the file has %d after it", riff, len(cut)-8)
	}
	start, _, _ := wavChunk(cut, "data")
	if !bytes.Equal(cut[start:], long[start:len(cut)]) {
		t.Fatal("the audio before the cut changed")
	}
	short := toneWAV(3 * time.Second)
	if got := wavTrim(short, 10*time.Second); !bytes.Equal(got, short) {
		t.Fatal("a file within the maximum changed")
	}
	if got := wavTrim([]byte("not a wav"), time.Second); string(got) != "not a wav" {
		t.Fatal("a file it cannot read changed")
	}
}
