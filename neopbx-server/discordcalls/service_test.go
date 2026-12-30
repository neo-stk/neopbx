package discordcalls_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Callers from outside get in only by the channel's outside rules: a
// listed number, or with "anyone" every shown number; a withheld number
// never.
func TestWhoGetsInFromOutside(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	calls, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := discordcalls.New(discordcalls.Options{DB: db, Secret: "test-only-server-secret-of-some-length"})
	if err != nil {
		t.Fatal(err)
	}
	var x discordcalls.Channel
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		bot, err := discordcalls.CreateBot(ctx, tx, discordcalls.Bot{Name: "Fernhill bot", UserID: "1500000000000000002", ApplicationID: "1500000000000000002"}, "sealed", time.Now())
		if err != nil {
			return err
		}
		x = discordcalls.NewChannel()
		x.DepartmentID, x.BotID, x.GuildID, x.ChannelID = strconv.FormatInt(dept, 10), strconv.FormatInt(bot, 10), "1200000000000000001", "1300000000000000001"
		x.Number, x.Name, x.OutsidePeople, x.Callers = "850", "Support", false, []string{"+493023125001"}
		id, err := discordcalls.CreateChannel(ctx, tx, x, nil, time.Now())
		x.ID = strconv.FormatInt(id, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	admit := func(c engine.DiscordCaller) bool {
		t.Helper()
		ok, _, err := svc.Admit(ctx, engine.DiscordChannel{ID: x.ID}, c)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	listed := engine.DiscordCaller{Number: "+493023125001"}
	stranger := engine.DiscordCaller{Number: "+493023125099"}
	withheld := engine.DiscordCaller{Anonymous: true}
	if !admit(listed) || admit(stranger) || admit(withheld) {
		t.Fatal("with a list, only the listed number gets in")
	}
	// The line sent a number that is somebody else's here, or one of another
	// phone system: neither is hidden (#3580)
	unnamed, short := engine.DiscordCaller{Name: "201 (Reception)"}, engine.DiscordCaller{Number: "4502"}
	if admit(unnamed) || admit(short) {
		t.Fatal("a caller who is not on the list gets in")
	}

	// A person who may use the channel gets in from their own mobile while
	// their extension is on
	people := true
	const mobile = "+493023125077"
	var ext int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		if _, err := discordcalls.Apply(ctx, tx, &x, discordcalls.ChannelInput{OutsidePeople: &people}); err != nil {
			return err
		}
		if err := discordcalls.UpdateChannel(ctx, tx, x, nil, time.Now()); err != nil {
			return err
		}
		account, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "mira", PasswordHash: "x"}, time.Now())
		if err != nil {
			return err
		}
		if err := access.SetMembership(ctx, tx, signinproof.ForTest(), account, dept, "user"); err != nil {
			return err
		}
		if ext, err = calls.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Mira", Enabled: true, AccountID: &account}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO extension_status (extension_id, mobile_number, changed_at, updated_at) VALUES (?, ?, ?, ?)`, ext, mobile,
			store.TimeValue(time.Now()), store.TimeValue(time.Now()))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	svc.Invalidate()
	if !admit(engine.DiscordCaller{Number: mobile}) {
		t.Fatal("a person's own mobile does not get in")
	}
	if _, err := db.Exec(ctx, `UPDATE extensions SET enabled = 0 WHERE id = ?`, ext); err != nil {
		t.Fatal(err)
	}
	if admit(engine.DiscordCaller{Number: mobile}) {
		t.Fatal("the mobile of a person whose extension is off got in")
	}

	anyone := true
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		if _, err := discordcalls.Apply(ctx, tx, &x, discordcalls.ChannelInput{OutsideAnyone: &anyone}); err != nil {
			return err
		}
		return discordcalls.UpdateChannel(ctx, tx, x, nil, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	svc.Invalidate()
	if !admit(listed) || !admit(stranger) || !admit(unnamed) || !admit(short) {
		t.Fatal("with anyone, everybody who doesn't hide their number gets in")
	}
	if admit(withheld) {
		t.Fatal("a withheld number got in")
	}
	id, _ := strconv.ParseInt(x.ID, 10, 64)
	got, err := discordcalls.Get(ctx, db, id)
	if err != nil || !got.OutsideAnyone {
		t.Fatalf("the channel keeps anyone as %v, %v", got.OutsideAnyone, err)
	}
}

// Discord hears only names the phone system knows: a contact's, never the
// one the line sent, which may be the number.
func TestTheNameOfACallerIsOneThePhoneSystemKnows(t *testing.T) {
	w := newMessageWorld(t, func(x *discordcalls.Channel) { x.OutsideAnyone, x.ShowCallerName = true, true })
	ctx := context.Background()
	const number = "+493023125001"
	who := func() string {
		t.Helper()
		ok, name, err := w.svc.Admit(ctx, w.call.Channel, engine.DiscordCaller{Number: number, Name: number})
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return name
	}
	w.call.Person = who()
	w.state(engine.DiscordWaiting, nil)
	if m := w.says("A caller", "Hang up"); strings.Contains(m.Content, "3023125001") {
		t.Fatalf("the number went out as the name: %s", m.Content)
	}
	if err := w.db.InTx(ctx, func(tx *store.Tx) error {
		dept, err := access.DefaultDepartment(ctx, tx)
		if err != nil {
			return err
		}
		id, err := tx.Insert(ctx, `INSERT INTO phonebook_entries (scope, department_id, first_name, last_name, company, email, created_at, updated_at) VALUES ('company', ?, 'Anna', 'Berg', '', '', ?, ?)`,
			dept, store.TimeValue(time.Now()), store.TimeValue(time.Now()))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO phonebook_numbers (entry_id, kind, number) VALUES (?, 'mobile', ?)`, id, number)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := who(); got != "Anna Berg" {
		t.Fatalf("a contact is %q", got)
	}
}
