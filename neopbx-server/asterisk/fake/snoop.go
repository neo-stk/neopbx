package fake

import (
	"sort"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The audio of snoop channels, as Asterisk's audiohooks carry it. A
// direction is seen from the snooped channel: "in" is the audio that comes
// from its phone (what the phone says), "out" the audio that goes to its
// phone (what the phone hears).
//
// - spy in: the snoop channel hears what the snooped phone says;
//   spy out: what the snooped phone hears; both: the two mixed.
// - whisper out: what the snoop channel gets from its own bridge goes to
//   the snooped phone only; whisper in: into what the snooped channel
//   sends to its call; both: the two.

// maxAudioDepth bounds the walk through bridges and snoop channels, so a
// snoop on a channel that is itself in a snoop's bridge cannot loop.
const maxAudioDepth = 6

// Audible lists the endpoints of the phones whose voice the phone's newest
// call hears, through mixing bridges and snoop channels, sorted. It is
// empty while the call hears music on hold, ringing or nothing.
func (p *Phone) Audible() []string {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return nil
	}
	set := f.heardLocked(c, 0)
	delete(set, p.endpoint())
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func hasDir(d, want asterisk.Direction) bool {
	return d == asterisk.DirectionBoth || d == want
}

// heardLocked is what reaches c's phone: the voices in its bridge and what
// snoop channels whisper to it.
func (f *Fake) heardLocked(c *channel, depth int) map[string]bool {
	set := map[string]bool{}
	if depth > maxAudioDepth || c == nil || c.State != asterisk.StateUp || c.phoneHeld || c.moh != "" || c.held {
		return set
	}
	if b := f.bridges[c.bridge]; b != nil && b.Type == asterisk.BridgeMixing && b.moh == "" {
		for _, id := range b.Channels {
			if x := f.channels[id]; x != nil && x != c {
				merge(set, f.saidLocked(x, depth+1))
			}
		}
	}
	for _, s := range f.channels {
		if s.snoopOf == c.ID && hasDir(s.whisper, asterisk.DirectionOut) {
			merge(set, f.intoSnoopLocked(s, depth+1))
		}
	}
	return set
}

// saidLocked is what x sends into its bridge: its phone's voice and what
// snoop channels whisper into it, or for a snoop channel what it hears of
// the channel it snoops on.
func (f *Fake) saidLocked(x *channel, depth int) map[string]bool {
	set := map[string]bool{}
	if depth > maxAudioDepth || x == nil || x.State != asterisk.StateUp {
		return set
	}
	if x.snoopOf != "" {
		t := f.channels[x.snoopOf]
		if t == nil {
			return set
		}
		if hasDir(x.spy, asterisk.DirectionIn) {
			merge(set, f.saidLocked(t, depth+1))
		}
		if hasDir(x.spy, asterisk.DirectionOut) {
			merge(set, f.heardLocked(t, depth+1))
		}
		return set
	}
	if x.phone != nil && !x.phoneHeld && !x.held && !hasDir(f.mutedLocked(x), asterisk.DirectionIn) {
		set[x.phone.endpoint()] = true
	}
	if x.external != "" && !hasDir(f.mutedLocked(x), asterisk.DirectionIn) {
		set["external:"+x.external] = true
	}
	for _, s := range f.channels {
		if s.snoopOf == x.ID && hasDir(s.whisper, asterisk.DirectionIn) {
			merge(set, f.intoSnoopLocked(s, depth+1))
		}
	}
	return set
}

// intoSnoopLocked is what a snoop channel gets from its own bridge, which
// it whispers on.
func (f *Fake) intoSnoopLocked(s *channel, depth int) map[string]bool {
	set := map[string]bool{}
	b := f.bridges[s.bridge]
	if b == nil || b.Type != asterisk.BridgeMixing {
		return set
	}
	for _, id := range b.Channels {
		if y := f.channels[id]; y != nil && y != s && y.snoopOf == "" {
			merge(set, f.saidLocked(y, depth+1))
		}
	}
	return set
}

func merge(dst, src map[string]bool) {
	for k := range src {
		dst[k] = true
	}
}
