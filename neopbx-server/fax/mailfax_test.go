package fax

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/imaptest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/inbound"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

const imapPassword = "imap-test-only-password"

// fakePDF draws a "PDF" of the form "%PDF-1.4\n%pages=N" as N white
// pages: the intake's limits without poppler.
type fakePDF struct{}

func (fakePDF) Rasterize(ctx context.Context, pdf []byte, dpi, maxPages int, maxInches float64, each func(*document.Gray) error) error {
	if bytes.Contains(pdf, []byte("%boom")) {
		// The drawing program fails in a way that is no refusal.
		return errors.New("the drawing program stopped")
	}
	_, rest, ok := bytes.Cut(pdf, []byte("%pages="))
	if !ok {
		return document.ErrCorrupt
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(rest)))
	if err != nil {
		return document.ErrCorrupt
	}
	if n > maxPages {
		return document.ErrTooLarge
	}
	for i := 0; i < n; i++ {
		g := &document.Gray{Width: 1700, Height: 2200, Pix: bytes.Repeat([]byte{255}, 1700*2200)}
		if err := each(g); err != nil {
			return err
		}
	}
	return nil
}

func fakePDFData(pages int) []byte { return []byte(fmt.Sprintf("%%PDF-1.4\n%%pages=%d", pages)) }

// checker is a fax sender that also checks routes like the engine.
type checker struct {
	fakeSender
	refuse error
	asked  []string
}

func (c *checker) CheckFax(ctx context.Context, extensionID, number string) error {
	c.asked = append(c.asked, number)
	return c.refuse
}

type mailFixture struct {
	*fixture
	srv  *imaptest.Server
	set  MailSettings
	jana int64
	jbox Box
	seq  int
}

func newMailFixture(t *testing.T, db *store.DB) *mailFixture {
	t.Helper()
	f := newFixture(t, db)
	sl, err := auth.NewSealer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	srv := imaptest.Start(t, imaptest.Options{User: "fax@fax.example.com", Password: imapPassword})
	f.s.SetSealer(sl)
	f.s.o.MailRootCAs = srv.Roots
	f.s.o.Rasterizer = fakePDF{}
	m := &mailFixture{fixture: f, srv: srv}
	m.set = DefaultMailSettings()
	m.set.Enabled, m.set.Host, m.set.Port, m.set.Username, m.set.Password = true, srv.Host, srv.Port, "fax@fax.example.com", imapPassword
	m.set.Address, m.set.AuthServID = "fax@fax.example.com", "mx.fax.example.com"
	m.save()
	m.jana = f.account("jana", "jana@example.com", f.main)
	ext := f.extension("201", f.main, m.jana)
	m.jbox = f.box(Box{DepartmentID: f.main, Name: "Jana's fax", Kind: KindUser, ExtensionID: &ext, FaxNumber: "+493023125088", Header: "Fernhill IT"})
	return m
}

func (m *mailFixture) save() {
	m.t.Helper()
	if err := SaveMailSettings(m.ctx, m.db, m.s.o.Sealer, m.set, m.now); err != nil {
		m.t.Fatal(err)
	}
}

// att is an attachment of a test mail.
type att struct {
	name, ctype string
	data        []byte
}

// msg is a test mail.
type msg struct {
	from, to, subject, id, text string
	auth                        []string
	headers                     []string
	atts                        []att
	// sig is the DKIM-Signature line: "" for one of example.com that
	// covers From, To, Cc, Subject, Date and Message-ID, "-" for none.
	sig string
	// date is the Date line; "" is a minute before the fixture's clock.
	date string
}

// defaultSig is a signature of example.com, folded as senders do.
const defaultSig = "v=1; a=rsa-sha256; c=relaxed/relaxed; d=example.com; s=sel;\r\n\th=from:to:cc:subject:date:message-id; bh=AAAA; b=BBBB"

// dkimPass is what the trusted server writes for a signed mail of
// example.com.
const dkimPass = "mx.fax.example.com; dkim=pass header.d=example.com header.s=sel; spf=none smtp.mailfrom=bounce.example.net"

func (m *mailFixture) raw(x msg) []byte {
	if x.from == "" {
		x.from = "Jana Becker <jana@example.com>"
	}
	if x.to == "" {
		x.to = "fax+03023125417@fax.example.com"
	}
	if x.id == "" {
		m.seq++
		x.id = fmt.Sprintf("m%d@example.com", m.seq)
	}
	var b strings.Builder
	for _, a := range x.auth {
		b.WriteString("Authentication-Results: " + a + "\r\n")
	}
	for _, h := range x.headers {
		b.WriteString(h + "\r\n")
	}
	switch x.sig {
	case "":
		b.WriteString("DKIM-Signature: " + defaultSig + "\r\n")
	case "-":
	default:
		b.WriteString("DKIM-Signature: " + x.sig + "\r\n")
	}
	if x.date == "" {
		x.date = m.now.Add(-time.Minute).Format(time.RFC1123Z)
	}
	b.WriteString("From: " + x.from + "\r\nTo: " + x.to + "\r\nSubject: " + x.subject + "\r\nMessage-ID: <" + x.id + ">\r\n")
	b.WriteString("Date: " + x.date + "\r\nMIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/mixed; boundary=\"b1\"\r\n\r\n")
	b.WriteString("--b1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + x.text + "\r\n")
	for _, a := range x.atts {
		b.WriteString("--b1\r\nContent-Type: " + a.ctype + "; name=\"" + a.name + "\"\r\nContent-Disposition: attachment; filename=\"" + a.name + "\"\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		enc := base64.StdEncoding.EncodeToString(a.data)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	b.WriteString("--b1--\r\n")
	return []byte(b.String())
}

func (m *mailFixture) add(x msg) uint32 { return m.srv.Add(m.raw(x)) }

func (m *mailFixture) poll() {
	m.t.Helper()
	if err := m.s.PollMail(m.ctx); err != nil {
		m.t.Fatalf("poll: %v", err)
	}
}

func (m *mailFixture) faxesOut() []Fax {
	m.t.Helper()
	items, _, err := ListFaxes(m.ctx, m.db, FaxFilter{AccountID: m.jana, Direction: DirectionOut}, 500, 0)
	if err != nil {
		m.t.Fatal(err)
	}
	return items
}

func (m *mailFixture) outcomes() []string {
	m.t.Helper()
	rows, err := m.db.Query(m.ctx, `SELECT outcome FROM fax_mail_messages ORDER BY id`)
	if err != nil {
		m.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func refusals(mails []mail.SinkMail) []mail.SinkMail {
	var out []mail.SinkMail
	for _, x := range mails {
		if x.Kind == "fax_mail_refused" {
			out = append(out, x)
		}
	}
	return out
}

func TestAProvenMailBecomesAFaxFromTheSendersBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		snd := &checker{}
		m.s.Attach(snd)
		m.add(msg{auth: []string{dkimPass}, subject: "Offer for Hamburg", text: "Hello Hamburg office,\nthe offer is attached.",
			atts: []att{{"offer.pdf", "application/pdf", fakePDFData(2)}, {"plan.png", "image/png", pngUpload(t)}}})
		m.poll()
		out := m.faxesOut()
		if len(out) != 1 {
			t.Fatalf("faxes %+v, outcomes %v", out, m.outcomes())
		}
		x := out[0]
		// The cover page with the mail's text, two PDF pages, the image.
		if x.BoxID != m.jbox.ID || x.RemoteNumber != "03023125417" || x.Pages != 4 || !x.Cover || x.Subject != "Offer for Hamburg" ||
			x.SentBy == nil || *x.SentBy != m.jana || x.Status != StatusQueued {
			t.Fatalf("fax %+v", x)
		}
		if len(snd.asked) != 1 || snd.asked[0] != "03023125417" {
			t.Fatalf("routes checked: %v", snd.asked)
		}
		// The mail is taken: read, deleted, remembered.
		if left := m.srv.Mails(); len(left) != 0 {
			t.Fatalf("mails left in the mailbox: %+v", left)
		}
		if got := m.outcomes(); len(got) != 1 || got[0] != MailQueued {
			t.Fatalf("outcomes %v", got)
		}
		if m.audits("fax.queued") != 1 {
			t.Error("no audit entry")
		}
		// It goes out like a fax from the console, with the box's number.
		m.s.RunOnce(m.ctx)
		if len(snd.reqs) != 1 || snd.reqs[0].CallerID != "+493023125088" {
			t.Fatalf("requests %+v", snd.reqs)
		}
		snd.reqs[0].Done(engine.FaxResult{CallID: "c1", Success: true, Status: "SUCCESS", Pages: 4, Outcome: engine.OutcomeAnswered})
		m.s.RunOnce(m.ctx)
		mails := m.sinkMails()
		if len(mails) != 1 || mails[0].Kind != "fax_sent" || mails[0].To != "jana@example.com" {
			t.Fatalf("report %+v", mails)
		}
		for _, c := range m.srv.Commands() {
			if strings.Contains(c, imapPassword) {
				t.Fatalf("the password went into a command the log shows: %q", c)
			}
		}
	})
}

func TestAPersonalSecretProvesAMailWithoutTheServersChecks(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		secret, err := m.s.MailSecret(m.ctx, db, m.jana, false)
		if err != nil || len(secret) != 12 {
			t.Fatalf("secret %q %v", secret, err)
		}
		again, _ := m.s.MailSecret(m.ctx, db, m.jana, false)
		if again != secret {
			t.Fatal("the secret changed without a renewal")
		}
		var sealed string
		_ = db.QueryRow(m.ctx, `SELECT secret FROM fax_mail_secrets WHERE account_id = ?`, m.jana).Scan(&sealed)
		if strings.Contains(sealed, secret) {
			t.Fatal("the secret is stored in plain text")
		}
		m.add(msg{to: "fax+03023125417+wrongsecret12@fax.example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.add(msg{to: "fax+03023125418+" + secret + "@fax.example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		out := m.faxesOut()
		if len(out) != 1 || out[0].RemoteNumber != "03023125418" {
			t.Fatalf("faxes %+v, outcomes %v", out, m.outcomes())
		}
		if got := m.outcomes(); len(got) != 2 || got[0] != MailUnproven {
			t.Fatalf("outcomes %v", got)
		}
		// With secrets off the right secret proves nothing either.
		m.set.Secrets = false
		m.save()
		m.add(msg{to: "fax+03023125419+" + secret + "@fax.example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if len(m.faxesOut()) != 1 {
			t.Fatal("a secret proved a mail with secrets off")
		}
		if len(refusals(m.sinkMails())) != 0 {
			t.Fatal("an unproven mail was answered")
		}
		// A renewed secret ends the old one.
		m.set.Secrets = true
		m.save()
		if fresh, _ := m.s.MailSecret(m.ctx, db, m.jana, true); fresh == secret {
			t.Fatal("renewing kept the secret")
		}
		m.add(msg{to: "fax+03023125420+" + secret + "@fax.example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if len(m.faxesOut()) != 1 {
			t.Fatal("the old secret still works")
		}
	})
}

func TestTheServersChecksProveOnlyTheFromDomain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		cases := []struct {
			name string
			auth []string
			ok   bool
		}{
			{"no header", nil, false},
			{"dkim failed", []string{"mx.fax.example.com; dkim=fail header.d=example.com; spf=softfail smtp.mailfrom=example.com"}, false},
			{"another server's pass", []string{"mx.elsewhere.example.org; dkim=pass header.d=example.com"}, false},
			{"forged pass below the real header", []string{"mx.fax.example.com; dkim=none; spf=fail smtp.mailfrom=example.com", "mx.fax.example.com; dkim=pass header.d=example.com"}, false},
			{"dkim of another domain", []string{"mx.fax.example.com; dkim=pass header.d=example.org"}, false},
			{"dmarc of another domain", []string{"mx.fax.example.com; dmarc=pass header.from=example.org"}, false},
			{"pass inside a quoted address", []string{`mx.fax.example.com; spf=pass smtp.mailfrom="a; dkim=pass header.d=example.com x"@attacker.example.org`}, false},
			// Only the server's top header counts, whichever checks it reports.
			{"dkim below a header with only spf", []string{"mx.fax.example.com; spf=none smtp.mailfrom=bounce.example.net", "mx.fax.example.com; dkim=pass header.d=example.com"}, false},
			{"spf below a header with only dkim", []string{"mx.fax.example.com; dkim=none", "mx.fax.example.com; spf=pass smtp.mailfrom=example.com"}, false},
			{"dmarc below two headers", []string{"mx.fax.example.com; dkim=none", "mx.fax.example.com; spf=none", "mx.fax.example.com; dmarc=pass header.from=example.com"}, false},
			{"spf between two headers", []string{"mx.fax.example.com; dkim=none", "mx.fax.example.com; spf=pass smtp.mailfrom=example.com", "mx.fax.example.com; dmarc=none"}, false},
			{"the name in another case below", []string{"mx.fax.example.com; dkim=none", "MX.Fax.Example.COM; spf=pass smtp.mailfrom=example.com"}, false},
			{"a folded header below", []string{"mx.fax.example.com; dkim=none", "\r\n\tmx.fax.example.com;\r\n\tspf=pass\r\n\tsmtp.mailfrom=example.com"}, false},
			{"the name with a trailing dot", []string{"mx.fax.example.com.; spf=pass smtp.mailfrom=example.com"}, false},
			{"a name below the server's", []string{"a.mx.fax.example.com; spf=pass smtp.mailfrom=example.com"}, false},
			{"the name as a second word", []string{"mx.elsewhere.example.org mx.fax.example.com; spf=pass smtp.mailfrom=example.com"}, false},
			// Proven mails last: the reading refuses unproven ones first.
			{"dkim", []string{dkimPass}, true},
			{"spf aligned", []string{"MX.Fax.Example.com; spf=pass smtp.mailfrom=jana@example.com"}, true},
		}
		for i, c := range cases {
			m.add(msg{auth: c.auth, subject: c.name, atts: []att{{"a.png", "image/png", pngUpload(t)}}, to: fmt.Sprintf("fax+030231254%02d@fax.example.com", i)})
		}
		m.poll()
		got := m.outcomes()
		if len(got) != len(cases) {
			t.Fatalf("outcomes %v", got)
		}
		for i, c := range cases {
			if (got[i] == MailQueued) != c.ok {
				t.Errorf("%s: %s", c.name, got[i])
			}
		}
		if n := len(refusals(m.sinkMails())); n != 0 {
			t.Errorf("unproven mails were answered: %d", n)
		}
		// Without a trusted server nothing but a secret proves a mail.
		m.set.AuthServID = ""
		m.save()
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if got := m.outcomes(); got[len(got)-1] != MailUnproven {
			t.Fatalf("outcome without a trusted server: %v", got)
		}
	})
}

// A DMARC pass proves a mail only together with the DKIM or SPF pass it
// rests on, in the same header (#2567). The person whose mails were taken
// until now hears what helps; nobody else does.
func TestADMARCPassAloneIsNoProof(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.set.Secrets = false
		m.save()
		png := []att{{"a.png", "image/png", pngUpload(t)}}
		const dmarc = "mx.fax.example.com; dmarc=pass header.from=example.com"
		const subdomain = "v=1; a=rsa-sha256; d=mail.example.com; s=sel; h=from:to:cc:subject:date:message-id; bh=A; b=B"
		answered := 0
		for _, c := range []struct {
			name    string
			x       msg
			outcome string
			answer  bool
		}{
			{"alone", msg{auth: []string{dmarc}, id: "alone@example.com"}, MailDMARCOnly, true},
			{"with dkim that failed", msg{auth: []string{dmarc + "; dkim=fail header.d=example.com"}}, MailDMARCOnly, true},
			{"with dkim of a stranger", msg{auth: []string{dmarc + "; dkim=pass header.d=example.org"}}, MailDMARCOnly, true},
			{"with spf of a bounce domain", msg{auth: []string{dmarc + "; spf=pass smtp.mailfrom=bounce.example.com"}}, MailDMARCOnly, true},
			{"dkim in a header below", msg{auth: []string{dmarc, dkimPass}}, MailDMARCOnly, true},
			{"with dkim", msg{auth: []string{dmarc + "; dkim=pass header.d=example.com"}}, MailQueued, false},
			{"with spf", msg{auth: []string{dmarc + "; spf=pass smtp.mailfrom=example.com"}, sig: "-"}, MailQueued, false},
			{"with dkim of the mail subdomain", msg{auth: []string{dmarc + "; dkim=pass header.d=mail.example.com"}, sig: subdomain}, MailQueued, false},
			{"with dkim of the mail subdomain as Google writes it", msg{auth: []string{"mx.fax.example.com; dkim=pass header.i=@mail.example.com header.s=sel header.b=AbCd; dmarc=pass (p=REJECT) header.from=example.com"}, sig: subdomain}, MailQueued, false},
			{"with dkim of a parent that names the domain in header.i, without dmarc", msg{auth: []string{"mx.fax.example.com; dkim=pass header.d=com header.i=@example.com"}}, MailUnproven, false},
			{"that dkim without dmarc", msg{auth: []string{"mx.fax.example.com; dkim=pass header.d=mail.example.com"}, sig: subdomain}, MailUnproven, false},
			// No answer where none went before
			{"not signed", msg{auth: []string{dmarc}, sig: "-"}, MailDMARCOnly, false},
			{"sent on to another number", msg{auth: []string{dmarc}, headers: []string{"Delivered-To: fax+03023125999@fax.example.com"}}, MailDMARCOnly, false},
			{"from nobody known", msg{auth: []string{dmarc}, from: "nobody@example.com"}, MailDMARCOnly, false},
			{"an automatic reply", msg{auth: []string{dmarc}, headers: []string{"Auto-Submitted: auto-replied"}}, MailDMARCOnly, false},
		} {
			// Past the one answer an hour
			m.now = m.now.Add(2 * time.Hour)
			x := c.x
			x.subject, x.atts = c.name, png
			m.add(x)
			m.poll()
			got := m.outcomes()
			if got[len(got)-1] != c.outcome {
				t.Errorf("%s: %s, want %s", c.name, got[len(got)-1], c.outcome)
			}
			if c.answer {
				answered++
			}
			if n := len(refusals(m.sinkMails())); n != answered {
				t.Fatalf("%s: %d answers, want %d", c.name, n, answered)
			}
		}
		secret, _ := m.s.MailSecret(m.ctx, db, m.jana, false)
		if last := refusals(m.sinkMails())[0]; last.To != "jana@example.com" ||
			!strings.Contains(last.Text, m.s.t("en", "server.mail.fax_mail_refused.reason.dmarc_only", nil)) ||
			!strings.Contains(last.Text, m.s.t("en", "server.mail.fax_mail_refused.dmarc_only_admin", nil)) {
			t.Errorf("answer %+v", last)
		}
		// The same mail sent again by whoever has it brings no second answer.
		m.now = m.now.Add(2 * time.Hour)
		m.add(msg{auth: []string{dmarc}, id: "alone@example.com", subject: "alone", atts: png, headers: []string{"Received: from elsewhere"},
			date: m.now.Add(-time.Hour).Format(time.RFC1123Z)})
		m.poll()
		if n := len(refusals(m.sinkMails())); n != answered {
			t.Errorf("%d answers after the mail came again, want %d", n, answered)
		}
		// With personal secrets on, that is what helps, and it does.
		m.set.Secrets = true
		m.save()
		m.now = m.now.Add(2 * time.Hour)
		m.add(msg{auth: []string{dmarc}, atts: png})
		m.poll()
		personal := 0
		for _, x := range refusals(m.sinkMails()) {
			if strings.Contains(x.Text+x.HTML+x.Subject, secret) {
				t.Error("an answer holds the person's secret")
			}
			if strings.Contains(x.Text, m.s.t("en", "server.mail.fax_mail_refused.dmarc_only_secret", nil)) {
				personal++
			}
		}
		if personal != 1 {
			t.Fatalf("%d answers name the personal address, want 1", personal)
		}
		m.add(msg{auth: []string{dmarc}, to: "fax+03023125417+" + secret + "@fax.example.com", atts: png})
		m.poll()
		if got := m.outcomes(); got[len(got)-1] != MailQueued {
			t.Fatalf("with the secret: %v", got[len(got)-1])
		}
	})
}

// With NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS a server that writes one header
// per filter is read whole, up to the first header of another server, and
// a check counts only when every header that reports it passed it (#2566).
func TestEveryHeaderOfTheTrustedServerCountsWithTheSetting(t *testing.T) {
	const srv = "mx.fax.example.com; "
	for _, c := range []struct {
		name string
		auth []string
		want proof
	}{
		{"dkim in the second header", []string{srv + "spf=none smtp.mailfrom=bounce.example.net", srv + "dkim=pass header.d=example.com"}, bySignature},
		{"spf in the third header", []string{srv + "dkim=none", srv + "dmarc=none", srv + "spf=pass smtp.mailfrom=example.com"}, byConnection},
		{"two headers disagree", []string{srv + "dkim=fail header.d=example.com", srv + "dkim=pass header.d=example.com"}, unproven},
		{"a disagreement ends another check's pass too", []string{srv + "spf=fail smtp.mailfrom=example.com", srv + "dkim=pass header.d=example.com", srv + "spf=pass smtp.mailfrom=example.com"}, unproven},
		{"dmarc and dkim in a header each", []string{srv + "dmarc=pass header.from=example.com", srv + "dkim=pass header.d=example.com"}, bySignature},
		{"below another server's header", []string{srv + "spf=none", "mx.elsewhere.example.org; arc=none", srv + "dkim=pass header.d=example.com"}, unproven},
	} {
		m := &inbound.Message{From: "jana@example.com"}
		for _, v := range c.auth {
			h, _ := inbound.ParseAuthResults(v)
			m.Auth = append(m.Auth, h)
		}
		if got, why := serverProof("mx.fax.example.com", true, m); got != c.want {
			t.Errorf("%s: proof %v (%s), want %v", c.name, got, why, c.want)
		}
		if got, _ := serverProof("mx.fax.example.com", false, m); got != unproven && got != dmarcOnly {
			t.Errorf("%s without the setting: proof %v", c.name, got)
		}
	}
}

// Each refusal: the mail is not sent, and a proven sender gets one
// answer that says why.
func TestRefusedMailsAreAnsweredWithTheReason(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(m *mailFixture)
		mail    func(m *mailFixture) msg
		outcome string
		reason  string
	}{
		{name: "unknown sender", outcome: MailUnknownSender, reason: "server.mail.fax_mail_refused.reason.unknown_sender",
			mail: func(m *mailFixture) msg {
				return msg{from: "ole@example.com", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}}
			}},
		{name: "sender without an extension", outcome: MailNotAllowed, reason: "server.mail.fax_mail_refused.reason.not_allowed",
			setup: func(m *mailFixture) {
				_ = m.account("ole", "ole@example.com", m.main) // reads the department's box, has no extension
				m.box2(KindDepartment)
			},
			mail: func(m *mailFixture) msg {
				return msg{from: "ole@example.com", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}}
			}},
		{name: "number the outbound rules forbid", outcome: "barred", reason: "fax.error.barred",
			setup: func(m *mailFixture) {
				m.s.Attach(&checker{refuse: &engine.FaxRefusedError{Kind: engine.DecideBarred}})
			},
			mail: func(m *mailFixture) msg {
				return msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}}
			}},
		{name: "emergency number", outcome: MailRecipient, reason: "fax.error.recipient_invalid",
			mail: func(m *mailFixture) msg {
				return msg{to: "fax+112@fax.example.com", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}}
			}},
		{name: "emergency number the engine knows", outcome: MailRecipient, reason: "fax.error.recipient_invalid",
			setup: func(m *mailFixture) { m.s.Attach(&checker{refuse: engine.ErrFaxEmergency}) },
			mail: func(m *mailFixture) msg {
				return msg{to: "fax+03023125999@fax.example.com", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}}
			}},
		{name: "too many pages", outcome: MailTooManyPages, reason: "server.mail.fax_mail_refused.reason.too_many_pages",
			setup: func(m *mailFixture) {
				set := DefaultSettings()
				set.MaxPages = 3
				if err := SaveSettings(m.ctx, m.db, set, m.now); err != nil {
					m.t.Fatal(err)
				}
				_ = m.s.Reload(m.ctx)
			},
			mail: func(m *mailFixture) msg {
				// Two files of two pages each: four together.
				return msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(2)}, {"b.pdf", "application/pdf", fakePDFData(2)}}}
			}},
		{name: "attachment that is no PDF or image", outcome: MailUnsupported, reason: "server.mail.fax_mail_refused.reason.unsupported",
			mail: func(m *mailFixture) msg {
				return msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)},
					{"offer.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", []byte("PK\x03\x04 not a fax")}}}
			}},
		{name: "no number", outcome: MailNumberMissing, reason: "server.mail.fax_mail_refused.reason.number_missing",
			mail: func(m *mailFixture) msg {
				return msg{to: "fax@fax.example.com", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}}
			}},
		{name: "nothing to send", outcome: MailNoDocument, reason: "server.mail.fax_mail_refused.reason.no_document",
			setup: func(m *mailFixture) { m.set.Cover = false; m.save() },
			mail:  func(m *mailFixture) msg { return msg{auth: []string{dkimPass}, text: "only text"} }},
		{name: "too large", outcome: MailTooLarge, reason: "server.mail.fax_mail_refused.reason.too_large",
			setup: func(m *mailFixture) {
				set := DefaultSettings()
				set.MaxUploadBytes = 1_000_000
				if err := SaveSettings(m.ctx, m.db, set, m.now); err != nil {
					m.t.Fatal(err)
				}
				_ = m.s.Reload(m.ctx)
			},
			mail: func(m *mailFixture) msg {
				big := append(fakePDFData(1), bytes.Repeat([]byte("x"), 3_500_000)...)
				return msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", big}}}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				m := newMailFixture(t, db)
				if c.setup != nil {
					c.setup(m)
				}
				x := c.mail(m)
				x.subject = "Offer"
				m.add(x)
				m.poll()
				if got := m.outcomes(); len(got) != 1 || got[0] != c.outcome {
					t.Fatalf("outcomes %v, want %s", got, c.outcome)
				}
				var faxes int
				_ = db.QueryRow(m.ctx, `SELECT COUNT(*) FROM faxes`).Scan(&faxes)
				if faxes != 0 {
					t.Fatalf("%d faxes for a refused mail", faxes)
				}
				answers := refusals(m.sinkMails())
				if len(answers) != 1 || !strings.Contains(answers[0].Text, c.reason) {
					t.Fatalf("answers %+v, want one with %s", answers, c.reason)
				}
				if m.audits("fax.mail_refused") != 1 {
					t.Error("no audit entry")
				}
				if len(m.srv.Mails()) != 0 {
					t.Error("the refused mail stayed in the mailbox")
				}
			})
		})
	}
}

func (m *mailFixture) box2(kind string) Box {
	return m.box(Box{DepartmentID: m.main, Name: "Office fax", Kind: kind, FaxNumber: "+493023125089"})
}

func TestAMailBombSendsAtMostTheLimitAndAnswersOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.set.MaxPerHour = 5
		m.save()
		for i := 0; i < 60; i++ {
			m.add(msg{auth: []string{dkimPass}, to: fmt.Sprintf("fax+0302312%04d@fax.example.com", 5000+i), atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		// One reading takes at most 50 mails.
		m.poll()
		if left := len(m.srv.Mails()); left != 10 {
			t.Fatalf("mails left after the first reading: %d", left)
		}
		m.poll()
		if n := len(m.faxesOut()); n != 5 {
			t.Fatalf("%d faxes, want 5", n)
		}
		var tooMany int
		for _, o := range m.outcomes() {
			if o == MailTooMany {
				tooMany++
			}
		}
		if tooMany != 55 {
			t.Fatalf("%d refused for the limit", tooMany)
		}
		if n := len(refusals(m.sinkMails())); n != 1 {
			t.Fatalf("%d answers to one sender within the hour", n)
		}
		// An hour later the sender may send and hear back again.
		m.advance(61 * time.Minute)
		for i := 0; i < 7; i++ {
			m.add(msg{auth: []string{dkimPass}, to: fmt.Sprintf("fax+0302312%04d@fax.example.com", 6000+i), atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		m.poll()
		if n := len(m.faxesOut()); n != 10 {
			t.Fatalf("%d faxes after an hour", n)
		}
		if n := len(refusals(m.sinkMails())); n != 2 {
			t.Fatalf("%d answers after an hour", n)
		}
		// Many strangers get no answer at all.
		for i := 0; i < 20; i++ {
			m.add(msg{from: fmt.Sprintf("x%d@example.org", i), atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		m.poll()
		if n := len(refusals(m.sinkMails())); n != 2 {
			t.Fatalf("strangers were answered: %d answers", n)
		}
	})
}

// A person with an extension sends by mail from the box the server made
// for them, without an admin making one first.
func TestANewPersonSendsByMailFromTheirOwnBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		ole := m.account("ole", "ole@example.com", m.sales)
		m.extension("301", m.sales, ole)
		m.add(msg{from: "ole@example.com", auth: []string{dkimPass}, subject: "Offer", atts: []att{{"a.pdf", "application/pdf", fakePDFData(1)}}})
		m.poll()
		out, _, err := ListFaxes(m.ctx, db, FaxFilter{AccountID: ole, Direction: DirectionOut}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := m.outcomes(); len(got) != 1 || got[0] != MailQueued || len(out) != 1 {
			t.Fatalf("outcomes %v, faxes %d", got, len(out))
		}
		b, err := GetBox(m.ctx, db, out[0].BoxID)
		if err != nil || !b.Automatic || b.Kind != KindUser || b.DepartmentID != m.sales || b.Name != "ole" {
			t.Fatalf("the fax went out from %+v (%v)", b, err)
		}
	})
}

func TestTheSameMailFetchedTwiceIsSentOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.set.Delete = false
		m.save()
		x := msg{auth: []string{dkimPass}, id: "same@example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}}
		m.add(x)
		m.add(x) // delivered twice
		m.poll()
		// Another program marks them unread again.
		m.srv.Unsee()
		m.poll()
		if n := len(m.faxesOut()); n != 1 {
			t.Fatalf("%d faxes for one mail", n)
		}
		for _, k := range m.srv.Mails() {
			if !k.Seen || k.Deleted {
				t.Fatalf("mail %+v: want read and kept", k)
			}
		}
	})
}

func TestAStrangerCannotUseAMessageIDToStopAFax(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		// The stranger's mail comes first, unproven, with Jana's
		// Message-ID and her address in From.
		m.add(msg{id: "jana-1@example.com", subject: "x", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		m.add(msg{auth: []string{dkimPass}, id: "jana-1@example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if n := len(m.faxesOut()); n != 1 {
			t.Fatalf("%d faxes, outcomes %v", n, m.outcomes())
		}
		// One mail to two numbers, delivered once to each, is two faxes.
		two := "fax+03023125418@fax.example.com, fax+03023125419@fax.example.com"
		m.add(msg{auth: []string{dkimPass}, id: "jana-2@example.com", to: two, headers: []string{"Delivered-To: fax+03023125418@fax.example.com"},
			atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.add(msg{auth: []string{dkimPass}, id: "jana-2@example.com", to: two, headers: []string{"Delivered-To: fax+03023125419@fax.example.com"},
			atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if n := len(m.faxesOut()); n != 3 {
			t.Fatalf("%d faxes, outcomes %v", n, m.outcomes())
		}
	})
}

func TestAMailWithMoreThanOneSenderIsRefused(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.add(msg{auth: []string{dkimPass}, from: "jana@example.com, mallory@attacker.example.org", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.add(msg{auth: []string{dkimPass}, headers: []string{"From: mallory@attacker.example.org"}, from: "jana@example.com",
			atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if got := m.outcomes(); len(got) != 2 || got[0] != MailNoSender || got[1] != MailNoSender {
			t.Fatalf("outcomes %v", got)
		}
		if len(m.faxesOut()) != 0 || len(refusals(m.sinkMails())) != 0 {
			t.Fatal("a mail with two senders was sent or answered")
		}
	})
}

func TestAutomaticMailsAreNeverAnswered(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.add(msg{auth: []string{dkimPass}, headers: []string{"Auto-Submitted: auto-replied"}, subject: "Out of office"})
		m.add(msg{auth: []string{dkimPass}, headers: []string{"Return-Path: <>"}, subject: "Undeliverable"})
		m.poll()
		if got := m.outcomes(); len(got) != 2 || got[0] != MailAutomatic || got[1] != MailAutomatic {
			t.Fatalf("outcomes %v", got)
		}
		if n := len(refusals(m.sinkMails())); n != 0 {
			t.Fatalf("%d answers to automatic mails", n)
		}
	})
}

func TestTheNumberCanBeInTheSubject(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.set.NumberIn = NumberInSubject
		m.save()
		m.add(msg{auth: []string{dkimPass}, to: "fax@fax.example.com", subject: "030 23125-417", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.add(msg{auth: []string{dkimPass}, to: "fax@fax.example.com", subject: "Offer", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		out := m.faxesOut()
		if len(out) != 1 || out[0].RemoteNumber != "03023125417" || out[0].Subject != "" {
			t.Fatalf("faxes %+v", out)
		}
		if got := m.outcomes(); got[1] != MailNumberMissing {
			t.Fatalf("outcomes %v", got)
		}
	})
}

func TestTheMailboxSettingsAreCheckedAndSealed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		var raw string
		_ = db.QueryRow(m.ctx, `SELECT value FROM server_config WHERE key = ?`, MailSettingsKey).Scan(&raw)
		if raw == "" || strings.Contains(raw, imapPassword) {
			t.Fatalf("stored settings %q", raw)
		}
		got, err := LoadMailSettings(m.ctx, db, m.s.o.Sealer)
		if err != nil || got.Password != imapPassword {
			t.Fatalf("loaded %+v %v", got, err)
		}
		bad := m.set
		bad.AuthServID, bad.Secrets = "", false
		if _, err := CheckMail(bad); !errors.Is(err, ErrMailProofRequired) {
			t.Errorf("no proof: %v", err)
		}
		bad = m.set
		bad.Address = "fax+x@fax.example.com"
		if _, err := CheckMail(bad); !errors.Is(err, ErrMailSettingsInvalid) {
			t.Errorf("address with +: %v", err)
		}
		if err := m.s.CheckMailbox(m.ctx, m.set); err != nil {
			t.Errorf("check: %v", err)
		}
		wrong := m.set
		wrong.Password = "not-it"
		if err := m.s.CheckMailbox(m.ctx, wrong); !errors.Is(err, ErrMailLogin) {
			t.Errorf("wrong password: %v", err)
		}
		wrong = m.set
		wrong.Folder = "Faxes"
		if err := m.s.CheckMailbox(m.ctx, wrong); !errors.Is(err, ErrMailFolder) {
			t.Errorf("missing folder: %v", err)
		}
		// Off reads nothing.
		logins := m.srv.Logins()
		m.set.Enabled = false
		m.save()
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		if err := m.s.PollMail(m.ctx); !errors.Is(err, ErrMailOff) {
			t.Fatalf("poll while off: %v", err)
		}
		if m.srv.Logins() != logins {
			t.Fatalf("signed in while off: %d logins", m.srv.Logins())
		}
	})
}

func TestStartTLSMailboxesWork(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		srv := imaptest.Start(t, imaptest.Options{User: "fax@fax.example.com", Password: imapPassword, StartTLS: true})
		m.s.o.MailRootCAs = srv.Roots
		m.srv = srv
		m.set.Security, m.set.Port = "starttls", srv.Port
		m.save()
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if len(m.faxesOut()) != 1 {
			t.Fatalf("outcomes %v", m.outcomes())
		}
	})
}

// A signature proves only the lines it covers (#788): a signed mail of a
// person, sent again by someone else, goes to no number the person did
// not write, and is not answered.
func TestASignedMailGoesOnlyWhereItsSignatureSays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		png := []att{{"a.png", "image/png", pngUpload(t)}}
		old := m.now.Add(-29*24*time.Hour - time.Hour).Format(time.RFC1123Z)
		cases := []struct {
			name string
			x    msg
			ok   bool
		}{
			{"delivered to the address in To", msg{headers: []string{"Delivered-To: fax+03023125417@fax.example.com"}}, true},
			{"in Cc", msg{to: "anna@example.org", headers: []string{"Cc: fax+03023125418@fax.example.com",
				"Delivered-To: fax+03023125418@fax.example.com"}}, true},
			{"delivered to another number", msg{headers: []string{"Delivered-To: fax+03023125999@fax.example.com"}}, false},
			{"a mail to someone else", msg{to: "mallory@attacker.example.org", headers: []string{"X-Original-To: fax+03023125999@fax.example.com"}}, false},
			{"To not signed", msg{sig: "v=1; d=example.com; s=sel; h=from:subject:date; b=x"}, false},
			{"no signature line", msg{sig: "-"}, false},
			{"signature of another domain", msg{sig: "v=1; d=example.org; s=sel; h=from:to:subject:date; b=x"}, false},
			{"part of the body signed", msg{sig: "v=1; d=example.com; s=sel; l=10; h=from:to:subject:date; b=x"}, false},
			{"Date not signed", msg{sig: "v=1; d=example.com; s=sel; h=from:to:subject; b=x"}, false},
			{"too old", msg{date: old}, false},
			{"a second To line", msg{headers: []string{"To: fax+03023125999@fax.example.com"}}, false},
			{"Message-ID not signed", msg{sig: "v=1; d=example.com; s=sel; h=from:to:subject:date; b=x"}, false},
			{"a second Message-ID line", msg{headers: []string{"Message-ID: <another@example.org>"}}, false},
		}
		for i, c := range cases {
			x := c.x
			x.auth, x.atts, x.subject = []string{dkimPass}, png, c.name
			x.id = fmt.Sprintf("signed-%d@example.com", i)
			m.add(x)
			m.poll()
			got := m.outcomes()
			if o := got[len(got)-1]; len(got) != i+1 || (o == MailQueued) != c.ok || (!c.ok && o != MailUnproven) {
				t.Errorf("%s: %v", c.name, got)
			}
		}
		for _, f := range m.faxesOut() {
			if f.RemoteNumber == "03023125999" {
				t.Errorf("a fax went to a number the sender did not sign")
			}
		}
		if n := len(refusals(m.sinkMails())); n != 0 {
			t.Errorf("%d answers to mails the signature does not prove", n)
		}
		// In the subject form the subject must be signed too.
		m.set.NumberIn = NumberInSubject
		m.save()
		m.add(msg{auth: []string{dkimPass}, to: "fax@fax.example.com", subject: "030 23125-420", atts: png,
			sig: "v=1; d=example.com; s=sel; h=from:to:date; b=x"})
		m.add(msg{auth: []string{dkimPass}, to: "fax@fax.example.com", subject: "030 23125-421", atts: png})
		m.poll()
		got := m.outcomes()
		if got[len(got)-2] != MailUnproven || got[len(got)-1] != MailQueued {
			t.Fatalf("subject form: %v", got[len(got)-2:])
		}
		// The person's secret proves a mail whatever the signature covers.
		secret, _ := m.s.MailSecret(m.ctx, db, m.jana, false)
		m.set.NumberIn = NumberInAddress
		m.save()
		m.add(msg{auth: []string{dkimPass}, sig: "-", to: "fax+03023125422+" + secret + "@fax.example.com", atts: png})
		m.poll()
		if got := m.outcomes(); got[len(got)-1] != MailQueued {
			t.Fatalf("with the secret: %v", got[len(got)-1])
		}
	})
}

// Junk does not hold up a person's mail (#789): unproven mails are
// refused on their header, all in one reading, and a proven mail behind
// them goes out in the same reading.
func TestJunkDoesNotHoldUpAPersonsMail(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		for i := 0; i < 120; i++ {
			m.add(msg{from: fmt.Sprintf("x%d@example.org", i), sig: "-", subject: "junk"})
		}
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if n := len(m.faxesOut()); n != 1 {
			t.Fatalf("%d faxes after one reading", n)
		}
		if left := len(m.srv.Mails()); left != 0 {
			t.Fatalf("%d mails left", left)
		}
		for _, c := range m.srv.Commands() {
			if strings.HasPrefix(c, "UID FETCH") && strings.Contains(c, "BODY.PEEK[]") && !strings.Contains(c, " 121 ") {
				t.Fatalf("junk was fetched whole: %s", c)
			}
		}
	})
}

// Refused mails count toward max_per_hour (#789): each may have cost a
// conversion.
func TestRefusedMailsCountTowardTheHourlyLimit(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.set.MaxPerHour = 3
		m.save()
		// Mails nobody proved, with Jana in From, do not use up her limit.
		for i := 0; i < 3; i++ {
			m.add(msg{sig: "-", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		// Nor do automatic mails from her, such as out-of-office replies.
		for i := 0; i < 3; i++ {
			m.add(msg{auth: []string{dkimPass}, headers: []string{"Auto-Submitted: auto-replied"}})
		}
		m.poll()
		for i := 0; i < 2; i++ {
			m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", []byte("%PDF-1.4 broken")}}})
		}
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		got := m.outcomes()
		if !slices.Equal(got[6:], []string{MailCorrupt, MailCorrupt, MailQueued, MailTooMany}) {
			t.Fatalf("outcomes %v", got)
		}
		m.advance(61 * time.Minute)
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if n := len(m.faxesOut()); n != 2 {
			t.Fatalf("%d faxes an hour later", n)
		}
	})
}

// A mail that fails without a refusal does not stop the mails after it. It is
// tried for an hour, then set aside, read and kept, with an audit entry and a
// mail to its sender (#789, #2566).
func TestAFailingMailIsTriedForAnHourAndItsSenderIsTold(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.set.Delete = true
		m.save()
		bad := m.add(msg{subject: "For the bakery", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", []byte("%PDF-1.4\n%boom")}}})
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		start, tries := m.now, 0
		for ; m.now.Sub(start) < mailFails; m.advance(time.Minute) {
			if err := m.s.PollMail(m.ctx); err == nil || errors.Is(err, ErrMailSkipped) {
				t.Fatalf("a reading after %v: %v", m.now.Sub(start), err)
			}
			if n := len(m.faxesOut()); n != 1 {
				t.Fatalf("%d faxes, want the other mail's", n)
			}
			m.s.mail.mu.Lock()
			for _, f := range m.s.mail.fails {
				tries = f.n
			}
			m.s.mail.mu.Unlock()
		}
		if tries != 6 || len(refusals(m.sinkMails())) != 0 {
			t.Fatalf("%d tries within the hour, %d mails to the sender", tries, len(refusals(m.sinkMails())))
		}
		m.advance(10 * time.Minute)
		if err := m.s.PollMail(m.ctx); !errors.Is(err, ErrMailSkipped) {
			t.Fatalf("after an hour: %v", err)
		}
		if st := m.s.MailStatus(); st.LastError != ErrMailSkipped.Code {
			t.Fatalf("last error %q", st.LastError)
		}
		left := m.srv.Mails()
		if len(left) != 1 || left[0].UID != bad || !left[0].Seen || left[0].Deleted {
			t.Fatalf("left %+v", left)
		}
		told := refusals(m.sinkMails())
		if len(told) != 1 || told[0].To != "jana@example.com" || !strings.Contains(told[0].Text, m.s.t("en", "server.mail.fax_mail_refused.reason.failed", nil)) ||
			strings.Contains(told[0].Text, m.s.t("en", "server.mail.fax_mail_refused.how_address", nil)) {
			t.Fatalf("the sender is told %+v", told)
		}
		var details string
		if err := db.QueryRow(m.ctx, `SELECT details FROM audit_log WHERE action = 'fax.mail_set_aside'`).Scan(&details); err != nil ||
			!strings.Contains(details, "jana@example.com") {
			t.Fatalf("audit entry %q, %v", details, err)
		}
		if err := m.s.PollMail(m.ctx); err != nil {
			t.Fatalf("the reading after: %v", err)
		}
	})
}

// A mail somebody took out of the unread ones starts its hour anew when it is
// unread again.
func TestAMailMarkedUnreadAgainHasItsHourAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", []byte("%PDF-1.4\n%boom")}}})
		fails := func() {
			t.Helper()
			if err := m.s.PollMail(m.ctx); err == nil || errors.Is(err, ErrMailSkipped) {
				t.Fatalf("a failing mail: %v", err)
			}
		}
		fails()
		m.srv.See()
		m.poll()
		m.advance(2 * mailFails)
		m.srv.Unsee()
		fails()
	})
}

// busy takes every converter and returns what gives them back.
func (m *mailFixture) busy() (free func()) {
	for range cap(m.s.converting) {
		m.s.converting <- struct{}{}
	}
	return func() {
		for range cap(m.s.converting) {
			<-m.s.converting
		}
	}
}

// waits reads the mailbox and expects mails to wait for a converter.
func (m *mailFixture) waits() {
	m.t.Helper()
	if err := m.s.PollMail(m.ctx); !errors.Is(err, ErrBusy) {
		m.t.Fatalf("a reading while mails wait: %v", err)
	}
	if st := m.s.MailStatus(); st.LastError != ErrBusy.Code {
		m.t.Fatalf("last error %q", st.LastError)
	}
}

// A mail that finds the converters busy stays new, however often, and goes
// out once one is free.
func TestAMailWaitsWhileTheConvertersAreBusy(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		free := m.busy()
		for range 4 {
			m.waits()
			m.advance(10 * time.Minute)
		}
		if left := m.srv.Mails(); len(left) != 1 || left[0].Seen || len(m.outcomes()) != 0 {
			t.Fatalf("while busy: left %+v, outcomes %v", left, m.outcomes())
		}
		free()
		m.poll()
		if got := m.outcomes(); len(m.faxesOut()) != 1 || !slices.Equal(got, []string{MailQueued}) || m.s.MailStatus().LastError != "" {
			t.Fatalf("%d faxes, outcomes %v", len(m.faxesOut()), got)
		}
	})
}

// A reading full of new mails does not get to one that waits, and still says
// that one does.
func TestAFullReadingSaysThatAMailStillWaits(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		m.set.MaxPerHour = 500
		m.save()
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		free := m.busy()
		m.waits()
		free()
		for range mailPerPoll {
			m.add(msg{auth: []string{dkimPass}}) // nothing to send: refused
		}
		m.waits()
		if n := len(m.srv.Mails()); n != 1 || len(m.faxesOut()) != 0 {
			t.Fatalf("%d mails left, %d faxes", n, len(m.faxesOut()))
		}
		m.poll()
		if n := len(m.faxesOut()); n != 1 || m.s.MailStatus().LastError != "" {
			t.Fatalf("%d faxes, last error %q", n, m.s.MailStatus().LastError)
		}
	})
}

func TestACopyCannotCancelAWaitingFax(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		m.set.MaxPerHour = 1
		m.save()
		suffix, err := m.s.MailSecret(m.ctx, db, m.jana, false)
		if err != nil {
			t.Fatal(err)
		}
		for i, withID := range []bool{true, false} {
			raw := m.raw(msg{id: "copy@example.com", to: "fax+03023125417+" + suffix + "@fax.example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
			if !withID {
				raw = bytes.Replace(raw, []byte("Message-ID: <copy@example.com>\r\n"), nil, 1)
			}
			free := m.busy()
			m.srv.Add(raw)
			m.waits()
			m.srv.Add(raw)
			m.waits()
			if len(m.srv.Mails()) != 2 || len(m.outcomes()) != i {
				t.Fatalf("with id %v: copy acknowledged while waiting: %v", withID, m.outcomes())
			}
			free()
			m.poll()
			if len(m.faxesOut()) != i+1 || len(m.srv.Mails()) != 0 {
				t.Fatalf("with id %v: %d faxes, outcomes %v", withID, len(m.faxesOut()), m.outcomes())
			}
			m.advance(2 * time.Hour)
		}
	})
}

func TestAnExpiredCorruptFaxStaysInTheMailboxWithoutAReply(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		m.s.SetMail(nil)
		broken := msg{id: "broken@example.com", auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", []byte("%PDF-1.4\nbroken")}}}
		m.add(broken)
		free := m.busy()
		m.waits()
		m.add(broken) // delivered again
		free()
		m.advance(mailWaits)
		err := m.s.PollMail(m.ctx)
		left := m.srv.Mails()
		if !errors.Is(err, ErrMailSkipped) || len(left) != 2 || !left[0].Seen || left[0].Deleted || !left[1].Seen || left[1].Deleted || len(m.outcomes()) != 0 {
			t.Fatalf("poll: %v, left %d, outcomes %v", err, len(left), m.outcomes())
		}
	})
}

func TestAnAutomaticReplyTakesNoPlaceWhileFaxesWait(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		m.set.MaxPerHour = 2
		m.save()
		send := msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}}
		m.add(send)
		m.add(msg{auth: []string{dkimPass}, headers: []string{"Auto-Submitted: auto-replied"}})
		m.add(send)
		free := m.busy()
		m.waits()
		free()
		m.poll()
		if got := m.outcomes(); !slices.Equal(got, []string{MailAutomatic, MailQueued, MailQueued}) || len(refusals(m.sinkMails())) != 0 {
			t.Fatalf("outcomes %v", got)
		}
	})
}

func TestExpiredFaxesWaitOnlyOncePerPoll(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = mailNextWait
		for range 6 {
			m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		free := m.busy()
		defer free()
		m.waits()
		m.advance(mailWaits)
		// Six full waits take 9 s, one and five short ones 2 s.
		m.s.o.ConvertWait = 1500 * time.Millisecond
		start := time.Now()
		m.poll()
		if took := time.Since(start); took > 6*time.Second || len(refusals(m.sinkMails())) != 6 || len(m.srv.Mails()) != 0 {
			t.Fatalf("final attempts took %s, outcomes %v", took, m.outcomes())
		}
	})
}

func TestRestartKeepsTheOriginalFaxDeadline(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = mailNextWait
		m.set.MaxPerHour = 1
		m.save()
		send := msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}}
		m.add(send)
		free := m.busy()
		m.waits()
		free()
		m.advance(mailWaits - time.Minute)
		m.s = New(m.s.o)
		if err := m.s.Reload(m.ctx); err != nil {
			t.Fatal(err)
		}
		free = m.busy()
		defer free()
		m.add(send)
		m.waits()
		m.advance(time.Minute)
		m.poll()
		if got := m.outcomes(); !slices.Equal(got, []string{MailTooMany, MailBusy}) || len(refusals(m.sinkMails())) != 2 {
			t.Fatalf("after restart: outcomes %v", got)
		}
	})
}

// another starts a second mail server, whose mails have the same UIDs, and
// returns what makes the service read the first or the second one.
func (m *mailFixture) another() (first, second func()) {
	use := func(srv *imaptest.Server) func() {
		return func() {
			m.srv, m.s.o.MailRootCAs = srv, srv.Roots
			m.set.Host, m.set.Port = srv.Host, srv.Port
			m.save()
		}
	}
	return use(m.srv), use(imaptest.Start(m.t, imaptest.Options{User: m.set.Username, Password: imapPassword}))
}

// A failing mail in another mailbox has an hour of its own.
func TestFailuresBelongToTheirMailbox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		first, second := m.another()
		tries := func(aside bool) {
			t.Helper()
			if err := m.s.PollMail(m.ctx); err == nil || errors.Is(err, ErrMailSkipped) != aside {
				t.Fatalf("the try ended with %v, want it set aside %v", err, aside)
			}
		}
		bad := msg{auth: []string{dkimPass}, atts: []att{{"a.pdf", "application/pdf", []byte("%PDF-1.4\n%boom")}}}
		m.add(bad)
		tries(false)
		m.advance(mailFails)
		second()
		m.add(bad)
		tries(false)
		first()
		tries(true)
	})
}

// A mail in another mailbox waits an hour of its own.
func TestAWaitBelongsToItsMailbox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = mailNextWait
		first, second := m.another()
		send := msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}}
		free := m.busy()
		defer free()
		m.add(send)
		m.waits()
		m.advance(mailWaits)
		second()
		m.add(send)
		m.waits()
		first()
		m.poll()
		if got := m.outcomes(); !slices.Equal(got, []string{MailBusy}) {
			t.Fatalf("outcomes %v, want the first mailbox's mail alone refused", got)
		}
	})
}

// A mail whose sender is no longer proven once a converter is free, such as
// after a new secret, is no stranger's: it stays in the mailbox.
func TestAMailNoLongerProvenAfterItsWaitIsSetAside(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		secret, err := m.s.MailSecret(m.ctx, db, m.jana, false)
		if err != nil {
			t.Fatal(err)
		}
		m.add(msg{to: "fax+03023125417+" + secret + "@fax.example.com", atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		free := m.busy()
		m.waits()
		free()
		if _, err := m.s.MailSecret(m.ctx, db, m.jana, true); err != nil {
			t.Fatal(err)
		}
		err = m.s.PollMail(m.ctx)
		left := m.srv.Mails()
		if !errors.Is(err, ErrMailSkipped) || len(left) != 1 || !left[0].Seen || left[0].Deleted || len(m.outcomes()) != 0 {
			t.Fatalf("poll: %v, left %+v, outcomes %v", err, left, m.outcomes())
		}
	})
}

// After an hour of waiting each mail is refused with an answer of its own.
// Waiting mails count towards the hourly limit. When no answer can go out,
// the mail is set aside and stays in the mailbox.
func TestAMailWaitsAnHourAtMostAndIsAnswered(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 10 * time.Millisecond
		m.set.MaxPerHour = 3
		m.save()
		send := func(subject string) {
			m.add(msg{subject: subject, auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		for i := range 4 {
			send(fmt.Sprintf("Plan %d", i+1))
		}
		free := m.busy()
		m.waits()
		if got := m.outcomes(); !slices.Equal(got, []string{MailTooMany}) {
			t.Fatalf("a fourth mail while three wait: %v", got)
		}
		m.advance(mailWaits - time.Minute)
		m.waits()
		if n := len(m.srv.Mails()); n != 3 {
			t.Fatalf("%d mails wait before the hour is over", n)
		}
		m.advance(time.Minute)
		m.poll()
		if got := m.outcomes(); !slices.Equal(got, []string{MailTooMany, MailBusy, MailBusy, MailBusy}) || len(m.srv.Mails()) != 0 {
			t.Fatalf("after the hour: %v, left %+v", got, m.srv.Mails())
		}
		var busy int
		answers := refusals(m.sinkMails())
		for _, a := range answers {
			if strings.Contains(a.Text, "api_errors.fax_busy") {
				busy++
			}
		}
		if len(answers) != 4 || busy != 3 {
			t.Errorf("%d answers, %d of them for the waiting", len(answers), busy)
		}

		m.advance(2 * time.Hour)
		send("Later")
		m.waits()
		m.s.SetMail(nil)
		m.advance(mailWaits)
		if err := m.s.PollMail(m.ctx); !errors.Is(err, ErrMailSkipped) {
			t.Fatalf("no answer can go out: %v", err)
		}
		if left := m.srv.Mails(); len(left) != 1 || !left[0].Seen || left[0].Deleted {
			t.Fatalf("left %+v", left)
		}
		free()
	})
}

// Mails that wait hold up no others: a reading waits for a converter once,
// and somebody else's mail goes out in it.
func TestWaitingMailsHoldUpNoOthers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		m.s.o.ConvertWait = 400 * time.Millisecond
		ben := m.account("ben", "ben@example.com", m.main)
		ext := m.extension("202", m.main, ben)
		m.box(Box{DepartmentID: m.main, Name: "Ben's fax", Kind: KindUser, ExtensionID: &ext, FaxNumber: "+493023125089", Header: "Fernhill IT"})
		for range 15 {
			m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		}
		// Jana's own turn is taken by an upload of hers
		release, err := m.s.convertTurn(m.ctx, "account:"+idText(m.jana), 0)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			m.add(msg{from: "Ben <ben@example.com>", auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
			start := time.Now()
			m.waits()
			if took := time.Since(start); took > 3*time.Second {
				t.Fatalf("a reading took %s", took)
			}
			if got := m.outcomes(); len(got) != i+1 || got[i] != MailQueued {
				t.Fatalf("Ben's mails: %v", got)
			}
		}
		release()
		m.poll()
		if n := len(m.faxesOut()); n != 15 || len(m.srv.Mails()) != 0 {
			t.Fatalf("%d faxes of Jana, left %+v", n, m.srv.Mails())
		}
	})
}

// With delete on and UIDPLUS, the reading removes only the mails it took
// (#790).
func TestTheReadingRemovesOnlyTheMailsItTook(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		srv := imaptest.Start(t, imaptest.Options{User: "fax@fax.example.com", Password: imapPassword, UIDPlus: true})
		m.s.o.MailRootCAs, m.srv, m.set.Port = srv.Roots, srv, srv.Port
		m.save()
		other := m.add(msg{sig: "-", subject: "someone's"})
		srv.MarkDeleted(other)
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.poll()
		if left := srv.Mails(); len(left) != 1 || left[0].UID != other {
			t.Fatalf("left %+v", left)
		}
	})
}

// A mail whose header is larger than a fax may be is set aside at once,
// and the reading goes on with the mails behind it (#2566).
func TestAMailWithAHugeHeaderIsSetAsideAndTheReadingGoesOn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		m := newMailFixture(t, db)
		set := DefaultSettings()
		set.MaxUploadBytes = 1_000_000
		if err := SaveSettings(m.ctx, db, set, m.now); err != nil {
			t.Fatal(err)
		}
		if err := m.s.Reload(m.ctx); err != nil {
			t.Fatal(err)
		}
		var pad []string
		for len(pad)*64<<10 <= maxMailBytes(set)+64<<10 {
			pad = append(pad, "X-Pad: "+strings.Repeat("p", 64<<10-9))
		}
		huge := m.add(msg{auth: []string{dkimPass}, headers: pad, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		m.add(msg{auth: []string{dkimPass}, atts: []att{{"a.png", "image/png", pngUpload(t)}}})
		if err := m.s.PollMail(m.ctx); !errors.Is(err, ErrMailSkipped) {
			t.Fatalf("reading: %v", err)
		}
		if n := len(m.faxesOut()); n != 1 {
			t.Fatalf("%d faxes, want the mail behind the huge one", n)
		}
		for _, x := range m.srv.Mails() {
			if x.UID == huge && (!x.Seen || x.Deleted) {
				t.Fatalf("the huge mail %+v, want it read and kept", x.UID)
			}
		}
		if err := m.s.PollMail(m.ctx); err != nil {
			t.Fatalf("the reading after: %v", err)
		}
	})
}

// A saved password that the server's secret does not open any more shows as
// the last reading's error.
func TestAPasswordThatDoesNotOpenIsReported(t *testing.T) {
	m := newMailFixture(t, storetest.Migrated(t))
	other, err := auth.NewSealer(strings.Repeat("o", 32))
	if err != nil {
		t.Fatal(err)
	}
	m.s.SetSealer(other)
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	go func() { defer close(done); m.s.RunMail(ctx) }()
	defer func() { cancel(); <-done }()
	for end := time.Now().Add(10 * time.Second); m.s.MailStatus().LastError == "" && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if st := m.s.MailStatus(); st.LastError != ErrMailPasswordRequired.Code {
		t.Fatalf("status %+v", st)
	}
}
