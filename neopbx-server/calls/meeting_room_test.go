//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A meeting's room is dialled by its address on the meetings' endpoint. A stand-in for
// LiveKit SIP takes the call, and then the phone the meeting calls rings and has it.
func TestAMeetingsRoomIsDialledByItsAddress(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: failsafeUsers()})
	rctx := pbx.Context()
	room := newWordlessProvider(t, pbx.Sandbox.IP, 0)
	room.comesBack(0)
	_, err := pbx.Reconfigure(rctx, func(cfg *astconf.Config) {
		cfg.Meetings = &astconf.MeetingsSFU{Host: pbx.Sandbox.IP, Port: room.port()}
	})
	must(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	users := failsafeUsers()
	id, err := pbx.Engine().CallFromEndpoint(ctx, engine.EndpointCall{ExtensionID: users[0].ID, Number: users[1].Number, Name: "Meeting",
		Endpoint: fmt.Sprintf("PJSIP/%s/sip:neopbx-meeting-1-1@%s:%d", astconf.MeetingsEndpoint, pbx.Sandbox.IP, room.port())})
	must(t, err)
	in, err := pbx.Phone(users[1].Devices[0].ID).WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	time.Sleep(time.Second)
	must(t, in.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, id)
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("the record says %s", rec.Outcome)
	}
	if seen := room.requests(); !slices.ContainsFunc(seen, func(s string) bool { return strings.HasSuffix(s, " INVITE") }) || !slices.ContainsFunc(seen, func(s string) bool { return strings.HasSuffix(s, " BYE") }) {
		t.Errorf("the room saw %q", seen)
	}
	pbx.AssertIdle(pbx.Context())
}
