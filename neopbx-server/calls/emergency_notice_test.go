//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Somebody dials the emergency number: the emergency service answers them,
// and meanwhile a colleague's phone rings, showing whose extension it is, a
// message waits in the app and a mail in the queue. A call that is given up at
// once tells them too (#2696).
func TestPeopleOnSiteAreToldWhileTheEmergencyCallIsUp(t *testing.T) {
	t.Parallel()
	const password = "test-only-trunk-password"
	s := startRealnetServer(t, password)
	sim := s.pbx.Carrier
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	settings, _ := json.Marshal(map[string]any{
		"mode": "register", "host": sim.ProviderDomain(), "outbound_proxy": sim.IP(), "outbound_proxy_port": 5060,
		"username": realnetLogin, "auth_username": realnetLogin, "from_domain": sim.ProviderDomain(),
		"caller_id_mode": "pai", "number_format": "national",
	})
	if code, out, errOut := s.cli(string(settings)+"\n"+password+"\n", "trunks", "create", "--name", "Provider", "--template", "generic", "--transport", "udp",
		"--numbers", realnetMain, "--main-number", realnetMain, "--settings-stdin", "--password-stdin", "--value", "id"); code != 0 {
		t.Fatalf("trunks create: %d %s %s", code, out, errOut)
	}
	must(t, sim.WaitRegistered(ctx, realnetLogin+"@"+sim.ProviderDomain()))

	main, err := access.DefaultDepartment(ctx, s.db)
	must(t, err)
	ext, dev, sip := map[string]int64{}, map[string]int64{}, map[string]string{}
	must(t, s.db.InTx(ctx, func(tx *store.Tx) error {
		now := store.TimeValue(time.Now())
		for number, name := range map[string]string{"201": "Ada", "202": "Ben"} {
			account, err := tx.Insert(ctx, `INSERT INTO accounts (username, first_name, last_name, email, created_at, updated_at) VALUES (?, ?, 'Lang', ?, ?, ?)`,
				strings.ToLower(name), name, strings.ToLower(name)+"@fernhill.example", now, now)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, account, main, now); err != nil {
				return err
			}
			if ext[number], err = s.calls.CreateExtension(ctx, tx, calling.Extension{Number: number, DepartmentID: main, Name: name + " Lang", Enabled: true, AccountID: &account}); err != nil {
				return err
			}
			if dev[number], sip[number], err = s.calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext[number], Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
		}
		office := onsite.Location{HouseNumber: "350", Street: "Fifth Avenue", City: "New York", State: "NY", PostalCode: "10118", Country: "US", Floor: "3"}
		return onsite.SavePlace(ctx, tx, 0, onsite.Place{Location: office, Extensions: []string{strconv.FormatInt(ext["202"], 10)}, Addresses: []string{"desk@fernhill.example"}}, time.Now())
	}))
	s.calls.Changed()

	files, err := static.Files("")
	must(t, err)
	bundle := i18n.New(static.Sub(files, "lang"))
	must(t, bundle.Load())
	sealer, err := auth.NewSealer(strings.Repeat("k", 48))
	must(t, err)
	lib, _, _ := promptSetup(t)
	teller := &onsite.Teller{DB: s.db, I18n: bundle, Language: func() string { return "en" }, Mail: mail.New(mail.Options{Store: s.db, Sealer: sealer}),
		Post: chat.New(chat.Options{DB: s.db, FilesDir: t.TempDir(), Now: time.Now}).PostNotice, Ring: s.svc.MakeCall,
		Player: func(context.Context, string) prompts.Player {
			return prompts.Player{Library: lib, Languages: []string{"en"}}
		}}
	notices := &onsite.Notifier{Places: func(ctx context.Context) (onsite.Places, error) { return onsite.Read(ctx, s.db) },
		Describe: func(ctx context.Context, n *onsite.Notice) error { return onsite.Describe(ctx, s.db, n) }, Ways: teller.Ways()}
	runCtx, stop := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { defer close(stopped); notices.Run(runCtx) }()
	defer func() { stop(); <-stopped }()
	tell := func(d engine.EmergencyDial) { notices.Tell(onsite.NoticeOf(d)) }
	s.emergencyDialled.Store(&tell)

	phones := map[string]*phonefarm.Phone{}
	for i, number := range []string{"201", "202"} {
		p, err := phonefarm.NewPhone(phonefarm.Config{User: "dev-" + strconv.FormatInt(dev[number], 10), Password: sip[number],
			Registrar: s.pbx.Asterisk.IP + ":5060", IP: s.pbx.Sandbox.IP, Tone: phonefarm.Tones[i], DisplayName: number})
		must(t, err)
		defer p.Close()
		for {
			try, done := context.WithTimeout(ctx, 5*time.Second)
			err := p.Register(try)
			done()
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				t.Fatal(err)
			}
			time.Sleep(200 * time.Millisecond)
		}
		phones[number] = p
	}

	count := func(q string) (n int) {
		must(t, s.db.QueryRow(ctx, q).Scan(&n))
		return n
	}
	until := func(what, q string, want int) {
		for deadline := time.Now().Add(15 * time.Second); count(q) != want; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d, want %d", what, count(q), want)
			}
		}
	}
	const messages, mails = `SELECT COUNT(*) FROM chat_messages`, `SELECT COUNT(*) FROM mail_queue WHERE kind = 'emergency_notice'`

	// Click to call rings the person first as well, and shows whom it is for
	for {
		_, err := s.svc.MakeCall(ctx, engine.CallRequest{ExtensionID: strconv.FormatInt(ext["202"], 10), Number: "201", Own: true})
		if err == nil {
			break
		}
		if !errors.Is(err, engine.ErrNoDevice) || ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	click, err := phones["202"].WaitCall(ctx)
	must(t, err)
	if got := click.Remote().User; got != "201" {
		t.Errorf("click to call shows %q on the person's own phone", got)
	}
	must(t, click.Reject(ctx, 486))
	must(t, click.WaitEnded(ctx))

	out, err := phones["201"].Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, carriersim.EmergencyTone))
	in, err := phones["202"].WaitCall(ctx)
	must(t, err)
	if got := in.Remote().User; got != "201" {
		t.Errorf("the colleague's phone shows %q", got)
	}
	must(t, in.Answer(ctx))
	until("messages", messages, 1)
	until("mails", mails, 1)
	var body string
	must(t, s.db.QueryRow(ctx, `SELECT body FROM chat_messages`).Scan(&body))
	if !strings.HasPrefix(body, "Ada Lang (201) called 112.\n") || !strings.Contains(body, "Floor 3, 350 Fifth Avenue") {
		t.Errorf("the message says %q", body)
	}
	must(t, out.Hears(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))

	// Given up before the emergency service answers
	out, err = phones["201"].Dial(ctx, "112")
	must(t, err)
	until("messages", messages, 2)
	_ = out.Hangup(ctx)
	until("mails", mails, 2)
	// The colleague's phone rang about it a moment ago, and no call list shows
	// that: only the click to call and the two emergency calls are in it
	if n := count(`SELECT COUNT(*) FROM calls`); n != 3 {
		t.Errorf("%d calls in the journal, want 3", n)
	}
	brief, over := context.WithTimeout(ctx, 3*time.Second)
	defer over()
	if _, err := phones["202"].WaitCall(brief); err == nil {
		t.Error("the colleague's phone rings again about the same caller")
	}
	if strings.Contains(s.log.String(), "Fifth Avenue") {
		t.Error("the address stands in the server's log")
	}
}
