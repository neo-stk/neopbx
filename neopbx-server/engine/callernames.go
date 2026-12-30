package engine

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// CallerNames names the outside party of a call: the phonebooks and the
// lookup providers (package lookup, docs/lookup.md). The engine asks it
// in the background when a call from or to an outside number starts and
// never waits for it: the phones ring at once with the name the provider
// of the call sent, and a name that arrives while the call goes on
// replaces it in the call record, the live call and on the phones of the
// call (connected line). A name that arrives after the call ended, or
// never, changes nothing.
type CallerNames interface {
	// CallerName returns the name of an outside number (E.164) for a
	// call of a department, "" when nobody knows it. It runs outside the
	// engine's loop and must return when ctx ends. With onServer nobody outside
	// the server may be asked.
	CallerName(ctx context.Context, departmentID, number string, onServer bool) string
}

// DefaultCallerNameTimeout is how long the engine waits for a name when
// Config.CallerNameTimeout is zero.
const DefaultCallerNameTimeout = 10 * time.Second

// lookUpName asks Config.CallerNames for the name of the call's outside
// party: the caller of an inbound call, the called number of an outbound
// one.
func (c *Call) lookUpName(number string, inbound bool) {
	names := c.e.cfg.CallerNames
	if names == nil || number == "" || c.helpLine {
		return
	}
	timeout := c.e.cfg.CallerNameTimeout
	if timeout <= 0 {
		timeout = DefaultCallerNameTimeout
	}
	// The number of the emergency service calling back leaves the server for
	// nobody, and no incoming call can be told apart from that one (#2852)
	dept, onServer := c.rec.DepartmentID, inbound && c.MayBeCallBack()
	if !numbering.ValidE164(number) {
		// An internal number of another phone system (#3580) says nothing to
		// a provider; the phonebook here may have it
		onServer = true
	}
	var name string
	c.Background(timeout, func(ctx context.Context) error {
		name = names.CallerName(ctx, dept, number, onServer)
		return nil
	}, func(c *Call, _ error) {
		if name != "" && !(inbound && c.nameShown) {
			c.nameOutside(name, inbound)
		}
	})
}

// ShowCallerAs gives the caller the name the phones show from here, such
// as "VIP Max Weber": in the record, on the live call, on the phones of the
// call and on those the engine dials later. A lookup that answers later
// does not replace it. A call flow's step "Show the call as" sets it.
func (c *Call) ShowCallerAs(name string) {
	if name == "" {
		return
	}
	c.nameShown = true
	c.nameOutside(name, true)
}

// nameOutside gives the outside party its name: in the record, on the
// live call and on the phones of the call that show it.
func (c *Call) nameOutside(name string, inbound bool) {
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	if !inbound {
		if c.rec.To.Name == name {
			return
		}
		c.rec.To.Name = name
		c.dirty = true
		if l := c.caller; l != nil && !l.Gone && l.Device.ID != "" {
			for _, x := range c.legs {
				if x != l && x.Trunk != "" && !x.Gone {
					x.who = nil
					p := c.partyOf(x)
					c.showTo(l, asterisk.Party{Name: name, Number: p.Number})
					break
				}
			}
		}
		c.publish(LiveCallChanged)
		return
	}
	if c.rec.From.Name == name {
		return
	}
	c.rec.From.Name = name
	c.dirty = true
	l := c.caller
	if l == nil || l.Gone {
		c.publish(LiveCallChanged)
		return
	}
	l.who = nil
	// Devices the engine dials later take the caller's name from the
	// record; the caller's channel carries it too, for what Asterisk
	// shows itself.
	id := l.Channel
	c.Do("set caller name", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, id, "CALLERID(name)", name)
	})
	who := c.shownParty(l)
	for _, x := range c.legs {
		if x != l && !x.Gone && x.Device.ID != "" {
			if x.State != LegUp {
				ringing, _ := c.ringName(x.Device, who)
				c.showTo(x, ringing)
				continue
			}
			c.showTo(x, who)
		}
	}
	c.publish(LiveCallChanged)
}
