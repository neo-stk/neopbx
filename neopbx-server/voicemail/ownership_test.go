package voicemail

import (
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func (h *harness) assign(ext extension, name string) Box {
	h.t.Helper()
	var account *int64
	if name != "" {
		now := store.TimeValue(start)
		var id int64
		if _, err := h.db.Exec(h.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, name, now, now); err != nil {
			h.t.Fatal(err)
		}
		if err := h.db.QueryRow(h.ctx, `SELECT id FROM accounts WHERE username = ?`, name).Scan(&id); err != nil {
			h.t.Fatal(err)
		}
		if _, err := h.db.Exec(h.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, 1, 'user', ?) ON CONFLICT DO NOTHING`, id, now); err != nil {
			h.t.Fatal(err)
		}
		account = &id
	}
	calls, err := calling.New(h.db, testSecret)
	if err != nil {
		h.t.Fatal(err)
	}
	current, err := calling.GetExtension(h.ctx, h.db, ext.id)
	if err != nil {
		h.t.Fatal(err)
	}
	current.AccountID = account
	tx(h.t, h, func(tx txT) error {
		_, err := calls.UpdateExtension(h.ctx, tx, current)
		return err
	})
	h.refresh()
	return h.box(ext)
}

func TestSavedVoicemailNumberFollowsTheExtension(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	const number = "+493023125002"
	routing := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
		Numbers: []string{number}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}}, DIDs: map[string]engine.DID{}}
	harness := newHarnessWith(t, func(config *engine.Config) { config.Routing = engine.StaticRouting{R: routing} })
	ext, _ := harness.extension("201", "Sales", "sales", fake.Behaviour{})
	first := harness.assign(ext, "ben")
	now := store.TimeValue(start)
	if _, err := harness.db.Exec(harness.ctx, `INSERT INTO trunks (id, name, created_at, updated_at) VALUES (1, 'Carrier', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	didID, err := harness.db.Insert(harness.ctx, `INSERT INTO dids (number, trunk_id, department_id, destination_kind, destination_id, created_at, updated_at)
		VALUES (?, 1, 1, 'voicemail', ?, ?, ?)`, number, idText(first.ID), now, now)
	if err != nil {
		t.Fatal(err)
	}
	carrier := harness.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	call := func(want Box, count int) {
		t.Helper()
		did, err := calling.GetDID(harness.ctx, harness.db, didID)
		if err != nil || did.Destination == nil {
			t.Fatalf("read saved number: %v, %v", did.Destination, err)
		}
		routing.DIDs[number] = engine.DID{Number: number, TrunkID: "1", DepartmentID: "1", Destination: engine.Ref{Kind: engine.DestinationKind(did.Destination.Kind), ID: did.Destination.ID}}
		carrier.CallIn("03023125002", asterisk.Party{Number: "03023125950"}, nil)
		harness.sync()
		harness.advance(10 * time.Second)
		if !carrier.HangUp() {
			t.Fatalf("number stopped taking messages: saved box %s, expected %d", did.Destination.ID, want.ID)
		}
		harness.sync()
		harness.svc.Wait()
		if got := len(harness.messages(want)); got != count {
			t.Fatalf("box %d has %d messages, want %d (saved box %s)", want.ID, got, count, did.Destination.ID)
		}
	}
	call(first, 1)
	second := harness.assign(ext, "kim")
	call(second, 1)
	if len(harness.messages(first)) != 1 || first.ID == second.ID {
		t.Fatal("original message did not stay with its owner")
	}
	other, _ := harness.extension("202", "Support", "support", fake.Behaviour{})
	if moved := harness.assign(other, "ben"); moved.ID != first.ID {
		t.Fatal("original box did not move to the new extension")
	}
	call(second, 2)
	harness.assign(other, "")
	call(harness.assign(ext, ""), 1)
	if restored := harness.assign(ext, "ben"); restored.ID != first.ID {
		t.Fatal("did not restore the original box")
	}
	call(first, 2)
	if err := harness.db.InTx(harness.ctx, func(tx *store.Tx) error {
		return lifecycle.Delete(harness.ctx, tx, signinproof.ForTest(), first.AccountID)
	}); err != nil {
		t.Fatal(err)
	}
	harness.refresh()
	unassigned := harness.box(ext)
	if unassigned.AccountID != 0 || unassigned.ID == first.ID {
		t.Fatal("deleting the account did not leave an unassigned mailbox")
	}
	call(unassigned, 1)
}

func TestDetachedBoxNotifiesItsOwner(t *testing.T) {
	harness := newHarness(t)
	ext, _ := harness.extension("201", "Sales", "sales", fake.Behaviour{})
	box := harness.assign(ext, "ben")
	message := harness.putMessage(box, "+493023125017", start, false)
	harness.assign(ext, "kim")
	bus := events.NewBus()
	harness.svc.SetBus(bus)
	sub := bus.Subscribe(live.BusType)
	defer bus.Unsubscribe(sub)
	harness.svc.PublishMessageCreated(harness.ctx, box.ID, message.ID)
	select {
	case event := <-sub.Ch:
		change := event.Payload.(*live.Message)
		if !slices.Equal(change.Audience.Accounts, []int64{box.AccountID}) || len(change.Audience.Extensions) != 0 || change.Voicemail.NewMessages != 1 {
			t.Fatalf("wrong audience or count: %+v %+v", change.Audience, change.Voicemail)
		}
	default:
		t.Fatal("missing voicemail notice")
	}
}

func TestSavedMenuOptionFollowsTheExtension(t *testing.T) {
	harness := newHarness(t)
	ext, _ := harness.extension("201", "Sales", "sales", fake.Behaviour{})
	first := harness.assign(ext, "ben")
	options := `[{"key":"1","action":"destination","destination":{"kind":"voicemail","id":"` + idText(first.ID) + `"}},{"key":"2","action":"repeat"}]`
	now := store.TimeValue(start)
	menuID, err := harness.db.Insert(harness.ctx, `INSERT INTO ivr_menus (number, department_id, name, options, timeout_kind, timeout_id, created_at, updated_at)
		VALUES ('601', 1, 'Support', ?, 'voicemail', ?, ?, ?)`, options, idText(first.ID), now, now)
	if err != nil {
		t.Fatal(err)
	}
	second := harness.assign(ext, "kim")
	menu, err := ivr.Get(harness.ctx, harness.db, menuID)
	if err != nil || len(menu.Options) != 2 || menu.Options[0].Destination == nil || menu.Options[0].Destination.ID != idText(second.ID) || menu.Options[1].Key != "2" {
		t.Fatalf("menu option after reassignment: %+v, %v", menu.Options, err)
	}
	if menu.TimeoutDestination == nil || menu.TimeoutDestination.ID != idText(second.ID) {
		t.Fatalf("menu timeout after reassignment: %+v", menu.TimeoutDestination)
	}
}

func TestPhoneMenuRejectsAnOutdatedBox(t *testing.T) {
	harness := newHarness(t)
	ext, phone := harness.extension("201", "Sales", "sales", fake.Behaviour{})
	box := harness.assign(ext, "ben")
	harness.putMessage(box, "+493023125017", start, false)
	harness.until("the lamp on", func() bool { count, ok := harness.lamps.of(ext.id); return ok && count[0] == 1 })
	harness.svc.refreshing.Lock()
	defer harness.svc.refreshing.Unlock()
	if _, err := harness.db.Exec(harness.ctx, `UPDATE voicemail_boxes SET extension_id = NULL WHERE id = ?`, box.ID); err != nil {
		t.Fatal(err)
	}
	phone.Dial("*97")
	harness.sync()
	if harness.played("voicemail/main_menu") || harness.played("voicemail/new_messages-one") {
		t.Fatalf("phone opened an outdated box: %v", harness.ast.Actions())
	}
	if !harness.played("general/goodbye") {
		t.Fatalf("menu did not end: %v", harness.ast.Actions())
	}
}

func TestAccountDeletionAuditsOnlyTheCommittedBox(t *testing.T) {
	harness := newHarness(t)
	ext, _ := harness.extension("201", "Sales", "sales", fake.Behaviour{})
	box := harness.assign(ext, "ben")
	harness.putMessage(box, "+493023125017", start, false)
	harness.putMessage(box, "+493023125018", start, true)
	harness.assign(ext, "kim")
	rollback := errors.New("rollback")
	remove := func(result error) error {
		return harness.db.InTx(harness.ctx, func(tx *store.Tx) error {
			if err := lifecycle.Delete(harness.ctx, tx, signinproof.ForTest(), box.AccountID); err != nil {
				return err
			}
			return result
		})
	}
	if err := remove(rollback); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	var count int
	const query = ` FROM audit_log WHERE action = 'voicemail.box_deleted' AND target_type = 'voicemail_box' AND target_id = ?`
	if err := harness.db.QueryRow(harness.ctx, `SELECT COUNT(*)`+query, idText(box.ID)).Scan(&count); err != nil || count != 0 || len(harness.messages(box)) != 2 {
		t.Fatalf("rollback: %d audit entries, %v", count, err)
	}
	if err := remove(nil); err != nil {
		t.Fatal(err)
	}
	var via, raw string
	if err := harness.db.QueryRow(harness.ctx, `SELECT via, details`+query, idText(box.ID)).Scan(&via, &raw); err != nil {
		t.Fatal(err)
	}
	var details map[string]any
	if json.Unmarshal([]byte(raw), &details) != nil || via != "system" || details["reason"] != "account_deleted" || details["messages"] != float64(2) {
		t.Fatalf("box deletion: %s %s", via, raw)
	}
}

func TestDetachedBoxKeepsItsMailAndMessages(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		now := store.TimeValue(start)
		account, err := db.Insert(ctx, `INSERT INTO accounts (username, email, created_at, updated_at) VALUES ('ben', 'ben@example.org', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		ext, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('201', 1, ?, 'Ben', ?, ?)`, account, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureBoxes(ctx, db, DeliveryNotify, start); err != nil {
			t.Fatal(err)
		}
		before, err := BoxOfExtension(ctx, db, ext)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM extensions WHERE id = ?`, ext); err != nil {
			t.Fatal(err)
		}
		if ids, err := orphanBoxes(ctx, db); err != nil || len(ids) != 0 {
			t.Errorf("housekeeping would delete boxes %v: %v", ids, err)
		}
		if list, err := recipients(ctx, db, before); err != nil || len(list) != 1 || list[0].accountID != account {
			t.Errorf("mail recipients after deletion: %v, %v", list, err)
		}
		shared, err := db.Insert(ctx, `INSERT INTO voicemail_boxes (kind, department_id, operator_kind, operator_id, created_at, updated_at)
			VALUES ('shared', 1, 'voicemail', ?, ?, ?)`, idText(before.ID), now, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return lifecycle.Delete(ctx, tx, signinproof.ForTest(), account) }); err != nil {
			t.Fatal(err)
		}
		if _, err := GetBox(ctx, db, before.ID); err != ErrBoxNotFound {
			t.Fatalf("deleted account's box: %v", err)
		}
		if got, err := GetBox(ctx, db, shared); err != nil || got.Operator.ID != "" {
			t.Fatalf("shared box points at deleted account's box: %+v, %v", got.Operator, err)
		}
	})
}

// TestCallingOutOfTheMenuStaysWithTheExtension: the switch gives the box
// the rights of its extension, so a box that goes to another one has it off
// until somebody who manages that one switches it on.
func TestCallingOutOfTheMenuStaysWithTheExtension(t *testing.T) {
	h := newHarness(t)
	sales, _ := h.extension("201", "Sales", "sales", fake.Behaviour{})
	support, _ := h.extension("202", "Support", "support", fake.Behaviour{})
	first := h.assign(sales, "ben")
	on := true
	h.patch(first, Patch{DialOut: &on})
	if !h.box(sales).DialOut {
		t.Fatal("the switch is not on")
	}
	h.assign(sales, "")
	if moved := h.assign(support, "ben"); moved.ID != first.ID || moved.DialOut {
		t.Errorf("Ben's box on the other extension: %d (was %d), dialling out %v", moved.ID, first.ID, moved.DialOut)
	}
}

// SQLite's lower() leaves Ü as it is, so a search for ü has to find it too.
func TestSearchesFindABoxWithACapitalUmlaut(t *testing.T) {
	h := newHarness(t)
	x, _ := h.extension("201", "Übergabe Nord", "a1", fake.Behaviour{})
	h.box(x)
	all := access.Scope{All: true}
	if list, _, err := ListBoxes(h.ctx, h.db, all, BoxFilter{Search: "übergabe"}, 10, 0); err != nil || len(list) != 1 {
		t.Errorf("boxes %+v %v", list, err)
	}
	if list, _, err := ListForwardTargets(h.ctx, h.db, all, 0, false, nil, "übergabe", 10, 0); err != nil || len(list) != 1 {
		t.Errorf("forward targets %+v %v", list, err)
	}
}
