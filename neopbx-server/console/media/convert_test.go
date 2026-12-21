package media

import (
	"context"
	"errors"
	"math"
	"runtime"
	"testing"
	"time"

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
	c, err := Convert(context.Background(), wav)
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

// An upload whose request ends while another one is converted stops
// waiting and converts nothing (#2536); once the slot is free the next
// one converts.
func TestACancelledUploadDoesNotWaitForTheConversion(t *testing.T) {
	done, err := OneConversion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	waited := make(chan error, 1)
	go func() {
		_, err := Convert(ctx, audio.WAV(audio.Signal{Rate: 8000, Samples: make([]float64, 8000)}))
		waited <- err
	}()
	cancel()
	select {
	case err := <-waited:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the cancelled upload answered %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled upload waits for the conversion")
	}
	if _, err := OneConversion(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("an ended request took the conversion: %v", err)
	}
	done()
	next, err := OneConversion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	next()
}
