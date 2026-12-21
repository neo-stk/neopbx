package media

import (
	"math"
	"runtime"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
)

// A 48 kHz upload is converted at 16 kHz, the highest rate written, so
// its memory stays near the bytes of the samples it reads: the longest
// upload must not take the server's calls into the out-of-memory killer.
func TestConvertingAnUploadWorksAtTheRateItWrites(t *testing.T) {
	const rate, seconds = 48000, 30
	s := audio.Signal{Rate: rate, Samples: make([]float64, rate*seconds)}
	for i := range s.Samples {
		s.Samples[i] = 0.3 * math.Sin(2*math.Pi*440*float64(i)/rate)
	}
	wav := audio.WAV(s)
	s.Samples = nil
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	c, err := Convert(wav)
	runtime.ReadMemStats(&after)
	if err != nil || c.Encoded.DurationMS < (seconds-1)*1000 {
		t.Fatalf("converted %d ms: %v", c.Encoded.DurationMS, err)
	}
	// Reading takes 8 bytes a sample; every step after it on all 48 kHz
	// samples took about 8 more each (62 in all), at 16 kHz a third.
	if per := float64(after.TotalAlloc-before.TotalAlloc) / float64(rate*seconds); per > 45 {
		t.Errorf("the conversion allocated %.0f bytes per sample read, want at most 45", per)
	}
}
