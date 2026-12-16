package chat

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// fakeWeb is the channel "web" as the live chat widget provides it: it
// keeps what it sends and the conversations that closed.
type fakeWeb struct {
	mu     sync.Mutex
	sent   []channel.Outbound
	closed []int64
	gone   map[int64]bool
}

func (f *fakeWeb) Name() string               { return ChannelWeb }
func (f *fakeWeb) Ready(context.Context) bool { return true }
func (f *fakeWeb) Send(_ context.Context, m channel.Outbound) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return "", nil
}
func (f *fakeWeb) Reachable(_ context.Context, id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.gone[id]
}
func (f *fakeWeb) Closed(_ context.Context, id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
}

type webWorld struct {
	*world
	web                  *fakeWeb
	ben, carl, dan, mia  int64
	eve, sam             int64
	ringGroup, supportRG int64
	benExt               int64
}

// newWebWorld: ben and carl answer the ring group 600 of the main
// department, dan is in main outside it, mia supervises main; eve and
// sam (a manager) are in Support, whose ring group 610 eve answers.
func newWebWorld(t *testing.T, db *store.DB) *webWorld {
	w := &webWorld{world: newWorld(t, db), web: &fakeWeb{gone: map[int64]bool{}}}
	w.s.Channels().Add(w.web)
	w.ben, w.carl, w.dan = w.account("ben", w.main, "user"), w.account("carl", w.main, "user"), w.account("dan", w.main, "user")
	w.mia = w.account("mia", w.main, "manager")
	w.eve, w.sam = w.account("eve", w.support, "user"), w.account("sam", w.support, "manager")
	w.benExt = w.extension("201", w.main, w.ben)
	carlExt := w.extension("202", w.main, w.carl)
	w.extension("203", w.main, w.dan)
	eveExt := w.extension("301", w.support, w.eve)
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		var err error
		if w.ringGroup, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '600', 'Front desk', ?, ?)`,
			w.main, now, now); err != nil {
			return err
		}
		if w.supportRG, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '610', 'Support line', ?, ?)`,
			w.support, now, now); err != nil {
			return err
		}
		for i, m := range []struct{ rg, x int64 }{{w.ringGroup, w.benExt}, {w.ringGroup, carlExt}, {w.supportRG, eveExt}} {
			if _, err := tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, ?)`, m.rg, m.x, i); err != nil {
				return err
			}
		}
		return nil
	})
	return w
}

func (w *webWorld) rg(id int64) *calling.Destination {
	return &calling.Destination{Kind: "ring_group", ID: idText(id)}
}

func (w *webWorld) visitor(m WebMessage) int64 {
	w.t.Helper()
	id, err := w.s.ReceiveWeb(w.ctx, m)
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

func titles(list []Conversation) []string {
	var out []string
	for _, c := range list {
		if c.Kind == KindExternal {
			out = append(out, c.Channel+":"+c.Title)
		}
	}
	return out
}

func TestAWebVisitorWaitsForTheWidgetsDestinationAndAnswersGoBackToTheWidget(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		bv, cv, dv, mv, ev, sv := w.viewer(w.ben), w.viewer(w.carl), w.viewer(w.dan), w.viewer(w.mia), w.viewer(w.eve), w.viewer(w.sam)
		id := w.visitor(WebMessage{SessionID: 7, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website", VisitorName: "Pia", Text: "Hello"})
		for name, v := range map[string]Viewer{"ben": bv, "carl": cv, "mia": mv} {
			c, err := w.s.Get(w.ctx, v, id)
			if err != nil || c.Channel != ChannelWeb || c.Title != "Pia" || c.State != StateWaiting || c.DepartmentID == nil || *c.DepartmentID != idText(w.main) {
				t.Errorf("%s reads %+v, %v", name, c, err)
			}
		}
		// Outside the ring group, and in another department, nobody reads it.
		for name, v := range map[string]Viewer{"dan": dv, "eve": ev, "sam": sv} {
			if _, err := w.s.Get(w.ctx, v, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s reads the visitor's conversation: %v", name, err)
			}
			list, _ := must2(t, w.s.List, w.ctx, v)
			if got := titles(list); len(got) != 0 {
				t.Errorf("%s lists %v", name, got)
			}
		}
		// The next message of the session goes into the same conversation;
		// a message that names another session's conversation does not.
		if again := w.visitor(WebMessage{ConversationID: id, SessionID: 7, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website",
			VisitorName: "Pia", Text: "Anyone?"}); again != id {
			t.Errorf("the second message opened %d, not %d", again, id)
		}
		if other := w.visitor(WebMessage{ConversationID: id, SessionID: 8, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website",
			Text: "Hijack"}); other == id {
			t.Error("another session's message went into Pia's conversation")
		} else if c := must(w.s.Get(w.ctx, mv, other)); c.Title != "Website" {
			t.Errorf("a visitor without a name is the widget: %q", c.Title)
		}
		page := must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		if len(page.Items) != 2 || page.Items[0].Author.Kind != AuthorContact || page.Items[0].Author.Name != "Pia" || page.Items[1].Body != "Anyone?" ||
			page.Items[1].Direction != DirectionIn {
			t.Errorf("the visitor's messages %+v", page.Items)
		}
		// Ben answers first and takes it; the outbox hands it to the widget
		// with the conversation and his name.
		must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Hi Pia, Ben here."}))
		if _, err := w.s.Get(w.ctx, cv, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("carl after ben took it: %v", err)
		}
		if n := must(w.s.SendQueued(w.ctx)); n != 1 {
			t.Fatalf("sent %d", n)
		}
		if len(w.web.sent) != 1 || w.web.sent[0].ConversationID != id || w.web.sent[0].AuthorName != "Ben Test" || w.web.sent[0].Text != "Hi Pia, Ben here." {
			t.Errorf("the widget got %+v", w.web.sent)
		}
		// A visitor who is gone cannot be answered: refused at once.
		w.web.gone[id] = true
		_, err := w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Still there?"})
		wantErr(t, "an answer to a visitor who left", err, ErrNotReachable)
		w.web.gone[id] = false
		// Closing it tells the widget; the next message opens a new one.
		must(w.s.Close(w.ctx, bv, act, id))
		if !slices.Equal(w.web.closed, []int64{id}) {
			t.Errorf("the widget heard of closes %v", w.web.closed)
		}
		if next := w.visitor(WebMessage{ConversationID: id, SessionID: 7, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website",
			VisitorName: "Pia", Text: "One more"}); next == id {
			t.Error("a message after the close went into the closed conversation")
		}
		// Visitors are not contacts to keep.
		if list, _ := must2c(t, w.s, mv); len(list) != 0 {
			t.Errorf("mia's contacts %+v", list)
		}
		// Deleting a conversation tells the widget too.
		must2d(t, w.s.Delete(w.ctx, mv, act, id))
		if len(w.web.closed) != 2 || w.web.closed[1] != id {
			t.Errorf("the widget heard of %v after the delete", w.web.closed)
		}
	})
}

func must2c(t *testing.T, s *Service, v Viewer) ([]Contact, int) {
	t.Helper()
	list, n, err := s.Contacts(context.Background(), v, "", false, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	return list, n
}

func must2d(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A widget of the main department whose chats go to Support's ring group:
// the conversation belongs to Support, which answers it.
func TestAWebConversationBelongsToTheDepartmentThatAnswersIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		id := w.visitor(WebMessage{SessionID: 3, DepartmentID: w.main, Destination: w.rg(w.supportRG), Title: "Website", VisitorName: "Max", Text: "Hi"})
		if c := must(w.s.Get(w.ctx, w.viewer(w.eve), id)); c.DepartmentID == nil || *c.DepartmentID != idText(w.support) {
			t.Errorf("eve's view %+v", c)
		}
		if _, err := w.s.Get(w.ctx, w.viewer(w.sam), id); err != nil {
			t.Errorf("Support's manager: %v", err)
		}
		for name, a := range map[string]int64{"ben": w.ben, "mia": w.mia} {
			if _, err := w.s.Get(w.ctx, w.viewer(a), id); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s of the widget's department reads it: %v", name, err)
			}
		}
		// Without a destination it stays in the widget's department, waits
		// for nobody and only supervisors see it.
		off := w.visitor(WebMessage{SessionID: 4, DepartmentID: w.main, Title: "Website", VisitorName: "Ida", Text: "Call me", Offline: true})
		c := must(w.s.Get(w.ctx, w.viewer(w.mia), off))
		if c.State != StateWaiting || c.LastMessage == nil {
			t.Errorf("the offline message %+v", c)
		}
		if _, err := w.s.Get(w.ctx, w.viewer(w.ben), off); !errors.Is(err, ErrNotFound) {
			t.Errorf("ben reads an offline message without destination: %v", err)
		}
		page := must(w.s.Messages(w.ctx, w.viewer(w.mia), off, 0, 0, 50))
		if len(page.Items) != 2 || page.Items[0].System == nil || page.Items[0].System.Code != "visitor_offline_message" {
			t.Errorf("the offline conversation %+v", page.Items)
		}
	})
}

func TestTheVisitorsEndClosesTheirConversationOnly(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		mv := w.viewer(w.mia)
		id := w.visitor(WebMessage{SessionID: 5, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website", Text: "Bye"})
		// Another session's end does not touch it.
		must2d(t, w.s.WebEnded(w.ctx, id, 6, WebEndedByVisitor))
		if c := must(w.s.Get(w.ctx, mv, id)); c.State != StateWaiting {
			t.Errorf("another session closed it: %s", c.State)
		}
		must2d(t, w.s.WebEnded(w.ctx, id, 5, WebEndedByVisitor))
		c := must(w.s.Get(w.ctx, mv, id))
		if c.State != StateClosed || c.LastMessage == nil {
			t.Fatalf("after the visitor left %+v", c)
		}
		page := must(w.s.Messages(w.ctx, mv, id, 0, 0, 50))
		if last := page.Items[len(page.Items)-1]; last.System == nil || last.System.Code != WebEndedByVisitor {
			t.Errorf("the last line %+v", last)
		}
		if len(w.web.closed) != 0 {
			t.Errorf("the visitor's own end was sent back to the widget: %v", w.web.closed)
		}
	})
}

func TestAWidgetIsStaffedOnlyWhenAnAgentWouldBeOffered(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		// Nobody is there: no tab open, no session used lately (#1030).
		if w.s.WebStaffed(w.ctx, w.main, *w.rg(w.ringGroup)) {
			t.Error("the front desk is staffed while its agents are away")
		}
		w.note.online[w.carl] = true
		if !w.s.WebStaffed(w.ctx, w.main, *w.rg(w.ringGroup)) {
			t.Error("the front desk with carl's tab open is not staffed")
		}
		w.note.online[w.carl] = false
		// Sessions used six minutes ago, a browser's and the phone app's
		// own sign-in, are too old.
		w.tx(func(tx *store.Tx) error {
			old, later := store.TimeValue(w.clock.now().Add(-6*time.Minute)), store.TimeValue(w.clock.now().Add(time.Hour))
			if _, err := tx.Exec(w.ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES ('h0', ?, ?, ?, ?)`,
				w.carl, old, old, later); err != nil {
				return err
			}
			_, err := tx.Exec(w.ctx, `INSERT INTO app_sessions (id, account_id, name, kind, thumbprint, access_hash, created_at, last_used_at,
				access_expires_at, expires_at) VALUES ('a0', ?, 'Phone', 'mobile', 't0', 'x0', ?, ?, ?, ?)`, w.carl, old, old, later, later)
			return err
		})
		if w.s.WebStaffed(w.ctx, w.main, *w.rg(w.ringGroup)) {
			t.Error("the front desk is staffed by sessions used six minutes ago")
		}
		// carl's phone app (its own sign-in) used its session a minute ago.
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `UPDATE app_sessions SET last_used_at = ? WHERE id = 'a0'`, store.TimeValue(w.clock.now().Add(-time.Minute)))
			return err
		})
		if !w.s.WebStaffed(w.ctx, w.main, *w.rg(w.ringGroup)) {
			t.Error("the front desk with carl's app in the background is not staffed")
		}
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `DELETE FROM app_sessions`)
			return err
		})
		// ben's browser used its session a minute ago.
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES ('h1', ?, ?, ?, ?)`,
				w.ben, store.TimeValue(w.clock.now().Add(-time.Hour)), store.TimeValue(w.clock.now().Add(-time.Minute)),
				store.TimeValue(w.clock.now().Add(time.Hour)))
			return err
		})
		if !w.s.WebStaffed(w.ctx, w.main, *w.rg(w.ringGroup)) {
			t.Error("the front desk with two agents is not staffed")
		}
		if !w.s.WebStaffed(w.ctx, w.main, calling.Destination{Kind: calling.KindExtension, ID: idText(w.benExt)}) {
			t.Error("ben's extension is not staffed")
		}
		if w.s.WebStaffed(w.ctx, w.main, calling.Destination{}) {
			t.Error("no destination is staffed")
		}
		// An empty ring group, and one whose members may not take chats.
		var empty, noRights int64
		w.tx(func(tx *store.Tx) error {
			now := store.TimeValue(w.clock.now())
			var err error
			if empty, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '620', 'Empty', ?, ?)`,
				w.main, now, now); err != nil {
				return err
			}
			if noRights, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '630', 'Main desk', ?, ?)`,
				w.main, now, now); err != nil {
				return err
			}
			// eve answers it, but she has no chat.view in main.
			_, err = tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position)
				SELECT ?, id, 0 FROM extensions WHERE number = '301'`, noRights)
			return err
		})
		w.note.online[w.eve] = true
		for name, rg := range map[string]int64{"empty": empty, "without chat.view": noRights} {
			if w.s.WebStaffed(w.ctx, w.main, *w.rg(rg)) {
				t.Errorf("the %s ring group is staffed", name)
			}
		}
	})
}

// Pushes of website chats are coalesced: one per agent and widget in
// WebPushWindow unless the agent opened the list since; more messages of
// a chat nobody answered push nobody; an answered chat pushes as usual.
func TestWebChatPushesAreCoalesced(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		// The widget does not matter: a company's many widgets are one
		// push too.
		chat := func(_, session int64, conv int64, text string) int64 {
			return w.visitor(WebMessage{ConversationID: conv, SessionID: session, DepartmentID: w.main,
				Destination: w.rg(w.ringGroup), Title: "Website", VisitorName: "V" + idText(session), Text: text})
		}
		want := func(what string, accounts ...int64) {
			t.Helper()
			got := w.note.take()
			slices.Sort(accounts)
			if !slices.Equal(got, accounts) {
				t.Errorf("%s: pushed %v, want %v", what, got, accounts)
			}
		}
		first := chat(1, 1, 0, "Hello")
		want("the first chat", w.ben, w.carl)
		second := chat(1, 2, 0, "Hello too")
		want("a second chat of the same widget")
		chat(2, 3, 0, "Hi from the shop")
		want("a chat of another widget")
		chat(1, 1, first, "Anyone there?")
		want("another message of a chat nobody answered")
		must2(t, w.s.List, w.ctx, w.viewer(w.ben))
		chat(1, 4, 0, "Hello again")
		want("a new chat after ben opened his list", w.ben)
		must(w.s.Send(w.ctx, w.viewer(w.ben), act, first, SendInput{Body: "Ben here."}))
		w.note.take()
		chat(1, 1, first, "Thanks")
		want("a message of a chat ben answered", w.ben)
		w.clock.add(WebPushWindow)
		chat(1, 2, second, "Still waiting")
		want("a message of a chat nobody answered, after the window")
		chat(1, 5, 0, "Late")
		want("a new chat after the window", w.ben, w.carl)
	})
}
