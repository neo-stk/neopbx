//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/incoming"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// The console's line "what happens when someone calls" (package incoming)
// against real calls: for numbers set up in different ways, a call from
// the carrier simulator ends where the number's path says.

// pathRecords gives package incoming the records the engine runs.
type pathRecords struct {
	menus  menuStore
	groups map[int64]ringgroups.RingGroup
	queues map[int64]queuestore.Queue
	exts   map[int64]calling.Extension
}

func (r pathRecords) Menu(ctx context.Context, id int64) (ivr.Menu, error) {
	return r.menus.Menu(ctx, id)
}
func (r pathRecords) RingGroup(_ context.Context, id int64) (ringgroups.RingGroup, error) {
	if g, ok := r.groups[id]; ok {
		return g, nil
	}
	return ringgroups.RingGroup{}, ringgroups.ErrRingGroupNotFound
}
func (r pathRecords) Queue(_ context.Context, id int64) (queuestore.Queue, error) {
	if q, ok := r.queues[id]; ok {
		return q, nil
	}
	return queuestore.Queue{}, queuestore.ErrQueueNotFound
}
func (r pathRecords) Extension(_ context.Context, id int64) (calling.Extension, error) {
	if x, ok := r.exts[id]; ok {
		return x, nil
	}
	return calling.Extension{}, calling.ErrExtensionNotFound
}
func (pathRecords) Box(context.Context, int64) (voicemail.Box, error) {
	return voicemail.Box{}, voicemail.ErrNoBox
}

// scheduleHours evaluates real schedules.Schedule definitions in UTC.
type scheduleHours map[string]*schedules.Schedule

func (h scheduleHours) HoursState(_ context.Context, id string, at time.Time) (engine.HoursState, error) {
	s, ok := h[id]
	if !ok {
		return engine.HoursOpen, nil
	}
	return s.HoursAt(at, time.UTC), nil
}

func everyDayRanges(start, end string) []schedules.Range {
	out := make([]schedules.Range, 0, len(schedules.Days))
	for _, d := range schedules.Days {
		out = append(out, schedules.Range{Day: d, Start: start, End: end})
	}
	return out
}

func extRef(id string) *calling.Destination {
	return &calling.Destination{Kind: calling.KindExtension, ID: id}
}

func TestTheIncomingPathSaysWhereTheCallGoes(t *testing.T) {
	t.Parallel()
	const (
		aliceID = "1"
		bobID   = "2"
		carolID = "3"
		daveID  = "4"
		eveID   = "5"
	)
	menus := menuStore{
		// 1 rings Bob; no key sends the caller to Alice.
		1: {ID: 1, Number: "500", DepartmentID: 1, Name: "Main", TimeoutSeconds: 10, MaxInvalid: 3, Repeats: 2,
			Greetings:          []ivr.Greeting{{Prompt: "ivr.welcome"}},
			Options:            []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Destination: extRef(bobID)}},
			TimeoutDestination: extRef(aliceID)},
		// No key at all: after one wait the call goes to Alice.
		2: {ID: 2, Number: "501", DepartmentID: 1, Name: "Quick", TimeoutSeconds: 1, MaxInvalid: 1, Repeats: 0,
			Greetings:          []ivr.Greeting{{Prompt: "ivr.welcome"}},
			Options:            []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Destination: extRef(bobID)}},
			TimeoutDestination: extRef(aliceID)},
		// A menu whose key leads to another menu, whose key rings Bob.
		3: {ID: 3, Number: "502", DepartmentID: 1, Name: "Top", TimeoutSeconds: 10, MaxInvalid: 3, Repeats: 2,
			Greetings: []ivr.Greeting{{Prompt: "ivr.welcome"}},
			Options:   []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Destination: &calling.Destination{Kind: ivr.Kind, ID: "4"}}}},
		4: {ID: 4, Number: "503", DepartmentID: 1, Name: "Sub", TimeoutSeconds: 10, MaxInvalid: 3, Repeats: 2,
			Greetings: []ivr.Greeting{{Prompt: "ivr.option_sales"}},
			Options:   []ivr.Option{{Key: "2", Action: ivr.ActionDestination, Destination: extRef(bobID)}}},
	}

	rgOffline := ringgroups.RingGroup{
		ID: 1, DepartmentID: 1, Number: "600", Name: "Offline desk",
		Strategy: ringgroups.StrategyRingAll, RingSeconds: 25,
		Members:  []ringgroups.Member{{ExtensionID: 5, DepartmentID: 1}},
		NoAnswer: extRef(bobID),
	}
	rgSrc := &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{"1": rgOffline}}

	qTimeout := queuestore.Queue{
		ID: 1, DepartmentID: 1, Number: "700", Name: "Support",
		Strategy: string(queues.RingAll), RingSeconds: 2, MaxWaitSeconds: 2,
		TimeoutDestination: extRef(bobID),
	}
	// Nobody is logged in here, and it has a place for that.
	qEmpty := queuestore.Queue{
		ID: 2, DepartmentID: 1, Number: "701", Name: "Night desk",
		Strategy: string(queues.RingAll), RingSeconds: 2, MaxWaitSeconds: 60,
		Agents:              []queuestore.Agent{{ExtensionID: 1}},
		NoAgentsDestination: extRef(bobID),
	}
	qManager := queues.New(queues.Options{RetryPause: time.Second})

	fwdSrc := forwarding.NewMemorySource()
	// Carol is on do not disturb and sends outside callers straight to Bob.
	rules(fwdSrc, carolID, forwarding.DND, func(p *forwarding.Profile) {
		p.Forward.NoAnswer.External = &forwarding.Target{Kind: calling.KindExtension, ID: bobID}
	})

	// An exception of Carol's sends every call to one number to Alice, whatever
	// her status says.
	carolState, err := fwdSrc.State(context.Background(), carolID)
	must(t, err)
	carolState.Exceptions = []forwarding.Exception{{DID: carriersim.RegistrationDID(20), Destination: forwarding.Target{Kind: calling.KindExtension, ID: aliceID}}}
	fwdSrc.Set(carolState)

	now := time.Now().UTC()
	hours := scheduleHours{
		"office": &schedules.Schedule{ID: 1, Name: "Closed office"},
		"holiday": &schedules.Schedule{
			ID: 2, Name: "Holiday today",
			Hours: everyDayRanges("00:00", "24:00"),
			Holidays: []schedules.Holiday{{
				Name:    "Company day",
				Date:    now.AddDate(0, 0, -1).Format("2006-01-02"),
				EndDate: now.AddDate(0, 0, 1).Format("2006-01-02"),
			}},
		},
		"manual-close": &schedules.Schedule{
			ID: 3, Name: "Closed by hand",
			Hours:    everyDayRanges("00:00", "24:00"),
			Override: &schedules.Override{State: engine.HoursClosed},
		},
		"break": &schedules.Schedule{
			ID: 4, Name: "Break right now",
			Hours:  everyDayRanges("00:00", "24:00"),
			Breaks: everyDayRanges("00:00", "24:00"),
		},
	}

	exts := []calls.Extension{
		{ID: aliceID, Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(1),
			Devices: []calls.Device{{ID: "a1"}}},
		{ID: bobID, Number: "202", Name: "Bob Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(1),
			Devices: []calls.Device{{ID: "b1"}}},
		{ID: carolID, Number: "203", Name: "Carol Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(1),
			Devices: []calls.Device{{ID: "c1"}}},
		{ID: daveID, Number: "204", Name: "Dave Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(1),
			RingTimeout: 2 * time.Second, Devices: []calls.Device{{ID: "d1"}}},
		{ID: eveID, Number: "205", Name: "Eve Offline", DepartmentID: "d1",
			Devices: []calls.Device{{ID: "e1", Offline: true}}},
	}
	records := pathRecords{
		menus:  menus,
		groups: map[int64]ringgroups.RingGroup{1: rgOffline},
		queues: map[int64]queuestore.Queue{1: qTimeout, 2: qEmpty},
		exts: map[int64]calling.Extension{
			1: {ID: 1, Number: "201", Name: "Alice Example"},
			2: {ID: 2, Number: "202", Name: "Bob Example"},
			3: {ID: 3, Number: "203", Name: "Carol Example"},
			4: {ID: 4, Number: "204", Name: "Dave Example", RingSeconds: 2},
			5: {ID: 5, Number: "205", Name: "Eve Offline"},
		},
	}

	ref := func(kind, id string) engine.Ref { return engine.Ref{Kind: engine.DestinationKind(kind), ID: id} }
	alice, bob := ref(calling.KindExtension, aliceID), ref(calling.KindExtension, bobID)
	carol, dave := ref(calling.KindExtension, carolID), ref(calling.KindExtension, daveID)
	reg := func(n int) string { return carriersim.RegistrationDID(n) }
	faxResults := make(chan engine.FaxResult, 1)

	var routing *engine.Routing
	var specialNumber, mobileNumber string
	speaker := ivr.ToneSpeaker{Dir: toneDir, Tones: map[string]float64{"ivr.welcome": greetingTone}, Fallback: []float64{optionTone}}

	setup := calls.Setup{
		PhoneTimeout: 30 * time.Second,
		Extensions:   exts,
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{
			{User: "outside"},
			{User: "special"},
			{User: "mobile"},
		}},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			routing = r
			specialNumber = p.Carrier.Phones()[1].Number
			mobileNumber = p.Carrier.Phones()[2].Number

			// Dave forwards unanswered outside callers to his mobile on the carrier simulator.
			st := forwarding.DefaultState(daveID)
			st.MobileNumber = mobileNumber
			prof := forwarding.DefaultProfile(forwarding.Available)
			prof.NoAnswerSeconds = 2
			prof.Forward.NoAnswer.External = &forwarding.Target{Kind: forwarding.KindMyMobile}
			st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: prof}
			fwdSrc.Set(st)

			r.Hours = hours
			did := func(number, trunk string, dest engine.Ref, h engine.Hours) {
				r.DIDs[number] = engine.DID{Number: number, TrunkID: trunk, DepartmentID: "d1", Destination: dest, Hours: h}
			}
			did(reg(1), calls.TrunkRegistration, ref(ivr.Kind, "1"), engine.Hours{})
			// Closed office hours with a destination of their own.
			did(reg(2), calls.TrunkRegistration, alice, engine.Hours{Schedule: "office", Closed: bob})
			// Closed office hours without one: the call goes where it goes anyway.
			did(reg(3), calls.TrunkRegistration, alice, engine.Hours{Schedule: "office"})
			// A rule for every caller with closed office hours beats the DID.
			did(reg(4), calls.TrunkRegistration, bob, engine.Hours{})
			r.Inbound = append(r.Inbound, engine.InboundRule{ID: "r1", DID: reg(4), Pattern: "*", Destination: bob,
				Hours: engine.Hours{Schedule: "office", Closed: alice}})
			// A caller rule for one number only does not change the general path.
			r.Inbound = append(r.Inbound, engine.InboundRule{ID: "r2", DID: reg(4), Pattern: "+4930999*", Destination: bob})
			// No destination: the trunk's default takes the call.
			did(reg(5), calls.TrunkRegistration, engine.Ref{}, engine.Hours{})
			tr := r.Trunks[calls.TrunkRegistration]
			tr.Default = bob
			r.Trunks[calls.TrunkRegistration] = tr
			did(reg(6), calls.TrunkRegistration, ref(ivr.Kind, "2"), engine.Hours{})
			// No destination on a trunk without a default: refused.
			did(carriersim.AddressDID(3), calls.TrunkAddress, engine.Ref{}, engine.Hours{})

			// Holiday today, manual close and break right now.
			did(reg(10), calls.TrunkRegistration, alice, engine.Hours{Schedule: "holiday", Closed: alice, Holiday: bob})
			did(reg(11), calls.TrunkRegistration, alice, engine.Hours{Schedule: "manual-close", Closed: bob})
			did(reg(12), calls.TrunkRegistration, alice, engine.Hours{Schedule: "break", Closed: alice, Break: bob})
			// A caller rule that matches a caller from outside.
			did(reg(13), calls.TrunkRegistration, alice, engine.Hours{})
			r.Inbound = append(r.Inbound, engine.InboundRule{ID: "r3", DID: reg(13), Pattern: specialNumber, Destination: bob})
			// A menu whose key leads to another menu.
			did(reg(14), calls.TrunkRegistration, ref(ivr.Kind, "3"), engine.Hours{})
			// A queue whose longest wait sends the caller on.
			did(reg(15), calls.TrunkRegistration, ref(queues.Kind, "1"), engine.Hours{})
			// A person on do not disturb, and a person who forwards to a mobile.
			did(reg(16), calls.TrunkRegistration, carol, engine.Hours{})
			did(reg(17), calls.TrunkRegistration, dave, engine.Hours{})
			// A ring group with no member online.
			did(reg(18), calls.TrunkRegistration, ref(ringgroups.KindRingGroup, "1"), engine.Hours{})
			// A queue without an agent on duty.
			did(reg(19), calls.TrunkRegistration, ref(queues.Kind, "2"), engine.Hours{})
			// Carol's exception for this number.
			did(reg(20), calls.TrunkRegistration, carol, engine.Hours{})
			// A rule for every caller with office hours of its own, closed now,
			// on a number that follows other ones.
			did(reg(21), calls.TrunkRegistration, alice, engine.Hours{Schedule: "manual-close", Closed: bob})
			r.Inbound = append(r.Inbound, engine.InboundRule{ID: "r4", DID: reg(21), Pattern: "*", Destination: alice, Hours: engine.Hours{Schedule: "office"}})
			// A fax number.
			did(carriersim.AddressDID(5), calls.TrunkAddress, ref(string(engine.DestinationFax), "1"), engine.Hours{})
			return r
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.Fax.Enabled = true
			for i := range cfg.Trunks {
				cfg.Trunks[i].T38 = true
			}
			return nil
		},
		RunInEngine: func(cfg *engine.Config) func(*engine.Engine) {
			dests := cfg.Destinations
			forwarding.Register(dests, forwarding.Options{Source: fwdSrc})
			dests.Register(ivr.Kind, &ivr.Resolver{Menus: menus, Speaker: speaker,
				Extensions: func(context.Context) ([]engine.Extension, error) {
					out := make([]engine.Extension, 0, len(exts))
					for _, u := range exts {
						out = append(out, engine.Extension{ID: u.ID, Number: u.Number, DepartmentID: u.DepartmentID})
					}
					return out, nil
				}})
			rgRT := &ringgroups.Runtime{Source: rgSrc}
			rgRT.Register(dests)
			qManager.Register(dests)
			dests.Register(engine.DestinationFax, engine.ResolverFunc(func(c *engine.Call, _ engine.Ref) (engine.Application, error) {
				return engine.NewFaxReceive(engine.FaxReceiveSpec{
					File:     "/var/spool/asterisk/fax-in-" + c.ID + ".tif",
					Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125105", MaxDuration: 5 * time.Minute},
					Done:     func(r engine.FaxResult) { faxResults <- r },
				}), nil
			}))
			dir := menuDirectory{Directory: cfg.Directory, menus: menus}
			dir2 := rgRT.Directory(groupNumbers{Directory: dir, numbers: map[string]engine.Ref{
				"600": {Kind: ringgroups.KindRingGroup, ID: "1"},
			}})
			cfg.Directory = qManager.Directory(dir2)
			return func(eng *engine.Engine) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := qManager.Attach(ctx, eng); err != nil {
					t.Fatal(err)
				}
				if err := qManager.Load(ctx, queues.Snapshot{Queues: []queues.Queue{queuestore.Engine(qTimeout), queuestore.Engine(qEmpty)}}); err != nil {
					t.Fatal(err)
				}
			}
		},
	}

	pbx := startIVR(t, setup)

	sources := func() incoming.Sources {
		return incoming.Sources{
			Routing: routing,
			Records: records,
			Now:     time.Now().UTC(),
			Statuses: func(ctx context.Context, id string) (forwarding.State, error) {
				return fwdSrc.State(ctx, id)
			},
			Online: func(id, _ int64) (int, bool) {
				if id == 5 {
					return 0, true
				}
				return 1, true
			},
			OnDuty: func(id string) (int, bool) {
				live, err := qManager.Summaries(context.Background())
				q, ok := live[id]
				return q.OnDuty(), err == nil && ok
			},
		}
	}
	fullPath := func(number string) incoming.Path {
		t.Helper()
		paths, err := incoming.Paths(context.Background(), sources(), []calling.DID{{ID: 1, Number: number}})
		if err != nil {
			t.Fatal(err)
		}
		return paths[0]
	}
	// activeTrack picks the track of p that applies right now for schedule.
	activeTrack := func(p incoming.Path, schedule string) []incoming.Step {
		st, _ := hours.HoursState(context.Background(), schedule, time.Now().UTC())
		switch st {
		case engine.HoursHoliday:
			if p.Holiday != nil {
				return p.Holiday
			}
			if p.Closed != nil {
				return p.Closed
			}
		case engine.HoursBreak:
			if p.Break != nil {
				return p.Break
			}
			if p.Closed != nil {
				return p.Closed
			}
		case engine.HoursClosed:
			if p.Closed != nil {
				return p.Closed
			}
		}
		return p.Open
	}
	device := map[string]string{aliceID: "a1", bobID: "b1", carolID: "c1", daveID: "d1"}

	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	special, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "special")
	must(t, err)
	mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "mobile")
	must(t, err)

	callID := 0
	answerFrom := func(caller *phonefarm.Phone, number string, step incoming.Step, key func(ctx context.Context, out *phonefarm.Call)) engine.CallRecord {
		t.Helper()
		callID++
		id := fmt.Sprintf("c%d", callID)
		ctx := pbx.Context()
		if step.Kind != calling.KindExtension || device[step.ID] == "" {
			t.Fatalf("%s: the path ends at %+v", number, step)
		}
		out, err := caller.Dial(ctx, number)
		must(t, err)
		if key != nil {
			key(ctx, out)
		}
		in, err := pbx.Phone(device[step.ID]).WaitCall(ctx)
		if err != nil {
			t.Fatalf("%s: %s did not ring: %v", number, step.ID, err)
		}
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		if _, err := pbx.WaitRecord(ctx, id, func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
			t.Fatal(err)
		}
		must(t, out.Hangup(ctx))
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != device[step.ID] {
			t.Errorf("%s: answered by %+v, the path says %s", number, rec.AnsweredBy, step.ID)
		}
		pbx.AssertIdle(ctx)
		return rec
	}
	answerAt := func(number string, step incoming.Step, key func(ctx context.Context, out *phonefarm.Call)) engine.CallRecord {
		return answerFrom(outside, number, step, key)
	}

	// 1. The menu: its first key rings Bob, as the line says.
	p := fullPath(reg(1)).Open
	if len(p) != 2 || p[0].Kind != ivr.Kind || len(p[0].Keys) != 1 || p[0].Keys[0].Key != "1" {
		t.Fatalf("menu path %+v", p)
	}
	answerAt(reg(1), p[0].Keys[0].Step, func(ctx context.Context, out *phonefarm.Call) {
		must(t, out.WaitAnswered(ctx))
		must(t, out.Hears(ctx, greetingTone))
		must(t, out.SendDTMF(ctx, "1"))
	})
	for _, number := range []string{reg(2), reg(3), reg(4), reg(5)} {
		fp := fullPath(number)
		steps := activeTrack(fp, "office")
		if len(steps) == 0 {
			t.Fatalf("%s: no path", number)
		}
		answerAt(number, steps[0], nil)
	}
	// No key pressed: the call goes to the menu's no-key step.
	p = fullPath(reg(6)).Open
	if len(p) != 2 || p[1].When != incoming.WhenNoKey {
		t.Fatalf("quick menu path %+v", p)
	}
	answerAt(reg(6), p[1], nil)

	// Refused: the caller gets a failure and nothing rings.
	p = fullPath(carriersim.AddressDID(3)).Open
	if len(p) != 1 || p[0].Kind != incoming.KindRefuse || p[0].Reason != incoming.ReasonNotSet {
		t.Fatalf("refused path %+v", p)
	}
	callID++
	out, err := outside.Dial(ctx, carriersim.AddressDID(3))
	must(t, err)
	if _, err := out.WaitFailed(ctx); err != nil {
		t.Fatal(err)
	}
	rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", callID))
	must(t, err)
	if rec.Outcome != engine.OutcomeUnknownNumber {
		t.Errorf("refused call %+v", rec)
	}
	pbx.AssertIdle(ctx)

	// 2. Holiday today, manual close and break right now.
	if fp := fullPath(reg(10)); len(fp.Holiday) == 0 || fp.Holiday[0].ID != bobID {
		t.Fatalf("holiday path %+v", fp)
	} else {
		answerAt(reg(10), activeTrack(fp, "holiday")[0], nil)
	}
	if fp := fullPath(reg(11)); len(fp.Closed) == 0 || fp.Closed[0].ID != bobID {
		t.Fatalf("manual close path %+v", fp)
	} else {
		answerAt(reg(11), activeTrack(fp, "manual-close")[0], nil)
	}
	if fp := fullPath(reg(12)); len(fp.Break) == 0 || fp.Break[0].ID != bobID {
		t.Fatalf("break path %+v", fp)
	} else {
		answerAt(reg(12), activeTrack(fp, "break")[0], nil)
	}

	// 3. A caller rule that matches: caller_rules counts it, other callers follow Open (Alice),
	// and the matching caller goes to the rule's target (Bob).
	if fp := fullPath(reg(13)); fp.CallerRules != 1 || fp.Open[0].ID != aliceID {
		t.Fatalf("caller rule path %+v", fp)
	} else {
		answerFrom(outside, reg(13), fp.Open[0], nil)
		answerFrom(special, reg(13), incoming.Step{Kind: calling.KindExtension, ID: bobID}, nil)
	}

	// 4. A menu whose key leads to another menu.
	top := fullPath(reg(14)).Open
	if len(top) < 1 || top[0].Kind != ivr.Kind || len(top[0].Keys) != 1 || top[0].Keys[0].Step.Kind != ivr.Kind || top[0].Keys[0].Step.ID != "4" {
		t.Fatalf("nested menu path %+v", top)
	}
	answerAt(reg(14), incoming.Step{Kind: calling.KindExtension, ID: bobID}, func(ctx context.Context, out *phonefarm.Call) {
		must(t, out.WaitAnswered(ctx))
		must(t, out.Hears(ctx, greetingTone))
		must(t, out.SendDTMF(ctx, "1"))
		must(t, out.Hears(ctx, optionTone))
		must(t, out.SendDTMF(ctx, "2"))
	})

	// 5. A queue whose longest wait sends the caller on to its timeout destination.
	qp := fullPath(reg(15)).Open
	if len(qp) != 2 || qp[0].Kind != queues.Kind || qp[1].When != incoming.WhenNoAnswer || qp[1].AfterSeconds != 2 || qp[1].ID != bobID {
		t.Fatalf("queue timeout path %+v", qp)
	}
	answerAt(reg(15), qp[1], func(ctx context.Context, out *phonefarm.Call) {
		must(t, out.WaitAnswered(ctx))
	})

	// 6. A person on do not disturb: Carol never rings, and the call goes straight to Bob.
	dndPath := fullPath(reg(16)).Open
	if len(dndPath) != 2 || dndPath[1].When != incoming.WhenAtOnce || dndPath[1].ID != bobID {
		t.Fatalf("dnd path %+v", dndPath)
	}
	dndRec := answerAt(reg(16), dndPath[1], nil)
	if rang(dndRec, "c1") {
		t.Errorf("do not disturb rang Carol's phone: %+v", dndRec.Legs)
	}

	// 7. A person who forwards unanswered outside calls to a mobile number.
	mobPath := fullPath(reg(17)).Open
	if len(mobPath) != 2 || mobPath[1].Kind != forwarding.KindMyMobile || mobPath[1].When != incoming.WhenNoAnswer || mobPath[1].AfterSeconds != 2 {
		t.Fatalf("mobile forward path %+v", mobPath)
	}
	{
		callID++
		id := fmt.Sprintf("c%d", callID)
		cctx := pbx.Context()
		out, err := outside.Dial(cctx, reg(17))
		must(t, err)
		desk, err := pbx.Phone("d1").WaitCall(cctx)
		must(t, err)
		must(t, desk.WaitEnded(cctx))
		mobIn, err := mobile.WaitCall(cctx)
		if err != nil {
			t.Fatalf("Dave's mobile did not ring: %v", err)
		}
		must(t, mobIn.Answer(cctx))
		must(t, out.WaitAnswered(cctx))
		must(t, out.HearsOnly(cctx, mobile.Tone()))
		must(t, mobIn.HearsOnly(cctx, outside.Tone()))
		must(t, out.Hangup(cctx))
		if _, err := pbx.WaitEnded(cctx, id); err != nil {
			t.Fatal(err)
		}
		pbx.AssertIdle(cctx)
	}

	// 8. A ring group with no member online: marked offline, goes straight to Bob without waiting 25 s.
	rgPath := fullPath(reg(18)).Open
	if len(rgPath) != 2 || !rgPath[0].Offline || rgPath[1].When != incoming.WhenAtOnce || rgPath[1].AfterSeconds != 0 || rgPath[1].ID != bobID {
		t.Fatalf("offline ring group path %+v", rgPath)
	}
	start := time.Now()
	answerAt(reg(18), rgPath[1], nil)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("offline ring group waited %v instead of going at once", took)
	}

	// 9. A queue without an agent on duty: the caller goes on at once.
	emptyPath := fullPath(reg(19)).Open
	if len(emptyPath) != 2 || !emptyPath[0].Offline || emptyPath[1].When != incoming.WhenAtOnce || emptyPath[1].ID != bobID {
		t.Fatalf("queue without agents path %+v", emptyPath)
	}
	answerAt(reg(19), emptyPath[1], nil)

	// 10. An exception that takes every call to a number comes before her status.
	excPath := fullPath(reg(20)).Open
	if len(excPath) != 2 || excPath[0].Elsewhere || excPath[1].When != incoming.WhenAtOnce || excPath[1].ID != aliceID {
		t.Fatalf("exception path %+v", excPath)
	}
	answerAt(reg(20), excPath[1], nil)

	// 11. A rule with office hours of its own: the line says it holds only while they
	// are open. They are closed, so the call goes by the number's own.
	rulePath := activeTrack(fullPath(reg(21)), "manual-close")
	if len(rulePath) == 0 || rulePath[0].ID != aliceID || rulePath[0].During == nil || rulePath[0].During.ID != "office" {
		t.Fatalf("rule with its own office hours path %+v", rulePath)
	}
	answerAt(reg(21), incoming.Step{Kind: calling.KindExtension, ID: bobID}, nil)

	// 12. A fax number receives an incoming fax.
	faxPath := fullPath(carriersim.AddressDID(5)).Open
	if len(faxPath) != 1 || faxPath[0].Kind != string(engine.DestinationFax) {
		t.Fatalf("fax path %+v", faxPath)
	}
	callID++
	fctx := faxContext(t)
	page, tiff := testPage(t)
	_, err = pbx.Carrier.SendFax(fctx, carriersim.FaxRequest{
		Trunk: carriersim.Address, To: carriersim.AddressDID(5),
		From: "+493023125799", Pages: tiff,
	})
	must(t, err)
	res := waitResult(t, fctx, faxResults)
	if !res.Success || res.Pages != 1 || res.Error != "" {
		t.Fatalf("fax result %+v", res)
	}
	gotFax, err := sandbox.ReadBinary(fctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+res.CallID+".tif")
	must(t, err)
	samePage(t, page, gotFax)
	if _, err := pbx.WaitEnded(fctx, fmt.Sprintf("c%d", callID)); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(fctx)
}
