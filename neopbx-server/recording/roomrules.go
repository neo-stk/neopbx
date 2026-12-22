package recording

import "strings"

// RoomPerson is a person in a conference room, or about to enter it, as
// the rules look at them: the facts of their own call.
type RoomPerson struct {
	Facts Facts
	// Refused: they said no to recording in a call flow, objected during
	// the notice, or their call may never be recorded.
	Refused bool
}

// RoomDecision is what the rules say about a conference room.
type RoomDecision struct {
	// Rule is the room's rule, nil for a room without one, which is never
	// recorded.
	Rule *Rule
	// Auto: the room is recorded while people talk in it. OnDemand: its
	// moderators may start and stop a recording.
	Auto     bool
	OnDemand bool
	// Blocked: someone in the room keeps it from being recorded.
	Blocked bool
	// Announcement and ObjectionKey: the strictest announcement of the
	// room's rule and of the rules of the people in it.
	Announcement string
	ObjectionKey string
}

// DecideRoom applies the rules to a conference room with people in it.
// rules must be in Sort's order.
//
// The room is recorded only by its own rule: a rule of an extension, a
// department or the server records calls, not a room other people are in.
// What those rules ask for before they record holds in the room too: their
// announcement plays when it is stricter than the room's, a protected
// extension (unless its own rule always records it) and a person who has
// to agree first keep the room from being recorded while they are in it.
func DecideRoom(rules []Rule, roomID string, people []RoomPerson) RoomDecision {
	d := RoomDecision{Announcement: AnnounceNone}
	for i := range rules {
		if r := &rules[i]; r.Enabled && r.AppliesTo == AppliesConferenceRoom && r.TargetID == roomID {
			d.Rule = r
			break
		}
	}
	if d.Rule == nil || d.Rule.Mode == ModeNever {
		return d
	}
	stricter := func(announcement, key string) {
		if announceLevel(announcement) > announceLevel(d.Announcement) {
			d.Announcement, d.ObjectionKey = announcement, key
		}
	}
	stricter(d.Rule.Announcement, d.Rule.ObjectionKey)
	for _, p := range people {
		if p.Refused || p.Facts.Emergency {
			d.Blocked = true
			continue
		}
		own := Decide(rules, p.Facts)
		if own.Blocked() && !own.Auto || own.Announcement == AnnounceNoticeOptIn {
			d.Blocked = true
			continue
		}
		stricter(own.Announcement, own.ObjectionKey)
	}
	if d.Announcement == AnnounceNoticeKey && strings.TrimSpace(d.ObjectionKey) == "" {
		d.ObjectionKey = DefaultObjectionKey
	}
	d.Auto = d.Rule.Mode == ModeAlways && !d.Blocked
	d.OnDemand = (d.Rule.Mode == ModeOnDemand || d.Rule.AllowControl) && !d.Blocked
	return d
}
