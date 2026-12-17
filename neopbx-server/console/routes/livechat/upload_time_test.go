package livechat

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// An upload may take as long as its announced length needs at a slow line,
// and never more than five minutes (#616).
func TestAnUploadsReadTimeFollowsItsLength(t *testing.T) {
	for n, want := range map[int64]time.Duration{
		1 << 10:   15 * time.Second,
		1 << 20:   23 * time.Second,
		25 << 20:  215 * time.Second,
		100 << 20: 5 * time.Minute,
	} {
		if got := uploadTime(n); got != want {
			t.Errorf("%d bytes: %v, want %v", n, got, want)
		}
	}
}

// chunks answers n bytes on each read, for ever.
type chunks struct{ n int }

func (c chunks) Read(p []byte) (int, error) { return min(c.n, len(p)), nil }

// Before its session is accepted an upload reads at most tokenBytes; after
// it, a file that falls behind uploadRate is cut off as it falls behind,
// not only when the whole read time is up.
func TestAnUploadIsCutOffBeforeItsTokenAndWhenItTrickles(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	b := newVisitorBody(chunks{n: 1000}, tokenBytes, clock)
	read, err := io.Copy(io.Discard, b)
	if !errors.Is(err, errTokenTooLarge) || read != tokenBytes {
		t.Fatalf("before the token: %d bytes, %v", read, err)
	}
	// A trickle of 10 KB a second.
	b = newVisitorBody(chunks{n: 10 << 10}, tokenBytes, clock)
	b.open(100 << 20)
	buf := make([]byte, uploadRate)
	var cut time.Duration
	start := now
	for i := 0; i < 600; i++ {
		now = now.Add(time.Second)
		if _, err := b.Read(buf); err != nil {
			if !errors.Is(err, errTooSlow) {
				t.Fatalf("the trickle: %v", err)
			}
			cut = now.Sub(start)
			break
		}
	}
	if cut == 0 || cut > uploadGrace+5*time.Second {
		t.Errorf("a trickle was cut off after %v, want soon after the grace of %v", cut, uploadGrace)
	}
	if got := readError(errTooSlow); got != widget.ErrFilesTooSlow {
		t.Errorf("the refusal of a trickle: %v", got)
	}
	// At the slowest line allowed it goes through.
	now = start
	b = newVisitorBody(chunks{n: uploadRate}, tokenBytes, clock)
	b.open(100 << 20)
	for i := 0; i < 120; i++ {
		now = now.Add(time.Second)
		if _, err := b.Read(buf[:uploadRate]); err != nil {
			t.Fatalf("a file at %d bytes a second, second %d: %v", uploadRate, i, err)
		}
	}
}
