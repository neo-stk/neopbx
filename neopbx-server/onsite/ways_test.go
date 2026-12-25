package onsite

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// What the people on site read: who called, from which phone and place, when,
// and the number to call back (47 CFR 9.3, MLTS notification).
func TestANoticeSaysWhoCalledFromWhereAndTheNumberToCallBack(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx, now := context.Background(), time.Date(2026, 12, 25, 15, 4, 0, 0, time.UTC)
		at := store.TimeValue(now)
		ids := map[string]int64{}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			insert := func(name, q string, args ...any) error {
				id, err := tx.Insert(ctx, q, args...)
				ids[name] = id
				return err
			}
			var dept int64
			if err := tx.QueryRow(ctx, `SELECT MIN(id) FROM departments`).Scan(&dept); err != nil {
				return err
			}
			for _, p := range []struct{ name, number string }{{"Ada", "201"}, {"Ben", "202"}} {
				if err := insert(p.name, `INSERT INTO accounts (username, first_name, last_name, email, created_at, updated_at) VALUES (?, ?, 'Lang', ?, ?, ?)`,
					strings.ToLower(p.name), p.name, strings.ToLower(p.name)+"@fernhill.example", at, at); err != nil {
					return err
				}
				if err := insert(p.number, `INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES (?, ?, ?, '', ?, ?)`,
					p.number, dept, ids[p.name], at, at); err != nil {
					return err
				}
			}
			for name, kind := range map[string]string{"Reception phone": calling.DeviceDeskPhone, "iPhone": calling.DeviceApp} {
				if err := insert(name, `INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at) VALUES (?, ?, ?, 'udp', '', ?, ?)`,
					ids["201"], name, kind, at, at); err != nil {
					return err
				}
			}
			if err := SavePlace(ctx, tx, 0, Place{Location: office(), Extensions: []string{idText(ids["202"])}}, now); err != nil {
				return err
			}
			return SaveDevice(ctx, tx, ids["Reception phone"], Location{Floor: "3", Room: "312"}, now)
		}); err != nil {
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
		sealer, err := auth.NewSealer(strings.Repeat("k", 48))
		if err != nil {
			t.Fatal(err)
		}
		var posted []string
		var asked []int64
		var mu sync.Mutex
		w := &Teller{DB: db, I18n: bundle, Language: func() string { return "en" }, Mail: mail.New(mail.Options{Store: db, Sealer: sealer}),
			Post: func(_ context.Context, id int64, title string, accounts []int64, text string) (int64, error) {
				mu.Lock()
				posted, asked = append(posted, title+"\n"+text), append(asked, id)
				mu.Unlock()
				time.Sleep(20 * time.Millisecond) // as a database takes
				if len(accounts) != 1 || accounts[0] != ids["Ben"] {
					t.Errorf("written to %v", accounts)
				}
				return 77, nil
			}}
		notice := func(device string) Notice {
			n := NoticeOf(engine.EmergencyDial{CallID: "c1", Number: "911", ExtensionID: idText(ids["201"]), DeviceID: idText(ids[device]), CallerID: "+12125550100", At: now})
			if err := Describe(ctx, db, &n); err != nil {
				t.Fatal(err)
			}
			places, err := Read(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			n.Location = places.Where(n.DeviceID, n.Site, n.Roams)
			return n
		}
		for device, want := range map[string]string{
			"Reception phone": "Place: Floor 3, Room 312, 350 Fifth Avenue, New York, NY 10118, US",
			"iPhone":          "Place: The call came from an app or a browser, so the place is not known.",
		} {
			posted = nil
			if err := w.Message(ctx, []string{idText(ids["202"])}, notice(device)); err != nil {
				t.Fatal(err)
			}
			full := "Emergency calls\nAda Lang (201) called 911.\nWhen: 2026-12-25 15:04 (UTC)\nPhone: " + device + "\n" + want + "\nCall back: +12125550100"
			if len(posted) != 1 || posted[0] != full {
				t.Errorf("posted %q\nwant   %q", posted, full)
			}
		}
		if len(asked) != 2 || asked[0] != 0 || asked[1] != 77 {
			t.Errorf("the group of the first notice is not used again: %v", asked)
		}
		// Two first notices at once for a place without a group make one
		if err := SaveChat(ctx, db, 0, 0); err != nil {
			t.Fatal(err)
		}
		asked = nil
		var both sync.WaitGroup
		for range 2 {
			both.Go(func() {
				if err := w.Message(ctx, []string{idText(ids["202"])}, notice("iPhone")); err != nil {
					t.Error(err)
				}
			})
		}
		both.Wait()
		if !slices.Equal(asked, []int64{0, 77}) {
			t.Errorf("two notices at once asked for the groups %v, want a new one and the same again", asked)
		}
		if err := w.SendMail(ctx, "front.desk@fernhill.example", notice("Reception phone")); err != nil {
			t.Fatal(err)
		}
		var subject, body string
		if err := db.QueryRow(ctx, `SELECT subject, body FROM mail_queue`).Scan(&subject, &body); err != nil {
			t.Fatal(err)
		}
		if subject != "Emergency call to 911: Ada Lang (201)" || strings.Contains(body, "Fifth Avenue") {
			t.Errorf("queued %q, body in the clear: %v", subject, strings.Contains(body, "Fifth Avenue"))
		}
	})
}
