//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// These tests prove abilities of the farm's phones against Asterisk. Where
// the product's configuration does not use what a phone can do, a file in
// Asterisk's custom folder turns it on for the test only.

// Asterisk grants two phones a registration of four seconds and a
// subscription of the four they ask for. The one that renews both can still
// be called and hears of the other extension's call after they would have
// run out; the one that does not is gone (#8).
func TestRegistrationsAndSubscriptionsAreRenewed(t *testing.T) {
	t.Parallel()
	const lifetime = 4 * time.Second
	brief := func(refresh bool) func(*phonefarm.Config) {
		return func(c *phonefarm.Config) { c.SubscribeExpires, c.NoRefresh = lifetime, !refresh }
	}
	var short strings.Builder
	for _, id := range []string{"b1", "c1"} {
		short.WriteString("[" + astconf.DeviceEndpoint(id) + "](+type=aor)\nminimum_expiration = 1\nmaximum_expiration = 4\n")
	}
	pbx := calls.Start(t, calls.Setup{
		Presence:    true,
		RingTimeout: 3 * time.Second,
		CustomFiles: map[string]string{"pjsip_short.conf": short.String()},
		Extensions: []calls.Extension{
			{ID: "alice", DepartmentID: "sales", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", DepartmentID: "sales", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Configure: brief(true)}}},
			{ID: "carol", DepartmentID: "sales", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1", Configure: brief(false)}}},
		},
	})
	ctx := pbx.Context()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	renewed, err := b1.SubscribeDialog(ctx, "201")
	must(t, err)
	lapsed, err := c1.SubscribeDialog(ctx, "201")
	must(t, err)
	_, err = lapsed.Wait(ctx, func(n phonefarm.Notification) bool { return strings.HasPrefix(n.State, "terminated") })
	must(t, err)
	time.Sleep(lifetime)

	ctx = pbx.Context()
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	_, err = renewed.Wait(ctx, func(n phonefarm.Notification) bool { return n.DialogState() == "confirmed" })
	must(t, err)
	must(t, out.Hangup(ctx))
	for _, n := range renewed.Notifications() {
		if strings.HasPrefix(n.State, "terminated") {
			t.Errorf("the renewed subscription ended: %s", n.State)
		}
	}

	out, err = a1.Dial(ctx, "203")
	must(t, err)
	brieflyCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if _, err := c1.WaitCall(brieflyCtx); err == nil {
		t.Error("a phone whose registration ran out was called")
	}
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
