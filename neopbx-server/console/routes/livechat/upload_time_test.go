package livechat

import (
	"testing"
	"time"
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
