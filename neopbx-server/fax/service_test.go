package fax

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const testSecret = "test-only-server-secret-of-some-length"

type fixture struct {
	t       *testing.T
	ctx     context.Context
	db      *store.DB
	s       *Service
	calls   *calling.Store
	now     time.Time
	main    int64
	sales   int64
	mailDir string
	mail    *mail.Service
	moving  sync.Mutex
}

// clock is the time the service sees. Its hooks run beside the test and
// read it while the test moves it on (advance).
func (f *fixture) clock() time.Time {
	f.moving.Lock()
	defer f.moving.Unlock()
	return f.now
}

func (f *fixture) advance(d time.Duration) {
	f.moving.Lock()
	defer f.moving.Unlock()
	f.now = f.now.Add(d)
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, ctx: ctx, db: db, calls: calls, now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC), mailDir: t.TempDir()}
	f.main, err = access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		f.sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales"})
		return err
	})
	sl, err := auth.NewSealer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.Store(ctx, db, signinproof.ForTest(), sl, mail.Settings{Host: "smtp.fernhill.example", Port: 587, Security: mail.SecurityStartTLS, FromAddress: "pbx@fernhill.example"}, f.now); err != nil {
		t.Fatal(err)
	}
	f.mail = mail.New(mail.Options{Store: db, Sealer: sl, Transport: &mail.Sink{Dir: f.mailDir}})
	media, spool := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(spool, Dir), 0o770); err != nil {
		t.Fatal(err)
	}
	f.s = New(Options{DB: db, MediaDir: media, SpoolDir: spool, Mail: f.mail, Now: f.clock})
	if err := f.s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.db.InTx(f.ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) account(username, email string, dept int64) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		now := store.TimeValue(f.now)
		var err error
		id, err = tx.Insert(f.ctx, `INSERT INTO accounts (username, email, created_at, updated_at) VALUES (?, ?, ?, ?)`, username, email, now, now)
		if err != nil {
			return err
		}
		_, err = tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, id, dept, now)
		return err
	})
	return id
}

func (f *fixture) extension(number string, dept, account int64) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		x := calling.Extension{Number: number, DepartmentID: dept, Name: "Jana Becker", Enabled: true}
		if account != 0 {
			x.AccountID = &account
		}
		id, err = f.calls.CreateExtension(f.ctx, tx, x)
		return err
	})
	return id
}

func (f *fixture) box(b Box) Box {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = CreateBox(f.ctx, tx, b, f.now)
		return err
	})
	got, err := GetBox(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.s.Reload(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *fixture) sinkMails() []mail.SinkMail {
	f.t.Helper()
	if _, err := f.mail.RunOnce(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(f.mailDir, "*.json"))
	var out []mail.SinkMail
	for _, file := range files {
		raw, _ := os.ReadFile(file)
		var m mail.SinkMail
		if err := json.Unmarshal(raw, &m); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func (f *fixture) audits(action string) int {
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestBoxesKeepTheirNumberAndWhoReadsThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		tom := f.account("tom", "tom@fernhill.example", f.sales)
		ext := f.extension("201", f.main, jana)
		own := f.box(Box{DepartmentID: f.main, Name: "Jana's fax", Kind: KindUser, ExtensionID: &ext, Number: "888", FaxNumber: "+493023125088"})
		sales := f.box(Box{DepartmentID: f.sales, Name: "Sales fax", Kind: KindDepartment})
		shared := f.box(Box{DepartmentID: f.main, Name: "Team fax", Kind: KindShared, MemberIDs: []string{idText(tom)}})

		// The number is in the number space: nothing else can take it.
		err := db.InTx(f.ctx, func(tx *store.Tx) error {
			_, err := f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: "888", DepartmentID: f.main, Name: "Twin", Enabled: true})
			return err
		})
		if !errors.Is(err, calling.ErrNumberTaken) {
			t.Fatalf("an extension took the fax box's number: %v", err)
		}
		if dept, err := calling.DestinationDepartment(f.ctx, db, calling.Destination{Kind: NumberKind, ID: idText(own.ID)}); err != nil || dept != f.main {
			t.Fatalf("a fax box as a destination: %d %v", dept, err)
		}
		// Pickers and lists of destinations name the box.
		opts, _, err := calling.ListDestinations(f.ctx, db, access.Scope{All: true}, calling.DestinationQuery{Kinds: []string{NumberKind}}, 50, 0)
		if err != nil || len(opts) != 1 || opts[0].Name != "Jana's fax" || opts[0].Number != "888" || opts[0].ID != idText(own.ID) {
			t.Fatalf("the fax box among the destinations: %+v %v", opts, err)
		}
		names := func(account int64, scope access.Scope) string {
			list, _, err := ListBoxes(f.ctx, db, BoxFilter{Scope: scope, AccountID: account}, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, b := range list {
				out = append(out, b.Name)
			}
			return strings.Join(out, ", ")
		}
		// The default department has the box the server made for it (migration 0063).
		if got := names(jana, access.Scope{}); got != "Main, Jana's fax" {
			t.Errorf("Jana reads %q", got)
		}
		if got := names(tom, access.Scope{}); got != "Sales fax, Team fax" {
			t.Errorf("Tom reads %q", got)
		}
		if got := names(0, access.Scope{IDs: []int64{f.sales}}); got != "Sales fax" {
			t.Errorf("fax.view in Sales sees %q", got)
		}
		if ok, _ := Reads(f.ctx, db, jana, shared); ok {
			t.Error("Jana reads the team box she is no member of")
		}
		_ = sales

		// A user box needs an extension of its department.
		err = db.InTx(f.ctx, func(tx *store.Tx) error {
			_, err := CreateBox(f.ctx, tx, Box{DepartmentID: f.sales, Name: "Wrong", Kind: KindUser, ExtensionID: &ext}, f.now)
			return err
		})
		if !errors.Is(err, ErrExtensionInvalid) {
			t.Errorf("a user box with another department's extension: %v", err)
		}
		f.tx(func(tx *store.Tx) error { _, _, err := DeleteBox(f.ctx, tx, own.ID); return err })
		if _, found, _ := calling.Lookup(f.ctx, db, "888"); found {
			t.Fatal("888 still taken after the box went")
		}
	})
}

// In multi-company mode a shared box takes members of its own company
// only, so a company's admin cannot let people of another company read
// its faxes, nor find out which account ids exist there.
func TestMultiCompanySharedBoxesTakeMembersOfTheirOwnDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		tom := f.account("tom", "tom@fernhill.example", f.sales)
		f.box(Box{DepartmentID: f.main, Name: "Before", Kind: KindShared, MemberIDs: []string{idText(tom)}})
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		f.box(Box{DepartmentID: f.main, Name: "Own", Kind: KindShared, MemberIDs: []string{idText(jana)}})
		err := db.InTx(f.ctx, func(tx *store.Tx) error {
			_, err := CreateBox(f.ctx, tx, Box{DepartmentID: f.main, Name: "Leak", Kind: KindShared, MemberIDs: []string{idText(jana), idText(tom)}}, f.now)
			return err
		})
		if !errors.Is(err, ErrMembersInvalid) {
			t.Fatalf("a shared box with a member of another company: %v", err)
		}
	})
}

// faxTIFF writes pages with a box on each as a received fax.
func faxTIFF(t *testing.T, pages int) []byte {
	t.Helper()
	var list []*document.Page
	for i := 0; i < pages; i++ {
		p := document.NewPage(document.FaxWidth, document.A4Rows(document.NormalYRes), document.FaxXRes, document.NormalYRes)
		for y := 100; y < 300+i*10; y++ {
			for x := 200; x < 800; x++ {
				p.Set(x, y)
			}
		}
		list = append(list, p)
	}
	data, err := document.WriteTIFF(list)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAReceivedFaxBecomesAPDFAndGoesOutByMail(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		b := f.box(Box{DepartmentID: f.main, Name: "Jana's fax", Kind: KindUser, ExtensionID: &ext, MailTo: []string{"office@fernhill.example"}, MailMembers: true})
		token := newToken()
		progress := f.s.progressIn(token)
		f.s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: "+493023125950", callID: "c1", at: f.now})
		f.s.RunOnce(f.ctx)
		every := FaxFilter{Scope: access.Scope{All: true}, EditScope: access.Scope{All: true}}
		// Answered, the machines negotiate: nobody sees a fax yet.
		progress(engine.FaxProgress{CallID: "c1", FaxCall: engine.FaxCall{Direction: engine.FaxIn, Stage: engine.FaxConnected}})
		f.s.RunOnce(f.ctx)
		if list, _, _ := ListFaxes(f.ctx, db, every, 10, 0); len(list) != 0 {
			t.Fatalf("before the first page: %+v", list)
		}
		// The first page begins: the fax shows, receiving.
		progress(engine.FaxProgress{CallID: "c1", FaxCall: engine.FaxCall{Direction: engine.FaxIn, Stage: engine.FaxTransferring, Page: 1}})
		f.s.RunOnce(f.ctx)
		list, _, _ := ListFaxes(f.ctx, db, every, 10, 0)
		if len(list) != 1 || list[0].Status != StatusReceiving || list[0].RemoteNumber != "+493023125950" {
			t.Fatalf("while receiving: %+v", list)
		}
		if err := os.WriteFile(f.s.spoolFile(token), faxTIFF(t, 2), 0o640); err != nil {
			t.Fatal(err)
		}
		f.s.enqueue(job{kind: jobReceived, token: token, result: engine.FaxResult{CallID: "c1", Success: true, Status: "SUCCESS", Pages: 2,
			RateBPS: 9600, ECM: true, T38: true, RemoteStationID: "+49 30 23125950", Outcome: engine.OutcomeAnswered}})
		f.s.RunOnce(f.ctx)
		got, err := GetFax(f.ctx, db, list[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != StatusReceived || got.Pages != 2 || got.RateBPS != 9600 || !got.T38 || !got.ECM || got.Error != "" || !got.HasDocument {
			t.Fatalf("received fax %+v", got)
		}
		pdf, err := f.s.Document(f.ctx, got)
		if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("/Count 2")) {
			t.Fatalf("document: %v", err)
		}
		if _, err := os.Stat(f.s.spoolFile(token)); !os.IsNotExist(err) {
			t.Error("the TIFF is still in the spool")
		}
		// The queue keeps no copy of the PDF per mail (#491): it is read
		// from the media folder when each mail goes out.
		rows, err := db.Query(f.ctx, `SELECT body FROM mail_queue`)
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
		sl, _ := auth.NewSealer(testSecret)
		head := base64.StdEncoding.EncodeToString(pdf[:48])
		for _, b := range bodies {
			plain, err := sl.Open(b)
			if err != nil || strings.Contains(plain, head) {
				t.Fatalf("a queued mail carries the PDF (%v)", err)
			}
		}
		mails := f.sinkMails()
		to := map[string]bool{}
		for _, m := range mails {
			to[m.To] = true
			if m.Kind != "fax_received" || len(m.Attachments) != 1 || m.Attachments[0].Name != "fax-"+idText(got.ID)+".pdf" ||
				m.Attachments[0].SizeBytes != len(pdf) {
				t.Errorf("mail %+v", m)
			}
		}
		if len(mails) != 2 || !to["office@fernhill.example"] || !to["jana@fernhill.example"] {
			t.Fatalf("mails to %v", to)
		}
		if f.audits("fax.received") != 1 {
			t.Error("no audit entry")
		}
	})
}

func TestAFaxThatIsNoImageIsRecordedAsFailed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		b := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindDepartment, MailTo: []string{"office@fernhill.example"}})
		token := newToken()
		f.s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: "", callID: "c1", at: f.now})
		_ = os.WriteFile(f.s.spoolFile(token), []byte("II*\x00garbage that a stranger sent"), 0o640)
		f.s.enqueue(job{kind: jobReceived, token: token, result: engine.FaxResult{Status: "FAILED", Error: "HANGUP", Outcome: engine.OutcomeAnswered, PageStarted: true}})
		f.s.RunOnce(f.ctx)
		list, _, _ := ListFaxes(f.ctx, db, FaxFilter{Scope: access.Scope{All: true}, EditScope: access.Scope{All: true}}, 10, 0)
		if len(list) != 1 || list[0].Status != StatusFailed || list[0].Error != ReasonLineDropped || list[0].HasDocument {
			t.Fatalf("faxes %+v", list)
		}
		if len(f.sinkMails()) != 0 {
			t.Error("a failed fax was mailed")
		}
		if f.audits("fax.receive_failed") != 1 {
			t.Error("no audit entry")
		}
	})
}

// fakeSender records what the queue hands the engine.
type fakeSender struct {
	reqs []engine.FaxSendRequest
	err  error
}

func (s *fakeSender) SendFax(ctx context.Context, req engine.FaxSendRequest) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	s.reqs = append(s.reqs, req)
	return "c" + idText(int64(len(s.reqs))), nil
}

// pngUpload is a page of stripes as a PNG file. It is drawn once: under
// the race detector a drawing takes a quarter of a second, and a test that
// mails dozens of them paid it for each.
func pngUpload(t *testing.T) []byte {
	return slices.Clone(stripesPNG())
}

var stripesPNG = sync.OnceValue(func() []byte {
	img := image.NewGray(image.Rect(0, 0, 600, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 600; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8(255 * ((x / 50) % 2))})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
})

func (f *fixture) sender() (int64, Box) {
	jana := f.account("jana", "jana@fernhill.example", f.main)
	ext := f.extension("201", f.main, jana)
	b := f.box(Box{DepartmentID: f.main, Name: "Jana's fax", Kind: KindUser, ExtensionID: &ext, FaxNumber: "+493023125088", Header: "Fernhill IT"})
	return jana, b
}

func (f *fixture) submit(account int64, b Box, number string, upload []byte, cover bool) (Fax, error) {
	return f.s.Submit(f.ctx, SendInput{Box: b, AccountID: account, Language: "en", Number: number, RecipientName: "Hamburg office",
		Subject: "Offer", Cover: cover, Upload: upload}, func(tx *store.Tx, x Fax) error {
		return auditlog.Write(f.ctx, tx, auditlog.Actor{ID: account, Via: auditlog.ViaSession}, auditlog.Entry{Action: "fax.queued", TargetType: "fax", TargetID: idText(x.ID)})
	})
}

func TestASubmittedFaxIsQueuedSentAndReported(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "030 23125-950", pngUpload(t), true)
		if err != nil {
			t.Fatal(err)
		}
		if x.Status != StatusQueued || x.Pages != 2 || !x.Cover || x.RemoteNumber != "03023125950" || x.MaxAttempts != 3 {
			t.Fatalf("queued fax %+v", x)
		}
		// Without the engine the fax waits.
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, x.ID); got.Status != StatusQueued {
			t.Fatalf("sent without an engine: %s", got.Status)
		}
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 1 {
			t.Fatalf("%d requests", len(snd.reqs))
		}
		req := snd.reqs[0]
		if req.Number != "03023125950" || req.CallerID != "+493023125088" || req.Settings.Header != "Fernhill IT" || !req.Settings.ECM {
			t.Fatalf("request %+v", req)
		}
		tif, err := os.ReadFile(req.File)
		if err != nil {
			t.Fatal(err)
		}
		var pages int
		if _, err := document.ReadTIFF(tif, document.ReceiveLimits, func(p *document.Page) error { pages++; return nil }); err != nil || pages != 2 {
			t.Fatalf("the TIFF the engine gets: %d pages, %v", pages, err)
		}
		if got, _ := GetFax(f.ctx, db, x.ID); got.Status != StatusSending || got.Attempts != 1 || got.CallID != "c1" {
			t.Fatalf("while sending %+v", got)
		}
		req.Done(engine.FaxResult{CallID: "c1", Success: true, Status: "SUCCESS", Pages: 2, RateBPS: 14400, TrunkID: "1", Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		got, _ := GetFax(f.ctx, db, x.ID)
		if got.Status != StatusSent || got.RateBPS != 14400 || got.FinishedAt.IsZero() {
			t.Fatalf("sent fax %+v", got)
		}
		if _, err := os.Stat(req.File); !os.IsNotExist(err) {
			t.Error("the TIFF stayed after the fax was sent")
		}
		if _, err := f.s.Document(f.ctx, got); err != nil {
			t.Errorf("the PDF went: %v", err)
		}
		mails := f.sinkMails()
		if len(mails) != 1 || mails[0].Kind != "fax_sent" || mails[0].To != "jana@fernhill.example" || len(mails[0].Attachments) != 1 {
			t.Fatalf("report %+v", mails)
		}
		if f.audits("fax.queued") != 1 || f.audits("fax.sent") != 1 {
			t.Error("audit entries missing")
		}
	})
}

func TestABusyFaxIsTriedAgainThenGivenUp(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		set := DefaultSettings()
		set.Attempts, set.RetryMinutes = 2, 10
		if err := SaveSettings(f.ctx, db, set, f.now); err != nil {
			t.Fatal(err)
		}
		_ = f.s.Reload(f.ctx)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		snd.reqs[0].Done(engine.FaxResult{Status: "FAILED", Error: "BUSY", Outcome: engine.OutcomeBusy})
		f.s.RunOnce(f.ctx)
		got, _ := GetFax(f.ctx, db, x.ID)
		if got.Status != StatusQueued || got.Error != "busy" || !got.NextAttemptAt.Time.Equal(f.now.Add(10*time.Minute)) {
			t.Fatalf("after the first try %+v", got)
		}
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 1 {
			t.Fatal("tried again before the pause was over")
		}
		f.advance(11 * time.Minute)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 2 {
			t.Fatalf("%d tries after the pause", len(snd.reqs))
		}
		snd.reqs[1].Done(engine.FaxResult{Status: "FAILED", Error: "NO_ANSWER", Outcome: engine.OutcomeNoAnswer})
		f.s.RunOnce(f.ctx)
		got, _ = GetFax(f.ctx, db, x.ID)
		if got.Status != StatusFailed || got.Attempts != 2 || got.Error != "no_answer" {
			t.Fatalf("after the last try %+v", got)
		}
		mails := f.sinkMails()
		if len(mails) != 1 || mails[0].Kind != "fax_failed" {
			t.Fatalf("report %+v", mails)
		}
		// A retry gives it a new set of tries.
		got, err = f.s.Retry(f.ctx, got, *got.SentBy, func(tx *store.Tx) error { return nil })
		if err != nil || got.Status != StatusQueued || got.MaxAttempts != 4 {
			t.Fatalf("retry %+v %v", got, err)
		}
		if f.audits("fax.retry_scheduled") != 1 || f.audits("fax.send_failed") != 1 {
			t.Error("audit entries missing")
		}
	})
}

func TestARefusedNumberFailsAtOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
		f.s.Attach(&fakeSender{err: &engine.FaxRefusedError{Kind: engine.DecideBarred}})
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, x.ID); got.Status != StatusFailed || got.Error != ReasonNumberNotAllowed || got.Detail != "BARRED" || got.Attempts != 1 {
			t.Fatalf("barred fax %+v", got)
		}
	})
}

func TestUploadsThatAreNoDocumentLeaveNothingBehind(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		cases := []struct {
			upload []byte
			want   error
		}{
			{[]byte("just some words"), ErrUploadUnsupported},
			{[]byte("\x89PNG\r\n\x1a\nbroken"), ErrUploadCorrupt},
			{bytes.Repeat([]byte{0}, 21<<20), ErrUploadTooLarge},
			{[]byte("%PDF-1.4 nobody draws this"), ErrPDFUnsupported},
			{nil, ErrUploadMissing},
		}
		for _, c := range cases {
			if _, err := f.submit(jana, b, "03023125950", c.upload, false); !errors.Is(err, c.want) {
				t.Errorf("upload %q: %v, want %v", truncate(c.upload), err, c.want)
			}
		}
		for n, want := range map[string]error{"112": ErrRecipientEmergency, "abc": ErrRecipientInvalid, "": ErrRecipientInvalid} {
			if _, err := f.submit(jana, b, n, pngUpload(t), false); !errors.Is(err, want) {
				t.Errorf("number %q: %v, want %v", n, err, want)
			}
		}
		var n int
		_ = db.QueryRow(f.ctx, `SELECT COUNT(*) FROM faxes`).Scan(&n)
		entries, _ := os.ReadDir(filepath.Join(f.s.o.MediaDir, Dir))
		if n != 0 || len(entries) != 0 {
			t.Fatalf("%d faxes and %d folders after refused uploads", n, len(entries))
		}
		// Someone without an extension cannot send.
		lea := f.account("lea", "", f.main)
		if _, err := f.submit(lea, b, "03023125950", pngUpload(t), false); !errors.Is(err, ErrNoExtension) {
			t.Errorf("without an extension: %v", err)
		}
	})
}

func truncate(b []byte) string {
	if len(b) > 20 {
		return string(b[:20]) + "..."
	}
	return string(b)
}

func TestAFaxToAnInternalBoxArrivesAtOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		office := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindDepartment, Number: "888", MailTo: []string{"office@fernhill.example"}})
		x, err := f.submit(jana, b, "888", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		if x.Status != StatusSent {
			t.Fatalf("status %s", x.Status)
		}
		in, _, _ := ListFaxes(f.ctx, db, FaxFilter{Scope: access.Scope{All: true}, BoxID: office.ID}, 10, 0)
		if len(in) != 1 || in[0].Direction != DirectionIn || in[0].Status != StatusReceived || in[0].RemoteNumber != "+493023125088" || !in[0].HasDocument {
			t.Fatalf("office box %+v", in)
		}
		if mails := f.sinkMails(); len(mails) != 1 || mails[0].To != "office@fernhill.example" {
			t.Fatalf("mails %+v", mails)
		}
	})
}

func TestRetentionDeletesOldFaxesWithTheirFiles(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		old, _ := f.submit(jana, b, "888", nil, true)
		_ = old
		set := DefaultSettings()
		set.RetentionDays = 30
		_ = SaveSettings(f.ctx, db, set, f.now)
		_ = f.s.Reload(f.ctx)
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = db.Exec(f.ctx, `UPDATE faxes SET status = 'sent' WHERE id = ?`, x.ID)
		got, _ := GetFax(f.ctx, db, x.ID)
		folder := f.s.folder(got.file)
		f.advance(31 * 24 * time.Hour)
		f.s.sweep(f.ctx)
		if _, err := GetFax(f.ctx, db, x.ID); !errors.Is(err, ErrFaxNotFound) {
			t.Fatalf("the old fax is still there: %v", err)
		}
		if _, err := os.Stat(folder); !os.IsNotExist(err) {
			t.Fatal("its folder is still there")
		}
	})
}

func TestFaxDetectionMarksTheDIDsThatListen(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		b := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindDepartment})
		f.s.cache.Load().detect["+493023125001"] = b.ID
		inner := engine.StaticRouting{R: &engine.Routing{DIDs: map[string]engine.DID{
			"+493023125001": {Number: "+493023125001"}, "+493023125002": {Number: "+493023125002"},
		}}}
		r, err := f.s.Routing(inner).Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if r.DIDs["+493023125001"].FaxDetect != (engine.Ref{Kind: engine.DestinationFax, ID: idText(b.ID)}) || !r.DIDs["+493023125002"].FaxDetect.IsZero() {
			t.Fatalf("DIDs %+v", r.DIDs)
		}
		if !inner.R.DIDs["+493023125001"].FaxDetect.IsZero() {
			t.Fatal("the inner routing data was changed")
		}
	})
}

func TestTheCoverLeavesOutEmptyLines(t *testing.T) {
	got := FillCover("Fax\nTo: {to_name} {to_number}\nSubject: {subject}\nPages: {pages}\n\n{note}", CoverFields{ToNumber: "+49 30 23125950", Pages: 3})
	if got != "Fax\nTo:  +49 30 23125950\nPages: 3\n" {
		t.Fatalf("%q", got)
	}
}

func TestThePartTurnsOnT38ForAdapters(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ext := f.extension("201", f.main, 0)
		var adapter, phone int64
		f.tx(func(tx *store.Tx) error {
			var err error
			if adapter, _, err = f.calls.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: "Fax machine", Kind: "adapter"}); err != nil {
				return err
			}
			phone, _, err = f.calls.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: "desk_phone"})
			return err
		})
		m := pbx.Model{Asterisk: astconf.Config{Devices: []astconf.Device{{ID: idText(adapter)}, {ID: idText(phone)}}}}
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if !m.Asterisk.Fax.Enabled || !m.Asterisk.Devices[0].T38 || m.Asterisk.Devices[1].T38 {
			t.Fatalf("model %+v", m.Asterisk.Devices)
		}
	})
}
