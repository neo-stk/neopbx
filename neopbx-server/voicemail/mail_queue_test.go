package voicemail

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A message of a shared box mailed with its recording to every member is
// kept once: the queue rows hold a reference, and each mail reads the
// recording when it goes out (#2552).
func TestASharedBoxsMessageIsQueuedOnceForAllMembers(t *testing.T) {
	h := newHarness(t)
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
	sink := t.TempDir()
	mail := pbxmail.New(pbxmail.Options{Store: h.db, Sealer: sealer, Transport: &pbxmail.Sink{Dir: sink}})
	if err := pbxmail.Store(h.ctx, h.db, signinproof.ForTest(), sealer, pbxmail.Settings{Host: "mail.fernhill-it.example", Port: 587,
		Security: "starttls", FromAddress: "pbx@fernhill-it.example"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	mail.SetAttachmentSource(MailSource, h.svc.MailAttachment)
	ms := &MailSender{Mail: mail, I18n: bundle}

	now := store.TimeValue(start)
	var members []int64
	for i, name := range []string{"bob", "carol", "dave"} {
		x, _ := h.extension("20"+string(rune('2'+i)), name, name, fake.Behaviour{})
		acc, err := h.db.Insert(h.ctx, `INSERT INTO accounts (username, email, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			name, name+"@fernhill-it.example", now, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Exec(h.ctx, `UPDATE extensions SET account_id = ? WHERE id = ?`, acc, x.id); err != nil {
			t.Fatal(err)
		}
		members = append(members, x.id)
	}
	var id int64
	tx(t, h, func(tx txT) error {
		var err error
		id, err = CreateShared(h.ctx, tx, SharedInput{Number: "600", Name: "Support", DepartmentID: 1, Delivery: DeliveryAttach}, start)
		return err
	})
	shared, err := GetBox(h.ctx, h.db, id)
	if err != nil {
		t.Fatal(err)
	}
	h.patch(shared, Patch{Members: &members})
	if shared, err = GetBox(h.ctx, h.db, id); err != nil {
		t.Fatal(err)
	}
	m := h.putMessage(shared, "+493023125017", start, false)
	wav, err := os.ReadFile(filepath.Join(h.media, filepath.FromSlash(m.file)))
	if err != nil {
		t.Fatal(err)
	}
	set, err := LoadSettings(h.ctx, h.db)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := ms.Queue(h.ctx, h.db, shared, m, wav, set); err != nil || !ok {
		t.Fatalf("queued %v: %v", ok, err)
	}
	rows, err := h.db.Query(h.ctx, `SELECT body FROM mail_queue`)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for rows.Next() {
		var b string
		_ = rows.Scan(&b)
		bodies = append(bodies, b)
	}
	rows.Close()
	head := base64.StdEncoding.EncodeToString(wav[44:92])
	if len(bodies) != 3 {
		t.Fatalf("%d queued mails, want one per member", len(bodies))
	}
	for _, b := range bodies {
		plain, err := sealer.Open(b)
		if err != nil || strings.Contains(plain, head) {
			t.Fatalf("a queued mail carries the recording (%v)", err)
		}
	}
	if _, err := mail.RunOnce(h.ctx); err != nil {
		t.Fatal(err)
	}
	sent, _ := filepath.Glob(filepath.Join(sink, "*.json"))
	if len(sent) != 3 {
		t.Fatalf("%d mails went out, want 3", len(sent))
	}
	for _, f := range sent {
		raw, _ := os.ReadFile(f)
		var got pbxmail.SinkMail
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Attachments) != 1 || got.Attachments[0].SizeBytes != len(wav) || got.Attachments[0].Name != "voicemail-"+idText(m.ID)+".wav" {
			t.Errorf("mail to %s: %+v", got.To, got.Attachments)
		}
	}
}
