package console

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
)

// boxOf is the voicemail box of an extension.
func (w *linkedCompanies) boxOf(ext string) string {
	w.t.Helper()
	var id int64
	if err := w.db.QueryRow(context.Background(), `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, ext).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return strconv.FormatInt(id, 10)
}

// A person who moves to another company leaves the extension they had
// with the old company, unassigned (#766): nothing that reaches them
// through it stays.
func TestAMoveLeavesTheExtensionWithItsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		box := w.boxOf(w.beaExt)
		now := store.TimeValue(time.Now())
		w.exec(`INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at) VALUES (?, 'Bea browser', 'web', 'ws', 'x', ?, ?)`,
			w.beaExt, now, now)
		at := time.Now().Add(time.Minute)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "call-to-202", Direction: engine.DirectionInbound, DepartmentID: w.a,
				StartedAt: at, EndedAt: at.Add(time.Minute), From: engine.Party{Number: "+493023125417"},
				To: engine.Party{ExtensionID: w.beaExt, Number: "202"}, Outcome: engine.OutcomeNoAnswer}})
		}); err != nil {
			t.Fatal(err)
		}
		// What bea gets of the extension: her box listed and readable, its
		// push, her calls, A's presence
		reach := func() (listed bool, read int, pushed, called, present bool) {
			listed = slices.Contains(itemIDs(w.bea.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "my boxes")), box)
			read = w.bea.do("GET", "/api/voicemail/boxes/"+box, nil).status
			accounts, err := mobilepush.VoicemailAccounts(ctx, db, id64(t, box))
			if err != nil {
				t.Fatal(err)
			}
			pushed = slices.Contains(accounts, id64(t, w.beaID))
			called = slices.Contains(ids(w.bea.do("GET", "/api/calls", nil).want(t, 200, "calls")), "call-to-202")
			numbers := numbersOf(w.bea.do("GET", "/api/presence", nil).want(t, 200, "presence").items(), "number")
			present = slices.Contains(numbers, "201") || slices.Contains(numbers, "202")
			return
		}
		if listed, read, pushed, called, present := reach(); !listed || read != 200 || !pushed || !called || !present {
			t.Fatalf("before the move bea gets her box %v %d, its push %v, her call %v, A's presence %v", listed, read, pushed, called, present)
		}
		left := w.moveToB(w.beaID)
		if got := left["unassigned_extensions"]; len(got.([]any)) != 1 || got.([]any)[0].(map[string]any)["id"] != w.beaExt ||
			got.([]any)[0].(map[string]any)["number"] != "202" {
			t.Errorf("the answer of the move names %v", got)
		}
		if listed, read, pushed, called, present := reach(); listed || read != 404 || pushed || called || present {
			t.Errorf("after the move bea gets her old box %v %d, its push %v, its call %v, A's presence %v", listed, read, pushed, called, present)
		}
		// The extension stays in A without her, so A's ring groups, queues
		// and calls to 202 ring nothing of hers: her own devices went
		x := w.owner.do("GET", "/api/extensions/"+w.beaExt, nil).want(t, 200, "extension").data()
		var devices int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE extension_id = ? AND kind = 'web'`, w.beaExt).Scan(&devices); err != nil {
			t.Fatal(err)
		}
		if x["account_id"] != nil || x["department_id"] != w.a || devices != 0 {
			t.Errorf("the extension after the move: account %v, department %v, her browser devices %d", x["account_id"], x["department_id"], devices)
		}
	})
}

// An extension moved to another company arrives without its person, who
// stays in the old one (#766).
func TestAnExtensionMovedToAnotherCompanyLeavesItsPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		doraID := w.s.addUser(w.owner, "dora", w.a, "user")
		ext := w.owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "dora", "account_id": doraID,
			"department_id": w.a}).want(t, 201, "extension").data()["id"].(string)
		dora := w.s.login("dora", "dora-password", "192.0.2.203")
		if err := w.s.srv.Deps().Voicemail.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		box := w.boxOf(ext)
		if !slices.Contains(itemIDs(dora.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "my boxes")), box) {
			t.Fatal("dora does not list her box")
		}
		x := w.owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": w.b}).want(t, 200, "move to B").data()
		if x["account_id"] != nil || x["department_id"] != w.b {
			t.Errorf("the moved extension: account %v, department %v", x["account_id"], x["department_id"])
		}
		// Dora stays in A and keeps her box with its messages; the
		// extension's new box in B is not hers
		if err := w.s.srv.Deps().Voicemail.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		mine := itemIDs(dora.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "my boxes"))
		if !slices.Contains(mine, box) {
			t.Error("dora lost her box when the extension moved")
		}
		if fresh := w.boxOf(ext); fresh == box || slices.Contains(mine, fresh) {
			t.Errorf("the moved extension's box in B: %s, dora's boxes %v", fresh, mine)
		}
	})
}

// An extension moved to another company leaves its box and the messages
// its old company's callers left behind (#766). Its person, who stays in
// the old company, keeps the box without the extension; a box that had
// lost its person first, when the person left the company, is gone for
// everyone, as a deleted account's box. Nobody of the new company reads it,
// and the extension starts with a new box there.
func TestAMovedExtensionLeavesItsBoxInTheOldCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		w.s.addUser(w.owner, "erin", w.b, "manager")
		erin := w.s.login("erin", "erin-password", "192.0.2.240")
		refresh := func() {
			t.Helper()
			if err := w.s.srv.Deps().Voicemail.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
		}
		withMessage := func(user, number string) (string, string, string) {
			t.Helper()
			id := w.s.addUser(w.owner, user, w.a, "user")
			ext := w.owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": user, "account_id": id,
				"department_id": w.a}).want(t, 201, "extension "+user).data()["id"].(string)
			refresh()
			box := w.boxOf(ext)
			w.exec(`INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file)
				VALUES (?, '+493023125417', ?, 3000, 10, 'voicemail/messages/a.wav')`, box, store.TimeValue(time.Now()))
			return id, ext, box
		}
		moved := func(name, ext, box string) {
			t.Helper()
			w.owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": w.b}).want(t, 200, name+": move to B")
			refresh()
			if w.boxOf(ext) == box {
				t.Errorf("%s: the moved extension took its old box along", name)
			}
			for _, path := range []string{"/api/voicemail/boxes/" + box, "/api/voicemail/boxes/" + box + "/messages"} {
				if a := erin.do("GET", path, nil); a.status != 404 {
					t.Errorf("%s: B's manager reads %s: %d", name, path, a.status)
				}
			}
		}

		_, ext, box := withMessage("dora", "203")
		dora := w.s.login("dora", "dora-password", "192.0.2.203")
		moved("assigned", ext, box)
		if n := len(itemIDs(dora.do("GET", "/api/voicemail/boxes/"+box+"/messages", nil).want(t, 200, "dora reads her box"))); n != 1 {
			t.Errorf("dora, who stays in A, sees %d messages in her box, want 1", n)
		}

		fredID, ext, box := withMessage("fred", "204")
		w.owner.do("DELETE", "/api/departments/"+w.a+"/members/"+fredID, nil).want(t, 200, "fred leaves A")
		refresh()
		if w.boxOf(ext) != box {
			t.Fatal("the box left the unassigned extension before it moved")
		}
		moved("unassigned, then moved", ext, box)
		var account, extension *int64
		if err := db.QueryRow(ctx, `SELECT account_id, extension_id FROM voicemail_boxes WHERE id = ?`, box).Scan(&account, &extension); err != nil {
			t.Fatal(err)
		}
		if account != nil || extension != nil {
			t.Errorf("the box the unassigned extension left: account %v, extension %v, want neither", account, extension)
		}
	})
}

// A group without a department keeps the company its creator had when it
// was stored: the creator's move takes nothing along (#766).
func TestAGroupKeepsItsCompanyWhenItsCreatorMoves(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		w.moveToB(w.anaID)
		if a := w.ana.do("GET", "/api/chat/conversations/"+w.group+"/messages", nil); a.status != 404 {
			t.Errorf("ana, who made A's group and moved to B, reads its messages: %d", a.status)
		}
		w.bea.do("GET", "/api/chat/conversations/"+w.group, nil).want(t, 200, "bea of A reads A's group")
	})
}

// A deleted creator changes nothing about a group's company (#766).
func TestAGroupKeepsItsCompanyWhenItsCreatorIsDeleted(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		w.owner.do("DELETE", "/api/users/"+w.anaID, nil).want(t, 200, "delete ana")
		w.bea.do("GET", "/api/chat/conversations/"+w.group, nil).want(t, 200, "bea reads the group of a deleted creator")
		if a := w.carl.do("GET", "/api/chat/conversations/"+w.group, nil); a.status != 404 {
			t.Errorf("carl of B reads A's group: %d", a.status)
		}
	})
}

// A group with no company stored and no creator follows the rule for
// groups of no single company: its members keep it while they share one
// (#766).
func TestAGroupWithoutAStoredCompanyFollowsTheRuleForHostMadeGroups(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		w.exec(`UPDATE chat_conversations SET created_by = NULL, company_id = NULL WHERE id = ?`, w.group)
		w.exec(`DELETE FROM chat_members WHERE conversation_id = ? AND account_id = ?`, w.group, w.carlID)
		w.bea.do("GET", "/api/chat/conversations/"+w.group, nil).want(t, 200, "bea reads a group of A alone")
		w.exec(`INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)`,
			w.group, w.carlID, store.TimeValue(time.Now()))
		for name, c := range map[string]*client{"bea": w.bea, "carl": w.carl} {
			if a := c.do("GET", "/api/chat/conversations/"+w.group, nil); a.status != 404 {
				t.Errorf("%s reads the group across companies: %d", name, a.status)
			}
		}
	})
}

// Switching the mode on stores the company of the groups that have none,
// and a group made in the mode gets its creator's at once (#766).
func TestSwitchingCompaniesOnStoresTheGroupsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		company := func(group string) string {
			t.Helper()
			var id *int64
			if err := db.QueryRow(context.Background(), `SELECT company_id FROM chat_conversations WHERE id = ?`, group).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if id == nil {
				return "none stored"
			}
			return strconv.FormatInt(*id, 10)
		}
		if got := company(w.group); got != w.a {
			t.Errorf("the group ana made before the switch has company %s, want %s", got, w.a)
		}
		made := w.carl.do("POST", "/api/chat/conversations", map[string]any{"kind": "group", "title": "B team",
			"account_ids": []string{}}).want(t, 201, "carl's group").data()["id"].(string)
		if got := company(made); got != w.b {
			t.Errorf("the group carl made in the mode has company %s, want %s", got, w.b)
		}
	})
}

// recordedLamps keeps the message lamps the voicemail service sets.
type recordedLamps struct {
	mu   sync.Mutex
	lamp map[int64][2]int
}

func (l *recordedLamps) SetMessages(_ context.Context, ext int64, n, o int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lamp[ext] = [2]int{n, o}
	return nil
}

func (l *recordedLamps) of(ext int64) ([2]int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, ok := l.lamp[ext]
	return n, ok
}

// A move reaches what holds the old company at once (#766): the open
// events socket gets no further event of the company left and the presence
// view drops it on the next read, for a person without an extension too,
// and the lamps show nothing of it on the moved person's new extension.
func TestAMoveReachesOpenSocketsPresenceAndLampsAtOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := serveLive(t, newServer(t, db, nil))
		w := newLinkedCompanies(t, ls.server, db)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		lamps := &recordedLamps{lamp: map[int64][2]int{}}
		vm := ls.srv.Deps().Voicemail
		vm.Attach(nil, lamps, nil)
		go func() { _ = vm.Run(ctx) }()
		w.exec(`INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file) VALUES (?, '+493023125417', ?, 3000, 10, 'voicemail/messages/a.wav')`,
			w.boxOf(w.beaExt), store.TimeValue(time.Now()))
		vm.Changed()
		// Erik of A has no extension: nothing but the move itself tells
		// what holds his grants
		erikID := w.s.addUser(w.owner, "erik", w.a, "user")
		erik := w.s.login("erik", "erik-password", "192.0.2.204")
		conn, status := ls.dial(erik)
		if conn == nil {
			t.Fatalf("socket: %d", status)
		}
		defer conn.close()
		a := id64(t, w.a)
		publish := func(id string) {
			ls.srv.Deps().Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
				Type: live.TypeCallStarted, Call: &live.Call{ID: id, Ringing: []string{}},
				Audience: live.Audience{MemberDepartments: []int64{a}}}})
		}
		deadline := time.Now().Add(20 * time.Second)
		for got := false; !got; {
			if time.Now().After(deadline) {
				t.Fatal("erik's socket gets no event of A")
			}
			publish("before")
			frame, _, _ := next(t, conn, 300*time.Millisecond)
			got = strings.Contains(frame, `"id":"before"`)
		}
		if numbers := numbersOf(erik.do("GET", "/api/presence", nil).want(t, 200, "presence").items(), "number"); !slices.Contains(numbers, "201") {
			t.Fatalf("before the move erik sees %v", numbers)
		}
		w.moveToB(erikID)
		if numbers := numbersOf(erik.do("GET", "/api/presence", nil).want(t, 200, "presence").items(), "number"); slices.Contains(numbers, "201") {
			t.Errorf("right after the move erik sees A's presence: %v", numbers)
		}
		// Well within the socket's own check of every 10 seconds
		time.Sleep(300 * time.Millisecond)
		publish("after")
		for end := time.Now().Add(time.Second); time.Now().Before(end); {
			if frame, closed, _ := next(t, conn, 200*time.Millisecond); closed {
				break
			} else if strings.Contains(frame, `"id":"after"`) {
				t.Errorf("after the move erik's socket gets A's event: %s", frame)
				break
			}
		}
		// The lamps: bea moves and gets an extension in B. The message left
		// for 202 stays on 202's lamp; her new extension shows none of it
		w.moveToB(w.beaID)
		ext := w.owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "bea", "account_id": w.beaID,
			"department_id": w.b}).want(t, 201, "bea's extension in B").data()["id"].(string)
		for end := time.Now().Add(5 * time.Second); ; {
			old, _ := lamps.of(id64(t, w.beaExt))
			now, set := lamps.of(id64(t, ext))
			if set && old[0] == 1 && now == [2]int{} {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("lamps: 202 %v, bea's new extension %v (set %v)", old, now, set)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// The follow-up list's handled event reaches the queue's agents and
// supervisors of its company only (#766).
func TestAHandledMissedCallReachesNoOtherCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		at := time.Now().UTC().Add(-time.Hour)
		w.exec(`INSERT INTO calls (id, department_id, direction, from_number, from_name, anonymous, outcome, started_at, ended_at, ring_ms)
			VALUES ('c1', ?, 'inbound', '+493023125101', 'Nora Wagner', 0, 'cancelled', ?, ?, 42000)`, w.a, store.TimeValue(at), store.TimeValue(at.Add(time.Minute)))
		w.exec(`INSERT INTO call_segments (call_id, position, kind, started_at, ended_at, result, target_kind, target_id)
			VALUES ('c1', 0, 'wait', ?, ?, 'abandoned', 'queue', ?)`, store.TimeValue(at), store.TimeValue(at.Add(time.Minute)), w.queue)
		sub := w.s.srv.Deps().Bus.SubscribeBuffered(live.BusType, 64)
		defer w.s.srv.Deps().Bus.Unsubscribe(sub)
		w.bea.do("POST", "/api/me/queue-missed/c1/handled", nil).want(t, 200, "handled")
		for {
			select {
			case ev := <-sub.Ch:
				m, ok := ev.Payload.(*live.Message)
				if !ok || m.Type != live.TypeQueueMissedHandled {
					continue
				}
				if to := m.Audience.Extensions; slices.Contains(to, w.carlExt) || !slices.Contains(to, w.beaExt) {
					t.Errorf("the handled call goes to %v", to)
				}
				return
			case <-time.After(5 * time.Second):
				t.Fatal("no queue.missed_handled on the bus")
			}
		}
	})
}

// An extension moved to another company leaves the old company's ring and
// paging groups, queues, shared boxes and conference rooms, and the blf
// and intercom keys between it and the old company go empty (#512), as
// its box stays behind (#766). The old company's log names what it left.
// Moved between two departments with the mode off, it keeps them.
func TestAMovedExtensionLeavesTheOldCompanysGroups(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		record := func(path, number, name, dept string) string {
			return w.owner.do("POST", path, map[string]any{"number": number, "name": name, "department_id": dept}).
				want(t, 201, name).data()["id"].(string)
		}
		ringA, ringB := record("/api/ring-groups", "610", "Front desk", w.a), record("/api/ring-groups", "611", "B desk", w.b)
		paging := record("/api/paging-groups", "650", "Shop floor", w.a)
		room := record("/api/conference-rooms", "800", "Weekly call", w.a)
		for _, row := range [][3]string{{"ring_group_members", "ring_group_id", ringA}, {"paging_group_members", "paging_group_id", paging},
			{"paging_group_senders", "paging_group_id", paging}, {"conference_moderators", "room_id", room}} {
			pos := ""
			if row[0] == "ring_group_members" || row[0] == "paging_group_members" {
				pos = ", position"
			}
			for i, ext := range []string{w.anaExt, w.beaExt} {
				args := []any{row[2], ext}
				vals := "?, ?"
				if pos != "" {
					args, vals = append(args, i+1), "?, ?, ?"
				}
				w.exec(`INSERT INTO `+row[0]+` (`+row[1]+`, extension_id`+pos+`) VALUES (`+vals+`)`, args...)
			}
		}
		w.exec(`INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, 1)`, ringB, w.carlExt)
		now := store.TimeValue(time.Now())
		device := func(ext, name string) int64 {
			id, err := db.Insert(ctx, `INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at)
				VALUES (?, ?, 'sip', 'udp', 'x', ?, ?)`, ext, name, now, now)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		anaDev, beaDev := device(w.anaExt, "Ana desk"), device(w.beaExt, "Bea desk")
		// Ana's desk phone holds its keys until it fetches again: it is told
		w.exec(`INSERT INTO phones (mac, model, device_id, created_at, updated_at) VALUES ('0015651234aa', 'yealink-t54w', ?, ?, ?)`,
			anaDev, now, now)
		key := func(dev int64, pos int, kind, target, label string) {
			w.exec(`INSERT INTO device_keys (device_id, position, kind, label, extension_id, value, line) VALUES (?, ?, ?, ?, ?, '', 1)`,
				dev, pos, kind, label, target)
		}
		key(anaDev, 1, "blf", w.beaExt, "Bea")
		key(anaDev, 2, "blf", w.anaExt, "Me")
		key(beaDev, 1, "intercom", w.anaExt, "Ana")
		key(beaDev, 2, "blf", w.beaExt, "Me")
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.QueryRow(ctx, query, args...).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		memberships := func(ext string) int {
			n := 0
			for _, table := range []string{"ring_group_members", "paging_group_members", "paging_group_senders", "queue_agents",
				"queue_supervisors", "voicemail_box_members", "conference_moderators"} {
				n += count(`SELECT COUNT(*) FROM `+table+` WHERE extension_id = ?`, ext)
			}
			return n
		}
		if got := memberships(w.beaExt); got != 7 {
			t.Fatalf("before the move 202 has %d memberships, want 7", got)
		}

		w.owner.do("PATCH", "/api/extensions/"+w.beaExt, map[string]any{"department_id": w.b}).want(t, 200, "move 202 to B")
		if got := memberships(w.beaExt); got != 0 {
			t.Errorf("after the move to B 202 is still in %d records of A", got)
		}
		if got := memberships(w.anaExt); got != 5 {
			t.Errorf("ana's memberships in A: %d, want 5", got)
		}
		if got := count(`SELECT COUNT(*) FROM ring_group_members WHERE ring_group_id = ?`, ringB); got != 1 {
			t.Errorf("B's ring group has %d members, want carl alone", got)
		}
		keys := func(dev int64) []string {
			t.Helper()
			var out []string
			rows, err := db.Query(ctx, `SELECT position, kind, label, COALESCE(extension_id, 0) FROM device_keys WHERE device_id = ? ORDER BY position`, dev)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var pos, target int64
				var kind, label string
				if err := rows.Scan(&pos, &kind, &label, &target); err != nil {
					t.Fatal(err)
				}
				out = append(out, strconv.FormatInt(pos, 10)+" "+kind+" "+label+" "+strconv.FormatInt(target, 10))
			}
			return out
		}
		if got, want := keys(anaDev), []string{"1 none  0", "2 blf Me " + w.anaExt}; !slices.Equal(got, want) {
			t.Errorf("ana's keys after the move: %q, want %q", got, want)
		}
		if got, want := keys(beaDev), []string{"1 none  0", "2 blf Me " + w.beaExt}; !slices.Equal(got, want) {
			t.Errorf("202's keys after the move: %q, want %q", got, want)
		}
		if got := count(`SELECT COUNT(*) FROM audit_log WHERE action = 'phone.resynced' AND details LIKE '%extension_moved%'`); got != 1 {
			t.Errorf("phones told to fetch again after the move: %d, want ana's", got)
		}
		entries := w.owner.do("GET", "/api/audit-log?action=extension.left_company", nil).want(t, 200, "audit").items()
		if len(entries) != 1 {
			t.Fatalf("the log has %d entries of what 202 left, want 1", len(entries))
		}
		e := entries[0].(map[string]any)
		details, _ := e["details"].(map[string]any)
		var names []string
		for _, m := range details["memberships"].([]any) {
			names = append(names, m.(map[string]any)["kind"].(string)+" "+m.(map[string]any)["name"].(string))
		}
		slices.Sort(names)
		want := []string{"conference_moderator Weekly call", "paging_group_member Shop floor", "paging_group_sender Shop floor",
			"queue_agent Support", "queue_supervisor Support", "ring_group_member Front desk", "voicemail_box_member Team messages"}
		if e["department_id"] != w.a || !slices.Equal(names, want) || details["emptied_buttons"] != float64(2) {
			t.Errorf("the log entry: department %v, memberships %q, keys %v", e["department_id"], names, details["emptied_buttons"])
		}

		// With the mode off departments are no companies: ana's extension
		// moves to B with its groups and keys
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "0"); err != nil {
			t.Fatal(err)
		}
		w.owner.do("PATCH", "/api/extensions/"+w.anaExt, map[string]any{"department_id": w.b, "account_id": ""}).want(t, 200, "move 201 to B")
		if got := memberships(w.anaExt); got != 5 {
			t.Errorf("with the mode off 201 keeps %d of its 5 memberships", got)
		}
		if got := keys(anaDev); len(got) != 2 || got[1] != "2 blf Me "+w.anaExt {
			t.Errorf("with the mode off 201's keys: %q", got)
		}
	})
}

// An extension moved to another company leaves the old company's
// recording rules for it, its forwards into the old company, the old
// company's favourites of it and its hot desk logins on the old company's
// phones (#2543); a new web caller of a person of the new company takes
// as keys only the favourites that person sees. The old company's log
// names what it left.
func TestAMovedExtensionLeavesTheOldCompanysRulesForwardsFavouritesAndDesks(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		// 202 is a role without a person, whose outside forwards are the
		// extension's and go along
		w.owner.do("PATCH", "/api/extensions/"+w.beaExt, map[string]any{"account_id": ""}).want(t, 200, "unassign 202")
		now := store.TimeValue(time.Now())
		w.exec(`INSERT INTO recording_rules (department_id, name, position, enabled, applies_to, extension_id, queue_id, direction, mode,
			announcement, objection_key, allow_control, protect, retention_days, created_at, updated_at)
			VALUES (?, 'Record 202', 1, 1, 'extension', ?, '', 'all', 'always', 'none', '', 0, 0, 30, ?, ?)`, w.a, w.beaExt, now, now)
		// A server-wide rule, which A's managers do not see (#2536)
		w.exec(`INSERT INTO recording_rules (department_id, name, position, enabled, applies_to, extension_id, queue_id, direction, mode,
			announcement, objection_key, allow_control, protect, retention_days, created_at, updated_at)
			VALUES (NULL, 'Server rule for 202', 2, 1, 'extension', ?, '', 'all', 'always', 'none', '', 0, 0, 0, ?, ?)`, w.beaExt, now, now)
		w.s.addUser(w.owner, "mona", w.a, "manager")
		mona := w.s.login("mona", "mona-password", "192.0.2.77")
		w.exec(`INSERT INTO status_forwards (extension_id, status, condition, caller, target_kind, target_id) VALUES (?, 'away', 'all', 'all', 'extension', ?)`,
			w.beaExt, w.anaExt)
		w.exec(`INSERT INTO status_forwards (extension_id, status, condition, caller, target_kind, target_id) VALUES (?, 'dnd', 'all', 'all', 'external_number', '+493023125100')`,
			w.beaExt)
		w.exec(`INSERT INTO forward_exceptions (extension_id, position, name, target_kind, target_id, created_at, updated_at)
			VALUES (?, 1, 'Lunch', 'queue', ?, ?, ?)`, w.beaExt, w.queue, now, now)
		w.exec(`INSERT INTO account_favourites (account_id, position, extension_id, label) VALUES (?, 1, ?, 'Bea')`, w.anaID, w.beaExt)
		w.exec(`INSERT INTO account_favourites (account_id, position, extension_id, label) VALUES (?, 1, ?, 'Ana')`, w.carlID, w.anaExt)
		w.exec(`INSERT INTO account_favourites (account_id, position, extension_id, label) VALUES (?, 2, ?, 'Bea')`, w.carlID, w.beaExt)
		shared, err := db.Insert(ctx, `INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at)
			VALUES (?, 'Hall phone', 'desk_phone', 'udp', 'x', ?, ?)`, w.anaExt, now, now)
		if err != nil {
			t.Fatal(err)
		}
		w.exec(`INSERT INTO hotdesk_devices (device_id, extension_id, logged_in_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			shared, w.beaExt, now, now, now)
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.QueryRow(ctx, query, args...).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}

		bus := w.s.srv.Deps().Bus.SubscribeBuffered(live.BusType, 256)
		defer w.s.srv.Deps().Bus.Unsubscribe(bus)
		w.owner.do("PATCH", "/api/extensions/"+w.beaExt, map[string]any{"department_id": w.b}).want(t, 200, "move 202 to B")
		// The hot desking page of A hears of the ended login (#2536)
		told := false
		for wait := time.After(5 * time.Second); !told; {
			select {
			case ev := <-bus.Ch:
				if m, ok := ev.Payload.(*live.Message); ok && m.Type == live.TypeHotDesk && m.HotDesk.DeviceID == strconv.FormatInt(shared, 10) {
					told = m.HotDesk.DepartmentID == w.a && m.HotDesk.ExtensionID == "" && m.HotDesk.By == "company_move"
					if !told {
						t.Fatalf("the hall phone's message reads %+v", *m.HotDesk)
					}
				}
			case <-wait:
				t.Fatal("no live message says the move ended 202's login at A's hall phone")
			}
		}
		if got := count(`SELECT COUNT(*) FROM recording_rules WHERE extension_id = ?`, w.beaExt); got != 0 {
			t.Errorf("A's recording rules for 202 after the move: %d", got)
		}
		var kinds []string
		rows, err := db.Query(ctx, `SELECT target_kind FROM status_forwards WHERE extension_id = ? UNION ALL
			SELECT target_kind FROM forward_exceptions WHERE extension_id = ?`, w.beaExt, w.beaExt)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				t.Fatal(err)
			}
			kinds = append(kinds, k)
		}
		rows.Close()
		if !slices.Equal(kinds, []string{"external_number"}) {
			t.Errorf("202's forwards after the move: %q, want only the outside number", kinds)
		}
		if got := count(`SELECT COUNT(*) FROM account_favourites WHERE extension_id = ?`, w.beaExt); got != 1 {
			t.Errorf("favourites of 202 after the move: %d, want carl's alone", got)
		}
		if got := count(`SELECT COUNT(*) FROM hotdesk_devices WHERE device_id = ? AND extension_id IS NOT NULL`, shared); got != 0 {
			t.Errorf("202 is still logged in at A's hall phone")
		}
		// The old company's entry names what 202 left with what it takes to
		// set it up again; a manager of A reads it without the server-wide
		// rule, which has an entry of its own outside any department (#2536)
		left := func(c *client) (names []string, details map[string]map[string]any) {
			t.Helper()
			details = map[string]map[string]any{}
			for _, e := range c.do("GET", "/api/audit-log?action=extension.left_company", nil).want(t, 200, "audit").items() {
				for _, m := range e.(map[string]any)["details"].(map[string]any)["memberships"].([]any) {
					m := m.(map[string]any)
					if k := m["kind"].(string); !strings.HasPrefix(k, "queue_") && !strings.HasPrefix(k, "voicemail_") {
						names = append(names, k+" "+m["name"].(string))
						d, _ := m["details"].(map[string]any)
						details[k+" "+m["name"].(string)] = d
					}
				}
			}
			slices.Sort(names)
			return names, details
		}
		names, details := left(w.owner)
		want := []string{"favourite ana", "forward_exception Lunch", "hotdesk_login Hall phone", "recording_rule Record 202",
			"recording_rule Server rule for 202", "status_forward away all all"}
		if !slices.Equal(names, want) {
			t.Errorf("the log names %q, want %q", names, want)
		}
		if d := details["status_forward away all all"]; d["target_kind"] != "extension" || d["target_id"] != w.anaExt || d["status"] != "away" {
			t.Errorf("the removed forward reads %v", d)
		}
		if d := details["forward_exception Lunch"]; d["target_kind"] != "queue" || d["target_id"] != w.queue {
			t.Errorf("the removed exception reads %v", d)
		}
		if d := details["recording_rule Record 202"]; d["mode"] != "always" || d["retention_days"] != float64(30) || d["direction"] != "all" {
			t.Errorf("the removed recording rule reads %v", d)
		}
		if d := details["hotdesk_login Hall phone"]; d["number"] != "202" || d["extension_id"] != w.beaExt {
			t.Errorf("the ended hot desk login reads %v", d)
		}
		names, _ = left(mona)
		if slices.Contains(names, "recording_rule Server rule for 202") || !slices.Contains(names, "recording_rule Record 202") {
			t.Errorf("a manager of A reads %q", names)
		}

		// Carl's new web caller takes bea as a key, not A's ana
		cred, err := w.s.srv.Deps().Calling.IssueWebCredential(ctx, id64(t, w.carlID), calling.Client{}, 0, nil)
		if err != nil || !cred.Created {
			t.Fatalf("carl's web caller: %+v, %v", cred, err)
		}
		var targets []string
		rows, err = db.Query(ctx, `SELECT extension_id FROM device_keys WHERE device_id = ? ORDER BY position`, cred.DeviceID)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			targets = append(targets, id)
		}
		rows.Close()
		if !slices.Equal(targets, []string{w.beaExt}) {
			t.Errorf("carl's new web caller's keys name %q, want 202 alone", targets)
		}
	})
}
