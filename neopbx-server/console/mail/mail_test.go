package mail_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"io"
	stdmail "net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mime"
	"mime/multipart"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func sealer(t *testing.T) *auth.Sealer {
	t.Helper()
	s, err := auth.NewSealer("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMailSettingsCheckRefusesWhatCannotWork(t *testing.T) {
	good := mail.Settings{Host: "smtp.fernhill-it.example", Security: mail.SecurityStartTLS, Username: "pbx", Password: "pw", FromAddress: "pbx@fernhill-it.example"}
	if s, err := mail.Check(good); err != nil || s.Port != 587 {
		t.Fatalf("good settings: %+v %v", s, err)
	}
	if s, _ := mail.Check(mail.Settings{Host: "smtp.example.com", Security: mail.SecurityTLS, FromAddress: "a@example.com"}); s.Port != 465 {
		t.Fatalf("TLS default port %d, want 465", s.Port)
	}
	cases := []struct {
		name string
		edit func(*mail.Settings)
		want error
	}{
		{"bad host", func(s *mail.Settings) { s.Host = "smtp example" }, mail.ErrHost},
		{"bad port", func(s *mail.Settings) { s.Port = 70000 }, mail.ErrPort},
		{"bad security", func(s *mail.Settings) { s.Security = "ssl3" }, mail.ErrSecurity},
		{"password without TLS", func(s *mail.Settings) { s.Security = mail.SecurityNone }, mail.ErrPlainPW},
		{"bad sender", func(s *mail.Settings) { s.FromAddress = "Fernhill <pbx@fernhill-it.example>" }, mail.ErrFrom},
		{"sender name with a line break", func(s *mail.Settings) { s.FromName = "PBX\r\nBcc: x@example.com" }, mail.ErrFromName},
		{"unknown notice", func(s *mail.Settings) { s.Off = []string{"everything"} }, mail.ErrNotice},
	}
	for _, c := range cases {
		s := good
		c.edit(&s)
		if _, err := mail.Check(s); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if s, err := mail.Check(mail.Settings{}); err != nil || s.Configured() {
		t.Fatalf("empty settings turn mail off: %+v %v", s, err)
	}
}

func TestMailSettingsKeepThePasswordSealed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		sl := sealer(t)
		in := mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, Username: "pbx",
			Password: "very secret words", FromAddress: "pbx@fernhill-it.example", Off: []string{mail.NoticeTokenCreated}}
		if err := mail.Store(ctx, db, signinproof.ForTest(), sl, in, time.Now()); err != nil {
			t.Fatal(err)
		}
		raw, _, err := db.GetConfig(ctx, mail.SettingsKey)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(raw, "very secret words") {
			t.Fatalf("the stored row holds the password in plain text: %s", raw)
		}
		out, err := mail.Load(ctx, db, sl)
		if err != nil || out.Password != "very secret words" || out.NoticeOn(mail.NoticeTokenCreated) || !out.NoticeOn(mail.NoticeNewSignIn) {
			t.Fatalf("read back %+v %v", out, err)
		}
	})
}

func TestSendNowUsesInlineFuncPerMessage(t *testing.T) {
	tr := &flaky{}
	current := "logo-v1"
	svc := mail.New(mail.Options{
		Transport: tr,
		InlineFunc: func() []mail.Inline {
			return []mail.Inline{{ContentID: "logo@neopbx", ContentType: "image/png", Name: "logo.png", Data: []byte(current)}}
		},
	})
	set := mail.Settings{Host: "mail.example", Port: 587, FromAddress: "pbx@example"}
	if err := svc.SendNow(context.Background(), set, mail.Mail{To: "a@example", Subject: "First", Text: "Hi", HTML: "<p>Hi</p>"}); err != nil {
		t.Fatal(err)
	}
	current = "logo-v2"
	if err := svc.SendNow(context.Background(), set, mail.Mail{To: "a@example", Subject: "Second", Text: "Hi", HTML: "<p>Hi</p>"}); err != nil {
		t.Fatal(err)
	}
	if len(tr.sent) != 2 || len(tr.sent[0].Inline) != 1 || len(tr.sent[1].Inline) != 1 {
		t.Fatalf("unexpected sent inline counts: %+v", tr.sent)
	}
	if got := string(tr.sent[0].Inline[0].Data) + "," + string(tr.sent[1].Inline[0].Data); got != "logo-v1,logo-v2" {
		t.Fatalf("inline logos seen=%q, want logo-v1,logo-v2", got)
	}
}

func TestMailBuildHasBothPartsAndTheLogo(t *testing.T) {
	raw, err := mail.Build(mail.Message{
		From: stdmail.Address{Name: "Fernhill IT Telefonanlage", Address: "pbx@fernhill-it.example"}, To: "clara@fernhill-it.example",
		Lang: "de", Subject: "Dein Konto bei NeoPBX\r\nBcc: evil@example.com", Text: "Hallo Clara,\nwillkommen.", HTML: "<p>Hallo Clara</p>",
		Inline: []mail.Inline{{ContentID: "logo@neopbx", ContentType: "image/png", Name: "neopbx.png", Data: []byte("png bytes")}},
	}, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := stdmail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Fatal("a line break in the subject added a header")
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if subject != "Dein Konto bei NeoPBX Bcc: evil@example.com" {
		t.Fatalf("subject %q", subject)
	}
	if msg.Header.Get("Content-Language") != "de" || msg.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Fatalf("headers %v", msg.Header)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	var kinds []string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ct, sub, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		kinds = append(kinds, ct)
		if ct == "text/plain" {
			body, _ := io.ReadAll(p)
			if !strings.Contains(string(body), "willkommen") {
				t.Fatalf("text part %q", body)
			}
		}
		if ct == "multipart/related" {
			rr := multipart.NewReader(p, sub["boundary"])
			for {
				q, err := rr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				kinds = append(kinds, q.Header.Get("Content-Type")+" "+q.Header.Get("Content-ID"))
			}
		}
	}
	want := "text/plain|multipart/related|text/html; charset=utf-8 |image/png <logo@neopbx>"
	if got := strings.Join(kinds, "|"); got != want {
		t.Fatalf("parts %q, want %q", got, want)
	}
	if _, err := mail.Build(mail.Message{From: stdmail.Address{Address: "pbx@fernhill-it.example"}, To: "a@example.com\r\nBcc: b@example.com"}, time.Now()); err == nil {
		t.Fatal("a recipient with a line break was taken")
	}
}

func smtpSettings(srv *mailtest.Server, security string) mail.Settings {
	return mail.Settings{Host: srv.Host, Port: srv.Port, Security: security, Username: "pbx", Password: "relay password",
		FromAddress: "pbx@fernhill-it.example", FromName: "Fernhill IT"}
}

func TestMailSMTPSendsOverStartTLSWithTheLogin(t *testing.T) {
	srv := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password"})
	tr := &mail.SMTP{RootCAs: srv.Roots, HelloName: "pbx.test"}
	set := smtpSettings(srv, mail.SecurityStartTLS)
	m := mail.Message{From: stdmail.Address{Address: set.FromAddress}, To: "ben@fernhill-it.example", Subject: "Test", Text: "hello"}
	raw, _ := mail.Build(m, time.Now())
	if err := tr.Send(context.Background(), set, m, raw); err != nil {
		t.Fatal(err)
	}
	got := srv.Mails()
	if len(got) != 1 || !got[0].TLS || got[0].User != "pbx" || got[0].To[0] != "ben@fernhill-it.example" || got[0].From != set.FromAddress {
		t.Fatalf("mails %+v", got)
	}
	set.Password = "wrong"
	if err := tr.Send(context.Background(), set, m, raw); err == nil {
		t.Fatal("a wrong password was taken")
	}
}

func TestMailSMTPSpeaksTLSFromTheFirstByte(t *testing.T) {
	srv := mailtest.Start(t, mailtest.Options{ImplicitTLS: true})
	set := smtpSettings(srv, mail.SecurityTLS)
	set.Username, set.Password = "", ""
	m := mail.Message{From: stdmail.Address{Address: set.FromAddress}, To: "ben@fernhill-it.example", Text: "hello"}
	raw, _ := mail.Build(m, time.Now())
	if err := (&mail.SMTP{RootCAs: srv.Roots}).Send(context.Background(), set, m, raw); err != nil {
		t.Fatal(err)
	}
	if got := srv.Mails(); len(got) != 1 || !got[0].TLS {
		t.Fatalf("mails %+v", got)
	}
}

func TestMailSMTPChecksTheCertificateAndRefusesWithoutStartTLS(t *testing.T) {
	srv := mailtest.Start(t, mailtest.Options{})
	set := smtpSettings(srv, mail.SecurityStartTLS)
	set.Username = ""
	m := mail.Message{From: stdmail.Address{Address: set.FromAddress}, To: "ben@fernhill-it.example", Text: "hello"}
	raw, _ := mail.Build(m, time.Now())
	// The system's roots do not know the test certificate
	if err := (&mail.SMTP{}).Send(context.Background(), set, m, raw); err == nil {
		t.Fatal("a certificate nobody vouches for was taken")
	}
	plain := mailtest.Start(t, mailtest.Options{NoStartTLS: true})
	set = smtpSettings(plain, mail.SecurityStartTLS)
	if err := (&mail.SMTP{RootCAs: plain.Roots}).Send(context.Background(), set, m, raw); !errors.Is(err, mail.ErrNoStartTLS) {
		t.Fatalf("a server without STARTTLS: %v", err)
	}
	if len(plain.Mails()) != 0 {
		t.Fatal("the mail went over a connection without TLS")
	}
}

func TestMailSMTPRefusesLinkLocalRelays(t *testing.T) {
	for _, host := range []string{"169.254.169.254", "64:ff9b::a9fe:a9fe", "64:ff9b:1:a9fe:a9:fe00::"} {
		refuseRelay(t, host)
	}
}

func refuseRelay(t *testing.T, host string) {
	t.Helper()
	set := mail.Settings{Host: host, Port: 25, Security: mail.SecurityNone, FromAddress: "pbx@fernhill-it.example"}
	m := mail.Message{From: stdmail.Address{Address: set.FromAddress}, To: "ben@fernhill-it.example"}
	raw, _ := mail.Build(m, time.Now())
	if err := (&mail.SMTP{}).Send(context.Background(), set, m, raw); !errors.Is(err, mail.ErrRelayRefused) {
		t.Errorf("link-local relay %s: %v", host, err)
	}
}

// flaky fails the first n sends.
type flaky struct {
	mu   sync.Mutex
	fail int
	sent []mail.Message
}

func (f *flaky) Send(_ context.Context, _ mail.Settings, m mail.Message, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail > 0 {
		f.fail--
		return errors.New("451 4.3.0 try again later")
	}
	f.sent = append(f.sent, m)
	return nil
}

func TestMailQueueRetriesAndSurvivesARestart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		sl := sealer(t)
		now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
		clock := func() time.Time { return now }
		if err := mail.Store(ctx, db, signinproof.ForTest(), sl, mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS,
			FromAddress: "pbx@fernhill-it.example"}, now); err != nil {
			t.Fatal(err)
		}
		tr := &flaky{fail: 2}
		first := mail.New(mail.Options{Store: db, Sealer: sl, Transport: tr, Now: clock})
		if err := first.Enqueue(ctx, db, mail.Mail{Kind: "welcome", To: "lea@fernhill-it.example", Lang: "de", Subject: "Willkommen",
			Text: "link https://pbx.fernhill-it.example/set-password#secret-token", HTML: "<p>x</p>"}); err != nil {
			t.Fatal(err)
		}
		var body string
		if err := db.QueryRow(ctx, `SELECT body FROM mail_queue`).Scan(&body); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body, "secret-token") {
			t.Fatal("the waiting mail's body is stored in plain text")
		}
		if n, _ := first.RunOnce(ctx); n != 1 || len(tr.sent) != 0 {
			t.Fatalf("first try: %d tried, %d sent", n, len(tr.sent))
		}
		// Not due again before its wait is over
		if n, _ := first.RunOnce(ctx); n != 0 {
			t.Fatalf("tried again at once: %d", n)
		}
		// A new process on the same store takes over the row
		now = now.Add(time.Minute)
		second := mail.New(mail.Options{Store: db, Sealer: sl, Transport: tr, Now: clock})
		second.RunOnce(ctx)
		now = now.Add(5 * time.Minute)
		second.RunOnce(ctx)
		if len(tr.sent) != 1 || tr.sent[0].Subject != "Willkommen" || !strings.Contains(tr.sent[0].Text, "secret-token") {
			t.Fatalf("sent %+v", tr.sent)
		}
		list, total, err := second.Outbox(ctx, 10, 0)
		if err != nil || total != 1 || list[0].Status != mail.StatusSent || list[0].Attempts != 3 || list[0].SentAt == nil {
			t.Fatalf("outbox %+v %d %v", list, total, err)
		}
		if err := db.QueryRow(ctx, `SELECT body FROM mail_queue`).Scan(&body); err != nil || body != "" {
			t.Fatalf("the sent mail keeps its body: %q %v", body, err)
		}
	})
}

// busy is a mail server that takes everything; while says what happens
// during each send.
type busy struct {
	sent  []string
	while func(kind string)
}

func (b *busy) Send(_ context.Context, _ mail.Settings, m mail.Message, _ []byte) error {
	b.sent = append(b.sent, m.Kind)
	b.while(m.Kind)
	return nil
}

// An import queues a welcome mail for each person. Any other mail goes
// before those that still wait, also one that comes while they go out
// (#2637).
func TestWelcomeMailsWaitBehindEveryOtherMail(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	sl := sealer(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	_ = mail.Store(ctx, db, signinproof.ForTest(), sl, mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, FromAddress: "pbx@fernhill-it.example"}, now)
	b := &busy{}
	s := mail.New(mail.Options{Store: db, Sealer: sl, Transport: b, Now: func() time.Time { return now }})
	add := func(kind string) {
		if err := s.Enqueue(ctx, db, mail.Mail{Kind: kind, To: "lea@fernhill-it.example", Lang: "en", Subject: kind, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	b.while = func(kind string) {
		if kind == "welcome" && len(b.sent) == 2 {
			add("password_reset")
		}
	}
	for range 3 {
		add("welcome")
	}
	add("fax_received")
	if n, err := s.RunOnce(ctx); n != 5 || err != nil {
		t.Fatalf("%d mails tried, %v", n, err)
	}
	if got := strings.Join(b.sent, " "); got != "fax_received welcome password_reset welcome welcome" {
		t.Errorf("sent in the order %s", got)
	}
}

func TestMailQueueGivesUpAfterMaxAttempts(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	sl := sealer(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	_ = mail.Store(ctx, db, signinproof.ForTest(), sl, mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, FromAddress: "pbx@fernhill-it.example"}, now)
	tr := &flaky{fail: 1000}
	svc := mail.New(mail.Options{Store: db, Sealer: sl, Transport: tr, Now: func() time.Time { return now }})
	_ = svc.Enqueue(ctx, db, mail.Mail{Kind: "test", To: "lea@fernhill-it.example", Subject: "s", Text: "t"})
	for range mail.MaxAttempts + 3 {
		svc.RunOnce(ctx)
		now = now.Add(4 * time.Hour)
	}
	list, _, _ := svc.Outbox(ctx, 10, 0)
	if list[0].Status != mail.StatusFailed || list[0].Attempts != mail.MaxAttempts || !strings.Contains(list[0].LastError, "try again later") {
		t.Fatalf("outbox %+v", list[0])
	}
}

func TestMailSinkWritesEveryMailAsAFile(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	sl := sealer(t)
	dir := t.TempDir()
	_ = mail.Store(ctx, db, signinproof.ForTest(), sl, mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, FromAddress: "pbx@fernhill-it.example"}, time.Now())
	svc := mail.New(mail.Options{Store: db, Sealer: sl, Transport: &mail.Sink{Dir: dir}})
	if !svc.SinkMode() {
		t.Fatal("not in sink mode")
	}
	_ = svc.Enqueue(ctx, db, mail.Mail{Kind: "password_reset", To: "ben@fernhill-it.example", Lang: "en", Subject: "Reset", Text: "link", HTML: "<p>link</p>"})
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	var got mail.SinkMail
	if err := json.Unmarshal(raw, &got); err != nil || got.Kind != "password_reset" || got.To != "ben@fernhill-it.example" || got.Text != "link" {
		t.Fatalf("sink file %s %v", raw, err)
	}
}

func TestMailBuildCarriesAnAttachmentAfterTheText(t *testing.T) {
	wav := []byte("RIFF....WAVEfmt fake recording bytes")
	raw, err := mail.Build(mail.Message{
		From: stdmail.Address{Address: "pbx@fernhill-it.example"}, To: "clara@fernhill-it.example",
		Subject: "New voicemail", Text: "A message from 030 23125017.", HTML: "<p>A message</p>",
		Attachments: []mail.Attachment{{Name: "voicemail-17.wav", ContentType: "audio/wav", Data: wav}},
	}, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := stdmail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	ct, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || ct != "multipart/mixed" {
		t.Fatalf("content type %q, %v", ct, err)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	first, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if ct, _, _ := mime.ParseMediaType(first.Header.Get("Content-Type")); ct != "multipart/alternative" {
		t.Fatalf("first part %q", ct)
	}
	file, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if file.FileName() != "voicemail-17.wav" {
		t.Fatalf("attachment name %q", file.FileName())
	}
	enc, _ := io.ReadAll(file)
	got, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
	if err != nil || string(got) != string(wav) || file.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Fatalf("attachment bytes %q", got)
	}
	if _, err := mail.Build(mail.Message{From: stdmail.Address{Address: "pbx@fernhill-it.example"}, To: "clara@fernhill-it.example",
		Attachments: []mail.Attachment{{Name: "a\r\nb.wav", ContentType: "audio/wav"}}}, time.Now()); err == nil {
		t.Fatal("an attachment name with a line break was taken")
	}
}

// A server remembers that it once had a relay, also after mail was
// switched off; settings stored before that mark count as having had one
// (decision P151b).
func TestMailSettingsRememberThatARelayWasSaved(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		sl := sealer(t)
		if out, err := mail.Load(ctx, db, sl); err != nil || out.RelaySaved {
			t.Fatalf("a new server: %+v %v", out, err)
		}
		relay := mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, FromAddress: "pbx@fernhill-it.example"}
		if err := mail.Store(ctx, db, signinproof.ForTest(), sl, relay, time.Now()); err != nil {
			t.Fatal(err)
		}
		saved, err := mail.Load(ctx, db, sl)
		if err != nil || !saved.RelaySaved {
			t.Fatalf("after a relay: %+v %v", saved, err)
		}
		off, err := mail.Check(mail.Settings{FromAddress: "pbx@fernhill-it.example", RelaySaved: saved.RelaySaved})
		if err != nil {
			t.Fatal(err)
		}
		if err := mail.Store(ctx, db, signinproof.ForTest(), sl, off, time.Now()); err != nil {
			t.Fatal(err)
		}
		if out, err := mail.Load(ctx, db, sl); err != nil || !out.RelaySaved || out.Host != "" {
			t.Errorf("after mail off: %+v %v", out, err)
		}
		if _, err := db.Exec(ctx, `UPDATE server_config SET value = '{"host":"","notices_off":[]}' WHERE key = ?`, mail.SettingsKey); err != nil {
			t.Fatal(err)
		}
		if out, err := mail.Load(ctx, db, sl); err != nil || !out.RelaySaved {
			t.Errorf("settings stored before the mark: %+v %v", out, err)
		}
	})
}

// The relay (host, port, connection type, user, password) is a sign-in
// setting: the store takes its change only with a proof of the check. The
// sender and the notices share the row and change without one (decision
// P151d).
func TestTheMailStoreTakesARelayChangeOnlyWithAProof(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		sl := sealer(t)
		set := mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, Username: "pbx",
			Password: "very secret words", FromAddress: "pbx@fernhill-it.example"}
		if err := mail.Store(ctx, db, signinproof.ForTest(), sl, set, time.Now()); err != nil {
			t.Fatal(err)
		}
		sender := set
		sender.FromAddress, sender.Off = "office@fernhill-it.example", []string{mail.NoticeTokenCreated}
		if err := mail.Store(ctx, db, signinproof.Proof{}, sl, sender, time.Now()); err != nil {
			t.Errorf("a change of the sender and notices without a proof: %v", err)
		}
		for name, change := range map[string]func(*mail.Settings){
			"host":     func(s *mail.Settings) { s.Host = "relay.elsewhere.example" },
			"port":     func(s *mail.Settings) { s.Port = 465 },
			"security": func(s *mail.Settings) { s.Security = mail.SecurityTLS },
			"user":     func(s *mail.Settings) { s.Username = "other" },
			"password": func(s *mail.Settings) { s.Password = "another secret" },
		} {
			next := sender
			change(&next)
			if err := mail.Store(ctx, db, signinproof.Proof{}, sl, next, time.Now()); !errors.Is(err, signinproof.ErrNoProof) {
				t.Errorf("a new %s without a proof: %v", name, err)
			}
		}
		if out, err := mail.Load(ctx, db, sl); err != nil || out.Host != set.Host || out.FromAddress != sender.FromAddress {
			t.Errorf("read back %+v %v", out, err)
		}
	})
}

// A queued mail whose attached file was deleted before it went out is not
// sent, since its text says the file is attached, and not tried again;
// one whose file is there goes out with it (#2566).
func TestAMailWhoseAttachmentIsGoneIsNotSent(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	sl := sealer(t)
	dir := t.TempDir()
	_ = mail.Store(ctx, db, signinproof.ForTest(), sl, mail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: mail.SecurityStartTLS, FromAddress: "pbx@fernhill-it.example"}, time.Now())
	svc := mail.New(mail.Options{Store: db, Sealer: sl, Transport: &mail.Sink{Dir: dir}})
	svc.SetAttachmentSource("doc", func(ctx context.Context, id string) (mail.Attachment, bool, error) {
		if id == "gone" {
			return mail.Attachment{}, false, nil
		}
		return mail.Attachment{Data: []byte("%PDF-1.4 kept")}, true, nil
	})
	for _, id := range []string{"gone", "kept"} {
		_ = svc.Enqueue(ctx, db, mail.Mail{Kind: "fax_received", To: id + "@fernhill-it.example", Subject: id, Text: "The fax is attached.",
			Attachments: []mail.Attachment{{Name: "fax.pdf", ContentType: "application/pdf", Ref: "doc:" + id}}})
	}
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatalf("%d mails went out, want the one with its file", len(files))
	}
	raw, _ := os.ReadFile(files[0])
	var got mail.SinkMail
	if err := json.Unmarshal(raw, &got); err != nil || got.To != "kept@fernhill-it.example" || len(got.Attachments) != 1 {
		t.Fatalf("sent %s %v", raw, err)
	}
	list, _, _ := svc.Outbox(ctx, 10, 0)
	failed := 0
	for _, m := range list {
		if m.Status == mail.StatusFailed {
			failed++
			if m.Subject != "gone" || !strings.Contains(m.LastError, "deleted") {
				t.Fatalf("the failed mail: %+v", m)
			}
		}
	}
	if failed != 1 {
		t.Fatalf("%d failed mails, want the one without its file: %+v", failed, list)
	}
}

// A relay that took the mail and then drops the connection has the mail:
// sending it again would deliver it twice.
func TestAMailTheRelayTookIsSentWhateverQuitSays(t *testing.T) {
	srv := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password", HangUpOnQuit: true})
	set := smtpSettings(srv, mail.SecurityStartTLS)
	m := mail.Message{From: stdmail.Address{Address: set.FromAddress}, To: "ben@fernhill-it.example", Subject: "Test", Text: "hello"}
	raw, _ := mail.Build(m, time.Now())
	if err := (&mail.SMTP{RootCAs: srv.Roots, HelloName: "pbx.test"}).Send(context.Background(), set, m, raw); err != nil || len(srv.Mails()) != 1 {
		t.Fatalf("%v, %d mails", err, len(srv.Mails()))
	}
}
