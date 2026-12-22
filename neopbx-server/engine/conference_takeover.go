package engine

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A conference goes on across a server restart (#2016): the people in a
// room stay in its bridge, which Asterisk keeps mixing, and the new engine
// gives each call back to the room (AppTakeover). The room keeps its
// bridge, start, lock and music; each person keeps their role, name and
// mute. Someone who was still entering (the PIN, the name) is no member
// yet and ends as an orphan.

// confTakeover is a person's part of the adoption snapshot, with the
// room's state as it was when the person's snapshot was written: every
// change of the room rewrites the snapshots of all its people.
type confTakeover struct {
	Bridge    string         `json:"bridge"`
	Role      ConferenceRole `json:"role"`
	Invited   bool           `json:"invited,omitempty"`
	Name      string         `json:"name,omitempty"`
	Muted     bool           `json:"muted,omitempty"`
	Forced    bool           `json:"forced,omitempty"`
	JoinedAt  time.Time      `json:"joined_at"`
	Locked    bool           `json:"locked,omitempty"`
	MOH       bool           `json:"moh,omitempty"`
	StartedAt time.Time      `json:"started_at"`
	// Changes is the room's change count when this snapshot was written:
	// the room comes back with the state of its latest one.
	Changes int `json:"changes"`
	// Moderated: a moderator was in the room.
	Moderated bool `json:"moderated,omitempty"`
	// Place is the person's place among the room's people, in the order
	// they joined.
	Place int `json:"place"`
	// Companion is the state of the room's recorder.
	Companion json.RawMessage `json:"companion,omitempty"`
}

// TakeoverSnapshot hands a person who is in a room over a restart.
func (a *confApp) TakeoverSnapshot() (Ref, []byte, []*Leg, bool) {
	c := a.call
	if c == nil || a.step != "joined" || a.left {
		return Ref{}, nil, nil, false
	}
	r := c.e.confs().rooms[a.room.ID]
	if r == nil || !slices.Contains(r.members, a) {
		return Ref{}, nil, nil, false
	}
	var comp json.RawMessage
	if r.companion != nil {
		comp = r.companion.TakeoverSnapshot()
	}
	b, err := json.Marshal(confTakeover{Companion: comp, Bridge: string(r.bridge), Role: a.role, Invited: a.invited, Name: a.name, Muted: a.muted,
		Forced: a.forced, JoinedAt: a.joinedAt, Locked: r.locked, MOH: r.moh, StartedAt: r.startedAt, Changes: r.changes,
		Moderated: r.hasModerator(), Place: slices.Index(r.members, a)})
	if err != nil {
		return Ref{}, nil, nil, false
	}
	return Ref{Kind: DestinationConferenceRoom, ID: a.room.ID}, b, nil, true
}

// Resume puts a person back in their room after a restart. The first one
// back opens the room on its old bridge.
func (a *confApp) Resume(c *Call, state []byte, _ []*Leg) {
	e := c.e
	var t confTakeover
	if json.Unmarshal(state, &t) != nil || t.Bridge == "" {
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
		return
	}
	bridge := asterisk.BridgeID(t.Bridge)
	var br asterisk.Bridge
	err := c.Do("read the conference bridge", func(ctx context.Context, p asterisk.Port) error {
		var err error
		br, err = p.Bridge(ctx, bridge)
		return err
	})
	if err != nil || !slices.Contains(br.Channels, c.caller.Channel) {
		c.Logger().Warn("a person of a conference is no longer in its bridge after the restart", "room", a.room.Number, "err", err)
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
		return
	}
	st := e.confs()
	r := st.rooms[a.room.ID]
	switch {
	case r == nil:
		r = &confRoom{room: a.room, bridge: bridge, locked: t.Locked, moh: t.MOH, startedAt: t.StartedAt, changes: t.Changes,
			companion: e.newConfCompanion(), companionState: t.Companion, rebuilding: true}
		st.rooms[a.room.ID] = r
		st.bridges[bridge] = r
		// Once every person of the takeover is back (they all come in one
		// step), the room's settings apply to who is there now: the music
		// of one alone, the end of a room whose moderator left
		e.after(0, func() { e.confRebuilt(r) })
	case r.bridge != bridge:
		c.Logger().Warn("a person of a conference is in another bridge than the room's after the restart", "room", a.room.Number)
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
		return
	default:
		r.room = a.room
		if t.Changes > r.changes {
			// A later snapshot of the room's state
			r.locked, r.moh, r.changes, r.companionState = t.Locked, t.MOH, t.Changes, t.Companion
		}
	}
	r.moderated = r.moderated || t.Moderated
	a.call, a.step = c, "joined"
	a.role, a.invited, a.name = t.Role, t.Invited, t.Name
	a.muted, a.forced, a.joinedAt, a.place = t.Muted, t.Forced, t.JoinedAt, t.Place
	if a.muted {
		// Asterisk may have taken an unmute the snapshot does not know
		// of; a snapshot never unmutes anyone
		id := c.caller.Channel
		_ = c.Do("mute", func(ctx context.Context, p asterisk.Port) error { return p.Mute(ctx, id, asterisk.DirectionIn) })
	}
	c.caller.bridge = r.bridge
	c.state = CallTalking
	r.members = append(r.members, a)
	slices.SortStableFunc(r.members, func(x, y *confApp) int {
		if n := x.joinedAt.Compare(y.joinedAt); n != 0 {
			return n
		}
		return x.place - y.place
	})
	if c.SegmentKind() != "conference_room" {
		c.openSegment("conference_room", c.caller.Device.ExtensionID, c.caller.Device.ID)
	}
	c.Logger().Info("back in a conference after a restart", "room", a.room.Number, "role", a.role)
	e.confChanged(r)
}

// confRebuilt applies the room's settings after a takeover brought its
// people back: the music of one alone or of people waiting for a
// moderator, and the end of a room whose last moderator left during the
// restart.
func (e *Engine) confRebuilt(r *confRoom) {
	if e.confs().rooms[r.room.ID] != r {
		return
	}
	moderated := r.moderated
	r.moderated, r.rebuilding = false, false
	if r.companion != nil && len(r.companionState) > 0 {
		// The recording goes on in Asterisk: its recorder takes it over
		// before anything else looks at the room
		r.companion.Resume(e.liveRoom(r), r.companionState)
		r.companionState = nil
	}
	if len(r.members) == 0 {
		e.closeRoom(r)
		e.confChanged(r)
		return
	}
	if r.room.EndWithModerator && moderated && !r.hasModerator() {
		e.confEnd(r)
		return
	}
	e.confMusic(r)
	e.confChanged(r)
}

var _ AppTakeover = (*confApp)(nil)
