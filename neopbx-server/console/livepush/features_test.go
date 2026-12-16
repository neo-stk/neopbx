package livepush

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

func httpxTimeForTest() httpx.Time {
	return httpx.TimeOf(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
}

// published returns the live messages a publish put on the bus.
func published(t *testing.T, publish func(bus *events.Bus)) []*live.Message {
	t.Helper()
	bus := events.NewBus()
	sub := bus.SubscribeBuffered(live.BusType, 10)
	publish(bus)
	var out []*live.Message
	for {
		select {
		case ev := <-sub.Ch:
			out = append(out, ev.Payload.(*live.Message))
		default:
			return out
		}
	}
}

// frameOf sends the messages to a socket of g and extension ext and
// returns the frame it got, "" for none.
func frameOf(t *testing.T, g *access.Grants, ext string, ms []*live.Message) string {
	t.Helper()
	s := New(Options{MaxBatch: 10})
	out := &sent{}
	s.add(&client{send: out.send, grants: g, extension: ext})
	for _, m := range ms {
		s.Handle(m)
	}
	s.Flush()
	if len(out.frames) == 0 {
		return ""
	}
	return out.frames[0]
}

func TestParkingConferenceAndHotDeskMessagesReachWhoMaySeeThem(t *testing.T) {
	viewer := access.TestGrants(map[int64][]string{7: {"parking.view", "conference.view", "device.view"}})
	nobody := access.TestGrants(map[int64][]string{9: {"call.view"}})

	slot := published(t, func(bus *events.Bus) {
		live.PublishParking(bus, live.ParkSlot{ID: "3", DepartmentID: "7", Number: "700", Calls: 1}, true)
	})
	if len(slot) != 1 || slot[0].Type != live.TypeParking {
		t.Fatalf("parking published %+v", slot)
	}
	var m struct {
		Type string        `json:"type"`
		Slot live.ParkSlot `json:"slot"`
	}
	f := frameOf(t, viewer, "", slot)
	if err := json.Unmarshal([]byte(f), &m); err != nil || m.Type != "parking.changed" || m.Slot.Number != "700" || m.Slot.Calls != 1 {
		t.Errorf("parking frame %q", f)
	}
	if f := frameOf(t, nobody, "", slot); f != "" {
		t.Errorf("a socket of another company without parking.view got %s", f)
	}
	// Who may take a call back from the slot gets it too (#932): in
	// multi-company mode a member of its department, otherwise everyone
	member := access.TestGrants(map[int64][]string{7: {"call.view"}})
	if f := frameOf(t, member, "", slot); f == "" {
		t.Error("a member of the slot's department did not get the change")
	}
	single := published(t, func(bus *events.Bus) {
		live.PublishParking(bus, live.ParkSlot{ID: "3", DepartmentID: "7", Number: "700", Calls: 1}, false)
	})
	if f := frameOf(t, nobody, "", single); f == "" {
		t.Error("with one company, someone of another department did not get the change")
	}
	other := published(t, func(bus *events.Bus) {
		live.PublishParking(bus, live.ParkSlot{ID: "4", DepartmentID: "8", Number: "800"}, true)
	})
	if f := frameOf(t, viewer, "", other); f != "" {
		t.Errorf("a slot of another department reached the socket: %s", f)
	}
	// Changes of two slots within a frame both arrive.
	two := published(t, func(bus *events.Bus) {
		live.PublishParking(bus, live.ParkSlot{ID: "3", DepartmentID: "7", Number: "700", Calls: 1}, true)
		live.PublishParking(bus, live.ParkSlot{ID: "6", DepartmentID: "7", Number: "701", Calls: 2}, true)
	})
	var batch struct {
		Type   string            `json:"type"`
		Events []json.RawMessage `json:"events"`
	}
	f = frameOf(t, viewer, "", two)
	if err := json.Unmarshal([]byte(f), &batch); err != nil || batch.Type != "batch" || len(batch.Events) != 2 {
		t.Errorf("two slots made the frame %q", f)
	}

	// Two changes of one room within a frame arrive once, as the newer.
	room := published(t, func(bus *events.Bus) {
		live.PublishConference(bus, live.ConferenceRoom{ID: "5", DepartmentID: "8", Participants: 2}, []string{"12"})
		live.PublishConference(bus, live.ConferenceRoom{ID: "5", DepartmentID: "8", Participants: 3, Talking: []string{"c1"}}, []string{"12"})
	})
	if f := frameOf(t, viewer, "", room); f != "" {
		t.Errorf("a room of another department reached conference.view in 7: %s", f)
	}
	var r struct {
		Type string              `json:"type"`
		Room live.ConferenceRoom `json:"room"`
	}
	f = frameOf(t, nobody, "12", room)
	if err := json.Unmarshal([]byte(f), &r); err != nil || r.Type != "conference.changed" || r.Room.Participants != 3 || len(r.Room.Talking) != 1 {
		t.Errorf("the moderator extension's frame %q", f)
	}
	if f := frameOf(t, nobody, "13", room); f != "" {
		t.Errorf("an extension that does not moderate got %s", f)
	}

	desk := published(t, func(bus *events.Bus) {
		live.PublishHotDesk(bus, live.HotDesk{DeviceID: "9", DepartmentID: "8", ExtensionID: "21", By: "phone"})
	})
	var d struct {
		Type string       `json:"type"`
		Desk live.HotDesk `json:"desk"`
	}
	f = frameOf(t, nobody, "21", desk)
	if err := json.Unmarshal([]byte(f), &d); err != nil || d.Type != "hotdesk.changed" || d.Desk.DeviceID != "9" || d.Desk.By != "phone" {
		t.Errorf("the logged-in person's frame %q", f)
	}
	if f := frameOf(t, viewer, "", desk); f != "" {
		t.Errorf("a desk of another department reached device.view in 7: %s", f)
	}
	inSeven := published(t, func(bus *events.Bus) {
		live.PublishHotDesk(bus, live.HotDesk{DeviceID: "10", DepartmentID: "7", By: "automatic"})
	})
	if f := frameOf(t, viewer, "", inSeven); f == "" {
		t.Error("a logout in the viewer's department did not reach device.view")
	}
}

func TestVoicemailEventsReachOnlyAuthorizedAccounts(t *testing.T) {
	dept7View := access.TestGrants(map[int64][]string{7: {"voicemail.view"}})
	dept7EditOnly := access.TestGrants(map[int64][]string{7: {"voicemail.edit"}})
	dept8View := access.TestGrants(map[int64][]string{8: {"voicemail.view"}})
	plain := access.TestGrants(map[int64][]string{7: {"presence.view"}})

	heard := true
	msgs := published(t, func(bus *events.Bus) {
		live.PublishVoicemail(bus, live.TypeVoicemailMessageUpdated, live.Voicemail{
			BoxID: "4", DepartmentID: "7", MessageID: "19",
			NewMessages: 1, TotalMessages: 3, Heard: &heard, TranscriptStatus: "done",
		}, []string{"11", "12"}, 0)
	})
	if len(msgs) != 1 || msgs[0].Type != live.TypeVoicemailMessageUpdated {
		t.Fatalf("voicemail published %+v", msgs)
	}

	// Owner/member extensions and voicemail.view / voicemail.edit in dept 7 receive it.
	for _, tc := range []struct {
		name string
		g    *access.Grants
		ext  string
		want bool
	}{
		{"box owner extension", plain, "11", true},
		{"shared box member extension", plain, "12", true},
		{"voicemail.view in same department", dept7View, "99", true},
		{"voicemail.edit only in same department", dept7EditOnly, "99", true},
		{"other plain user in same department", plain, "13", false},
		{"voicemail.view in another department", dept8View, "99", false},
		{"nil grants with matching extension", nil, "11", false},
	} {
		f := frameOf(t, tc.g, tc.ext, msgs)
		if (f != "") != tc.want {
			t.Errorf("%s: frame %q, want non-empty=%v", tc.name, f, tc.want)
		}
		if tc.want && f != "" {
			var got struct {
				Type      string         `json:"type"`
				Voicemail live.Voicemail `json:"voicemail"`
			}
			if err := json.Unmarshal([]byte(f), &got); err != nil || got.Type != live.TypeVoicemailMessageUpdated ||
				got.Voicemail.BoxID != "4" || got.Voicemail.MessageID != "19" || got.Voicemail.NewMessages != 1 ||
				got.Voicemail.Heard == nil || !*got.Voicemail.Heard || got.Voicemail.TranscriptStatus != "done" {
				t.Errorf("%s: unexpected payload %q", tc.name, f)
			}
		}
	}

	// Extension-only audience without Permission must not broadcast to everyone.
	extOnly := []*live.Message{{
		Type:     live.TypeQueue,
		Queue:    &live.Queue{ID: "5", DepartmentID: "7", Waiting: 2},
		Audience: live.Audience{Extensions: []string{"11"}},
	}}
	if f := frameOf(t, plain, "11", extOnly); f == "" {
		t.Error("matching extension missed extension-only message")
	}
	if f := frameOf(t, plain, "13", extOnly); f != "" {
		t.Errorf("non-matching extension got extension-only message: %s", f)
	}
	if f := frameOf(t, dept7View, "", extOnly); f != "" {
		t.Errorf("account without extension got extension-only message: %s", f)
	}
}

func TestQueueChangedAudienceAndFieldNarrowing(t *testing.T) {
	dept7View := access.TestGrants(map[int64][]string{7: {"queue.view"}})
	dept8View := access.TestGrants(map[int64][]string{8: {"queue.view"}})
	plain := access.TestGrants(map[int64][]string{7: {"presence.view"}})

	since := httpxTimeForTest()
	msgs := published(t, func(bus *events.Bus) {
		live.PublishQueue(bus, live.Queue{
			ID:                  "5",
			DepartmentID:        "7",
			Waiting:             3,
			LongestWaitingSince: &since,
			Agents:              &live.QueueAgents{Available: 1, Busy: 1, OnBreak: 1},
		}, since, []string{"20"}, map[string]live.QueueAgent{
			"11": {LoggedIn: true, State: "available"},
			"12": {LoggedIn: true, State: "on_break"},
			"20": {LoggedIn: false, State: "logged_out"},
		})
	})
	if len(msgs) != 1 || msgs[0].Type != live.TypeQueue {
		t.Fatalf("queue published %+v", msgs)
	}

	// Plain agent 11 gets only id, waiting, logged_in and their own state.
	f := frameOf(t, plain, "11", msgs)
	if f == "" {
		t.Fatal("agent 11 did not get queue.changed")
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(f), &raw); err != nil {
		t.Fatalf("decode agent frame: %v", err)
	}
	q := raw["queue"].(map[string]any)
	if q["id"] != "5" || q["waiting"] != float64(3) || q["logged_in"] != true || q["state"] != "available" {
		t.Fatalf("agent 11 got %v", q)
	}
	for _, forbidden := range []string{"agents", "longest_waiting_since", "department_id"} {
		if _, exists := q[forbidden]; exists {
			t.Errorf("plain agent received restricted field %q in %s", forbidden, f)
		}
	}

	// Plain agent 12 gets their own state (on_break), not agent 11's.
	f12 := frameOf(t, plain, "12", msgs)
	if f12 == "" {
		t.Fatal("agent 12 did not get queue.changed")
	}
	var raw12 map[string]any
	if err := json.Unmarshal([]byte(f12), &raw12); err != nil {
		t.Fatal(err)
	}
	q12 := raw12["queue"].(map[string]any)
	if q12["state"] != "on_break" || q12["logged_in"] != true {
		t.Fatalf("agent 12 got %v", q12)
	}
	if _, exists := q12["agents"]; exists {
		t.Errorf("agent 12 leaked agents field: %s", f12)
	}

	// Manager with queue.view in dept 7 (not an agent) gets full view without agent fields.
	fMgr := frameOf(t, dept7View, "99", msgs)
	if fMgr == "" {
		t.Fatal("queue.view in dept 7 did not get queue.changed")
	}
	var rawMgr map[string]any
	if err := json.Unmarshal([]byte(fMgr), &rawMgr); err != nil {
		t.Fatal(err)
	}
	qMgr := rawMgr["queue"].(map[string]any)
	if qMgr["department_id"] != "7" || qMgr["agents"] == nil || qMgr["longest_waiting_since"] == nil {
		t.Fatalf("manager missing full fields: %v", qMgr)
	}
	if _, hasState := qMgr["state"]; hasState {
		t.Errorf("non-agent manager got state field: %s", fMgr)
	}

	// Supervisor who is also an agent gets full view plus their own state.
	fSup := frameOf(t, plain, "20", msgs)
	if fSup == "" {
		t.Fatal("supervisor 20 did not get queue.changed")
	}
	var rawSup map[string]any
	if err := json.Unmarshal([]byte(fSup), &rawSup); err != nil {
		t.Fatal(err)
	}
	qSup := rawSup["queue"].(map[string]any)
	if qSup["agents"] == nil || qSup["state"] != "logged_out" || qSup["logged_in"] != false {
		t.Fatalf("supervisor-agent got %v", qSup)
	}

	// Non-agent plain user in same department and manager in another department get nothing.
	if got := frameOf(t, plain, "13", msgs); got != "" {
		t.Errorf("non-agent plain user got %s", got)
	}
	if got := frameOf(t, dept8View, "99", msgs); got != "" {
		t.Errorf("queue.view in dept 8 got %s", got)
	}
	if got := frameOf(t, nil, "11", msgs); got != "" {
		t.Errorf("nil grants with agent extension got %s", got)
	}
}
