package livepush

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// grants is an account that holds call.view in department 7 only.
func grants(t *testing.T) *access.Grants {
	t.Helper()
	return access.TestGrants(map[int64][]string{7: {"call.view"}})
}

func callIn(id string, dept int64, exts ...string) *live.Message {
	return &live.Message{Type: live.TypeCallStarted, Call: &live.Call{ID: id},
		Audience: live.Audience{Permission: "call.view", Department: dept, Extensions: exts}}
}

func TestSeesByPermissionDepartmentOrOwnExtension(t *testing.T) {
	g := grants(t)
	g.AccountID = 42
	cases := []struct {
		name string
		a    live.Audience
		ext  string
		want bool
	}{
		{"own department", live.Audience{Permission: "call.view", Department: 7}, "", true},
		{"other department", live.Audience{Permission: "call.view", Department: 8}, "", false},
		{"other department, own extension", live.Audience{Permission: "call.view", Department: 8, Extensions: []string{"5"}}, "5", true},
		{"other department, someone else's extension", live.Audience{Permission: "call.view", Department: 8, Extensions: []string{"6"}}, "5", false},
		{"no department", live.Audience{Permission: "call.view"}, "", false},
		{"one of the departments", live.Audience{Permission: "call.view", Department: 8, Departments: []int64{9, 7}}, "", true},
		{"none of the departments", live.Audience{Permission: "call.view", Department: 7, Departments: []int64{8, 9}}, "", false},
		{"one of the departments, not held", live.Audience{Permission: "trunk.view", Departments: []int64{7}}, "", false},
		{"everyone", live.Audience{}, "", true},
		{"one of the accounts", live.Audience{Accounts: []int64{3, 42}}, "", true},
		{"none of the accounts", live.Audience{Accounts: []int64{3, 4}}, "", false},
		{"not one of the accounts, but the permission", live.Audience{Permission: "call.view", Department: 7, Accounts: []int64{3}}, "", true},
		{"one of the accounts, without the permission", live.Audience{Permission: "chat.edit", Department: 7, Accounts: []int64{42}}, "", true},
		{"member department match", live.Audience{Permission: "presence.view", Department: 8, MemberDepartments: []int64{7}}, "", true},
		{"member department mismatch", live.Audience{Permission: "presence.view", Department: 8, MemberDepartments: []int64{8}}, "", false},
		{"published department", live.Audience{Permission: "presence.view", Department: 8, PublishedDepartment: true}, "", true},
		{"excluded self account", live.Audience{PublishedDepartment: true, MemberDepartments: []int64{7}, Accounts: []int64{42}, ExcludeAccount: 42}, "", false},
		{"empty audience with exclude is not broadcast", live.Audience{ExcludeAccount: 9}, "", false},
		{"reached by the feature's rule", live.Audience{Reach: func(g live.Granter) bool { return g.HasIn("call.view", 7) }}, "", true},
		{"not reached, no account: not broadcast", live.Audience{Reach: func(live.Granter) bool { return false }}, "", false},
		{"not reached, one of the accounts", live.Audience{Accounts: []int64{42}, Reach: func(live.Granter) bool { return false }}, "", true},
		{"left the call, sees the department's calls", live.Audience{Extensions: []string{"5"}, UnlessPermission: "call.view", Department: 7}, "5", false},
		{"left the call, not the department's calls", live.Audience{Extensions: []string{"5"}, UnlessPermission: "call.view", Department: 8}, "5", true},
	}
	for _, c := range cases {
		if got := Sees(c.a, g, c.ext); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	restricted := &access.Grants{AccountID: 99, Restricted: true}
	if Sees(live.Audience{PublishedDepartment: true}, restricted, "5") {
		t.Error("restricted socket saw published department")
	}
	if Sees(live.Audience{MemberDepartments: []int64{7}}, restricted, "5") {
		t.Error("restricted socket saw member department")
	}
	if Sees(live.Audience{Accounts: []int64{99}}, restricted, "5") {
		t.Error("restricted socket saw own-account message before second-factor enrolment")
	}
	if Sees(live.Audience{Reach: func(live.Granter) bool { return true }}, restricted, "5") {
		t.Error("restricted socket was reached by a feature's rule")
	}
	if Sees(live.Audience{Extensions: []string{"5"}}, restricted, "5") {
		t.Error("restricted socket saw own-extension message before second-factor enrolment")
	}
	if !Sees(live.Audience{}, restricted, "5") {
		t.Error("restricted socket did not see broadcast")
	}
	if Sees(live.Audience{Permission: "call.view", Department: 7}, nil, "") {
		t.Error("no grants see a call")
	}
}

type sent struct{ frames []string }

func (s *sent) send(b []byte) { s.frames = append(s.frames, string(b)) }

func newClient(t *testing.T, ext string) (*client, *sent) {
	out := &sent{}
	return &client{send: out.send, grants: grants(t), extension: ext}, out
}

func TestOneFramePerFlushWithTheNewestOfEachThing(t *testing.T) {
	s := New(Options{MaxBatch: 10})
	c, out := newClient(t, "")
	s.add(c)
	first := callIn("c1", 7)
	s.Handle(first)
	later := callIn("c1", 7)
	later.Type = live.TypeCallAnswered
	s.Handle(later)
	s.Handle(callIn("c2", 8)) // another department: not for this socket
	s.Flush()
	if len(out.frames) != 1 {
		t.Fatalf("frames %v", out.frames)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out.frames[0]), &m); err != nil || m["type"] != live.TypeCallAnswered {
		t.Errorf("frame %s", out.frames[0])
	}
	s.Flush()
	if len(out.frames) != 1 {
		t.Errorf("a flush with nothing waiting sent %v", out.frames[1:])
	}
	s.Handle(callIn("c3", 7))
	s.Handle(callIn("c4", 7))
	s.Flush()
	var batch struct {
		Type   string           `json:"type"`
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal([]byte(out.frames[1]), &batch); err != nil || batch.Type != TypeBatch || len(batch.Events) != 2 {
		t.Errorf("batch %s", out.frames[1])
	}
	if s.Stats().Frames != 2 {
		t.Errorf("stats %+v", s.Stats())
	}
}

func TestTooManyThingsAtOnceBecomeOneResync(t *testing.T) {
	s := New(Options{MaxBatch: 3})
	c, out := newClient(t, "")
	s.add(c)
	for _, id := range []string{"a", "b", "c", "d"} {
		s.Handle(callIn(id, 7))
	}
	s.Flush()
	if len(out.frames) != 1 || !strings.Contains(out.frames[0], `"resync"`) {
		t.Fatalf("frames %v", out.frames)
	}
	s.resyncAll()
	s.Flush()
	if len(out.frames) != 2 || !strings.Contains(out.frames[1], `"resync"`) {
		t.Errorf("after lost messages: %v", out.frames)
	}
}

func TestAChangedPermissionChangesWhatTheSocketGets(t *testing.T) {
	s := New(Options{})
	c, out := newClient(t, "")
	s.add(c)
	c.set(access.TestGrants(map[int64][]string{8: {"call.view"}}), "")
	s.Handle(callIn("c1", 7))
	s.Flush()
	if len(out.frames) != 0 {
		t.Errorf("a call of department 7 after losing it: %v", out.frames)
	}
	c.set(access.TestGrants(nil), "42")
	s.Handle(callIn("c2", 7, "42"))
	s.Flush()
	if len(out.frames) != 1 {
		t.Errorf("a call of one's own extension without a permission: %v", out.frames)
	}
	s.remove(c)
	s.Handle(callIn("c3", 7, "42"))
	s.Flush()
	if len(out.frames) != 1 || s.Clients() != 0 {
		t.Errorf("a closed socket still gets messages: %v", out.frames)
	}
}

func TestConnectedNamesTheAccountsWithASocket(t *testing.T) {
	s := New(Options{})
	c, _ := newClient(t, "")
	c.grants.AccountID = 42
	s.add(c)
	if !s.Connected(42) || s.Connected(43) {
		t.Errorf("connected: 42 %v, 43 %v", s.Connected(42), s.Connected(43))
	}
	s.remove(c)
	if s.Connected(42) {
		t.Error("an account whose socket closed is still connected")
	}

	// Restricted pre-2FA and impersonating sockets must not mark the account online.
	restr, _ := newClient(t, "5")
	restr.grants = &access.Grants{AccountID: 55, Restricted: true}
	s.add(restr)
	if s.Connected(55) {
		t.Error("restricted pre-2FA socket marked account connected")
	}
	s.remove(restr)

	imp, _ := newClient(t, "5")
	imp.grants.AccountID = 56
	imp.impersonating = true
	s.add(imp)
	if s.Connected(56) {
		t.Error("impersonating admin socket marked target account connected")
	}
	s.remove(imp)
}

func TestRestrictedSocketReceivesNoForShapedOrAccountMessages(t *testing.T) {
	s := New(Options{})
	out := &sent{}
	c := &client{
		send:      out.send,
		grants:    &access.Grants{AccountID: 77, Restricted: true},
		extension: "201",
	}
	s.add(c)
	logged := true
	s.Handle(&live.Message{
		Type: live.TypeQueue,
		For: func(_ bool, ext string) *live.Message {
			if ext != "201" {
				return nil
			}
			return &live.Message{
				Type:  live.TypeQueue,
				Queue: &live.Queue{ID: "9", Waiting: 2, LoggedIn: &logged, State: "available"},
			}
		},
	})
	s.Handle(&live.Message{
		Type:        live.TypeCallsMissedSeen,
		MissedCalls: &live.MissedCalls{Unseen: 0},
		Audience:    live.Audience{Accounts: []int64{77}},
	})
	s.Handle(&live.Message{
		Type:      live.TypeVoicemailMessageCreated,
		Voicemail: &live.Voicemail{BoxID: "1", DepartmentID: "7", NewMessages: 1, TotalMessages: 1},
		Audience:  live.Audience{Extensions: []string{"201"}},
	})
	s.Flush()
	if len(out.frames) != 0 {
		t.Fatalf("restricted socket received protected messages: %v", out.frames)
	}
}

func TestOnOnlineBatchCoalescesSignInStormAndFlaps(t *testing.T) {
	var mu sync.Mutex
	var batches int
	seen := map[int64]bool{}
	blockFirst := make(chan struct{})
	firstEntered := make(chan struct{})
	var once sync.Once

	s := New(Options{
		OnOnlineBatch: func(tr map[int64]bool) {
			once.Do(func() {
				close(firstEntered)
				<-blockFirst
			})
			mu.Lock()
			batches++
			for id, online := range tr {
				seen[id] = online
			}
			mu.Unlock()
		},
	})

	// First connect triggers drainOnline and blocks inside OnOnlineBatch while a burst arrives.
	c1, _ := newClient(t, "")
	c1.grants.AccountID = 1
	s.add(c1)
	<-firstEntered

	// While batch 1 is running, 30 accounts sign in concurrently and account 999 flaps 0->1->0.
	var wg sync.WaitGroup
	clients := make([]*client, 30)
	for i := range 30 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cl, _ := newClient(t, "")
			cl.grants.AccountID = int64(100 + idx)
			clients[idx] = cl
			s.add(cl)
		}(i)
	}
	wg.Wait()

	flap, _ := newClient(t, "")
	flap.grants.AccountID = 999
	s.add(flap)
	s.remove(flap)

	close(blockFirst)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(seen) == 31
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 31 {
		t.Fatalf("seen online accounts = %d, want 31 (%v)", len(seen), seen)
	}
	if _, leakedFlap := seen[999]; leakedFlap {
		t.Fatalf("0->1->0 flap published transition for 999: %v", seen)
	}
	if batches > 3 {
		t.Fatalf("30 concurrent sign-ins were not coalesced: %d batches", batches)
	}
}

// An admin who is signed in as somebody gets no word of their voicemail
// messages and chats, and everything else as before.
func TestAnAdminSignedInAsSomebodyGetsNoWordOfMessages(t *testing.T) {
	for typ, held := range map[string]bool{
		live.TypeChatMessage: true, live.TypeChatConversation: true, live.TypeChatRead: true, live.TypeChatTyping: true,
		live.TypeVoicemailMessageCreated: true, live.TypeVoicemailMessageUpdated: true, live.TypeVoicemailMessageDeleted: true,
		live.TypeVoicemailBoxUpdated: false, live.TypeStatus: false, live.TypeForwarding: false,
	} {
		for _, impersonating := range []bool{false, true} {
			c, _ := newClient(t, "5")
			c.impersonating = impersonating
			c.queue(&live.Message{Type: typ, Audience: live.Audience{Extensions: []string{"5"}}})
			if got, want := c.frame(10) != nil, !(held && impersonating); got != want {
				t.Errorf("%s, an admin signed in as the person %v: sent %v, want %v", typ, impersonating, got, want)
			}
		}
	}
}
