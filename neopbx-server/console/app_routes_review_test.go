package console

import (
	"context"
	"encoding/json"
	"slices"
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
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// Review test 1 (#692): voicemail live events reach only personal/shared box
// holders and voicemail.view/edit in that department; stop reaching a shared
// box member removed while their socket stays open and a manager demoted while
// their socket stays open; never reach another company in multi-company mode
// or a pre-2FA restricted socket; and never leak caller numbers or transcript
// text in the live payload.
func TestReview1VoicemailLiveEventsPermissionsAndRevocation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		compA := ls.department(owner, "Company A")
		compB := ls.department(owner, "Company B")

		aliceID := ls.addUser(owner, "alice", compA, "user")
		carolID := ls.addUser(owner, "carol", compA, "user")
		bobID := ls.addUser(owner, "bob", compB, "user")
		mgrAID := ls.addUser(owner, "mgra", compA, "manager")
		ls.addUser(owner, "mgrb", compB, "manager")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{
			"number": "201", "name": "Alice", "department_id": compA, "account_id": aliceID,
		}).want(t, 201, "alice ext").data()["id"].(string)
		carolExt := owner.do("POST", "/api/extensions", map[string]any{
			"number": "202", "name": "Carol", "department_id": compA, "account_id": carolID,
		}).want(t, 201, "carol ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "301", "name": "Bob", "department_id": compB, "account_id": bobID,
		}).want(t, 201, "bob ext")

		sharedBox := owner.do("POST", "/api/voicemail/boxes", map[string]any{
			"number": "650", "name": "Support Shared", "department_id": compA,
			"members": []string{carolExt},
		}).want(t, 201, "shared box").data()["id"].(string)

		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}

		alice := ls.login("alice", "alice-password", "192.0.2.101")
		carol := ls.login("carol", "carol-password", "192.0.2.102")
		bob := ls.login("bob", "bob-password", "192.0.2.103")
		mgrA := ls.login("mgra", "mgra-password", "192.0.2.104")
		mgrB := ls.login("mgrb", "mgrb-password", "192.0.2.105")

		aliceBox := alice.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "alice box").items()[0].(map[string]any)["id"].(string)

		// Impersonating admin signed in as Carol.
		imp := ls.login("olivia", ownerPassword, "192.0.2.106")
		imp.stepUp(ownerPassword)
		imp.do("POST", "/api/impersonation/start", map[string]any{"user_id": carolID, "reason": "Review voicemail"}).want(t, 200, "impersonate carol")

		// Enable 2FA requirement and open a new restricted pre-2FA session for Alice.
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		aliceRestricted := ls.client("192.0.2.107")
		if a := aliceRestricted.do("POST", "/api/auth/login", map[string]any{"username": "alice", "password": "alice-password"}).want(t, 200, "restricted login"); a.data()["must_enrol"] != true {
			t.Fatalf("expected must_enrol on second alice session: %s", a.raw)
		}

		aliceSock, _ := ls.dial(alice)
		carolSock, _ := ls.dial(carol)
		bobSock, _ := ls.dial(bob)
		mgrASock, _ := ls.dial(mgrA)
		mgrBSock, _ := ls.dial(mgrB)
		impSock, _ := ls.dial(imp)
		restrSock, _ := ls.dial(aliceRestricted)

		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 7 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		isVM := func(typ, boxID, msgID string) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				if ev["type"] != typ {
					return false
				}
				v, _ := ev["voicemail"].(map[string]any)
				return v != nil && v["box_id"] == boxID && (msgID == "" || v["message_id"] == msgID)
			}
		}

		// 1. Personal mailbox message + sensitive transcript: check exact audience and no caller/transcript leak.
		secretCaller := "+493023125911"
		secretTranscript := "Patient code 9481 confidential"
		m1 := leaveMessage(t, ls.server, aliceBox, secretCaller)
		ls.srv.Deps().Voicemail.PublishMessageCreated(context.Background(), vmID(t, aliceBox), vmID(t, m1))

		for _, tc := range []struct {
			name string
			s    *sock
		}{{"alice", aliceSock}, {"mgrA", mgrASock}} {
			ev := waitLiveEvent(t, tc.s, 3*time.Second, isVM(live.TypeVoicemailMessageCreated, aliceBox, m1))
			if ev == nil {
				t.Fatalf("%s did not receive personal voicemail.message_created", tc.name)
			}
			// The time can hold the number's last digits by chance
			// (20:02:05.911Z): only the event's content counts.
			delete(ev, "at")
			raw, _ := json.Marshal(ev)
			if strings.Contains(string(raw), secretCaller) || strings.Contains(string(raw), "911") {
				t.Fatalf("%s event leaked caller number: %s", tc.name, raw)
			}
		}
		for _, tc := range []struct {
			name string
			s    *sock
		}{
			{"colleague carol", carolSock},
			{"impersonating carol", impSock},
			{"other company bob", bobSock},
			{"other company mgrB", mgrBSock},
			{"alice pre-2FA restricted", restrSock},
		} {
			assertNoLiveEvent(t, tc.s, 350*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, aliceBox, m1), tc.name)
		}

		if err := ls.srv.Deps().Voicemail.FinishTranscript(context.Background(), vmID(t, m1), secretTranscript, voicemail.TranscriptDone); err != nil {
			t.Fatalf("FinishTranscript: %v", err)
		}
		ev := waitLiveEvent(t, aliceSock, 3*time.Second, isVM(live.TypeVoicemailMessageUpdated, aliceBox, m1))
		if ev == nil {
			t.Fatal("alice did not receive transcript status update")
		}
		if raw, _ := json.Marshal(ev); strings.Contains(string(raw), "9481") || strings.Contains(string(raw), "Patient") {
			t.Fatalf("voicemail.message_updated leaked transcript text: %s", raw)
		}
		assertNoLiveEvent(t, restrSock, 300*time.Millisecond, isVM(live.TypeVoicemailMessageUpdated, aliceBox, m1), "restricted socket on transcript")

		// Turn off require_second_factor so owner can patch boxes without enrolling TOTP.
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": false}).want(t, 200, "disable 2fa req")

		// 2. Shared mailbox: Carol and mgrA receive it; Alice, Company B and an admin signed in as Carol do not.
		m2 := leaveMessage(t, ls.server, sharedBox, "+493023125922")
		ls.srv.Deps().Voicemail.PublishMessageCreated(context.Background(), vmID(t, sharedBox), vmID(t, m2))
		for _, tc := range []struct {
			name string
			s    *sock
		}{{"carol member", carolSock}, {"mgrA", mgrASock}} {
			if got := waitLiveEvent(t, tc.s, 3*time.Second, isVM(live.TypeVoicemailMessageCreated, sharedBox, m2)); got == nil {
				t.Fatalf("%s did not receive shared voicemail.message_created", tc.name)
			}
		}
		assertNoLiveEvent(t, aliceSock, 300*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox, m2), "non-member alice")
		assertNoLiveEvent(t, impSock, 300*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox, m2), "admin signed in as carol")
		assertNoLiveEvent(t, bobSock, 300*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox, m2), "company B bob")

		// 3. Remove Carol from the shared mailbox while her socket and the impersonating socket stay open.
		owner.do("PATCH", "/api/voicemail/boxes/"+sharedBox, map[string]any{"members": []string{}}).want(t, 200, "remove carol from shared box")
		m3 := leaveMessage(t, ls.server, sharedBox, "+493023125933")
		ls.srv.Deps().Voicemail.PublishMessageCreated(context.Background(), vmID(t, sharedBox), vmID(t, m3))
		if got := waitLiveEvent(t, mgrASock, 3*time.Second, isVM(live.TypeVoicemailMessageCreated, sharedBox, m3)); got == nil {
			t.Fatal("mgrA missed m3 after carol removal")
		}
		assertNoLiveEvent(t, carolSock, 350*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox, m3), "removed member carol with open socket")
		assertNoLiveEvent(t, impSock, 350*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox, m3), "impersonator of removed carol with open socket")

		// 4. Demote mgrA from manager to plain user while mgrA's socket stays open -> wait past livePushCheckEvery (50ms).
		owner.do("PUT", "/api/departments/"+compA+"/members/"+mgrAID, map[string]any{"role": "user"}).want(t, 200, "demote mgrA")
		time.Sleep(180 * time.Millisecond)

		m4 := leaveMessage(t, ls.server, sharedBox, "+493023125944")
		ls.srv.Deps().Voicemail.PublishMessageCreated(context.Background(), vmID(t, sharedBox), vmID(t, m4))
		assertNoLiveEvent(t, mgrASock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox, m4), "demoted mgrA with open socket")
		_ = aliceExt
	})
}

// Review test 2 (#687): plain queue agents receive strictly the four fields
// (id, waiting, logged_in, state) even when state is empty; agents removed
// from the queue while their socket stays open stop receiving queue.changed
// immediately; restricted pre-2FA sockets and other companies receive nothing.
func TestReview2QueueChangedExactFourFieldsAndLiveRemoval(t *testing.T) {
	// Unit check: plain-agent MarshalJSON always outputs the exact 4 keys even when State == "".
	logged := false
	raw, err := json.Marshal(live.Queue{ID: "7", Waiting: 0, LoggedIn: &logged, State: ""})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 4 || decoded["id"] != "7" || decoded["waiting"] != float64(0) || decoded["logged_in"] != false || decoded["state"] != "" {
		t.Fatalf("plain-agent Queue JSON = %s, want exact 4 keys (id, waiting, logged_in, state)", raw)
	}

	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		compA := ls.department(owner, "Company A")
		compB := ls.department(owner, "Company B")

		pqCtx, pqCancel := context.WithCancel(context.Background())
		pqDone := make(chan struct{})
		go func() {
			defer close(pqDone)
			supervisor.PushQueues(pqCtx, db, ls.srv.Deps().Bus)
		}()
		t.Cleanup(func() {
			pqCancel()
			<-pqDone
		})

		a1ID := ls.addUser(owner, "agent1", compA, "user")
		a2ID := ls.addUser(owner, "agent2", compA, "user")
		bobID := ls.addUser(owner, "bob", compB, "user")
		ls.addUser(owner, "sup", compA, "manager")

		a1Ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Agent 1", "department_id": compA, "account_id": a1ID}).want(t, 201, "a1 ext").data()["id"].(string)
		a2Ext := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Agent 2", "department_id": compA, "account_id": a2ID}).want(t, 201, "a2 ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": compB, "account_id": bobID}).want(t, 201, "bob ext")

		qID := owner.do("POST", "/api/queues", map[string]any{
			"number": "801", "name": "Helpdesk", "department_id": compA,
			"agents": []any{
				map[string]any{"extension_id": a1Ext},
				map[string]any{"extension_id": a2Ext},
			},
		}).want(t, 201, "queue").data()["id"].(string)

		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}

		a1 := ls.login("agent1", "agent1-password", "192.0.2.111")
		a2 := ls.login("agent2", "agent2-password", "192.0.2.112")
		bob := ls.login("bob", "bob-password", "192.0.2.113")
		sup := ls.login("sup", "sup-password", "192.0.2.114")

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		a1Restricted := ls.client("192.0.2.115")
		a1Restricted.do("POST", "/api/auth/login", map[string]any{"username": "agent1", "password": "agent1-password"}).want(t, 200, "a1 restricted")

		a1Sock, _ := ls.dial(a1)
		a2Sock, _ := ls.dial(a2)
		bobSock, _ := ls.dial(bob)
		supSock, _ := ls.dial(sup)
		restrSock, _ := ls.dial(a1Restricted)

		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 5 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": false}).want(t, 200, "disable 2fa")

		emitQ := func(waiting int) {
			ls.srv.Deps().Bus.Publish(events.Event{
				Type: queuestore.EventQueueChanged,
				Data: map[string]string{
					"queue_id":              qID,
					"waiting":               idString(int64(waiting)),
					"longest_waiting_since": "2026-12-07T11:00:00.000Z",
				},
				Payload: queues.LiveSummary{
					QueueID: qID,
					Waiting: waiting,
					Members: map[string]queues.AgentState{
						a1Ext: queues.AgentAvailable,
						a2Ext: queues.AgentOnBreak,
					},
				},
			})
		}
		matchWaiting := func(w int) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				if ev["type"] != live.TypeQueue {
					return false
				}
				q, _ := ev["queue"].(map[string]any)
				return q != nil && q["id"] == qID && q["waiting"] == float64(w)
			}
		}

		emitQ(3)
		ev1 := waitLiveEvent(t, a1Sock, 3*time.Second, matchWaiting(3))
		if ev1 == nil {
			t.Fatal("agent1 did not get queue.changed")
		}
		q1 := ev1["queue"].(map[string]any)
		if len(q1) != 4 || q1["id"] != qID || q1["waiting"] != float64(3) || q1["logged_in"] != true || q1["state"] != "available" {
			t.Fatalf("agent1 queue keys = %v (len %d), want exact 4 keys", q1, len(q1))
		}
		if waitLiveEvent(t, a2Sock, 3*time.Second, matchWaiting(3)) == nil {
			t.Fatal("agent2 did not get queue.changed")
		}
		if waitLiveEvent(t, supSock, 3*time.Second, matchWaiting(3)) == nil {
			t.Fatal("supervisor did not get queue.changed")
		}
		assertNoLiveEvent(t, bobSock, 300*time.Millisecond, matchWaiting(3), "other company bob")
		assertNoLiveEvent(t, restrSock, 300*time.Millisecond, matchWaiting(3), "agent1 restricted pre-2FA socket")

		// Remove agent1 while agent2 remains; agent1's open socket must stop receiving queue.changed.
		owner.do("PATCH", "/api/queues/"+qID, map[string]any{
			"agents": []any{map[string]any{"extension_id": a2Ext}},
		}).want(t, 200, "remove agent1")
		// Drain any event emitted by PATCH itself, then emit waiting=5.
		_ = waitLiveEvent(t, supSock, 500*time.Millisecond, func(ev map[string]any) bool { return ev["type"] == live.TypeQueue })
		emitQ(5)
		if waitLiveEvent(t, a2Sock, 3*time.Second, matchWaiting(5)) == nil {
			t.Fatal("remaining agent2 missed waiting=5")
		}
		if waitLiveEvent(t, supSock, 3*time.Second, matchWaiting(5)) == nil {
			t.Fatal("supervisor missed waiting=5")
		}
		assertNoLiveEvent(t, a1Sock, 350*time.Millisecond, matchWaiting(5), "removed agent1 with open socket")

		// Remove agent2 as well (0 agents left); agent2's open socket must stop receiving queue.changed.
		owner.do("PATCH", "/api/queues/"+qID, map[string]any{
			"agents": []any{},
		}).want(t, 200, "remove all agents")
		_ = waitLiveEvent(t, supSock, 500*time.Millisecond, func(ev map[string]any) bool { return ev["type"] == live.TypeQueue })
		emitQ(7)
		if waitLiveEvent(t, supSock, 3*time.Second, matchWaiting(7)) == nil {
			t.Fatal("supervisor missed waiting=7")
		}
		assertNoLiveEvent(t, a2Sock, 350*time.Millisecond, matchWaiting(7), "removed agent2 when 0 agents remain")
	})
}

// Review test 3 (#681): missed calls count only real unanswered calls to the
// person's own extension (never ring-group or queue calls answered by a
// colleague, never direct calls picked up by a colleague, never directed
// pickup attempts / feature codes / self calls, never colleagues' missed calls
// even for a manager with call.view, and 0 when the account has no extension
// or was reassigned to a fresh extension); calls.missed_seen reaches only the
// same account's non-restricted sockets.
func TestReview3MissedCallsColleagueAnsweredPickupOutcomesAndAudience(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		compA := ls.department(owner, "Company A")
		compB := ls.department(owner, "Company B")

		aliceID := ls.addUser(owner, "alice", compA, "user")
		colleagueID := ls.addUser(owner, "colleague", compA, "user")
		mgrID := ls.addUser(owner, "mgr", compA, "manager")
		bobID := ls.addUser(owner, "bob", compB, "user")
		ls.addUser(owner, "noext", compA, "user")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": compA, "account_id": aliceID}).want(t, 201, "alice ext").data()["id"].(string)
		colExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Colleague", "department_id": compA, "account_id": colleagueID}).want(t, 201, "col ext").data()["id"].(string)
		mgrExt := owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "Manager", "department_id": compA, "account_id": mgrID}).want(t, 201, "mgr ext").data()["id"].(string)
		bobExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": compB, "account_id": bobID}).want(t, 201, "bob ext").data()["id"].(string)
		freshExt := owner.do("POST", "/api/extensions", map[string]any{"number": "209", "name": "Alice New", "department_id": compA}).want(t, 201, "fresh ext").data()["id"].(string)

		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}

		base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
		recs := []engine.CallRecord{
			// 1. Ring-group call where Alice's phone rang and timed out, answered by colleague: MUST NOT count.
			{
				ID: "rg-colleague-answered", Direction: engine.DirectionInbound, DepartmentID: compA,
				StartedAt: base, AnsweredAt: base.Add(4 * time.Second), EndedAt: base.Add(30 * time.Second),
				From:       engine.Party{Number: "+493023125101"},
				To:         engine.Party{Number: "600", Name: "Support Ring Group"},
				AnsweredBy: &engine.Party{ExtensionID: colExt, Number: "202"},
				Outcome:    engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
				Legs: []engine.LegRecord{
					{Channel: "rg-a", Role: engine.RoleCallee, ExtensionID: aliceExt, Number: "201", StartedAt: base, EndedAt: base.Add(4 * time.Second), Result: engine.LegCancelled},
					{Channel: "rg-c", Role: engine.RoleCallee, ExtensionID: colExt, Number: "202", StartedAt: base, AnsweredAt: base.Add(4 * time.Second), EndedAt: base.Add(30 * time.Second), Result: engine.LegAnswered},
				},
			},
			// 2. Queue call where Alice's phone rang, answered by colleague: MUST NOT count.
			{
				ID: "q-colleague-answered", Direction: engine.DirectionInbound, DepartmentID: compA,
				StartedAt: base.Add(time.Minute), AnsweredAt: base.Add(time.Minute + 5*time.Second), EndedAt: base.Add(2 * time.Minute),
				From:       engine.Party{Number: "+493023125102"},
				To:         engine.Party{Number: "801", Name: "Support Queue"},
				AnsweredBy: &engine.Party{ExtensionID: colExt, Number: "202"},
				Outcome:    engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
				Legs: []engine.LegRecord{
					{Channel: "q-a", Role: engine.RoleCallee, ExtensionID: aliceExt, Number: "201", StartedAt: base.Add(time.Minute), EndedAt: base.Add(time.Minute + 5*time.Second), Result: engine.LegCancelled},
					{Channel: "q-c", Role: engine.RoleCallee, ExtensionID: colExt, Number: "202", StartedAt: base.Add(time.Minute), AnsweredAt: base.Add(time.Minute + 5*time.Second), EndedAt: base.Add(2 * time.Minute), Result: engine.LegAnswered},
				},
			},
			// 3. Direct call to Alice picked up by colleague: MUST NOT count.
			{
				ID: "direct-picked-up", Direction: engine.DirectionInbound, DepartmentID: compA,
				StartedAt: base.Add(3 * time.Minute), AnsweredAt: base.Add(3*time.Minute + 3*time.Second), EndedAt: base.Add(4 * time.Minute),
				From:       engine.Party{Number: "+493023125103"},
				To:         engine.Party{ExtensionID: aliceExt, Number: "201"},
				AnsweredBy: &engine.Party{ExtensionID: colExt, Number: "202"},
				Outcome:    engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
			},
			// 4. Directed pickup attempts (*20*201) & non-call outcomes targeting Alice: MUST NOT count.
			{
				ID: "pickup-refused", Direction: engine.DirectionInternal, DepartmentID: compA,
				StartedAt: base.Add(5 * time.Minute), EndedAt: base.Add(5*time.Minute + time.Second),
				From:    engine.Party{ExtensionID: bobExt, Number: "301"},
				To:      engine.Party{ExtensionID: aliceExt, Number: "201"},
				Outcome: "pickup_refused", EndedBy: engine.EndedBySystem,
			},
			{
				ID: "pickup-nothing", Direction: engine.DirectionInternal, DepartmentID: compA,
				StartedAt: base.Add(6 * time.Minute), EndedAt: base.Add(6*time.Minute + time.Second),
				From:    engine.Party{ExtensionID: colExt, Number: "202"},
				To:      engine.Party{ExtensionID: aliceExt, Number: "201"},
				Outcome: "nothing_to_pick_up", EndedBy: engine.EndedBySystem,
			},
			{
				ID: "feature-row", Direction: engine.DirectionInternal, DepartmentID: compA,
				StartedAt: base.Add(7 * time.Minute), EndedAt: base.Add(7*time.Minute + time.Second),
				From:    engine.Party{ExtensionID: colExt, Number: "202"},
				To:      engine.Party{ExtensionID: aliceExt, Number: "201"},
				Outcome: engine.OutcomeFeature, EndedBy: engine.EndedBySystem,
			},
			// 5. Real missed call to Alice (counts = 1 for Alice only, not for mgr with call.view).
			{
				ID: "real-missed-alice", Direction: engine.DirectionInbound, DepartmentID: compA,
				StartedAt: base.Add(8 * time.Minute), EndedAt: base.Add(8*time.Minute + 15*time.Second),
				From:    engine.Party{Number: "+493023125104"},
				To:      engine.Party{ExtensionID: aliceExt, Number: "201"},
				Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller,
			},
			// 6. Real missed call to Bob in Company B.
			{
				ID: "real-missed-bob", Direction: engine.DirectionInbound, DepartmentID: compB,
				StartedAt: base.Add(9 * time.Minute), EndedAt: base.Add(9*time.Minute + 15*time.Second),
				From:    engine.Party{Number: "+493023125105"},
				To:      engine.Party{ExtensionID: bobExt, Number: "301"},
				Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller,
			},
		}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return calling.WriteCalls(context.Background(), tx, recs) }); err != nil {
			t.Fatal(err)
		}

		alice := ls.login("alice", "alice-password", "192.0.2.121")
		alice2 := ls.login("alice", "alice-password", "192.0.2.122")
		col := ls.login("colleague", "colleague-password", "192.0.2.123")
		mgr := ls.login("mgr", "mgr-password", "192.0.2.124")
		bob := ls.login("bob", "bob-password", "192.0.2.125")
		noext := ls.login("noext", "noext-password", "192.0.2.126")

		if got := alice.do("GET", "/api/me/missed-calls", nil).want(t, 200, "alice count").data(); got["unseen"] != float64(1) {
			t.Fatalf("alice unseen = %v, want 1 (only real-missed-alice)", got)
		}
		if got := col.do("GET", "/api/me/missed-calls", nil).want(t, 200, "colleague count").data(); got["unseen"] != float64(0) {
			t.Fatalf("colleague unseen = %v, want 0", got)
		}
		// Manager has call.view in Company A, yet /api/me/missed-calls must count only mgrExt (0), never Alice's missed call.
		if got := mgr.do("GET", "/api/me/missed-calls", nil).want(t, 200, "mgr count").data(); got["unseen"] != float64(0) {
			t.Fatalf("mgr unseen = %v, want 0 (own extension only)", got)
		}
		// Account with no extension gets unseen: 0 and cannot mark Alice's call_id seen.
		if got := noext.do("GET", "/api/me/missed-calls", nil).want(t, 200, "noext count").data(); got["unseen"] != float64(0) || got["seen_at"] != nil {
			t.Fatalf("noext missed-calls = %v, want unseen:0 seen_at:null", got)
		}
		if a := noext.do("POST", "/api/me/missed-calls/seen", map[string]any{"call_id": "real-missed-alice"}); a.status != 404 {
			t.Fatalf("noext marked alice call_id: %d %s", a.status, a.raw)
		}
		// Alice and Manager cannot mark Bob's call_id or Alice's call_id (for Manager) seen.
		if a := alice.do("POST", "/api/me/missed-calls/seen", map[string]any{"call_id": "real-missed-bob"}); a.status != 404 {
			t.Fatalf("alice marked bob call_id: %d %s", a.status, a.raw)
		}
		if a := mgr.do("POST", "/api/me/missed-calls/seen", map[string]any{"call_id": "real-missed-alice"}); a.status != 404 {
			t.Fatalf("mgr marked alice call_id as own: %d %s", a.status, a.raw)
		}

		// Open sockets including a restricted pre-2FA socket for Alice; verify calls.missed_seen reaches only Alice's active socket.
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		aliceRestr := ls.client("192.0.2.127")
		aliceRestr.do("POST", "/api/auth/login", map[string]any{"username": "alice", "password": "alice-password"}).want(t, 200, "alice restr")
		if a := aliceRestr.do("GET", "/api/me/missed-calls", nil); a.status != 403 {
			t.Fatalf("restricted session read missed-calls: %d %s", a.status, a.raw)
		}

		a2Sock, _ := ls.dial(alice2)
		colSock, _ := ls.dial(col)
		mgrSock, _ := ls.dial(mgr)
		bobSock, _ := ls.dial(bob)
		restrSock, _ := ls.dial(aliceRestr)

		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 5 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": false}).want(t, 200, "disable 2fa")

		// Reassign Alice from 201 to fresh extension 209 before marking seen -> 209 has 0 missed calls; reassign back to 201 to test event.
		owner.do("PATCH", "/api/extensions/"+aliceExt, map[string]any{"account_id": ""}).want(t, 200, "unlink 201")
		owner.do("PATCH", "/api/extensions/"+freshExt, map[string]any{"account_id": aliceID}).want(t, 200, "link 209")
		if got := alice.do("GET", "/api/me/missed-calls", nil).want(t, 200, "alice on 209").data(); got["unseen"] != float64(0) {
			t.Fatalf("alice on fresh 209 saw old 201 missed calls: %v", got)
		}
		owner.do("PATCH", "/api/extensions/"+freshExt, map[string]any{"account_id": ""}).want(t, 200, "unlink 209")
		owner.do("PATCH", "/api/extensions/"+aliceExt, map[string]any{"account_id": aliceID}).want(t, 200, "relink 201")

		// Back on 201 her count starts again, and her earlier call is
		// still hers to name (#2098)
		alice.do("POST", "/api/me/missed-calls/seen", map[string]any{"call_id": "real-missed-alice"}).want(t, 200, "her call from before")
		alice.do("POST", "/api/me/missed-calls/seen", map[string]any{}).want(t, 200, "alice mark seen")
		isSeen := func(ev map[string]any) bool { return ev["type"] == live.TypeCallsMissedSeen }
		if waitLiveEvent(t, a2Sock, 3*time.Second, isSeen) == nil {
			t.Fatal("alice second socket missed calls.missed_seen")
		}
		assertNoLiveEvent(t, colSock, 300*time.Millisecond, isSeen, "colleague")
		assertNoLiveEvent(t, mgrSock, 300*time.Millisecond, isSeen, "manager")
		assertNoLiveEvent(t, bobSock, 300*time.Millisecond, isSeen, "other company bob")
		assertNoLiveEvent(t, restrSock, 300*time.Millisecond, isSeen, "alice pre-2FA restricted socket")
		_ = mgrExt
	})
}

// Review test 4 (#685): favourites refuse targets outside the caller's
// directory, stop returning saved targets as soon as the caller loses sight of
// them (department unpublished, extension moved, or multi-company enabled),
// and two-way web device key sync preserves all non-BLF key types.
func TestReview4FavouritesDirectoryLossAndNonBLFKeyPreservation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		deptA := s.department(owner, "Support")
		deptB := s.department(owner, "Sales")
		deptHidden := s.department(owner, "Legal")
		owner.do("PATCH", "/api/departments/"+deptHidden, map[string]any{"published": false}).want(t, 200, "unpublish legal")

		aliceID := s.addUser(owner, "alice", deptA, "user")
		carolID := s.addUser(owner, "carol", deptA, "user")
		bobID := s.addUser(owner, "bob", deptB, "user")
		eveID := s.addUser(owner, "eve", deptHidden, "user")

		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": deptA, "account_id": aliceID}).want(t, 201, "alice ext")
		carolExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Carol", "department_id": deptA, "account_id": carolID}).want(t, 201, "carol ext").data()["id"].(string)
		bobExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": deptB, "account_id": bobID}).want(t, 201, "bob ext").data()["id"].(string)
		eveExt := owner.do("POST", "/api/extensions", map[string]any{"number": "401", "name": "Eve", "department_id": deptHidden, "account_id": eveID}).want(t, 201, "eve ext").data()["id"].(string)

		alice := s.login("alice", "alice-password", "192.0.2.131")

		// Writing Eve (in unpublished Legal) is refused.
		if a := alice.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{map[string]any{"extension_id": eveExt, "label": "Eve"}},
		}); a.status != 400 || a.code() != "key_target_hidden" {
			t.Fatalf("expected key_target_hidden for unpublished dept, got %d %s", a.status, a.raw)
		}

		// While Sales is published in single-company mode, Alice saves Carol and Bob.
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": true}).want(t, 200, "publish sales")
		alice.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{
				map[string]any{"extension_id": carolExt, "label": "Carol"},
				map[string]any{"extension_id": bobExt, "label": "Bob"},
			},
		}).want(t, 200, "save carol and bob")

		favExtIDs := func() []string {
			items := alice.do("GET", "/api/me/favourites", nil).want(t, 200, "get favs").data()["items"].([]any)
			out := make([]string, 0, len(items))
			for _, it := range items {
				out = append(out, it.(map[string]any)["extension_id"].(string))
			}
			return out
		}
		if got := favExtIDs(); !slices.Equal(got, []string{carolExt, bobExt}) {
			t.Fatalf("initial favs = %v, want [%s %s]", got, carolExt, bobExt)
		}

		// Case A: Sales becomes unpublished -> Bob disappears immediately on read.
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": false}).want(t, 200, "unpublish sales")
		if got := favExtIDs(); !slices.Equal(got, []string{carolExt}) {
			t.Fatalf("after unpublishing Sales, favs = %v, want [%s]", got, carolExt)
		}

		// Re-publish Sales, then Case B: enable multi-company mode -> Bob disappears across companies!
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": true}).want(t, 200, "republish sales")
		if got := favExtIDs(); !slices.Equal(got, []string{carolExt, bobExt}) {
			t.Fatalf("after republishing Sales, favs = %v", got)
		}
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		s.refreshPresenceWorld(t)
		if got := favExtIDs(); !slices.Equal(got, []string{carolExt}) {
			t.Fatalf("in multi-company mode, cross-company Bob leaked in favs: %v", got)
		}
		// Writing cross-company Bob in multi-company mode is refused even though Sales is published.
		if a := alice.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{map[string]any{"extension_id": bobExt, "label": "Bob"}},
		}); a.status != 400 || a.code() != "key_target_hidden" {
			t.Fatalf("multi-company cross-company write: %d %s", a.status, a.raw)
		}

		// Case C: Turn off multi-company mode (with Sales & Legal unpublished) and move Carol to unpublished Legal -> Carol disappears too.
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "0"); err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": false}).want(t, 200, "unpublish sales again")
		owner.do("PUT", "/api/departments/"+deptHidden+"/members/"+carolID, map[string]any{"role": "user"}).want(t, 200, "add carol to legal")
		owner.do("PATCH", "/api/extensions/"+carolExt, map[string]any{"department_id": deptHidden}).want(t, 200, "move carol ext")
		owner.do("DELETE", "/api/departments/"+deptA+"/members/"+carolID, nil).want(t, 200, "remove carol from support")
		if got := favExtIDs(); len(got) != 0 {
			t.Fatalf("after Carol moved out of Alice's directory, favs = %v, want []", got)
		}
		owner.do("PUT", "/api/departments/"+deptA+"/members/"+carolID, map[string]any{"role": "user"}).want(t, 200, "restore carol to support")
		owner.do("PATCH", "/api/extensions/"+carolExt, map[string]any{"department_id": deptA}).want(t, 200, "restore carol ext")
		owner.do("DELETE", "/api/departments/"+deptHidden+"/members/"+carolID, nil).want(t, 200, "remove carol from legal")

		// Two-way sync with web device keys must preserve ALL non-BLF key types.
		var aliceAcct int64
		_ = json.Unmarshal([]byte(aliceID), &aliceAcct)
		cred, err := s.srv.Deps().Calling.IssueWebCredential(context.Background(), aliceAcct, calling.Client{}, 0, nil)
		if err != nil {
			t.Fatalf("IssueWebCredential: %v", err)
		}
		webDevID := cred.DeviceID
		alice.do("PUT", "/api/devices/"+webDevID+"/keys", map[string]any{
			"keys": []any{
				map[string]any{"kind": "intercom", "extension_id": carolExt, "label": "Intercom Carol"},
				map[string]any{"kind": "speed_dial", "value": "+493023125000", "label": "Reception"},
				map[string]any{"kind": "dtmf", "value": "*80#", "label": "Feature"},
				map[string]any{"kind": "park", "value": "701", "label": "Park 1"},
				map[string]any{"kind": "queue_login", "value": "801", "label": "Queue Toggle"},
				map[string]any{"kind": "status", "value": "away", "label": "Away"},
				map[string]any{"kind": "blf", "extension_id": carolExt, "label": "Carol Fav"},
			},
		}).want(t, 200, "set all key kinds")

		// Update favourites and then clear favourites completely: all 6 non-BLF keys must survive untouched.
		alice.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{map[string]any{"extension_id": carolExt, "label": "Carol Updated"}},
		}).want(t, 200, "update fav")
		alice.do("PUT", "/api/me/favourites", map[string]any{"items": []any{}}).want(t, 200, "clear favs")

		keys := alice.do("GET", "/api/devices/"+webDevID+"/keys", nil).want(t, 200, "get keys").data()["keys"].([]any)
		gotKinds := make([]string, 0, len(keys))
		for _, k := range keys {
			gotKinds = append(gotKinds, k.(map[string]any)["kind"].(string))
		}
		wantKinds := []string{"intercom", "speed_dial", "dtmf", "park", "queue_login", "status"}
		if !slices.Equal(gotKinds, wantKinds) {
			t.Fatalf("non-BLF keys after clearing favourites = %v, want %v", gotKinds, wantKinds)
		}
	})
}

func (s *server) refreshPresenceWorld(t *testing.T) {
	t.Helper()
	if _, err := s.srv.Deps().Presence.FreshWorld(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Review test 5 (#683, #686): presence numbers expose direct DIDs only for
// visible departments, forwarding mobile numbers only for own extension or
// status.edit/extension.view/extension.edit in that department, company
// phonebooks only within phonebook.view + single-company published rules, and
// prevent plain users without account.view from probing colleagues' hidden
// account emails or account names via personal phonebook entries.
func TestReview5PresenceNumbersForwardingPhonebooksAndEmailOracle(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		deptA := s.department(owner, "Support")
		deptB := s.department(owner, "Sales")
		owner.do("PATCH", "/api/departments/"+deptA, map[string]any{"published": false}).want(t, 200, "unpublish A")
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": false}).want(t, 200, "unpublish B")

		aliceID := s.addUser(owner, "alice", deptA, "user")
		// Give Carol a distinct hidden account name and private account email that differ from her extension name "Carol Desk".
		carolID := owner.do("POST", "/api/users", map[string]any{
			"username": "carol", "password": "carol-password",
			"first_name": "Carolina", "last_name": "HiddenName",
			"email": "carol.secret@fernhill.example",
		}).want(t, 201, "create carol").data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/departments/"+deptA+"/members/"+carolID, map[string]any{"role": "user"}).want(t, 200, "carol member")
		s.addUser(owner, "mgra", deptA, "manager")
		bobID := s.addUser(owner, "bob", deptB, "user")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": deptA, "account_id": aliceID}).want(t, 201, "alice ext").data()["id"].(string)
		carolExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Carol Desk", "department_id": deptA, "account_id": carolID}).want(t, 201, "carol ext").data()["id"].(string)
		bobExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": deptB, "account_id": bobID}).want(t, 201, "bob ext").data()["id"].(string)

		trunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Carrier", "template_id": "generic", "transport": "udp", "enabled": false,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"},
		}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+trunkID+"/departments", map[string]any{
			"departments": []map[string]any{{"department_id": deptA}, {"department_id": deptB}},
		}).want(t, 200, "trunk depts")
		owner.do("POST", "/api/dids", map[string]any{
			"number": "+493023125202", "trunk_id": trunkID, "department_id": deptA,
			"destination": map[string]any{"kind": "extension", "id": carolExt},
		}).want(t, 201, "carol did")

		alice := s.login("alice", "alice-password", "192.0.2.141")
		carol := s.login("carol", "carol-password", "192.0.2.142")
		mgrA := s.login("mgra", "mgra-password", "192.0.2.143")
		bob := s.login("bob", "bob-password", "192.0.2.144")
		_ = aliceExt
		_ = bobExt

		// Carol sets a private mobile forwarding number.
		carol.do("PATCH", "/api/extensions/"+carolExt+"/forwarding", map[string]any{"mobile_number": "+493023125777"}).want(t, 200, "carol mobile")

		// Plain user Alice attempts an oracle attack via her personal phonebook against Carol's hidden account email and hidden account name.
		alice.do("POST", "/api/phonebook", map[string]any{
			"scope": "personal", "first_name": "Probe", "last_name": "ByEmail",
			"email":   "carol.secret@fernhill.example",
			"numbers": []map[string]any{{"kind": "mobile", "number": "+493023125881"}},
		}).want(t, 201, "alice email oracle entry")
		alice.do("POST", "/api/phonebook", map[string]any{
			"scope": "personal", "first_name": "Carolina", "last_name": "HiddenName",
			"numbers": []map[string]any{{"kind": "home", "number": "+493023125882"}},
		}).want(t, 201, "alice hidden name oracle entry")
		// Alice also adds a legitimate personal phonebook entry matching Carol's visible extension name "Carol Desk".
		alice.do("POST", "/api/phonebook", map[string]any{
			"scope": "personal", "first_name": "Carol", "last_name": "Desk",
			"numbers": []map[string]any{{"kind": "work", "number": "+493023125883"}},
		}).want(t, 201, "alice visible name entry")

		// Manager mgrA (who holds account.view in Support) adds a personal entry by Carol's email.
		mgrA.do("POST", "/api/phonebook", map[string]any{
			"scope": "personal", "first_name": "Manager", "last_name": "Note",
			"email":   "carol.secret@fernhill.example",
			"numbers": []map[string]any{{"kind": "other", "number": "+493023125884"}},
		}).want(t, 201, "mgrA email entry")

		// Sales company phonebook has an entry for "Carol Desk".
		owner.do("POST", "/api/phonebook", map[string]any{
			"scope": "company", "department_id": deptB,
			"first_name": "Carol", "last_name": "Desk",
			"numbers": []map[string]any{{"kind": "fax", "number": "+493023125885"}},
		}).want(t, 201, "sales company entry")

		s.refreshPresenceWorld(t)

		numsOf := func(c *client, extID string) map[string]string {
			d := c.do("GET", "/api/presence/"+extID, nil).want(t, 200, "get presence").data()
			out := map[string]string{}
			for _, raw := range d["numbers"].([]any) {
				m := raw.(map[string]any)
				out[m["number"].(string)] = m["kind"].(string)
			}
			return out
		}

		// Plain colleague Alice sees Carol's DID and her own visible-name personal note,
		// NEVER Carol's forwarding mobile (+493023125777), NEVER the hidden-email/name oracle numbers (+493023125881/882),
		// and NEVER unpublished Sales' phonebook (+493023125885).
		aliceNums := numsOf(alice, carolExt)
		if aliceNums["+493023125202"] != "did" || aliceNums["+493023125883"] != "work" {
			t.Fatalf("alice missing permitted numbers on carol: %v", aliceNums)
		}
		for _, forbidden := range []string{"+493023125777", "+493023125881", "+493023125882", "+493023125885"} {
			if _, leaked := aliceNums[forbidden]; leaked {
				t.Fatalf("plain user alice learned forbidden number %s on carol: %v", forbidden, aliceNums)
			}
		}

		// Carol sees her own forwarding mobile.
		if carolNums := numsOf(carol, carolExt); carolNums["+493023125777"] != "mobile" {
			t.Fatalf("carol missing own forwarding mobile: %v", carolNums)
		}

		// Manager mgrA (holds extension.view and account.view in Support) sees Carol's forwarding mobile and email-matched note.
		mgrNums := numsOf(mgrA, carolExt)
		if mgrNums["+493023125777"] != "mobile" || mgrNums["+493023125884"] != "other" {
			t.Fatalf("mgrA missing permitted forwarding/email numbers: %v", mgrNums)
		}

		// Bob in unpublished Sales gets 404 on Carol's presence; even if Support & Sales are published,
		// turning on multi-company mode hides Carol and Support's numbers completely from Bob and hides Sales' company phonebook from Alice.
		if a := bob.do("GET", "/api/presence/"+carolExt, nil); a.status != 404 {
			t.Fatalf("bob read unpublished Support presence: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/departments/"+deptA, map[string]any{"published": true}).want(t, 200, "publish A")
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": true}).want(t, 200, "publish B")
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		s.refreshPresenceWorld(t)
		if a := bob.do("GET", "/api/presence/"+carolExt, nil); a.status != 404 {
			t.Fatalf("bob read Company A presence in multi-company mode: %d %s", a.status, a.raw)
		}
		if aliceMulti := numsOf(alice, carolExt); aliceMulti["+493023125885"] != "" {
			t.Fatalf("alice saw Company B published phonebook number in multi-company mode: %v", aliceMulti)
		}
	})
}

// Review test 6 (#684): GET /api/calls/{id} hides trunk names from plain users
// and across departments/companies, hides queue names unless the caller holds
// queue.view/edit in that queue's department or is an agent/supervisor of it,
// hides colleagues' device names without device.view, and restricts an
// impersonating admin to the impersonated user's view.
func TestReview6CallDetailNamesAcrossDepartmentsCompaniesAndImpersonation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		compA := s.department(owner, "Company A")
		compB := s.department(owner, "Company B")

		aliceID := s.addUser(owner, "alice", compA, "user")
		bobID := s.addUser(owner, "bob", compB, "user")
		s.addUser(owner, "mgra", compA, "manager")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": compA, "account_id": aliceID}).want(t, 201, "alice ext").data()["id"].(string)
		bobExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": compB, "account_id": bobID}).want(t, 201, "bob ext").data()["id"].(string)

		owner.stepUp(ownerPassword)
		aliceDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": aliceExt, "name": "Alice App", "kind": "desk_phone"}).want(t, 201, "alice dev").data()["id"].(string)
		bobDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": bobExt, "name": "Bob App", "kind": "desk_phone"}).want(t, 201, "bob dev").data()["id"].(string)

		mkTrunk := func(name, host string) string {
			return owner.do("POST", "/api/trunks", map[string]any{
				"name": name, "template_id": "generic", "transport": "udp",
				"settings": map[string]any{"mode": "address", "host": host, "caller_id_mode": "pai"},
			}).want(t, 201, name).data()["id"].(string)
		}
		trunkA := mkTrunk("Trunk Company A", "192.0.2.21")
		owner.do("PUT", "/api/trunks/"+trunkA+"/departments", map[string]any{"departments": []map[string]any{{"department_id": compA}}}).want(t, 200, "assign trunkA")
		trunkB := mkTrunk("Trunk Company B", "192.0.2.22")
		owner.do("PUT", "/api/trunks/"+trunkB+"/departments", map[string]any{"departments": []map[string]any{{"department_id": compB}}}).want(t, 200, "assign trunkB")
		trunkGlobal := mkTrunk("Trunk Unassigned", "192.0.2.23")

		qJoined := owner.do("POST", "/api/queues", map[string]any{
			"number": "801", "name": "A Joined Queue", "department_id": compA,
			"agents": []any{map[string]any{"extension_id": aliceExt}},
		}).want(t, 201, "qJoined").data()["id"].(string)
		qHiddenA := owner.do("POST", "/api/queues", map[string]any{
			"number": "802", "name": "A Secret VIP Queue", "department_id": compA,
		}).want(t, 201, "qHiddenA").data()["id"].(string)
		qCompB := owner.do("POST", "/api/queues", map[string]any{
			"number": "901", "name": "B Secret Queue", "department_id": compB,
		}).want(t, 201, "qCompB").data()["id"].(string)

		at := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
		recs := []engine.CallRecord{
			{
				ID: "call-transferred", Direction: engine.DirectionInbound, DepartmentID: compA,
				TrunkID: trunkA, StartedAt: at, AnsweredAt: at.Add(5 * time.Second), EndedAt: at.Add(time.Minute),
				From:       engine.Party{Number: "+493023125500"},
				To:         engine.Party{ExtensionID: bobExt, Number: "301"},
				AnsweredBy: &engine.Party{ExtensionID: aliceExt, DeviceID: aliceDev},
				Outcome:    engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
				Legs: []engine.LegRecord{
					{Channel: "l-tb", Role: engine.RoleCaller, TrunkID: trunkB, Number: "+493023125500", StartedAt: at, EndedAt: at.Add(time.Minute), Result: engine.LegAnswered},
					{Channel: "l-tg", Role: engine.RoleCaller, TrunkID: trunkGlobal, Number: "+493023125500", StartedAt: at, EndedAt: at.Add(time.Minute), Result: engine.LegAnswered},
					{Channel: "l-alice", Role: engine.RoleCallee, ExtensionID: aliceExt, DeviceID: aliceDev, Number: "201", StartedAt: at, AnsweredAt: at.Add(5 * time.Second), EndedAt: at.Add(time.Minute), Result: engine.LegAnswered},
					{Channel: "l-bob", Role: engine.RoleCallee, ExtensionID: bobExt, DeviceID: bobDev, Number: "301", StartedAt: at.Add(20 * time.Second), EndedAt: at.Add(time.Minute), Result: engine.LegAnswered},
				},
				Segments: []engine.Segment{
					{Kind: "queue", Target: engine.Ref{Kind: "queue", ID: qJoined}, StartedAt: at, EndedAt: at.Add(2 * time.Second)},
					{Kind: "queue", Target: engine.Ref{Kind: "queue", ID: qHiddenA}, StartedAt: at.Add(2 * time.Second), EndedAt: at.Add(4 * time.Second)},
					{Kind: "queue", Target: engine.Ref{Kind: "queue", ID: qCompB}, StartedAt: at.Add(4 * time.Second), EndedAt: at.Add(5 * time.Second)},
				},
			},
		}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return calling.WriteCalls(context.Background(), tx, recs) }); err != nil {
			t.Fatal(err)
		}

		alice := s.login("alice", "alice-password", "192.0.2.151")
		bob := s.login("bob", "bob-password", "192.0.2.152")
		mgrA := s.login("mgra", "mgra-password", "192.0.2.153")
		imp := s.login("olivia", ownerPassword, "192.0.2.154")
		imp.stepUp(ownerPassword)
		imp.do("POST", "/api/impersonation/start", map[string]any{"user_id": aliceID, "reason": "Check call detail"}).want(t, 200, "impersonate alice")

		// Both Alice and Owner-impersonating-Alice must see ONLY Alice App and A Joined Queue.
		for label, cl := range map[string]*client{"alice": alice, "impersonating-alice": imp} {
			d := cl.do("GET", "/api/calls/call-transferred", nil).want(t, 200, label).data()
			if _, leaked := d["trunk_name"]; leaked {
				t.Fatalf("%s learned top-level trunk_name: %v", label, d["trunk_name"])
			}
			if d["answered_device_name"] != "Alice App" {
				t.Fatalf("%s missing own device name: %v", label, d["answered_device_name"])
			}
			legs := d["legs"].([]any)
			for i, idx := range []int{0, 1} {
				if _, leaked := legs[idx].(map[string]any)["trunk_name"]; leaked {
					t.Fatalf("%s learned leg %d trunk_name: %v", label, i, legs[idx])
				}
			}
			if _, leaked := legs[3].(map[string]any)["device_name"]; leaked {
				t.Fatalf("%s learned Bob's device_name: %v", label, legs[3])
			}
			segs := d["segments"].([]any)
			if segs[0].(map[string]any)["queue_name"] != "A Joined Queue" {
				t.Fatalf("%s missing joined queue_name: %v", label, segs[0])
			}
			if _, leaked := segs[1].(map[string]any)["queue_name"]; leaked {
				t.Fatalf("%s learned non-member queue_name in dept A: %v", label, segs[1])
			}
			if _, leaked := segs[2].(map[string]any)["queue_name"]; leaked {
				t.Fatalf("%s learned dept B queue_name: %v", label, segs[2])
			}
		}

		// Bob (party on ToExtensionID) sees Bob App only, and NO trunk names, NO Alice App, NO queue names.
		bd := bob.do("GET", "/api/calls/call-transferred", nil).want(t, 200, "bob").data()
		if _, leaked := bd["trunk_name"]; leaked {
			t.Fatalf("bob learned trunk_name: %v", bd["trunk_name"])
		}
		if _, leaked := bd["answered_device_name"]; leaked {
			t.Fatalf("bob learned Alice's answered_device_name: %v", bd["answered_device_name"])
		}
		if bd["legs"].([]any)[3].(map[string]any)["device_name"] != "Bob App" {
			t.Fatalf("bob missing own leg device_name: %v", bd["legs"])
		}
		for i, seg := range bd["segments"].([]any) {
			if _, leaked := seg.(map[string]any)["queue_name"]; leaked {
				t.Fatalf("bob learned queue_name on segment %d: %v", i, seg)
			}
		}

		// Manager of Company A: in single-company mode sees Trunk Company A + Trunk Unassigned + both Company A queues + Alice App,
		// NEVER Trunk Company B, B Secret Queue, or Bob App.
		md := mgrA.do("GET", "/api/calls/call-transferred", nil).want(t, 200, "mgrA single").data()
		if md["trunk_name"] != "Trunk Company A" {
			t.Fatalf("mgrA missing own dept trunk_name: %v", md["trunk_name"])
		}
		mLegs := md["legs"].([]any)
		if _, leaked := mLegs[0].(map[string]any)["trunk_name"]; leaked {
			t.Fatalf("mgrA learned Company B trunk_name: %v", mLegs[0])
		}
		if mLegs[1].(map[string]any)["trunk_name"] != "Trunk Unassigned" {
			t.Fatalf("mgrA missing unassigned trunk in single-company mode: %v", mLegs[1])
		}
		if _, leaked := mLegs[3].(map[string]any)["device_name"]; leaked {
			t.Fatalf("mgrA learned Company B device_name: %v", mLegs[3])
		}
		mSegs := md["segments"].([]any)
		if mSegs[0].(map[string]any)["queue_name"] != "A Joined Queue" || mSegs[1].(map[string]any)["queue_name"] != "A Secret VIP Queue" {
			t.Fatalf("mgrA missing Company A queue names: %v", mSegs)
		}
		if _, leaked := mSegs[2].(map[string]any)["queue_name"]; leaked {
			t.Fatalf("mgrA learned Company B queue_name: %v", mSegs[2])
		}

		// Enable multi-company mode: mgrA no longer learns unassigned global trunk names either.
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		mdMulti := mgrA.do("GET", "/api/calls/call-transferred", nil).want(t, 200, "mgrA multi").data()
		if mdMulti["trunk_name"] != "Trunk Company A" {
			t.Fatalf("mgrA multi own trunk: %v", mdMulti["trunk_name"])
		}
		if _, leaked := mdMulti["legs"].([]any)[1].(map[string]any)["trunk_name"]; leaked {
			t.Fatalf("mgrA learned unassigned trunk in multi-company mode: %v", mdMulti["legs"].([]any)[1])
		}
	})
}

// Review test 7 (#682): break reasons enforce department & multi-company
// isolation, 120-rune free-text and 80-rune name limits, ASCII/C1/separator
// control-character rejection, receptionist read-only vs manager dept-edit vs
// system-wide edit permissions, and write audit entries with impersonator info.
func TestReview7BreakReasonsLimitsPermissionsAndAudit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		compA := s.department(owner, "Company A")
		compB := s.department(owner, "Company B")

		owner.do("POST", "/api/roles", map[string]any{
			"key": "queue_viewer", "name": "Queue viewer", "base_role": "user",
			"permissions": []string{"queue.view"},
		}).want(t, 201, "queue_viewer role")

		aliceID := s.addUser(owner, "alice", compA, "user")
		s.addUser(owner, "viewer", compA, "queue_viewer")
		s.addUser(owner, "mgra", compA, "manager")
		s.addUser(owner, "mgrb", compB, "manager")

		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": compA, "account_id": aliceID}).want(t, 201, "alice ext")

		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}

		alice := s.login("alice", "alice-password", "192.0.2.161")
		viewer := s.login("viewer", "viewer-password", "192.0.2.162")
		mgrA := s.login("mgra", "mgra-password", "192.0.2.163")
		mgrB := s.login("mgrb", "mgrb-password", "192.0.2.164")

		globalID := owner.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Lunch", "position": 1}).want(t, 201, "global").data()["id"].(string)
		reasonA := mgrA.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Coaching", "department_id": compA, "position": 2}).want(t, 201, "reasonA").data()["id"].(string)
		reasonB := mgrB.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Demo call", "department_id": compB, "position": 2}).want(t, 201, "reasonB").data()["id"].(string)

		// Viewer with queue.view only can read Company A + global reasons, never Company B, and gets 403 on writes.
		if items := viewer.do("GET", "/api/queues/break-reasons", nil).want(t, 200, "viewer list").items(); len(items) != 2 {
			t.Fatalf("viewer saw %d reasons, want 2: %v", len(items), items)
		}
		if a := viewer.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Nope", "department_id": compA}); a.status != 403 {
			t.Fatalf("queue.view-only created break reason: %d %s", a.status, a.raw)
		}
		if a := viewer.do("PATCH", "/api/queues/break-reasons/"+reasonA, map[string]any{"name": "Nope"}); a.status != 403 {
			t.Fatalf("queue.view-only patched break reason: %d %s", a.status, a.raw)
		}
		if a := viewer.do("DELETE", "/api/queues/break-reasons/"+reasonA, nil); a.status != 403 {
			t.Fatalf("queue.view-only deleted break reason: %d %s", a.status, a.raw)
		}
		// Manager A cannot delete global reason (403) or use Company B reason_id.
		if a := mgrA.do("DELETE", "/api/queues/break-reasons/"+globalID, nil); a.status != 403 {
			t.Fatalf("mgrA deleted global reason: %d %s", a.status, a.raw)
		}
		if a := alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason_id": reasonB}); a.status != 404 {
			t.Fatalf("alice used Company B break reason_id: %d %s", a.status, a.raw)
		}

		// Name validation (>80 runes, leading/trailing whitespace, ASCII/C1/line-separator control chars).
		for _, badName := range []string{
			"",
			" Leading",
			"Trailing ",
			strings.Repeat("ä", 81),
			"Line\nBreak",
			"C1\u0085NextLine",
			"Sep\u2028Line",
			"Sep\u2029Para",
			"BOM\ufeffHere",
		} {
			if a := mgrA.do("POST", "/api/queues/break-reasons", map[string]any{"name": badName, "department_id": compA}); a.status != 400 {
				t.Fatalf("accepted bad break reason name %q: %d %s", badName, a.status, a.raw)
			}
		}

		// Free-text reason limits: 120 UTF-8 runes accepted; 121 runes and control/C1/separator chars refused.
		ok120 := strings.Repeat("ü", 120)
		st := alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason": ok120}).want(t, 200, "120 runes").data()
		if st["break_reason"] != ok120 {
			t.Fatalf("120-rune reason = %v", st["break_reason"])
		}
		for _, badText := range []string{
			strings.Repeat("ü", 121),
			"bad\x00nul",
			"bad\x07bell",
			"bad\x7fdel",
			"bad\u009fc1",
			"bad\u2028sep",
			"bad\u2029psep",
			"bad\ufeffbom",
		} {
			if a := alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason": badText}); a.status != 400 {
				t.Fatalf("accepted bad break free text %q: %d %s", badText, a.status, a.raw)
			}
		}

		// End break, then impersonating admin starts break with configured reasonA and updates/deletes reasonA: verify audit trail.
		alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": false}).want(t, 200, "end break")
		imp := s.login("olivia", ownerPassword, "192.0.2.165")
		imp.stepUp(ownerPassword)
		imp.do("POST", "/api/impersonation/start", map[string]any{"user_id": aliceID, "reason": "Break check"}).want(t, 200, "impersonate")
		imp.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason_id": reasonA}).want(t, 200, "imp start break")
		imp.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop imp")

		mgrA.do("PATCH", "/api/queues/break-reasons/"+reasonA, map[string]any{"name": "Peer coaching", "position": 3}).want(t, 200, "update reasonA")
		mgrA.do("DELETE", "/api/queues/break-reasons/"+reasonA, nil).want(t, 200, "delete reasonA")

		// Active break keeps its stored text ("Coaching") with break_reason_id cleared to null after reasonA is deleted.
		cur := alice.do("GET", "/api/me/agent", nil).want(t, 200, "alice after reason delete").data()
		if cur["on_break"] != true || cur["break_reason"] != "Coaching" || cur["break_reason_id"] != nil {
			t.Fatalf("active break after reason deletion = %v", cur)
		}

		audits := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit log").items()
		seenActions := map[string]bool{}
		for _, raw := range audits {
			m := raw.(map[string]any)
			seenActions[m["action"].(string)] = true
		}
		for _, want := range []string{
			"queue.break_reason_created",
			"queue.break_reason_updated",
			"queue.break_reason_deleted",
			"queue.break_started",
			"queue.break_ended",
		} {
			if !seenActions[want] {
				t.Errorf("missing audit action %q in %v", want, seenActions)
			}
		}
	})
}

// Review test 8 (#693, #689, #690):
//   - forward-targets includes a shared mailbox in an unpublished department
//     without leaking other personal or shared mailboxes in that department, and
//     blocks cross-company shared-box leaks when multi-company mode is turned on;
//   - chat before_id paging never leaks messages from another conversation;
//   - chat.online does not cross companies through a pre-multi-company
//     conversation, is not triggered by impersonating or restricted pre-2FA
//     sockets, and handles a concurrent sign-in burst cleanly;
//   - extension.status respects unpublished departments and multi-company mode.
func TestReview8ForwardTargetsChatPagingLiveStatusAndSignInBurst(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		deptA := ls.department(owner, "Dept A")
		deptB := ls.department(owner, "Dept B")
		owner.do("PATCH", "/api/departments/"+deptA, map[string]any{"published": false}).want(t, 200, "unpublish A")
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": false}).want(t, 200, "unpublish B")

		aliceID := ls.addUser(owner, "alice", deptA, "user")
		carolID := ls.addUser(owner, "carol", deptA, "user")
		bobID := ls.addUser(owner, "bob", deptB, "user")
		daveID := ls.addUser(owner, "dave", deptB, "user")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": deptA, "account_id": aliceID}).want(t, 201, "alice ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Carol", "department_id": deptA, "account_id": carolID}).want(t, 201, "carol ext")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": deptB, "account_id": bobID}).want(t, 201, "bob ext")
		owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Dave", "department_id": deptB, "account_id": daveID}).want(t, 201, "dave ext")

		// Alice in Dept A is made a member of ONE shared mailbox (661) in unpublished Dept B,
		// while Dept B also has personal boxes 301, 302 and another shared mailbox 662.
		owner.do("POST", "/api/voicemail/boxes", map[string]any{
			"number": "661", "name": "Cross Escalations", "department_id": deptB, "members": []string{aliceExt},
		}).want(t, 201, "shared 661")
		owner.do("POST", "/api/voicemail/boxes", map[string]any{
			"number": "662", "name": "Dept B Secret Shared", "department_id": deptB,
		}).want(t, 201, "shared 662")

		alice := ls.login("alice", "alice-password", "192.0.2.171")
		carol := ls.login("carol", "carol-password", "192.0.2.172")
		bob := ls.login("bob", "bob-password", "192.0.2.173")

		// 1. #693: Alice sees 201, 202 and her shared box 661, NEVER 301, 302 or 662 from unpublished Dept B!
		ftNums := func(cl *client) []string {
			items := cl.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "forward-targets").items()
			out := make([]string, 0, len(items))
			for _, it := range items {
				out = append(out, it.(map[string]any)["number"].(string))
			}
			return out
		}
		if got := ftNums(alice); !slices.Equal(got, []string{"201", "202", "661"}) {
			t.Fatalf("alice forward-targets with cross-dept shared box = %v, want [201 202 661]", got)
		}

		// 2. #689: before_id from Bob & Dave's conversation passed into Alice & Carol's conversation never leaks Bob & Dave's messages.
		convA := alice.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": carolID}).want(t, 201, "convA").data()["id"].(string)
		alice.do("POST", "/api/chat/conversations/"+convA+"/messages", map[string]any{"body": "a-msg-1"}).want(t, 201, "a1")
		convB := bob.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": daveID}).want(t, 201, "convB").data()["id"].(string)
		bMsg := bob.do("POST", "/api/chat/conversations/"+convB+"/messages", map[string]any{"body": "b-secret"}).want(t, 201, "b1").data()["id"].(string)

		paged := alice.do("GET", "/api/chat/conversations/"+convA+"/messages?before_id="+bMsg, nil).want(t, 200, "cross before_id").items()
		if len(paged) != 1 || paged[0].(map[string]any)["body"] != "a-msg-1" {
			t.Fatalf("before_id from convB returned unexpected items in convA: %v", paged)
		}
		for _, bad := range []string{"0", "-1", "abc"} {
			if a := alice.do("GET", "/api/chat/conversations/"+convA+"/messages?before_id="+bad, nil); a.status != 400 {
				t.Fatalf("before_id=%s got %d, want 400", bad, a.status)
			}
		}

		// 3. #690: Create a cross-department DM while published in single-company mode, THEN turn on multi-company mode!
		owner.do("PATCH", "/api/departments/"+deptB, map[string]any{"published": true}).want(t, 200, "publish B")
		alice.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": bobID}).want(t, 201, "pre-multi dm")

		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		// In multi-company mode, Alice's forward-targets must ALSO drop Dept B's shared box 661!
		if got := ftNums(alice); !slices.Equal(got, []string{"201", "202"}) {
			t.Fatalf("alice forward-targets in multi-company mode leaked Dept B shared box: %v", got)
		}
		// GET /api/chat/people in multi-company mode returns only Carol (with extension "202"), never Bob.
		people := alice.do("GET", "/api/chat/people", nil).want(t, 200, "alice chat people").items()
		if len(people) != 1 || people[0].(map[string]any)["id"] != carolID || people[0].(map[string]any)["extension"] != "202" {
			t.Fatalf("alice chat people in multi-company mode = %v", people)
		}

		// Open sockets for Carol (Company A) and Bob (Company B).
		carolSock, _ := ls.dial(carol)
		bobSock, _ := ls.dial(bob)
		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 2 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		isOnline := func(accID string, state bool) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				if ev["type"] != live.TypeChatOnline {
					return false
				}
				ch, _ := ev["chat"].(map[string]any)
				return ch != nil && ch["account_id"] == accID && ch["online"] == state
			}
		}

		// Impersonating admin opening a socket as offline Alice must NOT broadcast chat.online: true for Alice!
		imp := ls.login("olivia", ownerPassword, "192.0.2.175")
		imp.stepUp(ownerPassword)
		imp.do("POST", "/api/impersonation/start", map[string]any{"user_id": aliceID, "reason": "Online check"}).want(t, 200, "impersonate alice")
		impSock, _ := ls.dial(imp)
		assertNoLiveEvent(t, carolSock, 300*time.Millisecond, isOnline(aliceID, true), "impersonating admin must not mark alice online")
		impSock.close()

		// Now Alice connects for real: Carol (same company) receives chat.online: true,
		// while Bob (Company B, despite the pre-multi-company chat_members row!) receives NOTHING!
		aliceSock, _ := ls.dial(alice)
		if waitLiveEvent(t, carolSock, 3*time.Second, isOnline(aliceID, true)) == nil {
			t.Fatal("carol did not receive chat.online for alice")
		}
		assertNoLiveEvent(t, bobSock, 350*time.Millisecond, isOnline(aliceID, true), "company B bob on pre-multi-company DM")

		// Alice changes her status -> Carol receives extension.status, Company B Bob receives nothing.
		alice.do("PUT", "/api/extensions/"+aliceExt+"/status", map[string]any{"status": "away", "message": "In review"}).want(t, 200, "set status")
		isStatus := func(ev map[string]any) bool {
			if ev["type"] != live.TypeStatus {
				return false
			}
			st, _ := ev["status"].(map[string]any)
			return st != nil && st["extension_id"] == aliceExt && st["status"] == "away"
		}
		if waitLiveEvent(t, carolSock, 3*time.Second, isStatus) == nil {
			t.Fatal("carol did not receive extension.status")
		}
		assertNoLiveEvent(t, bobSock, 300*time.Millisecond, isStatus, "company B bob on extension.status")
		aliceSock.close()

		// Concurrent sign-in burst of 8 accounts in Company A: none leak to Company B Bob.
		burstIDs := make([]string, 8)
		burstClients := make([]*client, 8)
		for i := range 8 {
			u := "burst" + idString(int64(i))
			burstIDs[i] = ls.addUser(owner, u, deptA, "user")
			burstClients[i] = ls.login(u, u+"-password", "192.0.2.18"+idString(int64(i)))
		}
		var wg sync.WaitGroup
		socks := make([]*sock, 8)
		for i := range 8 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				socks[idx], _ = ls.dial(burstClients[idx])
			}(i)
		}
		wg.Wait()
		seenBurst := map[string]bool{}
		burstDeadline := time.Now().Add(4 * time.Second)
		for len(seenBurst) < len(burstIDs) && time.Now().Before(burstDeadline) {
			frame, closed, reason := next(t, carolSock, 200*time.Millisecond)
			if closed {
				t.Fatalf("carol socket closed during burst (%s)", reason)
			}
			if frame == "" {
				continue
			}
			for _, ev := range unpackLiveEvents(t, frame) {
				if ev["type"] == live.TypeChatOnline {
					if ch, _ := ev["chat"].(map[string]any); ch != nil && ch["online"] == true {
						if aid, _ := ch["account_id"].(string); slices.Contains(burstIDs, aid) {
							seenBurst[aid] = true
						}
					}
				}
			}
		}
		if len(seenBurst) != len(burstIDs) {
			t.Fatalf("carol saw %d/%d burst chat.online events: %v (want %v)", len(seenBurst), len(burstIDs), seenBurst, burstIDs)
		}
		assertNoLiveEvent(t, bobSock, 350*time.Millisecond, func(ev map[string]any) bool {
			return ev["type"] == live.TypeChatOnline
		}, "company B bob during Company A sign-in storm")
		for _, sc := range socks {
			if sc != nil {
				sc.close()
			}
		}
	})
}

// Review test 9 (#724): client_id deduplication cannot read or overwrite
// another author's message in the same conversation or across conversations,
// refuses a former member after removal from a group conversation, and
// resolves a concurrent race of identical sends to a single message row and
// single audit entry on both SQLite and PostgreSQL.
func TestReview9ChatClientIDIsolationRemovalAndConcurrentRace(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := s.department(owner, "Support")

		aliceID := s.addUser(owner, "alice", dept, "user")
		carolID := s.addUser(owner, "carol", dept, "user")
		daveID := s.addUser(owner, "dave", dept, "user")

		alice := s.login("alice", "alice-password", "192.0.2.191")
		carol := s.login("carol", "carol-password", "192.0.2.192")

		conv1 := alice.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": carolID}).want(t, 201, "conv1").data()["id"].(string)
		conv2 := alice.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": daveID}).want(t, 201, "conv2").data()["id"].(string)

		// 1. Alice sends with client_id "shared-cid"; retry with a different body does NOT overwrite her original body.
		m1 := alice.do("POST", "/api/chat/conversations/"+conv1+"/messages", map[string]any{
			"body": "Alice original secret", "client_id": "shared-cid",
		}).want(t, 201, "alice m1").data()
		m1Retry := alice.do("POST", "/api/chat/conversations/"+conv1+"/messages", map[string]any{
			"body": "Attempted overwrite", "client_id": "shared-cid",
		}).want(t, 201, "alice retry").data()
		if m1Retry["id"] != m1["id"] || m1Retry["body"] != "Alice original secret" {
			t.Fatalf("alice retry altered message: %v vs %v", m1Retry, m1)
		}

		// 2. Carol in the same conversation sends with the exact same client_id: creates Carol's own message, never returning or overwriting Alice's.
		carolMsg := carol.do("POST", "/api/chat/conversations/"+conv1+"/messages", map[string]any{
			"body": "Carol distinct message", "client_id": "shared-cid",
		}).want(t, 201, "carol msg").data()
		if carolMsg["id"] == m1["id"] || carolMsg["body"] != "Carol distinct message" {
			t.Fatalf("carol collided with alice's client_id: %v", carolMsg)
		}

		// 3. Alice in conv2 sends with the exact same client_id: creates a distinct message in conv2, never returning conv1's message.
		conv2Msg := alice.do("POST", "/api/chat/conversations/"+conv2+"/messages", map[string]any{
			"body": "Alice in conv2", "client_id": "shared-cid",
		}).want(t, 201, "alice conv2").data()
		if conv2Msg["id"] == m1["id"] || conv2Msg["conversation_id"] != conv2 {
			t.Fatalf("cross-conversation client_id collided: %v", conv2Msg)
		}

		// 4. Group conversation: Carol creates group with Alice and Dave; Alice sends "grp-cid", then leaves/is removed; retrying "grp-cid" must return 404.
		grp := carol.do("POST", "/api/chat/conversations", map[string]any{
			"kind": "group", "title": "Ops", "account_ids": []string{aliceID, daveID},
		}).want(t, 201, "group").data()["id"].(string)
		alice.do("POST", "/api/chat/conversations/"+grp+"/messages", map[string]any{
			"body": "Before leaving", "client_id": "grp-cid",
		}).want(t, 201, "alice group send")
		carol.do("DELETE", "/api/chat/conversations/"+grp+"/members/"+aliceID, nil).want(t, 200, "remove alice from group")
		if a := alice.do("POST", "/api/chat/conversations/"+grp+"/messages", map[string]any{
			"body": "Before leaving", "client_id": "grp-cid",
		}); a.status != 404 {
			t.Fatalf("removed member re-read earlier message via client_id: %d %s", a.status, a.raw)
		}

		// 5. Concurrent race: 8 goroutines send the exact same (conversation, author, client_id) simultaneously.
		const racers = 8
		clients := make([]*client, racers)
		for i := range racers {
			clients[i] = s.login("alice", "alice-password", "192.0.2.20"+idString(int64(i)))
		}
		start := make(chan struct{})
		results := make([]answer, racers)
		var wg sync.WaitGroup
		for i := range racers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				results[idx] = clients[idx].do("POST", "/api/chat/conversations/"+conv1+"/messages", map[string]any{
					"body":      "Concurrent message",
					"client_id": "race-cid-724",
				})
			}(i)
		}
		close(start)
		wg.Wait()

		var msgID string
		for i, res := range results {
			if res.status != 201 {
				t.Fatalf("racer %d status = %d: %s", i, res.status, res.raw)
			}
			gotID := res.data()["id"].(string)
			if msgID == "" {
				msgID = gotID
			} else if gotID != msgID {
				t.Fatalf("racer %d returned distinct message id %s, want %s", i, gotID, msgID)
			}
		}
		var dbRows, auditRows int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM chat_messages WHERE conversation_id = ? AND client_id = 'race-cid-724'`, conv1).Scan(&dbRows); err != nil {
			t.Fatal(err)
		}
		if dbRows != 1 {
			t.Fatalf("concurrent race inserted %d chat_messages rows, want 1", dbRows)
		}
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'chat.message_sent' AND target_id = ?`, msgID).Scan(&auditRows); err != nil {
			t.Fatal(err)
		}
		if auditRows != 1 {
			t.Fatalf("concurrent race wrote %d audit_log rows, want 1", auditRows)
		}
	})
}
