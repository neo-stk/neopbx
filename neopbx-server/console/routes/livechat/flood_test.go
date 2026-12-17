package livechat

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	_ "github.com/neodeskapp/neopbx/neopbx-server/ringgroups" // the ring_group destination kind
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// pushes counts the chat's pushes per account; everyone is online.
type pushes struct {
	mu  sync.Mutex
	per map[int64]int
}

func (p *pushes) Online(int64) bool { return true }
func (p *pushes) Push(_ context.Context, _, mobile []int64, _ string, _ time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range mobile {
		p.per[a]++
	}
}

type flood struct {
	ctx     context.Context
	db      *store.DB
	chat    *chat.Service
	widgets *widget.Service
	pushes  *pushes
	now     time.Time
	w       widget.Widget
	agents  []int64
}

// newFlood: a widget whose chats go to a ring group of two agents, with
// the default limits and no challenge.
func newFlood(t *testing.T, db *store.DB) *flood {
	f := &flood{ctx: context.Background(), db: db, pushes: &pushes{per: map[int64]int{}}, now: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return f.now }
	dept, err := access.DefaultDepartment(f.ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	err = db.InTx(f.ctx, func(tx *store.Tx) error {
		at := store.TimeValue(f.now)
		rg, err := tx.Insert(f.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '600', 'Front desk', ?, ?)`, dept, at, at)
		if err != nil {
			return err
		}
		for i, name := range []string{"ben", "carl"} {
			a, err := tx.Insert(f.ctx, `INSERT INTO accounts (username, first_name, last_name, email, created_at, updated_at) VALUES (?, ?, 'Test', ?, ?, ?)`,
				name, name, name+"@fernhill.example", at, at)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, a, dept, at); err != nil {
				return err
			}
			x, err := tx.Insert(f.ctx, `INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
				fmt.Sprint(201+i), dept, a, name, at, at)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, ?)`, rg, x, i); err != nil {
				return err
			}
			f.agents = append(f.agents, a)
		}
		w := widget.New()
		w.Name, w.DepartmentID, w.AllowedOrigins, w.Challenge = "Website", fmt.Sprint(dept), []string{"https://www.fernhill.example"}, widget.ChallengeOff
		w.Destination = &calling.Destination{Kind: "ring_group", ID: fmt.Sprint(rg)}
		id, err := widget.Create(f.ctx, tx, f.now, &w)
		if err != nil {
			return err
		}
		f.w, err = widget.Get(f.ctx, tx, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.chat = chat.New(chat.Options{DB: db, Notifier: f.pushes, Now: clock})
	f.widgets = widget.NewService(widget.Options{DB: db, Now: clock, PollWait: time.Millisecond})
	connect(f.chat, f.widgets)
	return f
}

// start opens a chat with a first message from an address.
func (f *flood) start(addr string) error {
	_, _, err := f.widgets.StartSession(f.ctx, f.w, widget.Visitor{Address: addr, UserAgent: "curl/8.5.0"},
		widget.StartInput{Name: "Bot", Text: "Hello", PageURL: "https://www.fernhill.example/"})
	return err
}

func (f *flood) waitingInChat(t *testing.T) int {
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT COUNT(*) FROM chat_conversations WHERE channel = 'web' AND state = 'waiting'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The reviewer's flood: 300 chats from 30 IPv6 /64s in a burst. The
// staff's list holds at most the widget's WaitingChats, each agent gets
// one push, the rest are refused as busy, and the list drains by itself
// after AnswerMinutes.
func TestAFloodOfChatsReachesTheStaffOnlyUpToTheWidgetsLimit(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFlood(t, db)
		limit := f.w.Limits.WaitingChats
		if limit != widget.DefaultWaitingChats {
			t.Fatalf("the widget holds %d", limit)
		}
		accepted, busy := 0, 0
		for net := 0; net < 30; net++ {
			for host := 1; host <= 10; host++ {
				err := f.start(fmt.Sprintf("2001:db8:0:%x::%x", net, host))
				switch {
				case err == nil:
					accepted++
				case errors.Is(err, widget.ErrBusy):
					busy++
				default:
					t.Fatalf("chat from /64 %d: %v", net, err)
				}
			}
		}
		if accepted != limit || busy != 300-limit {
			t.Errorf("accepted %d, refused as busy %d", accepted, busy)
		}
		if n := f.waitingInChat(t); n != limit {
			t.Errorf("%d chats wait for the staff, want %d", n, limit)
		}
		if cfg := f.widgets.Config(f.ctx, f.w, "192.0.2.1", "en"); !cfg.Busy {
			t.Error("the widget's config does not say busy")
		}
		for _, a := range f.agents {
			if f.pushes.per[a] != 1 {
				t.Errorf("agent %d got %d pushes", a, f.pushes.per[a])
			}
		}
		// The challenge costs the most extra bits while the widget is full.
		f.w.Challenge = widget.ChallengeProofOfWork
		if c, err := f.widgets.Challenge(f.ctx, f.w); err != nil || c.Bits != widget.DefaultPoWBits+widget.MaxExtraBits {
			t.Errorf("the challenge of a full widget: %+v %v", c, err)
		}
		f.w.Challenge = widget.ChallengeOff
		// Nobody answers: after AnswerMinutes every chat ends as missed and
		// the list is empty; new chats come in again.
		f.now = f.now.Add(time.Duration(f.w.Limits.AnswerMinutes)*time.Minute + time.Minute)
		if n, err := f.widgets.EndUnanswered(f.ctx); err != nil || n != limit {
			t.Fatalf("ended %d unanswered chats: %v", n, err)
		}
		if n := f.waitingInChat(t); n != 0 {
			t.Errorf("%d chats still wait after they were missed", n)
		}
		var missed int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM chat_messages WHERE system_code = 'visitor_missed'`).Scan(&missed); err != nil || missed != limit {
			t.Errorf("%d conversations say missed: %v", missed, err)
		}
		if err := f.start("2001:db8:1:1::1"); err != nil {
			t.Errorf("a new chat after the list drained: %v", err)
		}
	})
}

// After the burst, a widget takes new chats only slowly, however many
// addresses a script has.
func TestAWidgetTakesNewChatsSlowlyAfterABurst(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFlood(t, db)
		f.w.Limits.WaitingChats = 4
		for i := 0; i < 4; i++ {
			if err := f.start(fmt.Sprintf("2001:db8:2:%x::1", i)); err != nil {
				t.Fatal(err)
			}
		}
		// Ben answers them all, so the widget is not full; the bucket is empty.
		if _, err := db.Exec(f.ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, direction, created_at)
			SELECT id, 'account', ?, 'ben', 'Hi', 'out', ? FROM chat_conversations WHERE channel = 'web'`, f.agents[0], store.TimeValue(f.now)); err != nil {
			t.Fatal(err)
		}
		if err := f.start("2001:db8:3::1"); !errors.Is(err, widget.ErrBusy) {
			t.Errorf("a fifth chat right after the burst: %v", err)
		}
		// The config says busy before a visitor types.
		if cfg := f.widgets.Config(f.ctx, f.w, "192.0.2.1", "en"); !cfg.Busy {
			t.Error("the config of a widget with an empty bucket does not say busy")
		}
		f.now = f.now.Add(widget.BucketRefill / 4)
		if cfg := f.widgets.Config(f.ctx, f.w, "192.0.2.1", "en"); cfg.Busy {
			t.Error("the config says busy after the refill")
		}
		if err := f.start("2001:db8:4::1"); err != nil {
			t.Errorf("a chat after the refill: %v", err)
		}
	})
}

// A widget whose chats go to one person's extension gives each chat to
// them at once; it still counts as unanswered until they write, so the
// limit and the end of unanswered chats hold there too.
func TestAFloodToOnePersonsExtensionIsHeldBackToo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFlood(t, db)
		var ext int64
		if err := db.QueryRow(f.ctx, `SELECT id FROM extensions WHERE number = '201'`).Scan(&ext); err != nil {
			t.Fatal(err)
		}
		f.w.Destination = &calling.Destination{Kind: calling.KindExtension, ID: fmt.Sprint(ext)}
		accepted := 0
		for i := 0; i < 30; i++ {
			if err := f.start(fmt.Sprintf("2001:db8:5:%x::1", i)); err == nil {
				accepted++
			} else if !errors.Is(err, widget.ErrBusy) {
				t.Fatal(err)
			}
		}
		if accepted != f.w.Limits.WaitingChats {
			t.Errorf("accepted %d chats to one extension", accepted)
		}
		id, _ := widget.ParseID(f.w.ID)
		// Ben writes in one: it no longer counts.
		var conv int64
		if err := db.QueryRow(f.ctx, `SELECT id FROM chat_conversations WHERE channel = 'web' ORDER BY id LIMIT 1`).Scan(&conv); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(f.ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, direction, created_at)
			VALUES (?, 'account', ?, 'ben', 'Hi', 'out', ?)`, conv, f.agents[0], store.TimeValue(f.now)); err != nil {
			t.Fatal(err)
		}
		if n, err := f.widgets.Waiting(f.ctx, id); err != nil || n != f.w.Limits.WaitingChats-1 {
			t.Errorf("%d unanswered after ben wrote in one: %v", n, err)
		}
		f.now = f.now.Add(time.Duration(f.w.Limits.AnswerMinutes)*time.Minute + time.Minute)
		if n, err := f.widgets.EndUnanswered(f.ctx); err != nil || n != f.w.Limits.WaitingChats-1 {
			t.Errorf("ended %d unanswered chats to one extension: %v", n, err)
		}
	})
}

// A widget whose chats wait long (a long answer time and room for many)
// does not keep the chats of other widgets from ending: the job looks at
// every candidate, not only the first page of them.
func TestUnansweredChatsEndBehindAWidgetThatWaitsLong(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFlood(t, db)
		// The job reads five chats at a time.
		f.widgets = widget.NewService(widget.Options{DB: db, Now: func() time.Time { return f.now }, PollWait: time.Millisecond, EndPage: 5})
		connect(f.chat, f.widgets)
		slow := f.w
		slow.ID, slow.Name, slow.PublicKey = "", "Shop", ""
		slow.Limits.AnswerMinutes = widget.MaxAnswerMinutes
		err := db.InTx(f.ctx, func(tx *store.Tx) error {
			id, err := widget.Create(f.ctx, tx, f.now, &slow)
			if err != nil {
				return err
			}
			slow, err = widget.Get(f.ctx, tx, id)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 5; i++ {
			if _, _, err := f.widgets.StartSession(f.ctx, slow, widget.Visitor{Address: fmt.Sprintf("2001:db8:5:%x::1", i)},
				widget.StartInput{Name: "Shopper", Text: "Hello", PageURL: "https://www.fernhill.example/"}); err != nil {
				t.Fatalf("chat %d of the shop: %v", i, err)
			}
		}
		if err := f.start("2001:db8:6::1"); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(time.Duration(f.w.Limits.AnswerMinutes)*time.Minute + time.Minute)
		if n, err := f.widgets.EndUnanswered(f.ctx); err != nil || n != 1 {
			t.Errorf("ended %d unanswered chats, want the website's one: %v", n, err)
		}
	})
}
