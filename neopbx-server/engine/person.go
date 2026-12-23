package engine

import (
	"slices"
	"time"
)

// Whose a call is when its extension changes hands while it runs (#2777):
// an extension's part of a call belongs to whoever had the extension when
// that part began (Leg.began), to the end of the call. The call log decides
// about the finished call by the same rule (package calling, Own).

// Held is an extension while it was one person's: from Since until before
// Until. A zero time leaves that side open.
type Held struct {
	ExtensionID  string
	Since, Until time.Time
}

// Person is a person by the extensions they have and had. The zero Person
// is nobody.
type Person []Held

// Had reports whether the extension was the person's at that time.
func (p Person) Had(extensionID string, at time.Time) bool {
	return slices.ContainsFunc(p, func(h Held) bool {
		return extensionID != "" && h.ExtensionID == extensionID && !at.Before(h.Since) && (h.Until.IsZero() || at.Before(h.Until))
	})
}

// joined is an extension's part of a call and when it began. On says that
// it is on the call, else the call rings for it.
type joined struct {
	ExtensionID string
	At          time.Time
	On, Gone    bool
}

// joinedParts are the parts extensions have and had in the call.
func (c *Call) joinedParts() []joined {
	var out []joined
	for _, l := range c.legs {
		if l.Device.ExtensionID != "" {
			out = append(out, joined{ExtensionID: l.Device.ExtensionID, At: l.began(), On: l.State == LegUp || l == c.caller, Gone: l.Gone})
		}
	}
	for _, d := range c.wakeDevices {
		out = append(out, joined{ExtensionID: d.ExtensionID, At: c.wokenAt})
	}
	return out
}

// began is when the extension's part of the call began: the live parts of
// that kind, else any live one, else the last that is gone, else the call's
// own start (an extension none of whose devices rang).
func (c CallSnapshot) began(extensionID string, on bool) []time.Time {
	var kind, live, gone []time.Time
	for _, j := range c.joined {
		switch {
		case j.ExtensionID != extensionID:
		case j.Gone:
			gone = []time.Time{j.At}
		case j.On == on:
			kind = append(kind, j.At)
		default:
			live = append(live, j.At)
		}
	}
	for _, at := range [][]time.Time{kind, live, gone} {
		if len(at) > 0 {
			return at
		}
	}
	return []time.Time{c.StartedAt}
}

// theirs is the first of the extensions whose part is the person's.
func (c CallSnapshot) theirs(p Person, extensions []string, on bool) string {
	for _, id := range extensions {
		if slices.ContainsFunc(c.began(id, on), func(at time.Time) bool { return p.Had(id, at) }) {
			return id
		}
	}
	return ""
}

// OnCallAs is the extension the person is on the call with (OnCall), ""
// when they are not on it.
func (c CallSnapshot) OnCallAs(p Person) string { return c.theirs(p, c.OnCall(), true) }

// RingsForAs is the extension at which the call rings for the person
// (RingsFor), "" when it does not.
func (c CallSnapshot) RingsForAs(p Person) string { return c.theirs(p, c.RingsFor(), false) }

// PartOf is the extension that makes the call the person's own in every
// view and for every control (Audience), "" when it is not theirs.
func (c CallSnapshot) PartOf(p Person) string {
	if id := c.OnCallAs(p); id != "" {
		return id
	}
	return c.RingsForAs(p)
}

// PresentAs is the extension with which the person may end the call as
// their own (POST /api/calls/{id}/hangup), "" when they may not: one on it
// now, and until it is answered the one it is for. Whoever else it rings for
// declines only their part (Engine.HangUpRinging), and so does the one it is
// for when it may be the emergency service calling back somebody else too.
func (c CallSnapshot) PresentAs(p Person) string {
	if id := c.OnCallAs(p); id != "" || c.AnsweredBy != nil || c.ringsOthers {
		return id
	}
	return c.theirs(p, compact([]string{c.To.ExtensionID}), false)
}

// OwnPart reports whether whoever acts for the extension on the call acts
// for themselves: the part is theirs, or the extension is the one they have
// now (current) and has no part in the call.
func (c CallSnapshot) OwnPart(p Person, current, extensionID string) bool {
	if c.theirs(p, compact([]string{extensionID}), true) != "" && slices.Contains(c.Audience(), extensionID) {
		return true
	}
	return extensionID != "" && extensionID == current && !slices.Contains(c.Audience(), extensionID)
}

// began is when a leg's part of the call began: when its person placed or
// joined it, and for a device the call rang, when somebody answered there.
// Until then it rings for whoever had the extension when it began to ring;
// answered, it is of the person who has it now.
func (l *Leg) began() time.Time {
	if l.Role != RoleCaller && !l.AnsweredAt.IsZero() {
		return l.AnsweredAt
	}
	return l.StartedAt
}

// EachPart calls fn for the extensions of the call's Audience, each with
// when its part began.
func (c CallSnapshot) EachPart(fn func(extensionID string, at time.Time)) {
	for on, list := range map[bool][]string{true: c.OnCall(), false: c.RingsFor()} {
		for _, id := range list {
			for _, at := range c.began(id, on) {
				fn(id, at)
			}
		}
	}
}

// As says that the request is a person's own: it acts only on parts of the
// call that are theirs.
func As(p Person) ControlOption { return func(r *controlRule) { r.person = &p } }

// mine reports whether the request may act on the leg.
func (r controlRule) mine(l *Leg) bool {
	return r.person == nil || r.person.Had(l.Device.ExtensionID, l.began())
}

// theirsNow reports whether the leg belongs to whoever has its extension
// now, and not to someone who had it before.
func (e *Engine) theirsNow(l *Leg) bool {
	ctx, cancel := e.command()
	defer cancel()
	x, err := e.cfg.Directory.Extension(ctx, l.Device.ExtensionID)
	return err == nil && !l.began().Before(x.HandedAt)
}

// rangFor reports whether the extension has a part in the call that is the
// person's.
func (c *Call) rangFor(p Person, extensionID string) bool {
	return slices.ContainsFunc(c.joinedParts(), func(j joined) bool {
		return !j.Gone && j.ExtensionID == extensionID && p.Had(extensionID, j.At)
	})
}
