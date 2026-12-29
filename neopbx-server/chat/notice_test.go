package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	_ "github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore" // the queue destination kind
)

// notices records the supervisor notices as the mailer would queue them.
type notices struct {
	ready bool
	sent  []sentNotice
}

type sentNotice struct {
	to int64
	n  WaitNotice
}

func (m *notices) Ready(context.Context, store.Querier) bool { return m.ready }
func (m *notices) Wake()                                     {}
func (m *notices) QueueWaitNotice(_ context.Context, _ *store.Tx, a NoticeAccount, n WaitNotice) error {
	m.sent = append(m.sent, sentNotice{to: a.ID, n: n})
	return nil
}

// take answers the notices sent since the last call.
func (m *notices) take() []sentNotice {
	out := m.sent
	m.sent = nil
	return out
}

// noticeWorld is the SMS world with a supervisor notice on the number.
type noticeWorld struct {
	*smsWorld
	m *notices
}

func newNoticeWorld(t *testing.T, db *store.DB, minutes int) *noticeWorld {
	w := &noticeWorld{smsWorld: newSMSWorld(t, db), m: &notices{ready: true}}
	if minutes != 0 {
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{SupervisorNoticeMinutes: &minutes}))
	}
	return w
}

// sweep runs the notices on a service and answers who got one.
func (w *noticeWorld) sweep(s *Service) []sentNotice {
	w.t.Helper()
	if _, err := s.NotifyWaiting(w.ctx, w.m); err != nil {
		w.t.Fatal(err)
	}
	return w.m.take()
}

func recipients(list []sentNotice) []int64 {
	var out []int64
	for _, s := range list {
		out = append(out, s.to)
	}
	slices.Sort(out)
	return out
}

func (w *noticeWorld) waitingID(v Viewer) int64 {
	w.t.Helper()
	list := w.only(v, "waiting")
	if len(list) != 1 {
		w.t.Fatalf("%d waiting conversations", len(list))
	}
	return mustID(list[0].ID)
}

// The notice goes out once the minutes pass, not before, once per waiting
// stretch, to the supervisors only, and without the text or the whole
// number of the sender.
func TestASupervisorNoticeGoesOutOnceAfterTheMinutes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newNoticeWorld(t, db, 15)
		start := w.clock.now()
		w.inbound("+493023125831", "Is my order 4711 ready?")
		w.clock.add(15*time.Minute - time.Second)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Fatalf("a notice before the minutes passed: %+v", got)
		}
		w.clock.add(time.Second)
		got := w.sweep(w.s)
		if !slices.Equal(recipients(got), []int64{w.mia}) {
			t.Fatalf("the notice went to %v, want mia %d (ben %d, carl %d, dan %d)", recipients(got), w.mia, w.ben, w.carl, w.dan)
		}
		n := got[0].n
		id := w.waitingID(w.viewer(w.mia))
		if n.ConversationID != idText(id) || n.Number != ourNumber || n.Sender != "...831" || n.Destination != "600 Support line" ||
			!n.Since.Equal(start) || n.Waited != 15*time.Minute {
			t.Errorf("the notice %+v", n)
		}
		if all := fmt.Sprintf("%#v", n); strings.Contains(all, "order") || strings.Contains(all, "4711") || strings.Contains(all, "23125831") {
			t.Errorf("the notice carries the message or the number: %s", all)
		}
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a second notice for the same stretch: %+v", got)
		}
		// More messages of the same person, still unanswered: the same stretch.
		w.inbound("+493023125831", "Hello?")
		w.clock.add(time.Hour)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a notice for a later message of the same stretch: %+v", got)
		}
		// Ben answers (and takes it); mia hands it back to the ring group.
		// The contact got an answer, so nothing waits.
		bv, mv := w.viewer(w.ben), w.viewer(w.mia)
		must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "Yes, come by."}))
		must(w.s.Transfer(w.ctx, mv, act, id, TransferInput{Destination: &calling.Destination{Kind: "ring_group", ID: idText(w.ringGroup)}}))
		w.clock.add(time.Hour)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a notice for an answered conversation: %+v", got)
		}
		// The contact writes again: a new stretch, told again after the minutes.
		again := w.clock.now()
		w.inbound("+493023125831", "One more thing")
		w.clock.add(14 * time.Minute)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a notice before the new stretch's minutes: %+v", got)
		}
		w.clock.add(time.Minute)
		got = w.sweep(w.s)
		if !slices.Equal(recipients(got), []int64{w.mia}) || !got[0].n.Since.Equal(again) || got[0].n.ConversationID != idText(id) {
			t.Errorf("the new stretch's notice %+v", got)
		}
	})
}

// With the setting at 0 (the default) nothing is sent, however long a
// conversation waits, and a mailer that cannot send yet marks nothing.
func TestNoSupervisorNoticeWithTheSettingOff(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newNoticeWorld(t, db, 0)
		w.inbound("+493023125831", "Hello")
		w.clock.add(48 * time.Hour)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a notice with the setting off: %+v", got)
		}
		ten := 10
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{SupervisorNoticeMinutes: &ten}))
		w.m.ready = false
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a notice without mail: %+v", got)
		}
		w.m.ready = true
		if got := w.sweep(w.s); len(got) != 1 {
			t.Errorf("once mail works the waiting conversation is told: %+v", got)
		}
	})
}

// Taking or answering a conversation before the minutes pass sends
// nothing.
func TestNoSupervisorNoticeWhenSomeoneTakesOrAnswersFirst(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newNoticeWorld(t, db, 15)
		bv, cv := w.viewer(w.ben), w.viewer(w.carl)
		w.inbound("+493023125831", "Hello")
		taken := w.waitingID(bv)
		w.clock.add(5 * time.Minute)
		must(w.s.Take(w.ctx, bv, act, taken))
		w.inbound("+493023125832", "Hi there")
		answered := w.waitingID(cv)
		w.clock.add(5 * time.Minute)
		must(w.s.Send(w.ctx, cv, act, answered, SendInput{Body: "How can I help?"}))
		w.clock.add(time.Hour)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Errorf("a notice for a taken or answered conversation: %+v", got)
		}
	})
}

// The waiting time comes from the stored messages: a server that restarts
// halfway still tells the supervisors at the minute, and one that restarts
// after the notice does not tell them again.
func TestTheSupervisorNoticeSurvivesARestart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newNoticeWorld(t, db, 15)
		w.inbound("+493023125831", "Hello")
		w.clock.add(10 * time.Minute)
		if got := w.sweep(w.s); len(got) != 0 {
			t.Fatalf("a notice after 10 minutes: %+v", got)
		}
		restarted := func() *Service {
			return New(Options{DB: db, Bus: w.bus, FilesDir: t.TempDir(), Channels: channel.NewRegistry(), Now: w.clock.now})
		}
		w.clock.add(5 * time.Minute)
		if got := w.sweep(restarted()); len(got) != 1 || got[0].n.Waited != 15*time.Minute {
			t.Fatalf("after a restart: %+v", got)
		}
		w.clock.add(time.Hour)
		if got := w.sweep(restarted()); len(got) != 0 {
			t.Errorf("told again after a second restart: %+v", got)
		}
	})
}

// A conversation for a queue goes to the queue's supervisors who supervise
// the chat there; agents, supervisors of other queues and people without
// chat.edit get nothing, nor does a supervisor who turned the chat's mails
// off. A queue without such a supervisor falls back to the chat's
// supervisors of the department.
func TestTheSupervisorNoticeGoesToTheSupervisorsOfTheDestination(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newNoticeWorld(t, db, 5)
		ivy, otto, eve := w.account("ivy", w.main, "manager"), w.account("otto", w.main, "manager"), w.account("eve", w.main, "user")
		muted := w.account("muriel", w.main, "manager")
		ivyExt, ottoExt, eveExt := w.extension("210", w.main, ivy), w.extension("211", w.main, otto), w.extension("212", w.main, eve)
		mutedExt := w.extension("213", w.main, muted)
		var queue, other int64
		w.tx(func(tx *store.Tx) error {
			now := store.TimeValue(w.clock.now())
			var err error
			if queue, err = tx.Insert(w.ctx, `INSERT INTO queues (number, department_id, name, strategy, created_at, updated_at)
				VALUES ('700', ?, 'Support', 'ring_all', ?, ?)`, w.main, now, now); err != nil {
				return err
			}
			if other, err = tx.Insert(w.ctx, `INSERT INTO queues (number, department_id, name, strategy, created_at, updated_at)
				VALUES ('701', ?, 'Sales', 'ring_all', ?, ?)`, w.main, now, now); err != nil {
				return err
			}
			for _, r := range [][2]int64{{queue, ivyExt}, {queue, eveExt}, {queue, mutedExt}, {other, ottoExt}} {
				if _, err := tx.Exec(w.ctx, `INSERT INTO queue_supervisors (queue_id, extension_id) VALUES (?, ?)`, r[0], r[1]); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(w.ctx, `INSERT INTO queue_agents (queue_id, extension_id, position, logged_in) VALUES (?, ?, 0, 1)`, queue, w.benExt); err != nil {
				return err
			}
			_, err = tx.Exec(w.ctx, `INSERT INTO chat_preferences (account_id, digest_mail, updated_at) VALUES (?, 0, ?)`, muted, now)
			return err
		})
		route := func(q int64) {
			must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{Destination: calling.DestPatch{Set: true, Value: &calling.Destination{Kind: "queue", ID: idText(q)}}}))
		}
		route(queue)
		w.inbound("+493023125831", "Hello")
		w.clock.add(5 * time.Minute)
		if got := recipients(w.sweep(w.s)); !slices.Equal(got, []int64{ivy}) {
			t.Errorf("the queue's notice went to %v, want ivy %d (mia %d, otto %d, eve %d, muriel %d, ben %d)",
				got, ivy, w.mia, otto, eve, muted, w.ben)
		}
		// A queue whose supervisor has no chat.edit there: the chat's supervisors.
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `DELETE FROM queue_supervisors WHERE queue_id = ? AND extension_id <> ?`, queue, eveExt)
			return err
		})
		w.inbound("+493023125832", "Hi")
		w.clock.add(5 * time.Minute)
		if got := recipients(w.sweep(w.s)); !slices.Equal(got, []int64{w.mia, ivy, otto}) {
			t.Errorf("without a queue supervisor the notice went to %v, want mia %d, ivy %d, otto %d", got, w.mia, ivy, otto)
		}
	})
}

// The setting takes 0 or 1 to 1440 minutes, in the answer and the audit.
func TestTheSupervisorNoticeBoundsAreChecked(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newNoticeWorld(t, db, 0)
		mv := w.viewer(w.mia)
		for _, bad := range []int{-1, 1441, 100000} {
			_, err := w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, SMSNumberInput{SupervisorNoticeMinutes: &bad})
			wantErr(t, fmt.Sprintf("%d minutes", bad), err, ErrSettingsInvalid)
		}
		for _, good := range []int{1, 1440, 0, 30} {
			n := must(w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, SMSNumberInput{SupervisorNoticeMinutes: &good}))
			if n.SupervisorNoticeMinutes != good {
				t.Errorf("%d minutes answered %d", good, n.SupervisorNoticeMinutes)
			}
		}
		if list := must2n(t, w.s, mv); len(list) != 1 || list[0].SupervisorNoticeMinutes != 30 {
			t.Errorf("the list %+v", list)
		}
		var raw string
		if err := db.QueryRow(w.ctx, `SELECT details FROM audit_log WHERE action = 'chat.sms_number_updated' ORDER BY id DESC LIMIT 1`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var details map[string]any
		if err := json.Unmarshal([]byte(raw), &details); err != nil || details["supervisor_notice_minutes"] != float64(30) {
			t.Errorf("the audit details %s", raw)
		}
		// A new number refuses it too.
		var did int64
		w.tx(func(tx *store.Tx) error {
			now := store.TimeValue(w.clock.now())
			var err error
			did, err = tx.Insert(w.ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at)
				SELECT '+493023125006', trunk_id, department_id, ?, ? FROM dids WHERE number = ?`, now, now, ourNumber)
			return err
		})
		didID, bad := idText(did), 2000
		_, err := w.s.CreateSMSNumber(w.ctx, mv, act, SMSNumberInput{DIDID: &didID, SupervisorNoticeMinutes: &bad})
		wantErr(t, "a new number with 2000 minutes", err, ErrSettingsInvalid)
	})
}
