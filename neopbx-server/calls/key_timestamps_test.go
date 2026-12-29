//go:build calls

package calls_test

import (
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// stream changes the RTP packets a phone sends, as real phones and networks do.
type stream struct {
	mu   sync.Mutex
	ts   uint32 // added to each timestamp
	seq  uint16 // added to each sequence number
	ssrc uint32 // changes the source
	last uint32 // the newest timestamp that went out

	noEnds bool // the ends of keys get lost
	mess   bool // each packet of a key comes twice, and once more after the next two
	late   [][]byte
}

func (s *stream) send(pkt []byte, from *net.UDPConn, to *net.UDPAddr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := append([]byte(nil), pkt...)
	binary.BigEndian.PutUint16(p[2:], binary.BigEndian.Uint16(p[2:])+s.seq)
	s.last = binary.BigEndian.Uint32(p[4:]) + s.ts
	binary.BigEndian.PutUint32(p[4:], s.last)
	binary.BigEndian.PutUint32(p[8:], binary.BigEndian.Uint32(p[8:])^s.ssrc)
	key := p[1]&0x7f == 101 // telephone-event
	if key && s.noEnds && p[13]&0x80 != 0 {
		return
	}
	_, _ = from.WriteToUDP(p, to)
	if !s.mess {
		return
	}
	if len(s.late) > 2 {
		_, _ = from.WriteToUDP(s.late[0], to)
		s.late = s.late[1:]
	}
	if key {
		_, _ = from.WriteToUDP(p, to)
		s.late = append(s.late, p)
	}
}

// change runs f between two packets.
func (s *stream) change(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// wrapsIn has the timestamps pass their end after d.
func (s *stream) wrapsIn(d time.Duration) {
	s.change(func() { s.ts += -uint32(d.Seconds()*8000) - s.last })
}

// Every key arrives once for as long as a call lasts, whatever the timestamps
// of the phone's stream do: they begin anywhere and wrap, and the stream can go
// on from another source or with others (#3467).
func TestKeysArriveForAsLongAsACallLasts(t *testing.T) {
	t.Parallel()
	const tenMinutes = 600 * 8000
	for _, c := range []struct {
		name string
		// between runs after two keys, before two more
		between func(s *stream)
		// held is how long the third key is pressed
		held time.Duration
		mess bool
		// lost: the end of the third key does not arrive
		lost bool
		// call has Alice call Bob instead of both being in a room
		call bool
	}{
		{name: "as usual", between: func(*stream) {}},
		{name: "the timestamps wrap between two keys", between: func(s *stream) { s.wrapsIn(100 * time.Millisecond) }},
		{name: "the timestamps wrap while a key is held", between: func(s *stream) { s.wrapsIn(500 * time.Millisecond) }, held: 1200 * time.Millisecond},
		{name: "the end of a key gets lost as the timestamps wrap", between: func(s *stream) { s.wrapsIn(300 * time.Millisecond) }, lost: true},
		{name: "packets of the keys come twice and late as the timestamps wrap", between: func(s *stream) { s.wrapsIn(300 * time.Millisecond) }, mess: true},
		{name: "a new source with older timestamps", between: func(s *stream) {
			s.change(func() { s.ssrc, s.ts, s.seq = 0x5a5a5a5a, s.ts-tenMinutes, s.seq+12345 })
		}},
		{name: "the same source with older timestamps", between: func(s *stream) { s.change(func() { s.ts -= tenMinutes }) }},
		{name: "the timestamps wrap between two keys of a call", between: func(s *stream) { s.wrapsIn(100 * time.Millisecond) }, call: true},
		{name: "a new source with older timestamps in a call", between: func(s *stream) {
			s.change(func() { s.ssrc, s.ts, s.seq = 0x5a5a5a5a, s.ts-tenMinutes, s.seq+12345 })
		}, call: true},
		{name: "the same source begins anew", between: func(s *stream) {
			s.change(func() { s.ts, s.seq = s.ts-tenMinutes, s.seq-20000 })
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", Announce: engine.AnnounceNone, DTMFPassthrough: true}}
			pbx := calls.Start(t, conferenceSetup(src))
			ctx := pbx.Context()
			alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
			number := "800"
			if c.call {
				number = "202"
			}
			a, err := alice.Dial(ctx, number)
			must(t, err)
			var b *phonefarm.Call
			if c.call {
				b, err = bob.WaitCall(ctx)
				must(t, err)
				must(t, b.Answer(ctx))
			} else {
				b, err = bob.Dial(ctx, number)
				must(t, err)
				must(t, b.WaitAnswered(ctx))
			}
			must(t, a.WaitAnswered(ctx))
			must(t, a.Hears(ctx, bob.Tone()))
			must(t, b.Hears(ctx, alice.Tone()))
			s := &stream{mess: c.mess}
			a.SendMediaWith(s.send)
			// Far from their end to begin with
			s.wrapsIn(time.Hour)
			press := func(key string, held time.Duration) {
				t.Helper()
				if held == 0 {
					must(t, a.SendDTMF(ctx, key))
				} else {
					must(t, a.HoldDTMF(ctx, key, held))
				}
				time.Sleep(200 * time.Millisecond)
			}
			press("1", 0)
			press("2", 0)
			c.between(s)
			s.change(func() { s.noEnds = c.lost })
			press("3", c.held)
			time.Sleep(600 * time.Millisecond) // the end that got lost is noticed
			s.change(func() { s.noEnds = false })
			press("3", 0) // the same key again is a second one
			press("4", 0)
			time.Sleep(500 * time.Millisecond)
			if got := b.DTMF(); got != "12334" {
				t.Fatalf("the keys 12334 arrived as %q", got)
			}
			if got := b.DTMFLengths()[2]; c.held > 0 && (got < c.held-200*time.Millisecond || got > c.held+300*time.Millisecond) {
				t.Errorf("a key held for %v arrived with a length of %v", c.held, got)
			}
			must(t, b.Hears(ctx, alice.Tone()))
			must(t, a.Hangup(ctx))
			if c.call {
				must(t, b.WaitEnded(ctx))
			} else {
				must(t, b.Hangup(ctx))
			}
			pbx.AssertIdle(ctx)
		})
	}
}
