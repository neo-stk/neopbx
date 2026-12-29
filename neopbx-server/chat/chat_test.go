package chat

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	_ "github.com/neodeskapp/neopbx/neopbx-server/ringgroups" // the ring_group destination kind
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// notifier records pushes; online accounts get none.
type notifier struct {
	mu     sync.Mutex
	online map[int64]bool
	pushed []int64
}

func (n *notifier) Online(a int64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.online[a]
}

func (n *notifier) Push(_ context.Context, accounts, _ []int64, _ string, _ time.Time) {
	n.mu.Lock()
	n.pushed = append(n.pushed, accounts...)
	n.mu.Unlock()
}

func (n *notifier) take() []int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.pushed
	n.pushed = nil
	slices.Sort(out)
	return out
}

// fakeChannel is an SMS channel that keeps what it sends.
type fakeChannel struct {
	mu    sync.Mutex
	ready bool
	sent  []channel.Outbound
	fail  error
	n     int
}

func (f *fakeChannel) Name() string               { return ChannelSMS }
func (f *fakeChannel) Ready(context.Context) bool { return f.ready }
func (f *fakeChannel) Send(_ context.Context, m channel.Outbound) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return "", f.fail
	}
	f.n++
	f.sent = append(f.sent, m)
	return "p-" + idText(int64(f.n)), nil
}

type world struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	s     *Service
	clock *clock
	note  *notifier
	ch    *fakeChannel
	bus   *events.Bus

	main, support int64
}

var act = auditlog.Actor{Via: auditlog.ViaSystem}

func newWorld(t *testing.T, db *store.DB) *world {
	t.Helper()
	w := &world{t: t, ctx: context.Background(), db: db, clock: &clock{t: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)},
		note: &notifier{online: map[int64]bool{}}, ch: &fakeChannel{ready: true}, bus: events.NewBus()}
	var err error
	if w.main, err = access.DefaultDepartment(w.ctx, db); err != nil {
		t.Fatal(err)
	}
	w.tx(func(tx *store.Tx) error {
		w.support, err = access.CreateDepartment(w.ctx, tx, access.Department{Name: "Support"})
		return err
	})
	reg := channel.NewRegistry()
	reg.Add(w.ch)
	w.s = New(Options{DB: db, Bus: w.bus, FilesDir: t.TempDir(), Channels: reg, Notifier: w.note, Now: w.clock.now})
	return w
}

func (w *world) tx(fn func(tx *store.Tx) error) {
	w.t.Helper()
	if err := w.db.InTx(w.ctx, fn); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) account(name string, dept int64, role string) int64 {
	w.t.Helper()
	var id int64
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		var err error
		first := strings.ToUpper(name[:1]) + name[1:]
		if id, err = tx.Insert(w.ctx, `INSERT INTO accounts (username, first_name, last_name, email, created_at, updated_at) VALUES (?, ?, 'Test', ?, ?, ?)`,
			name, first, name+"@fernhill.example", now, now); err != nil {
			return err
		}
		_, err = tx.Exec(w.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, ?, ?)`, id, dept, role, now)
		return err
	})
	return id
}

func (w *world) extension(number string, dept, account int64) int64 {
	w.t.Helper()
	var id int64
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		var err error
		id, err = tx.Insert(w.ctx, `INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			number, dept, account, "Ext "+number, now, now)
		return err
	})
	return id
}

func (w *world) viewer(account int64) Viewer {
	w.t.Helper()
	g, err := access.Load(w.ctx, w.db, account)
	if err != nil {
		w.t.Fatal(err)
	}
	v, err := ViewerOf(w.ctx, w.db, account, g)
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

// must answers v, and fails the test (by a panic, which names the line)
// on an error.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func wantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: %v, want %v", what, err, want)
	}
}

func ids(list []Conversation) []string {
	var out []string
	for _, c := range list {
		out = append(out, c.Kind+":"+c.Title)
	}
	return out
}

func TestTeamConversationsArePrivateToTheirMembers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user")
		av, bv, cv := w.viewer(ada), w.viewer(ben), w.viewer(carl)
		c, created := func() (Conversation, bool) {
			c, created, err := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
			return must(c, err), created
		}()
		if !created || c.Title != "Ben Test" || c.Peer == nil || c.Peer.Username != "ben" {
			t.Fatalf("the direct conversation %+v", c)
		}
		again, created, err := w.s.Create(w.ctx, bv, act, CreateInput{Kind: KindDirect, AccountID: idText(ada)})
		if err != nil || created || again.ID != c.ID {
			t.Errorf("ben's direct conversation with ada is another one: %v %v %v", again.ID, created, err)
		}
		cid := mustID(c.ID)
		m := must(w.s.Send(w.ctx, av, act, cid, SendInput{Body: "Hello @ben"}))
		if m.Body != "Hello @ben" || len(m.Mentions) != 1 || m.Mentions[0].Username != "ben" {
			t.Errorf("the message %+v", m)
		}
		// Carl reads neither the list entry nor the conversation.
		list, _ := must2(t, w.s.List, w.ctx, cv)
		for _, x := range list {
			if x.ID == c.ID {
				t.Error("carl lists ada's conversation with ben")
			}
		}
		_, err = w.s.Get(w.ctx, cv, cid)
		wantErr(t, "carl reads", err, ErrNotFound)
		_, err = w.s.Send(w.ctx, cv, act, cid, SendInput{Body: "me too"})
		wantErr(t, "carl writes", err, ErrNotFound)
		_, err = w.s.Messages(w.ctx, cv, cid, 0, 0, 50)
		wantErr(t, "carl reads the messages", err, ErrNotFound)
		_, err = w.s.Edit(w.ctx, cv, act, mustID(m.ID), "changed")
		wantErr(t, "carl edits", err, ErrMessageNotFound)
		// Ben has one unread message, until he reads it.
		got := must(w.s.Get(w.ctx, bv, cid))
		if got.UnreadCount != 1 {
			t.Errorf("ben's unread count %d", got.UnreadCount)
		}
		if mark := must(w.s.MarkRead(w.ctx, bv, cid, 0)); mark != m.ID {
			t.Errorf("the read mark %s, want %s", mark, m.ID)
		}
		if got := must(w.s.Get(w.ctx, bv, cid)); got.UnreadCount != 0 {
			t.Errorf("ben's unread count after reading %d", got.UnreadCount)
		}
		// A read mark never moves back.
		if mark := must(w.s.MarkRead(w.ctx, bv, cid, 1)); mark != m.ID {
			t.Errorf("the read mark moved back to %s", mark)
		}
		// Self and unknown people are refused.
		_, _, err = w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(ada)})
		wantErr(t, "a conversation with oneself", err, ErrSelf)
		_, _, err = w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: "999999"})
		wantErr(t, "a conversation with nobody", err, ErrPersonNotFound)
	})
}

func must2(t *testing.T, list func(context.Context, Viewer, Filter, int, int) ([]Conversation, int, error), ctx context.Context, v Viewer) ([]Conversation, int) {
	t.Helper()
	out, n, err := list(ctx, v, Filter{}, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	return out, n
}

func TestNobodyChatsAcrossCompanies(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, mira := w.account("ada", w.main, "user"), w.account("mira", w.support, "user")
		if _, err := db.Exec(w.ctx, `UPDATE departments SET published = 1`); err != nil {
			t.Fatal(err)
		}
		// One company: a published department is in reach.
		if _, _, err := w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindDirect, AccountID: idText(mira)}); err != nil {
			t.Fatalf("one company: %v", err)
		}
		if err := db.SetConfig(w.ctx, "accounts.multi_company", "1"); err != nil {
			t.Fatal(err)
		}
		av := w.viewer(ada)
		if !av.MultiCompany {
			t.Fatal("the mode did not switch")
		}
		_, _, err := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(mira)})
		wantErr(t, "a direct conversation across companies", err, ErrPersonNotFound)
		_, _, err = w.s.Create(w.ctx, av, act, CreateInput{Kind: KindGroup, Title: "Both", AccountIDs: []string{idText(mira)}})
		wantErr(t, "a group across companies", err, ErrPersonNotFound)
		// A system role reaches both, and still cannot join them in a group.
		boss := w.account("boss", w.main, "user")
		if _, err := db.Exec(w.ctx, `UPDATE accounts SET system_role = 'system_admin' WHERE id = ?`, boss); err != nil {
			t.Fatal(err)
		}
		_, _, err = w.s.Create(w.ctx, w.viewer(boss), act, CreateInput{Kind: KindGroup, Title: "Both", AccountIDs: []string{idText(ada), idText(mira)}})
		wantErr(t, "a system admin's group across companies", err, ErrCrossesCompanies)
	})
}

func TestGroupRolesDecideWhoManagesTheGroup(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl, dora := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user"), w.account("dora", w.main, "user")
		av, bv, cv := w.viewer(ada), w.viewer(ben), w.viewer(carl)
		g, _, err := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindGroup, Title: " Project Elbe ", AccountIDs: []string{idText(ben), idText(carl)}})
		if err != nil {
			t.Fatal(err)
		}
		gid := mustID(g.ID)
		if g.Title != "Project Elbe" || g.Role != RoleOwner || g.MemberCount != 3 || !g.Can.Manage || !g.Can.Delete {
			t.Errorf("the group %+v", g)
		}
		// A member may not add, rename or delete.
		_, err = w.s.AddMember(w.ctx, bv, act, gid, idText(dora))
		wantErr(t, "a member adds", err, ErrForbidden)
		title := "Mine"
		_, err = w.s.Update(w.ctx, bv, act, gid, UpdateInput{Title: &title})
		wantErr(t, "a member renames", err, ErrForbidden)
		wantErr(t, "a member deletes", w.s.Delete(w.ctx, bv, act, gid), ErrForbidden)
		// The owner makes ben an admin; ben adds dora and removes carl, not ada.
		must(w.s.SetMemberRole(w.ctx, av, act, gid, idText(ben), RoleAdmin))
		must(w.s.AddMember(w.ctx, bv, act, gid, idText(dora)))
		if err := w.s.RemoveMember(w.ctx, bv, act, gid, idText(carl)); err != nil {
			t.Fatalf("an admin removes a member: %v", err)
		}
		wantErr(t, "an admin removes the owner", w.s.RemoveMember(w.ctx, bv, act, gid, idText(ada)), ErrForbidden)
		_, err = w.s.Get(w.ctx, cv, gid)
		wantErr(t, "a removed member reads", err, ErrNotFound)
		// The owner leaves only after handing the group on.
		wantErr(t, "the owner leaves", w.s.RemoveMember(w.ctx, av, act, gid, idText(ada)), ErrLastOwner)
		must(w.s.SetMemberRole(w.ctx, av, act, gid, idText(ben), RoleOwner))
		if got := must(w.s.Get(w.ctx, av, gid)); got.Role != RoleAdmin {
			t.Errorf("the old owner is %q", got.Role)
		}
		if err := w.s.RemoveMember(w.ctx, av, act, gid, idText(ada)); err != nil {
			t.Errorf("ada leaves: %v", err)
		}
		members := must(w.s.Members(w.ctx, bv, gid))
		var names []string
		for _, m := range members {
			names = append(names, m.Username+"="+m.Role)
		}
		if strings.Join(names, ",") != "ben=owner,dora=member" {
			t.Errorf("the members %v", names)
		}
		// Every change left a line of the system.
		page := must(w.s.Messages(w.ctx, bv, gid, 0, 0, 50))
		var codes []string
		for _, m := range page.Items {
			if m.System != nil {
				codes = append(codes, m.System.Code)
			}
		}
		if strings.Join(codes, ",") != "group_created,member_role_admin,member_added,member_removed,member_role_owner,member_left" {
			t.Errorf("the lines %v", codes)
		}
	})
}

func TestTheDepartmentConversationFollowsMemberships(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, mira := w.account("ada", w.main, "user"), w.account("mira", w.support, "user")
		av, mv := w.viewer(ada), w.viewer(mira)
		list, _ := must2(t, w.s.List, w.ctx, av)
		if len(list) != 1 || list[0].Kind != KindDepartment {
			t.Fatalf("ada's list %v", ids(list))
		}
		dept := mustID(list[0].ID)
		must(w.s.Send(w.ctx, av, act, dept, SendInput{Body: "Coffee is ready"}))
		_, err := w.s.Get(w.ctx, mv, dept)
		wantErr(t, "a member of another department reads", err, ErrNotFound)
		// Mira joins the department and reads it.
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`,
				mira, w.main, store.TimeValue(w.clock.now()))
			return err
		})
		if got := must(w.s.Get(w.ctx, w.viewer(mira), dept)); got.UnreadCount != 1 || got.LastMessage == nil || got.LastMessage.Text != "Coffee is ready" {
			t.Errorf("mira's view %+v", got)
		}
	})
}

func TestTheAuthorEditsWithinTheWindowAndModeratorsDelete(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user")
		av, bv, cv := w.viewer(ada), w.viewer(ben), w.viewer(carl)
		g, _, _ := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindGroup, Title: "Team", AccountIDs: []string{idText(ben), idText(carl)}})
		gid := mustID(g.ID)
		mb := must(w.s.Send(w.ctx, bv, act, gid, SendInput{Body: "draft"}))
		if mb.EditableUntil == nil || !mb.EditableUntil.Equal(w.clock.now().Add(DefaultEditMinutes*time.Minute)) {
			t.Errorf("editable until %v", mb.EditableUntil)
		}
		edited := must(w.s.Edit(w.ctx, bv, act, mustID(mb.ID), " final "))
		if edited.Body != "final" || edited.EditedAt == nil {
			t.Errorf("the edit %+v", edited)
		}
		_, err := w.s.Edit(w.ctx, cv, act, mustID(mb.ID), "carl's words")
		wantErr(t, "someone else edits", err, ErrNotEditable)
		w.clock.add(DefaultEditMinutes*time.Minute + time.Second)
		_, err = w.s.Edit(w.ctx, bv, act, mustID(mb.ID), "too late")
		wantErr(t, "an edit after the window", err, ErrEditWindow)
		// Carl, a member, may not delete ben's message; ada, the owner, may.
		_, err = w.s.DeleteMessage(w.ctx, cv, act, mustID(mb.ID))
		wantErr(t, "a member deletes another's message", err, ErrForbidden)
		del := must(w.s.DeleteMessage(w.ctx, av, act, mustID(mb.ID)))
		if !del.Deleted || del.Body != "" || del.EditableUntil != nil {
			t.Errorf("the deleted message %+v", del)
		}
		// Ben deletes his own at any time.
		mine := must(w.s.Send(w.ctx, bv, act, gid, SendInput{Body: "oops"}))
		w.clock.add(48 * time.Hour)
		if _, err := w.s.DeleteMessage(w.ctx, bv, act, mustID(mine.ID)); err != nil {
			t.Errorf("ben deletes his own message: %v", err)
		}
		// Replies point into the same conversation only.
		other, _, _ := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		elsewhere := must(w.s.Send(w.ctx, av, act, mustID(other.ID), SendInput{Body: "private"}))
		_, err = w.s.Send(w.ctx, av, act, gid, SendInput{Body: "re", ReplyToID: elsewhere.ID})
		wantErr(t, "a reply to another conversation's message", err, ErrReplyInvalid)
		q := must(w.s.Send(w.ctx, av, act, gid, SendInput{Body: "Who has the keys?"}))
		r := must(w.s.Send(w.ctx, bv, act, gid, SendInput{Body: "I do", ReplyToID: q.ID}))
		if r.ReplyTo == nil || r.ReplyTo.Preview != "Who has the keys?" || r.ReplyTo.AuthorName != "Ada Test" {
			t.Errorf("the reply %+v", r.ReplyTo)
		}
		_, err = w.s.Send(w.ctx, av, act, gid, SendInput{Body: strings.Repeat("x", MaxBodyRunes+1)})
		wantErr(t, "a text too long", err, ErrBodyTooLong)
		_, err = w.s.Send(w.ctx, av, act, gid, SendInput{Body: "   "})
		wantErr(t, "an empty message", err, ErrBodyEmpty)
	})
}

func TestNotificationsGoToReadersWithoutATabUnlessTheyMuted(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl, dora := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user"), w.account("dora", w.main, "user")
		av := w.viewer(ada)
		g, _, _ := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindGroup, Title: "Team", AccountIDs: []string{idText(ben), idText(carl), idText(dora)}})
		gid := mustID(g.ID)
		w.note.online[ben] = true
		muted := true
		must(w.s.Update(w.ctx, w.viewer(carl), act, gid, UpdateInput{Muted: &muted}))
		must(w.s.Update(w.ctx, w.viewer(dora), act, gid, UpdateInput{Muted: &muted}))
		w.note.take()
		must(w.s.Send(w.ctx, av, act, gid, SendInput{Body: "Lunch?"}))
		if got := w.note.take(); len(got) != 0 {
			t.Errorf("pushed to %v: ben has a tab open, carl and dora muted", got)
		}
		must(w.s.Send(w.ctx, av, act, gid, SendInput{Body: "@dora are you in?"}))
		if got := w.note.take(); !slices.Equal(got, []int64{dora}) {
			t.Errorf("pushed to %v, want dora, whom it names", got)
		}
		w.note.online[ben] = false
		must(w.s.Send(w.ctx, av, act, gid, SendInput{Body: "Ben?"}))
		if got := w.note.take(); !slices.Equal(got, []int64{ben}) {
			t.Errorf("pushed to %v, want ben", got)
		}
	})
}

func TestLiveEventsReachOnlyTheConversationsReaders(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben := w.account("ada", w.main, "user"), w.account("ben", w.main, "user")
		sub := w.bus.SubscribeBuffered(live.BusType, 64)
		defer w.bus.Unsubscribe(sub)
		c, _, _ := w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		must(w.s.Send(w.ctx, w.viewer(ada), act, mustID(c.ID), SendInput{Body: "Hi", ClientID: "c-1"}))
		if err := w.s.Typing(w.ctx, w.viewer(ben), mustID(c.ID)); err != nil {
			t.Fatal(err)
		}
		var got []string
		deadline := time.After(5 * time.Second)
		for len(got) < 3 {
			select {
			case ev := <-sub.Ch:
				m := ev.Payload.(*live.Message)
				got = append(got, m.Type)
				switch m.Type {
				case live.TypeChatMessage:
					if !slices.Equal(m.Audience.Accounts, []int64{ada, ben}) || m.Audience.Permission != "" || !strings.Contains(string(m.Chat.Message), `"client_id":"c-1"`) {
						t.Errorf("the message event %+v %s", m.Audience, m.Chat.Message)
					}
				case live.TypeChatTyping:
					if !slices.Equal(m.Audience.Accounts, []int64{ada}) || m.Chat.Name != "Ben Test" {
						t.Errorf("typing goes to %v, named %q", m.Audience.Accounts, m.Chat.Name)
					}
				}
			case <-deadline:
				t.Fatalf("events %v", got)
			}
		}
		if !slices.Equal(got, []string{live.TypeChatConversation, live.TypeChatMessage, live.TypeChatTyping}) {
			t.Errorf("events %v", got)
		}
		// Typing twice at once goes out once.
		if err := w.s.Typing(w.ctx, w.viewer(ben), mustID(c.ID)); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-sub.Ch:
			t.Errorf("a second typing event %v", ev.Payload)
		case <-time.After(50 * time.Millisecond):
		}
	})
}

// smsWorld has a trunk with a DID that takes SMS for a ring group of ben
// and carl; mia supervises (manager), ada is a user without an extension.
type smsWorld struct {
	*world
	ben, carl, mia, dan int64
	number              int64
	ringGroup           int64
	benExt, carlExt     int64
}

const ourNumber = "+493023125005"

func newSMSWorld(t *testing.T, db *store.DB) *smsWorld {
	w := &smsWorld{world: newWorld(t, db)}
	w.ben, w.carl, w.mia = w.account("ben", w.main, "user"), w.account("carl", w.main, "user"), w.account("mia", w.main, "manager")
	w.dan = w.account("dan", w.main, "user")
	w.benExt, w.carlExt = w.extension("201", w.main, w.ben), w.extension("202", w.main, w.carl)
	w.extension("203", w.main, w.dan)
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		trunk, err := tx.Insert(w.ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('Main line', ?, ?)`, now, now)
		if err != nil {
			return err
		}
		did, err := tx.Insert(w.ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			ourNumber, trunk, w.main, now, now)
		if err != nil {
			return err
		}
		if w.ringGroup, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '600', 'Support line', ?, ?)`,
			w.main, now, now); err != nil {
			return err
		}
		for i, x := range []int64{w.benExt, w.carlExt} {
			if _, err := tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, ?)`, w.ringGroup, x, i); err != nil {
				return err
			}
		}
		_ = did
		return nil
	})
	var did int64
	if err := db.QueryRow(w.ctx, `SELECT id FROM dids WHERE number = ?`, ourNumber).Scan(&did); err != nil {
		t.Fatal(err)
	}
	didID := idText(did)
	n, err := w.s.CreateSMSNumber(w.ctx, w.viewer(w.mia), act, SMSNumberInput{DIDID: &didID,
		Destination: calling.DestPatch{Set: true, Value: &calling.Destination{Kind: "ring_group", ID: idText(w.ringGroup)}}})
	if err != nil {
		t.Fatal(err)
	}
	w.number = mustID(n.ID)
	if n.Number != ourNumber || n.DestinationName != "600 Support line" {
		t.Errorf("the SMS number %+v", n)
	}
	return w
}

func (w *smsWorld) inbound(from, text string) {
	w.t.Helper()
	if err := w.s.Receive(w.ctx, channel.Inbound{Channel: ChannelSMS, To: "493023125005", From: channel.Identity{Address: from}, Text: text}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *smsWorld) only(v Viewer, show string) []Conversation {
	w.t.Helper()
	list, _, err := w.s.List(w.ctx, v, Filter{Show: show}, 50, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

func TestAnSMSNumberCanLoseItsDestination(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		mv := w.viewer(w.mia)
		// change sends a PATCH's body as it comes in
		change := func(body string) SMSNumber {
			var in SMSNumberInput
			if err := json.Unmarshal([]byte(body), &in); err != nil {
				t.Fatal(err)
			}
			return must(w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, in))
		}
		if n := change(`{"enabled":true}`); n.Destination == nil {
			t.Error("a change without the member cleared the destination")
		}
		if n := change(`{"destination":null}`); n.Destination != nil {
			t.Errorf("null left the destination %+v", n.Destination)
		}
		w.inbound("493023125831", "Is my order ready?")
		if got := w.only(w.viewer(w.ben), "waiting"); len(got) != 0 {
			t.Errorf("the ring group still gets %v", ids(got))
		}
	})
}

func TestAnSMSWaitsForTheRingGroupAndTheFirstAnswerTakesIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv, cv, mv, dv := w.viewer(w.ben), w.viewer(w.carl), w.viewer(w.mia), w.viewer(w.dan)
		w.inbound("493023125831", "Is my order ready?")
		for name, v := range map[string]Viewer{"ben": bv, "carl": cv, "mia": mv} {
			list := w.only(v, "waiting")
			if len(list) != 1 || list[0].Title != "+493023125831" || list[0].State != StateWaiting || list[0].DestinationName != "600 Support line" {
				t.Fatalf("%s's waiting list %+v", name, list)
			}
		}
		if got := w.only(dv, "waiting"); len(got) != 0 {
			t.Errorf("dan, outside the ring group, sees %v", ids(got))
		}
		id := mustID(w.only(bv, "waiting")[0].ID)
		if _, err := w.s.Get(w.ctx, dv, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("dan reads it: %v", err)
		}
		// A second message of the same person goes into the same conversation.
		w.inbound("+493023125831", "Order 4711")
		if got := must(w.s.Get(w.ctx, cv, id)); got.UnreadCount != 2 {
			t.Errorf("carl's unread count %d", got.UnreadCount)
		}
		// Ben answers first and takes it; carl loses it, mia keeps seeing it.
		m := must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Yes, it is."}))
		if m.Direction != DirectionOut || m.Delivery != DeliveryQueued {
			t.Errorf("the answer %+v", m)
		}
		_, err := w.s.Get(w.ctx, cv, id)
		wantErr(t, "carl after ben took it", err, ErrNotFound)
		got := must(w.s.Get(w.ctx, mv, id))
		if got.Assignee == nil || got.Assignee.Username != "ben" || got.State != StateActive || !got.Can.Transfer {
			t.Errorf("mia's view %+v", got)
		}
		_, err = w.s.Take(w.ctx, cv, act, id)
		wantErr(t, "carl takes it", err, ErrNotFound)
		// The outbox hands it to the channel from the DID's number.
		if n := must(w.s.SendQueued(w.ctx)); n != 1 {
			t.Fatalf("sent %d", n)
		}
		if len(w.ch.sent) != 1 || w.ch.sent[0].From != ourNumber || w.ch.sent[0].To.Address != "+493023125831" || w.ch.sent[0].Text != "Yes, it is." {
			t.Errorf("the channel got %+v", w.ch.sent)
		}
		if err := w.s.Status(w.ctx, channel.Status{Channel: ChannelSMS, ProviderID: "p-1", State: channel.Delivered}); err != nil {
			t.Fatal(err)
		}
		if err := w.s.Status(w.ctx, channel.Status{Channel: ChannelSMS, ProviderID: "p-1", State: channel.Sent}); err != nil {
			t.Fatal(err)
		}
		page := must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		last := page.Items[len(page.Items)-1]
		if last.Delivery != DeliveryDelivered || last.EditableUntil != nil {
			t.Errorf("the delivered message %+v", last)
		}
		_, err = w.s.Edit(w.ctx, bv, act, mustID(last.ID), "changed")
		wantErr(t, "an edit of a delivered SMS", err, ErrNotEditable)
		// Ben hands it to carl, carl closes it, mia opens it again.
		must(w.s.Transfer(w.ctx, bv, act, id, TransferInput{AccountID: idText(w.carl)}))
		if _, err := w.s.Get(w.ctx, bv, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("ben after the transfer: %v", err)
		}
		closed := must(w.s.Close(w.ctx, cv, act, id))
		if closed.State != StateClosed || !closed.Can.Reopen || closed.Can.Write {
			t.Errorf("the closed conversation %+v", closed)
		}
		if len(w.only(cv, "")) != 1 || len(w.only(cv, "closed")) != 1 {
			// The department conversation stays; the closed one moves to closed.
			t.Errorf("carl's lists after closing: %v / %v", ids(w.only(cv, "")), ids(w.only(cv, "closed")))
		}
		_, err = w.s.Send(w.ctx, cv, act, id, SendInput{Body: "One more thing"})
		wantErr(t, "a message to a closed conversation", err, ErrClosed)
		// The same person writes again: a new conversation, waiting again.
		w.inbound("+493023125831", "Thanks!")
		waiting := w.only(bv, "waiting")
		if len(waiting) != 1 || waiting[0].ID == idText(id) {
			t.Errorf("after closing a new message opens %v", ids(waiting))
		}
		// Transfer to the ring group puts it back to waiting.
		nid := mustID(waiting[0].ID)
		must(w.s.Take(w.ctx, mv, act, nid))
		must(w.s.Transfer(w.ctx, mv, act, nid, TransferInput{Destination: &calling.Destination{Kind: "ring_group", ID: idText(w.ringGroup)}}))
		if got := must(w.s.Get(w.ctx, cv, nid)); got.State != StateWaiting || got.Assignee != nil {
			t.Errorf("after the transfer to the ring group %+v", got)
		}
		_, err = w.s.Transfer(w.ctx, mv, act, nid, TransferInput{AccountID: "999999"})
		wantErr(t, "a transfer to nobody", err, ErrTransferTarget)
		reopened := must(w.s.Reopen(w.ctx, mv, act, id))
		if reopened.State != StateActive || reopened.Assignee == nil || reopened.Assignee.Username != "carl" {
			t.Errorf("reopened %+v", reopened)
		}
	})
}

// A provider that sends its webhook again (it got no answer in time)
// must not store the message twice (#555).
func TestARetriedWebhookStoresTheMessageOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		receive := func(providerID, text string) {
			t.Helper()
			if err := w.s.Receive(w.ctx, channel.Inbound{Channel: ChannelSMS, To: "493023125005", ProviderID: providerID,
				From: channel.Identity{Address: "+493023125801"}, Text: text}); err != nil {
				t.Fatal(err)
			}
		}
		receive("seven-77", "Is my order ready?")
		receive("seven-77", "Is my order ready?")
		bv := w.viewer(w.ben)
		list := w.only(bv, "waiting")
		if len(list) != 1 {
			t.Fatalf("%d waiting conversations", len(list))
		}
		id := mustID(list[0].ID)
		count := func() int {
			t.Helper()
			page := must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
			n := 0
			for _, m := range page.Items {
				if m.Direction == DirectionIn {
					n++
				}
			}
			return n
		}
		if n := count(); n != 1 {
			t.Errorf("the retried webhook stored %d messages", n)
		}
		if got := must(w.s.Get(w.ctx, bv, id)); got.UnreadCount != 1 {
			t.Errorf("unread count %d", got.UnreadCount)
		}
		// Another message of the provider, and one without an id, are new.
		receive("seven-78", "Order 4711")
		receive("", "Thanks")
		receive("", "Thanks")
		if n := count(); n != 4 {
			t.Errorf("%d messages, want 4", n)
		}
	})
}

func TestARingGroupMemberWithoutChatViewIsNotOffered(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.tx(func(tx *store.Tx) error {
			return access.CreateCustomRole(w.ctx, tx, "phone_only", "Phone only", "", "user", []string{"presence.view"})
		})
		eve := w.account("eve", w.main, "phone_only")
		eveExt := w.extension("204", w.main, eve)
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, 2)`, w.ringGroup, eveExt)
			return err
		})
		w.inbound("+493023125832", "Hello?")
		id := mustID(w.only(w.viewer(w.ben), "waiting")[0].ID)
		ev := w.viewer(eve)
		if got := w.only(ev, "waiting"); len(got) != 0 {
			t.Errorf("eve, without chat.view, lists %v", ids(got))
		}
		_, err := w.s.Get(w.ctx, ev, id)
		wantErr(t, "eve reads it", err, ErrNotFound)
		_, err = w.s.Take(w.ctx, ev, act, id)
		wantErr(t, "eve takes it", err, ErrNotFound)
	})
}

func TestStopEndsTheMessagesToAContactUntilStart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv := w.viewer(w.ben)
		w.inbound("+493023125832", "Hello")
		id := mustID(w.only(bv, "waiting")[0].ID)
		must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Hi, how can I help?"}))
		w.inbound("+493023125832", " Stop! ")
		_, err := w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Are you sure?"})
		wantErr(t, "a message after STOP", err, ErrOptedOut)
		got := must(w.s.Get(w.ctx, bv, id))
		if got.Contact == nil || !got.Contact.OptedOut {
			t.Errorf("the contact %+v", got.Contact)
		}
		w.inbound("+493023125832", "START")
		if _, err := w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Welcome back"}); err != nil {
			t.Errorf("a message after START: %v", err)
		}
		page := must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		var codes []string
		for _, m := range page.Items {
			if m.System != nil {
				codes = append(codes, m.System.Code)
			}
		}
		if strings.Join(codes, ",") != "taken,contact_opted_out,contact_opted_in" {
			t.Errorf("the lines %v", codes)
		}
		// A message to a number without SMS is dropped.
		if err := w.s.Receive(w.ctx, channel.Inbound{Channel: ChannelSMS, To: "+493023125999", From: channel.Identity{Address: "+493023125833"}, Text: "x"}); err != nil {
			t.Errorf("an SMS to another number: %v", err)
		}
		var n int
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM chat_contacts WHERE address = '+493023125833'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("a contact of a dropped SMS: %d %v", n, err)
		}
		// A number an admin turned off or removed refuses answers.
		mv := w.viewer(w.mia)
		off := false
		must(w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, SMSNumberInput{Enabled: &off}))
		_, err = w.s.Send(w.ctx, bv, act, id, SendInput{Body: "x"})
		wantErr(t, "a message from a number turned off", err, ErrChannelOff)
		on := true
		must(w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, SMSNumberInput{Enabled: &on}))
		must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Back on"}))
		if err := w.s.DeleteSMSNumber(w.ctx, mv, act, w.number); err != nil {
			t.Fatal(err)
		}
		_, err = w.s.Send(w.ctx, bv, act, id, SendInput{Body: "x"})
		wantErr(t, "a message from a removed number", err, ErrChannelOff)
		// A channel that is off refuses answers.
		w.ch.ready = false
		_, err = w.s.Send(w.ctx, bv, act, id, SendInput{Body: "x"})
		wantErr(t, "a message while the channel is off", err, ErrChannelOff)
	})
}

func TestTheOutboxRetriesAndGivesUp(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv := w.viewer(w.ben)
		w.inbound("+493023125834", "Hello")
		id := mustID(w.only(bv, "waiting")[0].ID)
		m := must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "One moment"}))
		w.ch.fail = errors.New("timeout")
		for range MaxAttempts - 1 {
			must(w.s.SendQueued(w.ctx))
		}
		page := must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		if got := page.Items[len(page.Items)-1]; got.ID != m.ID || got.Delivery != DeliveryQueued {
			t.Fatalf("after %d failures %+v", MaxAttempts-1, got)
		}
		must(w.s.SendQueued(w.ctx))
		page = must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		if got := page.Items[len(page.Items)-1]; got.Delivery != DeliveryFailed || got.DeliveryError != "timeout" {
			t.Errorf("after %d failures %+v", MaxAttempts, got)
		}
		// A permanent refusal fails at once.
		w.ch.fail = channel.Permanent(errors.New("number refused"))
		must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Again"}))
		must(w.s.SendQueued(w.ctx))
		page = must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		if got := page.Items[len(page.Items)-1]; got.Delivery != DeliveryFailed {
			t.Errorf("after a permanent refusal %+v", got)
		}
	})
}

func TestSearchFindsOnlyWhatTheViewerReads(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user")
		c, _, _ := w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		must(w.s.Send(w.ctx, w.viewer(ada), act, mustID(c.ID), SendInput{Body: "The invoice for Elbe GmbH"}))
		found, total := must2s(t, w.s, w.viewer(ben), "elbe")
		if total != 1 || found[0].ConversationTitle != "Ada Test" || found[0].Message.Body != "The invoice for Elbe GmbH" {
			t.Errorf("ben's search %d %+v", total, found)
		}
		if _, total := must2s(t, w.s, w.viewer(carl), "elbe"); total != 0 {
			t.Errorf("carl finds %d", total)
		}
		if _, _, err := w.s.Search(w.ctx, w.viewer(ben), "e", 10, 0); !errors.Is(err, ErrSearchInvalid) {
			t.Errorf("a search of one letter: %v", err)
		}
	})
}

func must2s(t *testing.T, s *Service, v Viewer, q string) ([]SearchResult, int) {
	t.Helper()
	out, n, err := s.Search(context.Background(), v, q, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	return out, n
}

func TestTranscriptsAndExportsHoldEveryMessage(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben := w.account("ada", w.main, "user"), w.account("ben", w.main, "user")
		c, _, _ := w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		must(w.s.Send(w.ctx, w.viewer(ada), act, mustID(c.ID), SendInput{Body: "Line one\nLine two"}))
		gone := must(w.s.Send(w.ctx, w.viewer(ben), act, mustID(c.ID), SendInput{Body: "secret"}))
		must(w.s.DeleteMessage(w.ctx, w.viewer(ben), act, mustID(gone.ID)))
		tr := must(w.s.Transcript(w.ctx, w.viewer(ada), mustID(c.ID)))
		text := tr.Text(TextLabels{Deleted: "deleted", Edited: "edited", File: "File"})
		want := "Ben Test\n\n[2026-12-06 09:00] Ada Test: Line one\n    Line two\n[2026-12-06 09:00] Ben Test: (deleted)\n"
		if text != want {
			t.Errorf("the transcript\n%q\nwant\n%q", text, want)
		}
		if strings.Contains(text, "secret") {
			t.Error("the transcript holds a deleted text")
		}
	})
}

type digests struct {
	mu   sync.Mutex
	sent map[int64][]DigestItem
}

func (d *digests) Ready(context.Context, store.Querier) bool { return true }
func (d *digests) Wake()                                     {}
func (d *digests) QueueDigest(_ context.Context, _ *store.Tx, a DigestAccount, items []DigestItem) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sent[a.ID] = append(d.sent[a.ID], items...)
	return nil
}

func TestDigestsMailUnreadMessagesOnceAfterTheWait(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user")
		c, _, _ := w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindGroup, Title: "Team", AccountIDs: []string{idText(ben), idText(carl)}})
		must(w.s.Send(w.ctx, w.viewer(ada), act, mustID(c.ID), SendInput{Body: "Meeting at three"}))
		d := &digests{sent: map[int64][]DigestItem{}}
		if n := must(w.s.SendDigests(w.ctx, d)); n != 0 {
			t.Errorf("digests while they are off: %d", n)
		}
		w.tx(func(tx *store.Tx) error {
			st := DefaultSettings()
			st.DigestMinutes = 30
			return WriteSettings(w.ctx, tx, st, w.clock.now())
		})
		if n := must(w.s.SendDigests(w.ctx, d)); n != 0 {
			t.Errorf("digests before the wait: %d", n)
		}
		must(w.s.MarkRead(w.ctx, w.viewer(carl), mustID(c.ID), 0))
		if _, err := w.s.SetPreferences(w.ctx, act, ada, false); err != nil {
			t.Fatal(err)
		}
		w.clock.add(31 * time.Minute)
		if n := must(w.s.SendDigests(w.ctx, d)); n != 1 {
			t.Errorf("digests after the wait: %d", n)
		}
		if got := d.sent[ben]; len(got) != 1 || got[0].Title != "Team" || got[0].Unread != 1 || got[0].LastAuthor != "Ada Test" {
			t.Errorf("ben's digest %+v", got)
		}
		if len(d.sent[carl]) != 0 || len(d.sent[ada]) != 0 {
			t.Errorf("carl read it and ada wrote it: %v", d.sent)
		}
		if n := must(w.s.SendDigests(w.ctx, d)); n != 0 {
			t.Errorf("a second digest of the same message: %d", n)
		}
	})
}

func TestCloseIdleClosesOnlyQuietExternalConversations(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.inbound("+493023125835", "Hello")
		w.tx(func(tx *store.Tx) error {
			st := DefaultSettings()
			st.CloseAfterDays = 2
			return WriteSettings(w.ctx, tx, st, w.clock.now())
		})
		w.clock.add(24 * time.Hour)
		w.inbound("+493023125836", "Hi")
		w.clock.add(25 * time.Hour)
		if n := must(w.s.CloseIdle(w.ctx)); n != 1 {
			t.Errorf("closed %d, want the one quiet for 49 hours", n)
		}
		if got := w.only(w.viewer(w.mia), "waiting"); len(got) != 1 || got[0].Title != "+493023125836" {
			t.Errorf("still waiting %v", ids(got))
		}
	})
}

func TestNormalizeAddressAndKeywords(t *testing.T) {
	for in, want := range map[string]string{"493023125831": "+493023125831", "+493023125831": "+493023125831",
		"00493023125831": "+493023125831", "Fernhill": "Fernhill", "03023125831": "03023125831", " 4930 ": "+4930"} {
		if got := NormalizeAddress(in); got != want {
			t.Errorf("NormalizeAddress(%q) = %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{"STOP", " stopp ", "Abmelden.", "unsubscribe!"} {
		if !IsOptOut(s) {
			t.Errorf("%q is no opt-out", s)
		}
	}
	for _, s := range []string{"please stop calling", "stop it", ""} {
		if IsOptOut(s) {
			t.Errorf("%q is an opt-out", s)
		}
	}
	if !IsOptIn("Start") || IsOptIn("started") {
		t.Error("START")
	}
}

func TestMentionedNames(t *testing.T) {
	got := mentionedNames("Hi @ben and @Carl.Test, mail ada@fernhill.example, @ben again")
	if strings.Join(got, ",") != "ben,carl.test" {
		t.Errorf("mentions %v", got)
	}
}

func TestAnSMSBelongsToTheDepartmentThatAnswersIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		// The support line moves to Support with a new member, eva.
		eva := w.account("eva", w.support, "user")
		evaExt := w.extension("301", w.support, eva)
		w.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(w.ctx, `UPDATE ring_groups SET department_id = ? WHERE id = ?`, w.support, w.ringGroup); err != nil {
				return err
			}
			_, err := tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, 5)`, w.ringGroup, evaExt)
			return err
		})
		w.inbound("+493023125837", "Hello Support")
		list := w.only(w.viewer(eva), "waiting")
		if len(list) != 1 || list[0].DepartmentID == nil || *list[0].DepartmentID != idText(w.support) {
			t.Fatalf("eva's waiting list %+v", list)
		}
		// Ben is in the ring group but holds chat.view only in the main
		// department: the conversation is not offered to him.
		if got := w.only(w.viewer(w.ben), "waiting"); len(got) != 0 {
			t.Errorf("ben sees %v", ids(got))
		}
		// Eva sees the number she answers on.
		nums := must2n(t, w.s, w.viewer(eva))
		if len(nums) != 1 || nums[0].Number != ourNumber {
			t.Errorf("eva's SMS numbers %+v", nums)
		}
	})
}

func must2n(t *testing.T, s *Service, v Viewer) []SMSNumber {
	t.Helper()
	out, _, err := s.SMSNumbers(context.Background(), v, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestQuickRepliesFollowChatEditInTheirDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		mia, mira, ben := w.account("mia", w.main, "manager"), w.account("mira", w.support, "manager"), w.account("ben", w.main, "user")
		boss := w.account("boss", w.main, "user")
		if _, err := db.Exec(w.ctx, `UPDATE accounts SET system_role = 'system_admin' WHERE id = ?`, boss); err != nil {
			t.Fatal(err)
		}
		title, body := "Order ready", "Your order is ready."
		r := must(w.s.CreateQuickReply(w.ctx, w.viewer(mia), act, QuickReplyInput{Title: &title, Body: &body}))
		if r.DepartmentID == nil || *r.DepartmentID != idText(w.main) || !r.CanEdit {
			t.Errorf("mia's reply %+v", r)
		}
		everyone := ""
		_, err := w.s.CreateQuickReply(w.ctx, w.viewer(mia), act, QuickReplyInput{DepartmentID: &everyone, Title: &title, Body: &body})
		wantErr(t, "a manager's reply for every department", err, ErrForbidden)
		all := must(w.s.CreateQuickReply(w.ctx, w.viewer(boss), act, QuickReplyInput{DepartmentID: &everyone, Title: &title, Body: &body}))
		if all.DepartmentID != nil {
			t.Errorf("the system admin's reply %+v", all)
		}
		nowhere := "999999"
		_, err = w.s.CreateQuickReply(w.ctx, w.viewer(boss), act, QuickReplyInput{DepartmentID: &nowhere, Title: &title, Body: &body})
		wantErr(t, "a reply for a department that does not exist", err, ErrQuickReplyInvalid)
		_, err = w.s.UpdateQuickReply(w.ctx, w.viewer(boss), act, mustID(all.ID), QuickReplyInput{DepartmentID: &nowhere})
		wantErr(t, "a reply moved to a department that does not exist", err, ErrQuickReplyInvalid)
		_, err = w.s.CreateQuickReply(w.ctx, w.viewer(ben), act, QuickReplyInput{Title: &title, Body: &body})
		wantErr(t, "a user adds a reply", err, ErrForbidden)
		list, _, err := w.s.QuickReplies(w.ctx, w.viewer(ben), QuickReplyFilter{}, 50, 0)
		if err != nil || len(list) != 2 || list[0].CanEdit {
			t.Errorf("ben's replies %+v %v", list, err)
		}
		// Mira manages Support only: she neither sees nor changes main's.
		list, _, _ = w.s.QuickReplies(w.ctx, w.viewer(mira), QuickReplyFilter{}, 50, 0)
		if len(list) != 1 || list[0].DepartmentID != nil {
			t.Errorf("mira's replies %+v", list)
		}
		_, err = w.s.UpdateQuickReply(w.ctx, w.viewer(mira), act, mustID(r.ID), QuickReplyInput{Title: &title})
		wantErr(t, "mira changes main's reply", err, ErrQuickReplyNotFound)
	})
}

func TestAReaderWhoLostAConversationIsToldItIsGone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.inbound("+493023125838", "Hello")
		id := mustID(w.only(w.viewer(w.ben), "waiting")[0].ID)
		sub := w.bus.SubscribeBuffered(live.BusType, 64)
		defer w.bus.Unsubscribe(sub)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, id))
		var gone []int64
		deadline := time.After(5 * time.Second)
		for gone == nil {
			select {
			case ev := <-sub.Ch:
				m := ev.Payload.(*live.Message)
				if m.Type == live.TypeChatConversation && m.Chat.Gone {
					gone = m.Audience.Accounts
					if m.Audience.Permission != "" {
						t.Errorf("a gone event reaches supervisors too: %+v", m.Audience)
					}
				}
			case <-deadline:
				t.Fatal("no gone event")
			}
		}
		if !slices.Equal(gone, []int64{w.carl}) {
			t.Errorf("gone for %v, want carl, the other agent", gone)
		}
	})
}

func TestSearchFindsASenderHoweverItIsWritten(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.inbound("Fernhill", "Your parcel is here")
		for _, term := range []string{"fernhill", "FERNHILL"} {
			if list, _, err := w.s.List(w.ctx, w.viewer(w.mia), Filter{Show: "waiting", Search: term}, 50, 0); err != nil || len(list) != 1 {
				t.Errorf("%d conversations for %q: %v", len(list), term, err)
			}
			if list, _, err := w.s.Contacts(w.ctx, w.viewer(w.mia), term, false, 50, 0); err != nil || len(list) != 1 {
				t.Errorf("%d contacts for %q: %v", len(list), term, err)
			}
		}
		if _, err := db.Exec(w.ctx, `UPDATE chat_contacts SET name = 'Änne Böhm'`); err != nil {
			t.Fatal(err)
		}
		if list, _, err := w.s.Contacts(w.ctx, w.viewer(w.mia), "änne", false, 50, 0); err != nil || len(list) != 1 {
			t.Errorf("%d contacts for änne: %v", len(list), err)
		}
	})
}

func TestARefusedFirstSMSLeavesNoConversation(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv := w.viewer(w.ben)
		start := func(body string) error {
			_, _, err := w.s.Create(w.ctx, bv, act, CreateInput{Kind: KindExternal, NumberID: idText(w.number), To: "+493023125703", Body: body})
			return err
		}
		wantErr(t, "a text too long", start(strings.Repeat("x", MaxSMSRunes+1)), ErrBodyTooLong)
		w.ch.ready = false
		wantErr(t, "a channel that is off", start("Hello"), ErrChannelOff)
		if list := w.only(bv, "external"); len(list) != 0 {
			t.Errorf("conversations stay: %+v", list)
		}
	})
}

// SQLite's lower() leaves Ü as it is, so a search for ü has to find it too.
func TestSearchesFindCapitalUmlauts(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		mia, uwe := w.account("mia", w.main, "manager"), w.account("uwe", w.main, "user")
		if _, err := db.Exec(w.ctx, `UPDATE accounts SET last_name = 'Übermut' WHERE id = ?`, uwe); err != nil {
			t.Fatal(err)
		}
		if people, _, err := w.s.People(w.ctx, w.viewer(mia), "übermut", 10, 0); err != nil || len(people) != 1 {
			t.Errorf("people %+v %v", people, err)
		}
		c, _, _ := w.s.Create(w.ctx, w.viewer(mia), act, CreateInput{Kind: KindDirect, AccountID: idText(uwe)})
		must(w.s.Send(w.ctx, w.viewer(mia), act, mustID(c.ID), SendInput{Body: "Die Übergabe ist um neun"}))
		if _, total := must2s(t, w.s, w.viewer(uwe), "übergabe"); total != 1 {
			t.Errorf("%d messages", total)
		}
		title, body := "Öffnungszeiten", "Ändern Sie den Termin online."
		must(w.s.CreateQuickReply(w.ctx, w.viewer(mia), act, QuickReplyInput{Title: &title, Body: &body}))
		for _, q := range []string{"öffnung", "ändern"} {
			if list, _, err := w.s.QuickReplies(w.ctx, w.viewer(mia), QuickReplyFilter{Search: q}, 10, 0); err != nil || len(list) != 1 {
				t.Errorf("quick replies for %q: %+v %v", q, list, err)
			}
		}
	})
}
