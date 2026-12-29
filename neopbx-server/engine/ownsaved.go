package engine

import "slices"

// Calls a former engine left that are not taken over yet: Asterisk gave no
// answer about one (doubt), for as long as it gives none, or its destination's
// configuration cannot be read yet (hold, adoptHoldMax at most). They are up as
// far as anybody knows, so the people on them see them as they were saved.

// untoldChannels reports whether Asterisk did not say which call a channel
// belongs to, so that nothing is known of the call. Loop only.
func (e *Engine) untoldChannels() bool {
	for d := range e.doubts {
		if d.call == "" && d.saved == nil {
			return true
		}
	}
	return false
}

// savedOwnCalls are the calls a person takes part in that are not taken over
// yet, without what only the engine that has a call can do. Loop only.
func (e *Engine) savedOwnCalls(who Person) []OwnCall {
	waiting := slices.Clone(e.held)
	for d := range e.doubts {
		if s := d.saved; s != nil {
			waiting = append(waiting, *s)
		} else if d.known != nil {
			waiting = append(waiting, *d.known)
		}
	}
	var out []OwnCall
	for _, s := range waiting {
		if slices.ContainsFunc(e.order, func(c *Call) bool { return c.ID == s.Call && !c.ended }) {
			continue
		}
		if oc, ok := e.savedOwnCall(s, who); ok {
			out = append(out, oc)
		}
	}
	return out
}

func (e *Engine) savedOwnCall(s adoptSnapshot, who Person) (OwnCall, bool) {
	oc := OwnCall{Call: CallSnapshot{
		ID: s.Call, State: s.CallState, Direction: s.Head.Direction, DepartmentID: s.Head.DepartmentID, TrunkID: s.Head.TrunkID,
		Emergency: s.Head.Emergency, HelpLine: s.Flags.HelpLine, From: s.Head.From, To: s.Head.To, AnsweredBy: s.Head.AnsweredBy,
		StartedAt: s.Head.StartedAt, AnsweredAt: s.Head.AnsweredAt, CallerIDPresented: s.Head.CallerIDPresented,
		Held:     s.Holder != "",
		CallBack: s.Flags.CallBack || s.Head.Direction == DirectionInbound && e.mayCallBack(s.Head.DepartmentID),
	}}
	switch {
	case s.State == adoptTalking:
		oc.Call.State = CallTalking
	case s.State == adoptRinging:
		oc.Call.State = CallRinging
	case oc.Call.State == "":
		oc.Call.State = CallRouting
	}
	for _, l := range s.Legs {
		oc.Call.CallBack = oc.Call.CallBack || l.CallBack
		at := l.Started
		if l.Role != RoleCaller && !l.Answered.IsZero() {
			at = l.Answered
		}
		if oc.ExtensionID != "" && l.Extension != oc.ExtensionID || !who.Had(l.Extension, at) {
			continue
		}
		oc.ExtensionID = l.Extension
		switch {
		case l.Role == RoleCallee && l.State != LegUp && oc.Call.State != CallTalking:
			if !slices.Contains(oc.RingingDeviceIDs, l.DeviceID) {
				oc.RingingDeviceIDs = append(oc.RingingDeviceIDs, l.DeviceID)
			}
		case oc.DeviceID == "":
			oc.DeviceID = l.DeviceID
		}
	}
	oc.CalledFor = s.Flags.CalledFor[oc.ExtensionID]
	// Whether the device was called for help is not known here (calledForHelp), so
	// a possible call back is not said to outlive the session
	oc.Kept = oc.DeviceID != "" && oc.Call.Emergency
	return oc, oc.DeviceID != "" || len(oc.RingingDeviceIDs) > 0
}
