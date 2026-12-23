//go:build calls

package calls_test

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// The ringing phone of an agent shows the queue's name before the caller's,
// with the caller's own number, and the call then talks both ways (#2663).
func TestARingingPhoneNamesTheQueueTheCallerRang(t *testing.T) {
	t.Parallel()
	_, hook := withQueues(t, support(func(q *queues.Queue) { q.ShowName = engine.ShowNameBefore }))
	pbx := calls.Start(t, calls.Setup{Extensions: queueUsers(), RunInEngine: hook})
	ctx := pbx.Context()

	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	if got := in.Remote(); got.DisplayName != "Support: Alice Example" || got.User != "201" {
		t.Errorf("the phone shows %q <%s>", got.DisplayName, got.User)
	}
	must(t, in.Answer(ctx))
	must(t, in.WaitAnswered(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.From.Name != "Alice Example" {
		t.Errorf("the record names the caller %q", rec.From.Name)
	}
	pbx.AssertIdle(ctx)
}

// A caller who hides their number stays hidden behind the number's name,
// also when the line passes the number on in P-Asserted-Identity, and a name
// with characters of a SIP header in it stays one name (#2663).
func TestAHiddenCallerStaysHiddenBehindTheNumbersName(t *testing.T) {
	t.Parallel()
	const odd = `Büro "Süd" \ <sip:x@192.0.2.1>;a=1, b`
	names := map[string]string{carriersim.AddressDID(2): "Sales", carriersim.AddressDID(3): odd}
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "1", Devices: []calls.Device{{ID: "b1"}}}},
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob", carriersim.AddressDID(3): "bob"})
			for number, name := range names {
				d := r.DIDs[number]
				d.DepartmentID, d.Name, d.ShowName = "1", name, engine.ShowNameBefore
				r.DIDs[number] = d
			}
			return r
		},
	})
	ctx := pbx.WaitRegistered()
	from := carriersim.PhoneNumber(3)
	for _, tc := range []struct {
		what   string
		req    carriersim.CallRequest
		shows  string
		hidden bool
	}{
		{"hidden", carriersim.CallRequest{To: carriersim.AddressDID(2), From: from, Anonymous: true}, "Sales", true},
		{"hidden, with P-Asserted-Identity", carriersim.CallRequest{To: carriersim.AddressDID(2), From: from, Anonymous: true, PAI: true}, "Sales", true},
		{"known", carriersim.CallRequest{To: carriersim.AddressDID(2), From: from, Name: "Max Weber"}, "Sales: Max Weber", false},
		{"an odd name", carriersim.CallRequest{To: carriersim.AddressDID(3), From: from, Name: "Max Weber"},
			strings.NewReplacer(`"`, "'", `\`, "/").Replace(odd) + ": Max Weber", false},
	} {
		tc.req.Trunk, tc.req.Tone, tc.req.RingTime = carriersim.Address, carriersim.EmergencyTone, 10*time.Second
		_, err := pbx.Carrier.Call(ctx, tc.req)
		must(t, err)
		in, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		got := in.Remote()
		t.Logf("%s: %+v", tc.what, got)
		if !strings.HasPrefix(got.DisplayName, tc.shows) {
			t.Errorf("%s: the phone shows %q, want %q", tc.what, got.DisplayName, tc.shows)
		}
		if all := got.DisplayName + got.User + got.URI; tc.hidden && (strings.Contains(all, from[len(from)-6:]) || !strings.Contains(strings.ToLower(all), "anonymous")) {
			t.Errorf("%s: the phone shows %+v", tc.what, got)
		}
		must(t, in.Hangup(ctx))
		time.Sleep(500 * time.Millisecond)
	}
	pbx.AssertIdle(ctx)
}
