//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// Ring groups, paging and intercom through the real Asterisk, with the
// audio checked by frequency. The users have numeric ids, as extensions
// in the store do, because group members name extensions by id.

// groupNumbers is a directory that also knows the numbers of the groups.
type groupNumbers struct {
	engine.Directory
	numbers map[string]engine.Ref
}

func (d groupNumbers) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := d.numbers[number]; ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// withGroups starts a phone system with the caller 201 (device a1) and
// the members 202 (b1) and 203 (c1), and the groups of src.
func withGroups(t *testing.T, src *ringgroups.MemorySource) *calls.PBX {
	return withGroupsAndStatuses(t, src, nil)
}

// withGroupsAndStatuses is withGroups with the members' statuses, which
// may leave a member out (#314).
func withGroupsAndStatuses(t *testing.T, src *ringgroups.MemorySource, statuses ringgroups.Availability) *calls.PBX {
	return withGroupsSetup(t, src, statuses, nil)
}

// withGroupsSetup is withGroupsAndStatuses with the office hours the
// engine reads (#316); nil reads none.
func withGroupsSetup(t *testing.T, src *ringgroups.MemorySource, statuses ringgroups.Availability, hours engine.HoursSource) *calls.PBX {
	numbers := map[string]engine.Ref{}
	for id, g := range src.Ring {
		numbers[g.Number] = engine.Ref{Kind: ringgroups.KindRingGroup, ID: id}
	}
	for id, g := range src.Paging {
		numbers[g.Number] = engine.Ref{Kind: ringgroups.KindPagingGroup, ID: id}
	}
	var routing func(p *calls.PBX) *engine.Routing
	if hours != nil {
		routing = func(*calls.PBX) *engine.Routing {
			plan, err := numbering.Get("DE")
			if err != nil {
				t.Fatal(err)
			}
			return &engine.Routing{Plan: plan, Hours: hours}
		}
	}
	return calls.Start(t, calls.Setup{
		Routing:      routing,
		PhoneTimeout: 30 * time.Second,
		Extensions: []calls.Extension{
			{ID: "1", Number: "201", Name: "Alice", DepartmentID: "1", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "2", Number: "202", Name: "Bob", DepartmentID: "1", Devices: []calls.Device{{ID: "b1"}}},
			{ID: "3", Number: "203", Name: "Carol", DepartmentID: "1", Devices: []calls.Device{{ID: "c1"}}},
		},
		Extend: func(_ *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
			rt := &ringgroups.Runtime{Source: src, PageAnswerTimeout: 10 * time.Second, Availability: statuses}
			rt.Register(dests)
			return rt.Directory(groupNumbers{Directory: dir, numbers: numbers})
		},
	})
}

func members(ids ...int64) []ringgroups.Member {
	out := make([]ringgroups.Member, len(ids))
	for i, id := range ids {
		out[i] = ringgroups.Member{ExtensionID: id}
	}
	return out
}

func TestRingGroupHuntRingsTheNextMemberWithAudio(t *testing.T) {
	t.Parallel()
	pbx := withGroups(t, &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{
		"7": {ID: 7, Number: "600", Name: "Support line", Strategy: ringgroups.StrategyPrioritisedHunt, RingSeconds: 5, Members: members(2, 3)},
	}})
	ctx := pbx.Context()
	a1, c1 := pbx.Phone("a1"), pbx.Phone("c1")

	out, err := a1.Dial(ctx, "600")
	must(t, err)
	first, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, first.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	// Bob does not answer: after the ring time he stops and Carol rings.
	must(t, first.WaitEnded(ctx))
	second, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, second.Ring(ctx))
	must(t, second.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, second.HearsOnly(ctx, a1.Tone()))

	must(t, out.Hangup(ctx))
	must(t, second.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	wantLeg(t, rec, "b1", engine.LegNoAnswer)
	wantLeg(t, rec, "c1", engine.LegAnswered)
	var got []string
	for _, s := range rec.Segments {
		if s.Kind == "ring_group_member" {
			got = append(got, s.ExtensionID+":"+s.Result)
		}
	}
	if strings.Join(got, ",") != "2:no_answer,3:answered" {
		t.Errorf("member segments %v", got)
	}
	pbx.AssertIdle(ctx)
}

func TestRingAllGroupTheFirstMemberToAnswerTakesTheCall(t *testing.T) {
	t.Parallel()
	pbx := withGroups(t, &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{
		"7": {ID: 7, Number: "600", Name: "Support line", Strategy: ringgroups.StrategyRingAll, RingSeconds: 20, Members: members(2, 3)},
	}})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	out, err := a1.Dial(ctx, "600")
	must(t, err)
	inB, err := b1.WaitCall(ctx)
	must(t, err)
	inC, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, inB.Ring(ctx))
	must(t, inC.Ring(ctx))
	must(t, inB.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, inC.WaitEnded(ctx))
	if !inC.EndedByRemote() {
		t.Error("Carol's phone did not get a CANCEL")
	}
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, inB.HearsOnly(ctx, a1.Tone()))
	must(t, inB.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	wantLeg(t, rec, "c1", engine.LegAnsweredElsewhere)
	pbx.AssertIdle(ctx)
}

// A member in do not disturb is left out of a ring-all group: only the
// other member rings and takes the call (#314).
func TestRingAllGroupLeavesOutAMemberInDoNotDisturb(t *testing.T) {
	t.Parallel()
	statuses := forwarding.NewMemorySource()
	statuses.SetStatus("3", forwarding.DND)
	pbx := withGroupsAndStatuses(t, &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{
		"7": {ID: 7, Number: "600", Name: "Support line", Strategy: ringgroups.StrategyRingAll, RingSeconds: 20, Members: members(2, 3)},
	}}, forwarding.GroupAvailability{Source: statuses})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "600")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rang(rec, "c1") {
		t.Error("Carol's phone rang while she is in do not disturb")
	}
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	pbx.AssertIdle(ctx)
}

// closedHours answers every schedule as closed.
type closedHours struct{}

func (closedHours) HoursState(context.Context, string, time.Time) (engine.HoursState, error) {
	return engine.HoursClosed, nil
}

// A call to a ring group outside its office hours reaches the closed
// destination, Carol, without any member ringing (#316).
func TestARingGroupOutsideItsHoursSendsTheCallToTheClosedDestination(t *testing.T) {
	t.Parallel()
	pbx := withGroupsSetup(t, &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{
		"7": {ID: 7, Number: "600", Name: "Support line", Strategy: ringgroups.StrategyRingAll, RingSeconds: 20, Members: members(2),
			OfficeHours: calling.OfficeHours{ScheduleID: "5", ClosedDestination: &calling.Destination{Kind: calling.KindExtension, ID: "3"}}},
	}}, nil, closedHours{})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "600")
	must(t, err)
	in, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rang(rec, "b1") {
		t.Error("Bob's phone rang while the group is closed")
	}
	if len(rec.Segments) == 0 || rec.Segments[0].Kind != engine.SegmentHours || rec.Segments[0].Result != string(engine.HoursClosed) {
		t.Errorf("segments %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}

func TestPageCarriesTheCallersVoiceOneWayToEveryPhone(t *testing.T) {
	t.Parallel()
	pbx := withGroups(t, &ringgroups.MemorySource{Paging: map[string]ringgroups.PagingGroup{
		"5": {ID: 5, DepartmentID: 1, Number: "650", Name: "Workshop", Senders: ringgroups.SendersDepartment, Members: members(2, 3)},
	}})
	ctx := pbx.Context()
	a1 := pbx.Phone("a1")

	out, err := a1.Dial(ctx, "650")
	must(t, err)
	inB, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	inC, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	// The phones are told to answer by themselves; the farm's phones do
	// what such a phone does.
	for _, in := range []interface{ Header(string) string }{inB, inC} {
		if h := in.Header("Call-Info"); !strings.Contains(h, "answer-after=0") {
			t.Errorf("Call-Info %q asks for no auto answer", h)
		}
		if h := in.Header("Alert-Info"); !strings.Contains(h, "alert-autoanswer") {
			t.Errorf("Alert-Info %q asks for no auto answer", h)
		}
	}
	must(t, inB.Answer(ctx))
	must(t, inC.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	// Both paged phones hear only the caller; the caller hears neither.
	must(t, inB.HearsOnly(ctx, a1.Tone()))
	must(t, inC.HearsOnly(ctx, a1.Tone()))
	must(t, out.HearsSilence(ctx))

	must(t, out.Hangup(ctx))
	must(t, inB.WaitEnded(ctx))
	must(t, inC.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}

// A page to a single phone keeps that room's sound away from the caller
// too: in a bridge of two, Asterisk would pass the audio natively past
// the paged phone's mute (#142).
func TestAPageToOnePhoneDoesNotCarryItsRoomBack(t *testing.T) {
	t.Parallel()
	pbx := withGroups(t, &ringgroups.MemorySource{Paging: map[string]ringgroups.PagingGroup{
		"5": {ID: 5, DepartmentID: 1, Number: "650", Name: "Workshop", Senders: ringgroups.SendersDepartment, Members: members(2)},
	}})
	ctx := pbx.Context()
	a1 := pbx.Phone("a1")

	out, err := a1.Dial(ctx, "650")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.HearsSilence(ctx))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestIntercomAsksThePhoneToAnswerAndTalksBothWays(t *testing.T) {
	t.Parallel()
	pbx := withGroups(t, &ringgroups.MemorySource{})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	out, err := a1.Dial(ctx, "*90202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	if h := in.Header("Call-Info"); !strings.Contains(h, "answer-after=0") {
		t.Errorf("Call-Info %q asks for no auto answer", h)
	}
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}
