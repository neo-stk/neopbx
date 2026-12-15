package engine

// These are the parts of a call that applications of other packages use:
// the journal's segments, values kept with the call, the routing data and
// sending the call on to a destination.

// OpenSegment starts a stretch of the call in the journal, such as the
// time in an IVR menu. target is what the stretch is about. An open
// segment ends first.
func (c *Call) OpenSegment(kind string, target Ref) {
	c.openSegment(kind, "", "")
	c.rec.Segments[c.segment].Target = target
}

// SegmentIndex is the position of the open segment in the call's
// journal record, -1 when none is open.
func (c *Call) SegmentIndex() int { return c.segment }

// AmendEndedSegment sets the result (unless "") and the detail of one of
// the segments of a call that has ended and saves the record again. An application whose work goes on
// after the caller hung up (a call flow that sends a message's mail) says
// with it where it got. It does nothing while the call goes on or for a
// position the record does not have.
func (c *Call) AmendEndedSegment(pos int, result, detail string) {
	if !c.ended || pos < 0 || pos >= len(c.rec.Segments) {
		return
	}
	if result != "" {
		c.rec.Segments[pos].Result = result
	}
	c.rec.Segments[pos].Detail = detail
	c.save()
}

// CloseSegmentWith ends the open segment with a result and a detail,
// such as "key" and the key pressed. It does nothing when no segment is
// open.
func (c *Call) CloseSegmentWith(result, detail string) {
	if c.segment >= 0 && detail != "" {
		c.rec.Segments[c.segment].Detail = detail
	}
	c.closeSegment(result)
}

// The keys of values the engine and its applications share.
const (
	// ValueLanguage is the caller's language (a code such as "de"), as a
	// menu chose it by key or by the caller's number. Prompts play in it
	// first.
	ValueLanguage = "language"
	// ValueAfterCall is a Ref: when the party that answered hangs up first
	// in a call of two, the caller goes there (once) instead of the call
	// ending. A call flow sets it to go on after a transfer, for a survey.
	ValueAfterCall = "after_call"
	// ValueRecording is what the caller said about recording this call,
	// as a call flow asked them: "yes" records the call once it is
	// answered, "no" records nothing on it, whatever the rules say.
	ValueRecording = "recording"
	// ValueRecordingAsked lists the seats (Leg.Seat) of the people a yes
	// in ValueRecording covers: those on the call when it was given, and
	// those who gave it in a call that was joined to this one. The
	// recorder fills it; a join carries it over.
	ValueRecordingAsked = "recording_asked"
)

// StringValue returns a text value kept with the call (Value), "" when
// there is none or it is no text.
func (c *Call) StringValue(key string) string {
	s, _ := c.Value(key).(string)
	return s
}

// SendTo sends the call to a destination through the registry
// (Config.Destinations): the destination's application takes the call
// and the current one leaves. A destination that does not resolve ends
// the call with no_route.
func (c *Call) SendTo(ref Ref) { c.sendTo(ref) }

// CallerNumber is the caller's number: E.164 for a call from the outside
// world ("" when it was hidden), the extension for an internal call.
func (c *Call) CallerNumber() string {
	if c.rec.Direction == DirectionInbound {
		if c.rec.Anonymous {
			return ""
		}
		return c.rec.From.Number
	}
	if c.rec.From.Extension != "" {
		return c.rec.From.Extension
	}
	return c.rec.From.Number
}

// DepartmentID is the department the call belongs to: the DID's for a
// call from the outside world, the caller's extension's otherwise.
func (c *Call) DepartmentID() string { return c.rec.DepartmentID }
