package queuestore

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// A queue mails its supervisors about the events it is set to (#307): a
// failed callback at once, the callers who hung up in one digest, each in
// the supervisor's language; a supervisor without an address or with a
// disabled account gets none, and a withheld caller shows no number.
func TestAQueueMailsItsSupervisorsWhatItIsSetTo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		sealer, err := auth.NewSealer(strings.Repeat("s", 32))
		if err != nil {
			t.Fatal(err)
		}
		files, err := static.Files("")
		if err != nil {
			t.Fatal(err)
		}
		bundle := i18n.New(static.Sub(files, "lang"))
		if err := bundle.Load(); err != nil {
			t.Fatal(err)
		}
		mail := pbxmail.New(pbxmail.Options{Store: db, Sealer: sealer, Transport: &pbxmail.Sink{Dir: t.TempDir()}})
		if err := pbxmail.Store(f.ctx, db, signinproof.ForTest(), sealer, pbxmail.Settings{Host: "mail.fernhill-it.example", Port: 587,
			Security: "starttls", FromAddress: "pbx@fernhill-it.example"}, time.Now()); err != nil {
			t.Fatal(err)
		}
		ms := &MailSender{Mail: mail, I18n: bundle, BaseURL: func(context.Context) string { return "https://pbx.fernhill-it.example" }}

		// Supervisors: Clara (German, an address), one without an address
		// and one whose account is disabled
		now := store.TimeValue(time.Now())
		addSupervisor := func(number, username, email, lang, status string) int64 {
			ext := f.extension(number)
			var acc int64
			f.tx(func(tx *store.Tx) error {
				var err error
				acc, err = tx.Insert(f.ctx, `INSERT INTO accounts (username, email, first_name, language, status, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?)`, username, email, strings.ToUpper(username[:1])+username[1:], lang, status, now, now)
				if err != nil {
					return err
				}
				_, err = tx.Exec(f.ctx, `UPDATE extensions SET account_id = ? WHERE id = ?`, acc, ext)
				return err
			})
			return ext
		}
		sups := []int64{addSupervisor("201", "clara", "clara@fernhill-it.example", "de", "active"),
			addSupervisor("202", "noaddress", "", "", "active"),
			addSupervisor("203", "gone", "gone@fernhill-it.example", "", "disabled")}
		x := Defaults()
		x.Number, x.Name, x.DepartmentID = "700", "Support", f.dept
		x.SupervisorMails = []string{string(queues.NoticeCallbackFailed), string(queues.NoticeAbandoned)}
		var q int64
		f.tx(func(tx *store.Tx) error {
			var err error
			if q, err = f.s.Store.Create(f.ctx, tx, x); err != nil {
				return err
			}
			for _, ext := range sups {
				if _, err := tx.Exec(f.ctx, `INSERT INTO queue_supervisors (queue_id, extension_id) VALUES (?, ?)`, q, ext); err != nil {
					return err
				}
			}
			return nil
		})
		f.s.SetMailer(ms)
		queued := func() []string {
			t.Helper()
			rows, err := db.Query(f.ctx, `SELECT recipient, language, kind, subject FROM mail_queue ORDER BY id`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var out []string
			for rows.Next() {
				var to, lang, kind, subject string
				if err := rows.Scan(&to, &lang, &kind, &subject); err != nil {
					t.Fatal(err)
				}
				out = append(out, to+" "+lang+" "+kind+" "+subject)
			}
			return out
		}
		batched := func() int {
			var n int
			if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM queue_mail_batch`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		at := time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC)
		qid := strconv.FormatInt(q, 10)

		// Off for this queue: no mail, nothing kept
		f.s.mailNotice(f.ctx, queues.Notice{Kind: queues.NoticeCallbackBooked, QueueID: qid, Caller: "+493023125417", At: at})
		f.s.mailNotice(f.ctx, queues.Notice{Kind: queues.NoticeSLABreached, QueueID: qid, Caller: "+493023125417", At: at})
		if got := queued(); len(got) != 0 || batched() != 0 {
			t.Fatalf("mails for events the queue does not mail: %q, %d kept", got, batched())
		}
		// A failed callback goes out at once, to Clara alone
		f.s.mailNotice(f.ctx, queues.Notice{Kind: queues.NoticeCallbackFailed, QueueID: qid, Caller: "+493023125417",
			CallerName: "Nordlicht Bäckerei", At: at})
		want := []string{"clara@fernhill-it.example de queue_callback_failed Rückruf an Nordlicht Bäckerei (+493023125417) fehlgeschlagen"}
		if got := queued(); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("queued %q, want %q", got, want)
		}
		// Callers who hung up wait for the digest
		f.s.mailNotice(f.ctx, queues.Notice{Kind: queues.NoticeAbandoned, QueueID: qid, At: at, Wait: 75 * time.Second})
		f.s.mailNotice(f.ctx, queues.Notice{Kind: queues.NoticeAbandoned, QueueID: qid, Caller: "+493023125418", At: at.Add(time.Minute),
			Wait: 30 * time.Second})
		if n := len(queued()); n != 1 || batched() != 2 {
			t.Fatalf("%d mails and %d kept before the digest, want 1 and 2", n, batched())
		}
		// A queue that cannot be read keeps its callers for the next digest
		rename := func(from, to string) {
			if _, err := db.Exec(f.ctx, `ALTER TABLE `+from+` RENAME TO `+to); err != nil {
				t.Fatal(err)
			}
		}
		rename("queue_agents", "queue_agents_away")
		f.s.sendDigests(f.ctx)
		rename("queue_agents_away", "queue_agents")
		if n := len(queued()); n != 1 || batched() != 2 {
			t.Fatalf("%d mails and %d kept after a digest that failed, want 1 and 2", n, batched())
		}
		f.s.sendDigests(f.ctx)
		want = append(want, "clara@fernhill-it.example de queue_digest Anrufer zum Nachsehen in 700 Support")
		if got := queued(); strings.Join(got, "\n") != strings.Join(want, "\n") || batched() != 0 {
			t.Fatalf("after the digest: %q and %d kept, want %q and none", got, batched(), want)
		}

		// The digest names the hidden caller as such and the other by number
		got, err := Get(f.ctx, db, q)
		if err != nil {
			t.Fatal(err)
		}
		m, err := ms.render(supervisor{address: "clara@fernhill-it.example", name: "Clara", language: "de"}, got, mailOne{lines: []digestLine{
			{kind: queues.NoticeAbandoned, wait: 75 * time.Second, at: at},
			{kind: queues.NoticeAbandoned, caller: "+493023125418", wait: 30 * time.Second, at: at.Add(time.Minute)},
		}}, "https://pbx.fernhill-it.example")
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"Beim Warten aufgelegt:", "Unterdrückte Nummer, gewartet 1:15, 09:30", "+493023125418, gewartet 0:30, 09:31",
			"https://pbx.fernhill-it.example/supervisor/live"} {
			if !strings.Contains(m.Text, line) {
				t.Errorf("the digest lacks %q:\n%s", line, m.Text)
			}
		}
	})
}
