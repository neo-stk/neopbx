//go:build calls

package calls_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// office is alice (201), bob (202) and carol (203) in department d1, and
// erik (301) in d2, as the server's presence part writes them: hints per
// department with the server's custom state, and every device subscribes
// only in its own department. Carol's phone says it is a Digium phone, so
// Asterisk adds the person's presence to her PIDF bodies.
func office() []calls.Extension {
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1", Mailbox: true}}},
		{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "c1", UserAgent: "Digium D65 2.9.13"}}},
		{ID: "erik", Number: "301", Name: "Erik Example", DepartmentID: "d2", Devices: []calls.Device{{ID: "e1"}}},
	}
}

func startOffice(t *testing.T) *calls.PBX {
	t.Helper()
	pbx := calls.Start(t, calls.Setup{Extensions: office(), Presence: true, Pickup: engine.Pickup{Code: presence.PickupCode}})
	// The server sets every extension's custom state once it connects.
	ctx := pbx.Context()
	for _, n := range []string{"201", "202", "203", "301"} {
		must(t, presence.PushStatus(ctx, pbx.ARI(), n, presence.Status{State: presence.StatusAvailable}))
	}
	return pbx
}

func dialogIs(state, direction string, held bool) func(phonefarm.Dialog) bool {
	return func(d phonefarm.Dialog) bool {
		return d.State == state && d.Direction == direction && d.OnHold == held
	}
}

// watch follows one subscription: each wait accepts only a NOTIFY that
// came after the one the previous wait accepted, so every step proves a
// new state.
type watch struct {
	t    *testing.T
	sub  *phonefarm.Subscription
	seen int
}

func (w *watch) next(ctx context.Context, what string, match func(phonefarm.Notification) bool) phonefarm.Notification {
	w.t.Helper()
	i := 0
	n, err := w.sub.Wait(ctx, func(n phonefarm.Notification) bool {
		i++
		return i > w.seen && match(n)
	})
	if err != nil {
		var got []string
		for _, n := range w.sub.Notifications()[w.seen:] {
			got = append(got, string(n.Body))
		}
		w.t.Fatalf("%s: %v; NOTIFY bodies since the last step: %q", what, err, got)
	}
	w.seen = i
	return n
}

func (w *watch) dialog(ctx context.Context, what string, match func(phonefarm.Dialog) bool) phonefarm.Dialog {
	w.t.Helper()
	n := w.next(ctx, what, func(n phonefarm.Notification) bool { d, ok := n.Dialog(); return ok && match(d) })
	d, _ := n.Dialog()
	return d
}

func (w *watch) presence(ctx context.Context, what string, match func(phonefarm.Presence) bool) phonefarm.Presence {
	w.t.Helper()
	n := w.next(ctx, what, func(n phonefarm.Notification) bool { p, ok := n.Presence(); return ok && match(p) })
	p, _ := n.Presence()
	return p
}

func subscribe(t *testing.T, fn func() (*phonefarm.Subscription, error)) *watch {
	t.Helper()
	sub, err := fn()
	must(t, err)
	return &watch{t: t, sub: sub}
}

func TestBLFLampsFollowEveryStateOfAnExtension(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	ctx := pbx.Context()
	c1 := pbx.Phone("c1")
	blf := subscribe(t, func() (*phonefarm.Subscription, error) { return c1.SubscribeDialog(ctx, "202") })
	pres := subscribe(t, func() (*phonefarm.Subscription, error) { return c1.SubscribePresence(ctx, "202") })
	blfAlice := subscribe(t, func() (*phonefarm.Subscription, error) { return c1.SubscribeDialog(ctx, "201") })

	// Idle: no call, the presence is open.
	blf.dialog(ctx, "idle", dialogIs("terminated", "", false))
	pres.presence(ctx, "idle presence", func(p phonefarm.Presence) bool { return p.Basic == "open" && p.Activity == "available" })
	blfAlice.dialog(ctx, "alice idle", dialogIs("terminated", "", false))

	// Ringing: the lamp blinks and names the caller.
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	d := blf.dialog(ctx, "ringing", dialogIs("early", "recipient", false))
	if !strings.Contains(d.Remote, "201") {
		t.Errorf("the ringing lamp names %q (%q) as the caller, want 201", d.Remote, d.RemoteName)
	}

	// In a call.
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	blf.dialog(ctx, "in a call", dialogIs("confirmed", "", false))
	// The phones see the answer before the engine has bridged them.
	_, err = pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)

	// Bob holds the call, then takes it back. Asterisk's PJSIP channel
	// driver marks the held side: alice, who hears music on hold, shows
	// the held lamp (+sip.rendering=no); bob's lamp stays in a call.
	must(t, in.Hold(ctx))
	blfAlice.dialog(ctx, "alice held", dialogIs("confirmed", "", true))
	if n, _ := blf.sub.Latest(); func() bool { d, _ := n.Dialog(); return d.State != "confirmed" || d.OnHold }() {
		t.Errorf("bob's lamp while he holds: %q", n.Body)
	}
	must(t, in.Resume(ctx))
	blfAlice.dialog(ctx, "alice taken back", dialogIs("confirmed", "", false))

	// The call ends: idle again.
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	blf.dialog(ctx, "idle after the call", dialogIs("terminated", "", false))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)

	// Do not disturb: the lamp shows busy, the presence says dnd.
	must(t, presence.PushStatus(ctx, pbx.ARI(), "202", presence.Status{State: presence.StatusDND}))
	blf.dialog(ctx, "do not disturb", dialogIs("confirmed", "", false))
	pres.presence(ctx, "do not disturb presence", func(p phonefarm.Presence) bool { return p.Activity == "dnd" })

	// Away with a message: the lamp is idle, the presence says away.
	must(t, presence.PushStatus(ctx, pbx.ARI(), "202", presence.Status{State: "lunch", Message: "Back at one"}))
	blf.dialog(ctx, "away", dialogIs("terminated", "", false))
	p := pres.presence(ctx, "away presence", func(p phonefarm.Presence) bool { return p.Activity == "away" })
	if p.Subtype != "lunch" || p.Message != "Back at one" {
		t.Errorf("away presence %+v", p)
	}

	// Offline: bob's only phone unregisters, the presence closes.
	must(t, presence.PushStatus(ctx, pbx.ARI(), "202", presence.Status{State: presence.StatusAvailable}))
	pres.presence(ctx, "available again", func(p phonefarm.Presence) bool { return p.Activity == "available" && p.Basic == "open" })
	must(t, pbx.Phone("b1").Unregister(ctx))
	pres.presence(ctx, "offline", func(p phonefarm.Presence) bool { return p.Basic == "closed" })

	// A refresh renews the subscription and sends the state again.
	must(t, blf.sub.Refresh(ctx))
	blf.dialog(ctx, "after the refresh", dialogIs("terminated", "", false))
	must(t, blf.sub.Unsubscribe(ctx))
	must(t, pres.sub.Unsubscribe(ctx))
	must(t, blfAlice.sub.Unsubscribe(ctx))
	pbx.AssertIdle(ctx)
}

func TestAPhoneSubscribesOnlyToExtensionsItsPersonMaySee(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	ctx := pbx.Context()
	e1 := pbx.Phone("e1")
	_, err := e1.SubscribeDialog(ctx, "202")
	var se *phonefarm.StatusError
	if !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("a phone of d2 subscribed to 202 of d1: %v", err)
	}
	_, err = e1.SubscribePresence(ctx, "202")
	if !errors.As(err, &se) || se.Code != 404 {
		t.Fatalf("a phone of d2 subscribed to the presence of 202: %v", err)
	}
	// Its own department works.
	own, err := pbx.Phone("a1").SubscribeDialog(ctx, "202")
	must(t, err)
	must(t, own.Unsubscribe(ctx))
}

// ringingAtBob has alice call bob and waits until bob's phone rings.
func ringingAtBob(t *testing.T, pbx *calls.PBX) (out, in *phonefarm.Call) {
	t.Helper()
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in, err = pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	return out, in
}

func checkPickedUp(t *testing.T, pbx *calls.PBX, out, in, picked *phonefarm.Call) {
	t.Helper()
	ctx := pbx.Context()
	must(t, picked.WaitAnswered(ctx))
	must(t, in.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
	must(t, picked.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, picked.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "c1" || rec.AnsweredBy.Extension != "203" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
	roles := map[string]engine.LegRole{}
	results := map[string]engine.LegResult{}
	for _, l := range rec.Legs {
		roles[l.DeviceID], results[l.DeviceID] = l.Role, l.Result
	}
	if roles["c1"] != engine.RolePickup || results["b1"] != engine.LegAnsweredElsewhere {
		t.Errorf("legs %+v", rec.Legs)
	}
	pbx.AssertIdle(ctx)
}

func TestDirectedPickupFromABLFKeyConnectsTheCaller(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	out, in := ringingAtBob(t, pbx)
	picked, err := pbx.Phone("c1").Dial(pbx.Context(), presence.PickupCode+"202")
	must(t, err)
	checkPickedUp(t, pbx, out, in, picked)
}

func TestGroupPickupByCodeConnectsTheCaller(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	out, in := ringingAtBob(t, pbx)
	picked, err := pbx.Phone("c1").Dial(pbx.Context(), presence.PickupCode)
	must(t, err)
	checkPickedUp(t, pbx, out, in, picked)
}

func TestPickupFromAnotherDepartmentIsRefused(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	ctx := pbx.Context()
	out, in := ringingAtBob(t, pbx)
	try, err := pbx.Phone("e1").Dial(ctx, presence.PickupCode+"202")
	must(t, err)
	if _, err := try.WaitFailed(ctx); err != nil {
		t.Fatalf("the refused pickup: %v", err)
	}
	rec, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.Outcome != engine.OutcomePickupRefused {
		t.Errorf("the pickup ended %s", rec.Outcome)
	}
	if in.State() != phonefarm.Incoming {
		t.Errorf("bob's phone is %s after the refused pickup", in.State())
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestTheMessageLampFollowsTheMailbox(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	ctx := pbx.Context()
	b1 := pbx.Phone("b1")
	lamp := func(on bool, n, o int) func(phonefarm.Notification) bool {
		return func(x phonefarm.Notification) bool {
			w, nn, oo, ok := x.MessagesWaiting()
			return ok && w == on && nn == n && oo == o
		}
	}
	// The voicemail part sets the counts the way SetMessages does.
	must(t, pbx.ARI().SetMailbox(ctx, presence.Mailbox("202"), asterisk.MailboxState{New: 2, Old: 1}))
	_, err := b1.WaitNotification(ctx, lamp(true, 2, 1))
	must(t, err)
	must(t, pbx.ARI().SetMailbox(ctx, presence.Mailbox("202"), asterisk.MailboxState{New: 0, Old: 3}))
	_, err = b1.WaitNotification(ctx, lamp(false, 0, 3))
	must(t, err)
	// A phone without the mailbox gets nothing.
	for _, n := range pbx.Phone("a1").Notifications() {
		if n.Event == "message-summary" {
			t.Errorf("alice's phone got a message lamp: %q", n.Body)
		}
	}
	// A phone that subscribes gets the counts in its subscription.
	sub, err := b1.SubscribeMWI(ctx)
	must(t, err)
	_, err = sub.Wait(ctx, lamp(false, 0, 3))
	must(t, err)
	must(t, sub.Unsubscribe(ctx))
}

// A phone whose person may see others now, because the extension moved to
// another department, sees them alone from then on: Asterisk ends what it
// followed with a last NOTIFY that says nothing about anybody and tells it to
// subscribe again, which it can do for those it may see. The message lamp and
// everybody else's keys go on (#2871).
func TestAPhoneWhoseDepartmentChangedSeesOnlyWhomItMayNow(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Presence: true, Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "1", Devices: []calls.Device{{ID: "a1", Mailbox: true}}},
		{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "1", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "2", Devices: []calls.Device{{ID: "c1"}}},
		{ID: "dora", Number: "204", Name: "Dora Example", DepartmentID: "1", Devices: []calls.Device{{ID: "d1"}}},
	}})
	ctx := pbx.Context()
	for _, n := range []string{"201", "202", "203", "204"} {
		must(t, presence.PushStatus(ctx, pbx.ARI(), n, presence.Status{State: presence.StatusAvailable}))
	}
	a1, d1 := pbx.Phone("a1"), pbx.Phone("d1")
	idle := dialogIs("terminated", "", false)
	bob := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribeDialog(ctx, "202") })
	bobPresence := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribePresence(ctx, "202") })
	lamp := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribeMWI(ctx) })
	stays := subscribe(t, func() (*phonefarm.Subscription, error) { return d1.SubscribeDialog(ctx, "202") })
	bob.dialog(ctx, "idle", idle)
	bobPresence.next(ctx, "idle presence", func(n phonefarm.Notification) bool { return len(n.Body) > 0 })
	stays.dialog(ctx, "idle", idle)
	if _, err := a1.SubscribeDialog(ctx, "203"); err == nil {
		t.Fatal("alice follows another department's extension")
	}

	_, err := pbx.Reconfigure(ctx, func(c *astconf.Config) {
		for i := range c.Devices {
			if c.Devices[i].ID == "a1" {
				c.Devices[i].SubscribeScope = "moved"
			}
		}
		c.SubscribeScopes = append(c.SubscribeScopes, astconf.SubscribeScope{ID: "moved", Departments: []string{"2"}})
		for i := range c.Hints {
			if c.Hints[i].Extension == "201" {
				c.Hints[i].Department = "2"
			}
		}
	})
	must(t, err)
	for _, w := range []*watch{bob, bobPresence} {
		n := w.next(ctx, "the end of the subscription", func(n phonefarm.Notification) bool { return strings.HasPrefix(n.State, "terminated") })
		if len(n.Body) > 0 || !strings.Contains(n.State, "reason=deactivated") {
			t.Errorf("the last NOTIFY says %q with body %q", n.State, n.Body)
		}
	}
	// The phone subscribes again at once, as deactivated asks it to
	carol := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribeDialog(ctx, "203") })
	carol.dialog(ctx, "idle", idle)
	if _, err := a1.SubscribeDialog(ctx, "202"); err == nil {
		t.Error("alice still follows her old department")
	}
	must(t, lamp.sub.Refresh(ctx))

	seen := [2]int{len(bob.sub.Notifications()), len(bobPresence.sub.Notifications())}
	out, err := d1.Dial(ctx, "202")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	stays.dialog(ctx, "ringing", dialogIs("early", "recipient", false))
	must(t, out.Hangup(ctx))
	stays.dialog(ctx, "idle again", idle)
	must(t, stays.sub.Refresh(ctx))
	if now := [2]int{len(bob.sub.Notifications()), len(bobPresence.sub.Notifications())}; now != seen {
		t.Errorf("alice still hears of bob: %v notifications, before %v", now, seen)
	}
	for _, n := range lamp.sub.Notifications() {
		if strings.HasPrefix(n.State, "terminated") {
			t.Errorf("the message lamp ended: %s", n.State)
		}
	}
	pbx.AssertIdle(ctx)
}
