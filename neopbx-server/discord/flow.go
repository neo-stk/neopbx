package discord

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// flowStats counts, per speaker in the channel, what happened to their
// frames on the way to the callers: from the voice server's UDP packets
// through end-to-end decryption, the queue to the downlink, the jitter
// buffer and the decoder to the mix. A link keeps one for its life; its
// summary goes into the link's last log line and into test failures.
type flowStats struct {
	mu       sync.Mutex
	speakers map[string]*flowCounts
}

// flowCounts are one speaker's counts.
type flowCounts struct {
	Arrived      int // packets that opened with the transport key
	NotDecrypted int // frames end-to-end decryption refused
	QueueFull    int // frames dropped because the downlink lagged
	Buffered     int // frames the jitter buffer took
	Late         int // frames that came after their time was played
	Overflow     int // frames dropped to keep the delay down
	Skipped      int // frames left out to give added delay back
	Decoded      int // frames played
	Concealed    int // frames made up for a missing one
	Restarts     int // times the speaker fell silent and started again
	Mixed        int // 20 ms blocks the speaker was part of
}

func newFlowStats() *flowStats { return &flowStats{speakers: map[string]*flowCounts{}} }

// add changes a speaker's counts; nil flowStats count nothing.
func (f *flowStats) add(user string, fn func(c *flowCounts)) {
	if f == nil || user == "" {
		return
	}
	f.mu.Lock()
	c := f.speakers[user]
	if c == nil {
		c = &flowCounts{}
		f.speakers[user] = c
	}
	fn(c)
	f.mu.Unlock()
}

// counts returns a copy of a speaker's counts.
func (f *flowStats) counts(user string) flowCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.speakers[user]; c != nil {
		return *c
	}
	return flowCounts{}
}

// String sums up every speaker's counts, sorted by speaker.
func (f *flowStats) String() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	users := make([]string, 0, len(f.speakers))
	for u := range f.speakers {
		users = append(users, u)
	}
	sort.Strings(users)
	var b strings.Builder
	for i, u := range users {
		c := f.speakers[u]
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s: arrived %d, not decrypted %d, queue full %d, buffered %d, late %d, overflow %d, skipped %d, decoded %d, concealed %d, restarts %d, mixed %d",
			u, c.Arrived, c.NotDecrypted, c.QueueFull, c.Buffered, c.Late, c.Overflow, c.Skipped, c.Decoded, c.Concealed, c.Restarts, c.Mixed)
	}
	return b.String()
}
