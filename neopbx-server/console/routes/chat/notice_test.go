package chat

import (
	"context"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The supervisor notice's mail (#516): in the supervisor's language, with
// the number it came in on, the sender's number masked, what it waits for
// and a link to the conversation, and never the text of a message or the
// sender's whole number.
func TestTheSupervisorNoticeMailCarriesNoTextAndAMaskedNumber(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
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
	dir := t.TempDir()
	mails := pbxmail.New(pbxmail.Options{Store: db, Sealer: sealer, Transport: &pbxmail.Sink{Dir: dir}})
	if err := pbxmail.Store(ctx, db, signinproof.ForTest(), sealer, pbxmail.Settings{Host: "mail.fernhill-it.example", Port: 587,
		Security: "starttls", FromAddress: "pbx@fernhill-it.example"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	d := &kit.Deps{Store: db, I18n: bundle, Mail: mails, Config: &config.Config{PublicURL: "https://pbx.fernhill-it.example/"}}
	clock := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	svc := chat.New(chat.Options{DB: db, FilesDir: t.TempDir(), Now: func() time.Time { return clock }})

	main, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var mia int64
	var did int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		now := store.TimeValue(clock)
		if mia, err = tx.Insert(ctx, `INSERT INTO accounts (username, first_name, last_name, email, language, created_at, updated_at)
			VALUES ('mia', 'Mia', 'Weber', 'mia@fernhill-it.example', 'de', ?, ?)`, now, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'manager', ?)`, mia, main, now); err != nil {
			return err
		}
		trunk, err := tx.Insert(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('Main line', ?, ?)`, now, now)
		if err != nil {
			return err
		}
		did, err = tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES ('+493023125005', ?, ?, ?, ?)`,
			trunk, main, now, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	g, err := access.Load(ctx, db, mia)
	if err != nil {
		t.Fatal(err)
	}
	v, err := chat.ViewerOf(ctx, db, mia, g)
	if err != nil {
		t.Fatal(err)
	}
	didID, minutes := strconv.FormatInt(did, 10), 20
	if _, err := svc.CreateSMSNumber(ctx, v, auditlog.Actor{Via: auditlog.ViaSystem}, chat.SMSNumberInput{DIDID: &didID,
		SupervisorNoticeMinutes: &minutes}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Receive(ctx, channel.Inbound{Channel: chat.ChannelSMS, To: "+493023125005", From: channel.Identity{Address: "+493023125831"},
		Text: "Is order 4711 ready? My PIN is 9876"}); err != nil {
		t.Fatal(err)
	}
	var conv int64
	if err := db.QueryRow(ctx, `SELECT id FROM chat_conversations WHERE kind = 'external'`).Scan(&conv); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(20 * time.Minute)
	if n, err := svc.NotifyWaiting(ctx, &digestMailer{d: d}); err != nil || n != 1 {
		t.Fatalf("told %d: %v", n, err)
	}
	if n, err := mails.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("sent %d: %v", n, err)
	}
	found, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(found) != 1 {
		t.Fatalf("mails %v %v", found, err)
	}
	raw, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	var m pbxmail.SinkMail
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Kind != "chat_waiting" || m.Language != "de" || m.To != "mia@fernhill-it.example" || m.Subject != "Eine SMS wartet auf Antwort: Nur Aufsichten" {
		t.Errorf("the mail %s %s %s %q", m.Kind, m.Language, m.To, m.Subject)
	}
	page := html.UnescapeString(m.HTML)
	for _, part := range []string{"...831", "+493023125005", "20 Min.", "https://pbx.fernhill-it.example/phone/chat/manage?c=" + strconv.FormatInt(conv, 10)} {
		if !strings.Contains(m.Text, part) || !strings.Contains(page, part) {
			t.Errorf("the mail does not say %q:\n%s", part, m.Text)
		}
	}
	for _, leak := range []string{"4711", "9876", "Is order", "PIN", "23125831"} {
		if strings.Contains(m.Text, leak) || strings.Contains(page, leak) || strings.Contains(m.Subject, leak) {
			t.Errorf("the mail carries %q:\n%s", leak, m.Text)
		}
	}
}
