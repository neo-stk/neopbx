package chat

import (
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/chattest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

func (world *smsWorld) startText(viewer Viewer, line int64, to string) error {
	_, _, err := world.s.Create(world.ctx, viewer, act, CreateInput{Kind: KindExternal, NumberID: idText(line), To: to, Body: "Hello"})
	return err
}

func expectTextRefusal(t *testing.T, err error, code string) {
	t.Helper()
	if problem, ok := AsProblem(err); !ok || problem.Status != 400 || problem.Code != code {
		t.Errorf("got %v, want 400 %s", err, code)
	}
}

func TestSMSChecksTheSendingDepartment(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				world := newSMSWorld(t, db)
				ctx, now := world.ctx, store.TimeValue(world.clock.now())
				other := world.account("eva", world.support, "user")
				world.extension("301", world.support, other)
				var line int64
				world.tx(func(tx *store.Tx) error {
					did, err := tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES ('+493023125006', (SELECT trunk_id FROM dids WHERE number = ?), ?, ?, ?)`, ourNumber, world.support, now, now)
					if err != nil {
						return err
					}
					line, err = tx.Insert(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, created_at, updated_at) VALUES (?, ?, ?, ?)`, did, world.support, now, now)
					if err != nil {
						return err
					}
					_, err = tx.Exec(ctx, `INSERT INTO blocked_numbers (department_id, pattern, direction, created_at) VALUES
						(?, '+4930231258*', 'outbound', ?), (?, '*701', 'both', ?), (NULL, '*702', 'both', ?), (NULL, '*703', 'inbound', ?)`, world.main, now, world.support, now, now, now)
					return err
				})
				if multi {
					if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				ben, eva := world.viewer(world.ben), world.viewer(other)
				wantErr(t, "other line", world.startText(ben, line, "+493023125703"), ErrSMSNumberNotFound)
				wantErr(t, "other department", world.startText(eva, world.number, "+493023125703"), ErrSMSNumberNotFound)
				expectTextRefusal(t, world.startText(ben, world.number, "030 23125 801"), "chat_sms_not_allowed")
				expectTextRefusal(t, world.startText(eva, line, "+493023125701"), "chat_sms_not_allowed")
				expectTextRefusal(t, world.startText(ben, world.number, "+493023125702"), "chat_sms_not_allowed")
				expectTextRefusal(t, world.startText(eva, line, "+493023125702"), "chat_sms_not_allowed")
				for _, err := range []error{world.startText(ben, world.number, "+493023125701"), world.startText(eva, line, "+493023125801"), world.startText(ben, world.number, "+493023125703")} {
					if err != nil {
						t.Fatal(err)
					}
				}
				if count := must(world.s.SendQueued(ctx)); count != 3 || len(world.ch.sent) != 3 {
					t.Fatalf("simulator received %d messages, want 3", count)
				}
			})
		})
	}
}

func TestSMSChecksEmergencyNumbersBeforeLocalExpansionAndOnReply(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		world := newSMSWorld(t, db)
		if err := db.SetConfig(world.ctx, calling.KeyAreaCode, "30"); err != nil {
			t.Fatal(err)
		}
		ben := world.viewer(world.ben)
		for _, number := range chattest.EmergencyRecipients {
			expectTextRefusal(t, world.startText(ben, world.number, number), "chat_sms_call_instead")
			chattest.CheckRows(t, db, 0, 0, 0)
		}
		world.inbound("112", "Hello")
		var id int64
		if err := db.QueryRow(world.ctx, `SELECT id FROM chat_conversations WHERE state = 'waiting'`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		_, err := world.s.Send(world.ctx, ben, act, id, SendInput{Body: "Answer"})
		expectTextRefusal(t, err, "chat_sms_call_instead")
		for _, number := range chattest.EmergencyRecipients {
			chattest.SetRecipient(t, db, number)
			_, err := world.s.Send(world.ctx, ben, act, id, SendInput{Body: "Answer"})
			expectTextRefusal(t, err, "chat_sms_call_instead")
			chattest.CheckRows(t, db, 1, 1, 1)
		}
		if err := world.startText(ben, world.number, "２３١٢٥\u202f1\u200b12"); err != nil {
			t.Fatal(err)
		}
		if count := must(world.s.SendQueued(world.ctx)); count != 1 || world.ch.sent[0].To.Address != "+493023125112" {
			t.Errorf("simulator received %d messages, want only the ordinary local number", count)
		}
		if err := world.startText(ben, world.number, "23125 112"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(world.ctx, `UPDATE chat_contacts SET address = ? WHERE address = '+493023125112'`, "+49\u202f１\u200b١2"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if count := must(world.s.SendQueued(world.ctx)); count != 0 || len(world.ch.sent) != 1 {
				t.Fatal("an emergency text reached the simulator")
			}
		}
		var reason string
		if err := db.QueryRow(world.ctx, `SELECT delivery_error FROM chat_messages WHERE delivery = 'failed' AND attempts = 1`).Scan(&reason); err != nil || reason != "chat_sms_call_instead" {
			t.Errorf("late refusal: %q, %v", reason, err)
		}
	})
}

func TestSMSChecksBarringAndCountryLimits(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		world := newSMSWorld(t, db)
		ctx, ben := world.ctx, world.viewer(world.ben)
		const to = "+493023125851"
		set := func(value string) {
			if _, err := db.Exec(ctx, `UPDATE extensions SET outbound_calls = ? WHERE id = ?`, value, world.benExt); err != nil {
				t.Fatal(err)
			}
		}
		set(calling.OutboundInternal)
		expectTextRefusal(t, world.startText(ben, world.number, to), "chat_sms_not_allowed")
		set(calling.OutboundNational)
		if err := db.SetConfig(ctx, calling.KeyCountry, "AT"); err != nil {
			t.Fatal(err)
		}
		expectTextRefusal(t, world.startText(ben, world.number, to), "chat_sms_not_allowed")
		set(calling.OutboundAll)
		world.tx(func(tx *store.Tx) error {
			return security.SaveServerLimits(ctx, tx, world.clock.now(), security.Limits{AllowedCountries: []string{"43"}})
		})
		expectTextRefusal(t, world.startText(ben, world.number, to), "chat_sms_not_allowed")
		world.tx(func(tx *store.Tx) error {
			return security.SaveDepartmentLimits(ctx, tx, world.clock.now(), world.main, security.DepartmentLimits{AllowedCountries: &[]string{"49"}})
		})
		if err := world.startText(ben, world.number, to); err != nil {
			t.Fatal(err)
		}
		if count := must(world.s.SendQueued(ctx)); count != 1 {
			t.Errorf("sent %d, want 1", count)
		}
	})
}

func TestSMSRechecksRefusedRangesOnReplyAndRetry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		world := newSMSWorld(t, db)
		ctx, ben := world.ctx, world.viewer(world.ben)
		world.inbound("+493023125811", "Hello")
		id := mustID(world.only(ben, "waiting")[0].ID)
		must(world.s.Send(ctx, ben, act, id, SendInput{Body: "First"}))
		world.ch.fail = errors.New("temporary failure")
		if count := must(world.s.SendQueued(ctx)); count != 0 {
			t.Fatalf("sent %d while offline", count)
		}
		world.ch.fail = nil
		if _, err := db.Exec(ctx, `INSERT INTO refused_ranges (prefix, created_at) VALUES ('+49302312581', ?)`, store.TimeValue(world.clock.now())); err != nil {
			t.Fatal(err)
		}
		expectTextRefusal(t, world.startText(ben, world.number, "+493023125812"), "chat_sms_not_allowed")
		_, err := world.s.Send(ctx, ben, act, id, SendInput{Body: "Second"})
		expectTextRefusal(t, err, "chat_sms_not_allowed")
		if count := must(world.s.SendQueued(ctx)); count != 0 || len(world.ch.sent) != 0 {
			t.Errorf("sent %d, want 0", count)
		}
		page := must(world.s.Messages(ctx, ben, id, 0, 0, 50))
		if last := page.Items[len(page.Items)-1]; last.Delivery != DeliveryFailed || last.Body != "First" {
			t.Errorf("queued text: %+v", last)
		}
		// One number of the range is always allowed (#2695)
		if _, err := db.Exec(ctx, `INSERT INTO refused_ranges (prefix, allowed, created_at) VALUES ('+493023125813', 1, ?)`, store.TimeValue(world.clock.now())); err != nil {
			t.Fatal(err)
		}
		if err := world.startText(ben, world.number, "+493023125813"); err != nil {
			t.Errorf("a text to the allowed number: %v", err)
		}
	})
}

// A block written in national or international form stops texts to the
// number as it stops calls (#1944).
func TestABlockInNationalFormStopsTextsToTheNumber(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		world := newSMSWorld(t, db)
		ctx, now := world.ctx, store.TimeValue(world.clock.now())
		world.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO blocked_numbers (department_id, pattern, direction, created_at) VALUES
				(NULL, '03023125851', 'outbound', ?), (NULL, '0049302312586*', 'both', ?)`, now, now)
			return err
		})
		ben := world.viewer(world.ben)
		expectTextRefusal(t, world.startText(ben, world.number, "+493023125851"), "chat_sms_not_allowed")
		expectTextRefusal(t, world.startText(ben, world.number, "+493023125869"), "chat_sms_not_allowed")
		if err := world.startText(ben, world.number, "+493023125852"); err != nil {
			t.Fatal(err)
		}
	})
}
