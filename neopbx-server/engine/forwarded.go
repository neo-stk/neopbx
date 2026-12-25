package engine

import (
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// What a call an extension forwards to an outside number shows
// (Extension.ForwardedCaller, #3188).
const (
	ForwardedShowsOwn    = "own"
	ForwardedShowsCaller = "caller"
)

// ShowCaller makes a forwarded call show its caller's number on every line of d
// whose provider allows it, when by, who forwards it, or else the server wants
// that. Elsewhere, and for every other caller, the line's own number goes out
// as before.
//
// Only a number the provider of an incoming call named counts: never one
// somebody typed or a flow set, none that came over a bridge, none of a caller
// who hides it or of a help line, and never on an emergency call.
func (c *Call) ShowCaller(r *Routing, d *Decision, by Extension) {
	if r == nil || d.Kind != DecideOutbound || d.HelpLine || d.Anonymous || c.helpLine || c.rec.Emergency || !r.ShowsCaller(by) {
		return
	}
	l := c.caller
	if l == nil || len(c.legs) == 0 || l != c.legs[0] || c.rec.Direction != DirectionInbound || c.rec.Anonymous ||
		l.anonymous || !numbering.ValidE164(l.e164) {
		return
	}
	if from, ok := r.Trunks[l.Trunk]; !ok || from.Bridge != nil {
		return
	}
	for i := range d.Trunks {
		if ch := &d.Trunks[i]; ch.Skipped == "" && !ch.Emergency && r.Trunks[ch.TrunkID].ForeignNumbers {
			ch.ShownE164 = l.e164
		}
	}
}
