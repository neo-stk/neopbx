//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

const meetingNoticeTone = 2350

// Somebody a meeting called talks in its room, a phone here that hears what a
// recording would take. As a recording begins the room hears nothing of them
// until the notice has played to them, and nothing while they have the call on
// hold (#3545).
func TestARecordingTakesACallerOnlyAfterTheyHeardTheNotice(t *testing.T) {
	t.Parallel()
	f := fakesfu.New()
	t.Cleanup(f.Close)
	db := storetest.Migrated(t)
	svc, err := meetings.New(meetings.Options{DB: db, Secret: "a-test-secret-of-some-length", Keys: meetings.Keys{Secret: fakesfu.Secret},
		Settings: meetings.Settings{On: true, SFUURL: f.URL, DialIn: true, SIPPort: 5070, Recording: true, RecordingsDir: t.TempDir()}})
	must(t, err)
	svc.SetSFU(&meetings.SFU{URL: f.URL, Key: fakesfu.Key, Secret: fakesfu.Secret})
	dialIn := &meetings.DialIn{Service: svc, Speaker: ivr.ToneSpeaker{Dir: "/var/lib/neopbx/notice", Tones: map[string]float64{meetings.PromptRecorded: meetingNoticeTone}},
		Room: func(string) string { return "PJSIP/" + astconf.DeviceEndpoint("r1") }}
	plan, err := numbering.Get("DE")
	must(t, err)
	pbx := calls.Start(t, calls.Setup{Companions: dialIn.Companions, Routing: func(*calls.PBX) *engine.Routing { return &engine.Routing{Plan: plan} }, Extensions: []calls.Extension{
		{ID: "org", Number: "201", Name: "Organiser", Devices: []calls.Device{{ID: "o1"}}},
		{ID: "alice", Number: "202", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "room", Number: "203", Name: "Room", Devices: []calls.Device{{ID: "r1"}}},
		{ID: "bob", Number: "204", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{
		fmt.Sprintf("neopbx/notice/%d.wav", meetingNoticeTone): sandbox.ToneWAV([]float64{meetingNoticeTone}, 5*time.Second)}}))
	dialIn.Engine = pbx.Engine
	svc.SetDialer(dialIn, func(context.Context, int64) (string, error) { return "org", nil })

	now := store.TimeValue(time.Now())
	dept, err := db.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, now, now)
	must(t, err)
	id, err := db.Insert(ctx, `INSERT INTO accounts (username, email, first_name, last_name, created_at, updated_at) VALUES ('org', 'org@fernhill.example', 'Olga', 'Test', ?, ?)`, now, now)
	must(t, err)
	_, err = db.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, id, dept, now)
	must(t, err)
	grants, err := access.Load(ctx, db, id)
	must(t, err)
	who, by, title := meetings.Viewer{AccountID: id, Grants: grants}, auditlog.Actor{ID: id, Name: "org", Via: auditlog.ViaSession}, "Review"
	m, err := svc.Create(ctx, who, by, meetings.Input{Title: &title})
	must(t, err)
	_, err = svc.Join(ctx, m.Link, meetings.JoinRequest{Name: "Olga", IP: "192.0.2.10", AccountID: id, Grants: grants})
	must(t, err)
	m, err = svc.Get(ctx, who, m.RowID())
	must(t, err)

	_, err = svc.DialOut(ctx, m, by, id, "202")
	must(t, err)
	answer := func(device string) *phonefarm.Call {
		t.Helper()
		c, err := pbx.Phone(device).WaitCall(ctx)
		must(t, err)
		must(t, c.Answer(ctx))
		return c
	}
	room := answer("r1")
	alice := answer("a1")
	roomTone, aliceTone := pbx.Phone("r1").Tone(), pbx.Phone("a1").Tone()
	must(t, room.HearsOnly(ctx, aliceTone))
	must(t, alice.HearsOnly(ctx, roomTone))

	record := func() {
		t.Helper()
		_, err := svc.StartRecording(ctx, m, by, "Olga")
		must(t, err)
	}
	record()
	must(t, alice.Hears(ctx, meetingNoticeTone))
	must(t, room.HearsSilence(ctx))
	must(t, room.HearsOnly(ctx, aliceTone))
	must(t, alice.HearsOnly(ctx, roomTone))

	// The next recording begins while Alice has the call on hold; her phone
	// goes on sending
	must(t, svc.HandleEvent(ctx, &meetings.Event{Event: "egress_ended", EgressInfo: &meetings.EgressInfo{EgressID: "EG_1", Status: "EGRESS_COMPLETE"}}))
	must(t, alice.Hold(ctx))
	time.Sleep(500 * time.Millisecond)
	record()
	time.Sleep(6 * time.Second)
	must(t, alice.Resume(ctx))
	must(t, alice.Hears(ctx, meetingNoticeTone))
	must(t, room.HearsSilence(ctx))
	must(t, room.HearsOnly(ctx, aliceTone))

	// Alice hands the call on to Bob: he is told as well before the room hears
	// him, and the room opens again after that
	must(t, alice.Transfer(ctx, "204"))
	bob := answer("b1")
	must(t, bob.Hears(ctx, meetingNoticeTone))
	must(t, room.HearsSilence(ctx))
	must(t, room.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, bob.HearsOnly(ctx, roomTone))

	must(t, bob.Hangup(ctx))
	must(t, room.WaitEnded(ctx))
	pbx.AssertIdle(pbx.Context())
}
