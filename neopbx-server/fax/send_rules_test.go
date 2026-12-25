package fax

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// did enters a number with a destination, without fax detection.
func (f *fixture) did(number string, dept int64, dest *calling.Destination) calling.DID {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var trunk int64
		err := tx.QueryRow(f.ctx, `SELECT id FROM trunks ORDER BY id LIMIT 1`).Scan(&trunk)
		if isNoRows(err) {
			trunk, err = f.calls.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: true,
				Inbound: true, Outbound: true, Settings: calling.GenericSettings{Mode: "address", Host: "198.51.100.7"}}, "")
		}
		if err != nil {
			return err
		}
		id, err = f.calls.CreateDID(f.ctx, tx, calling.DID{Number: number, TrunkID: trunk, DepartmentID: dept, Destination: dest})
		return err
	})
	d, err := calling.GetDID(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

// sendOne queues a fax from b and hands it to a fake engine.
func (f *fixture) sendOne(account int64, b Box) (Fax, *fakeSender) {
	f.t.Helper()
	x, err := f.submit(account, b, "03023125950", pngUpload(f.t), false)
	if err != nil {
		f.t.Fatal(err)
	}
	snd := &fakeSender{}
	f.s.Attach(snd)
	f.s.RunOnce(f.ctx)
	if len(snd.reqs) > 0 {
		// The engine reports it sent, so the queue has room for the next.
		snd.reqs[0].Done(engine.FaxResult{Success: true, Status: "SUCCESS", Pages: 1, Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
	}
	got, err := GetFax(f.ctx, f.db, x.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return got, snd
}

// A fax from a box that leaves its numbers and header open goes out under
// the number its faxes arrive on, else the sender's own number, and with
// the company's name at the top of each page. These are worked out when
// the fax goes out, so a changed number is followed; the box's own values
// win.
func TestAFaxGoesOutAsThePersonAndTheCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		f.ensure()
		own := f.ownBox(ext)
		f.renameDepartment("Fernhill Müller & Söhne")

		x, err := calling.GetExtension(f.ctx, db, ext)
		if err != nil {
			t.Fatal(err)
		}
		x.OutboundCallerID = "+493023125000"
		f.tx(func(tx *store.Tx) error { _, err := f.calls.UpdateExtension(f.ctx, tx, x); return err })
		check := func(name, caller, station, header string, box bool) {
			t.Helper()
			_, snd := f.sendOne(jana, f.ownBox(ext))
			if len(snd.reqs) != 1 {
				t.Fatalf("%s: %d requests", name, len(snd.reqs))
			}
			r := snd.reqs[0]
			if r.BoxNumber != box || r.CallerID != caller || r.Settings.StationID != station || r.Settings.Header != header {
				t.Errorf("%s: the box's %v, caller %q, station %q, header %q; want %q, %q, %q", name, r.BoxNumber, r.CallerID, r.Settings.StationID, r.Settings.Header,
					caller, station, header)
			}
		}
		check("no number of her own", "+493023125000", "+493023125000", "Fernhill Muller & Sohne", false)

		direct := f.did("+493023125021", f.main, &calling.Destination{Kind: calling.KindExtension, ID: idText(ext)})
		check("her direct number", "+493023125021", "+493023125021", "Fernhill Muller & Sohne", false)

		// The number her faxes arrive on wins over her own.
		faxLine := f.did("+493023125029", f.main, nil)
		f.tx(func(tx *store.Tx) error { return SetDetection(f.ctx, tx, faxLine, own, f.now) })
		check("the number that takes her faxes", "+493023125029", "+493023125029", "Fernhill Muller & Sohne", true)

		// The box's own values win.
		b := f.ownBox(ext)
		b.FaxNumber, b.StationID, b.Header = "+493023125088", "+49 30 23125088", "Fernhill IT"
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
		check("the box's own", "+493023125088", "+49 30 23125088", "Fernhill IT", true)
		if direct.Number == "" {
			t.Fatal("no direct number")
		}
	})
}

func (f *fixture) renameDepartment(name string) {
	f.t.Helper()
	f.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE departments SET name = ? WHERE id = ?`, name, f.main)
		return err
	})
}

func TestHeaderTextIsPlainASCII(t *testing.T) {
	for in, want := range map[string]string{
		"Fernhill IT":       "Fernhill IT",
		"Büro Krause  GmbH": "Buro Krause GmbH",
		"Straße":            "Strasse",
		"Æble ØL":           "AEble OL",
		"東京":                "",
		"A very long company name that goes on and on and on": "A very long company name that goes on and on and o",
	} {
		if got := headerText(in); got != want {
			t.Errorf("headerText(%q) = %q, want %q", in, got, want)
		}
	}
}

// A fax in the queue does not go out once its sender was disabled or lost
// the box (#492): it fails with sender_left and no call is made.
func TestAQueuedFaxStaysHomeWhenItsSenderLeft(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE accounts SET status = 'disabled' WHERE id = ?`, jana)
			return err
		})
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		got, _ := GetFax(f.ctx, db, x.ID)
		if len(snd.reqs) != 0 || got.Status != StatusFailed || got.Error != "sender_left" {
			t.Fatalf("a disabled sender's fax: %d calls, %s %s", len(snd.reqs), got.Status, got.Error)
		}

		// Tom leaves the team whose box he sent from.
		tom := f.account("tom", "tom@fernhill.example", f.sales)
		f.extension("301", f.sales, tom)
		team := f.box(Box{DepartmentID: f.main, Name: "Team fax", Kind: KindShared, MemberIDs: []string{idText(tom)}})
		y, err := f.submit(tom, team, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		team.MemberIDs = nil
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, team, f.now) })
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, y.ID); len(snd.reqs) != 0 || got.Error != "sender_left" {
			t.Fatalf("a fax of someone who left the box: %d calls, %s %s", len(snd.reqs), got.Status, got.Error)
		}
		if may, err := MaySendFrom(f.ctx, db, tom, team); err != nil || may {
			t.Errorf("tom may still send from the team box: %v %v", may, err)
		}
	})
}

// blockingPDF draws one page per PDF once it is let go, and counts how
// many it draws at once.
type blockingPDF struct {
	mu        sync.Mutex
	now, most int
	started   chan struct{}
	release   chan struct{}
}

func (p *blockingPDF) Rasterize(ctx context.Context, pdf []byte, dpi, maxPages int, maxInches float64, each func(*document.Gray) error) error {
	p.mu.Lock()
	p.now++
	p.most = max(p.most, p.now)
	p.mu.Unlock()
	p.started <- struct{}{}
	<-p.release
	p.mu.Lock()
	p.now--
	p.mu.Unlock()
	return fakePDF{}.Rasterize(ctx, pdf, dpi, maxPages, maxInches, each)
}

// Only a few uploads are turned into pages at once (#490): the others
// wait their turn and are refused with fax_busy when it does not come in
// time.
func TestOnlyAFewUploadsAreConvertedAtOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		pdf := &blockingPDF{started: make(chan struct{}, 8), release: make(chan struct{})}
		f.s.o.Rasterizer = pdf
		f.s.o.ConvertWait = 300 * time.Millisecond
		errs := make(chan error, 4)
		for range 4 {
			go func() {
				_, err := f.submit(jana, b, "03023125950", fakePDFData(1), false)
				errs <- err
			}()
		}
		for range 2 {
			<-pdf.started
		}
		// Two are drawn; the other two wait and give up. A third that is
		// drawn at the same time fails the test at once.
		var busy int
		deadline := time.After(20 * time.Second)
		for busy < 2 {
			select {
			case err := <-errs:
				if !errors.Is(err, ErrBusy) {
					close(pdf.release)
					t.Fatalf("an upload beyond the limit: %v", err)
				}
				busy++
			case <-pdf.started:
				close(pdf.release)
				t.Fatal("a third upload is drawn while two are")
			case <-deadline:
				close(pdf.release)
				t.Fatal("the uploads beyond the limit neither waited nor gave up")
			}
		}
		close(pdf.release)
		for range 2 {
			if err := <-errs; err != nil {
				t.Errorf("an upload within the limit: %v", err)
			}
		}
		if pdf.most != 2 || busy != 2 {
			t.Fatalf("%d converted at once, %d refused as busy", pdf.most, busy)
		}
	})
}

// endlessPDF draws until its context ends.
type endlessPDF struct{ started chan struct{} }

func (p endlessPDF) Rasterize(ctx context.Context, pdf []byte, dpi, maxPages int, maxInches float64, each func(*document.Gray) error) error {
	p.started <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

// An upload that takes too long to convert is refused, one whose request
// is gone stops, and both give their turn back.
func TestAConversionEndsInTime(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		pdf := endlessPDF{started: make(chan struct{}, 1)}
		f.s.o.Rasterizer = pdf
		f.s.o.ConvertTime = 50 * time.Millisecond
		if _, err := f.submit(jana, b, "03023125950", fakePDFData(1), false); !errors.Is(err, ErrUploadTooManyPage) {
			t.Fatalf("a conversion without an end: %v", err)
		}
		<-pdf.started
		f.s.o.ConvertTime = time.Minute
		ctx, cancel := context.WithCancel(f.ctx)
		done := make(chan error, 1)
		go func() {
			_, err := f.s.Submit(ctx, SendInput{Box: b, AccountID: jana, Language: "en", Number: "03023125950", Upload: fakePDFData(1)},
				func(tx *store.Tx, x Fax) error { return nil })
			done <- err
		}()
		<-pdf.started
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("a request that is gone: %v", err)
		}
		if n := len(f.s.converting); n != 0 {
			t.Fatalf("%d converters are still taken", n)
		}
	})
}

// A person sends at most the setting max_faxes_per_10_minutes in
// SendWindow from the console or the API, counted in the database: only
// faxes the server took count, the count survives a restart (another
// Service on the same database), and the setting is followed at once
// (#1486).
func TestAPersonSendsALimitedNumberOfFaxesInARow(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if limit := DefaultSettings().MaxFaxesPer10Minutes; limit != 30 {
			t.Fatalf("the default limit is %d", limit)
		}
		set := DefaultSettings()
		set.MaxFaxesPer10Minutes = 3
		if err := SaveSettings(f.ctx, db, set, f.now); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		jana, b := f.sender()
		send := func(number string) error {
			_, err := f.s.Submit(f.ctx, SendInput{Box: b, AccountID: jana, Language: "en", Number: number, Upload: pngUpload(t), CountFor: jana},
				func(tx *store.Tx, x Fax) error { return nil })
			return err
		}
		// Refused faxes use up nothing.
		for range 4 {
			if err := send("112"); err == nil || errors.Is(err, ErrRateLimited) {
				t.Fatalf("a fax to 112: %v", err)
			}
		}
		for i := range 3 {
			if err := send("03023125950"); err != nil {
				t.Fatalf("fax %d: %v", i+1, err)
			}
			f.advance(time.Second)
		}
		if err := send("03023125950"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("the 4th fax: %v", err)
		}
		if n := f.count(`SELECT COUNT(*) FROM faxes`); n != 3 {
			t.Errorf("%d faxes stored", n)
		}
		wait, err := f.s.SendWait(f.ctx, jana)
		if err != nil || wait != SendWindow-3*time.Second {
			t.Errorf("wait %s %v", wait, err)
		}
		// After a restart the count is still there.
		again := New(Options{DB: db, Now: f.clock})
		if err := again.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		if wait, _ := again.SendWait(f.ctx, jana); wait <= 0 {
			t.Error("a restart forgot the count")
		}
		if wait, _ := again.SendWait(f.ctx, jana+1000); wait != 0 {
			t.Error("another person was held back")
		}
		f.advance(SendWindow)
		if wait, _ := f.s.SendWait(f.ctx, jana); wait != 0 {
			t.Errorf("still held back after the window: %s", wait)
		}
		if err := send("03023125950"); err != nil {
			t.Errorf("after the window: %v", err)
		}
	})
}

// One account converts one upload at a time, so it cannot take every
// converter of the server: a second upload of the same account waits for
// the first while another account's goes ahead (#1486).
func TestOneAccountConvertsOneUploadAtATime(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		pdf := &blockingPDF{started: make(chan struct{}, 8), release: make(chan struct{})}
		f.s.o.Rasterizer = pdf
		f.s.o.ConvertWait = 20 * time.Second
		errs := make(chan error, 3)
		submit := func(holder string) {
			_, err := f.s.Submit(f.ctx, SendInput{Box: b, AccountID: jana, Language: "en", Number: "03023125950", Upload: fakePDFData(1), Holder: holder},
				func(tx *store.Tx, x Fax) error { return nil })
			errs <- err
		}
		go submit("account:1")
		go submit("account:1")
		<-pdf.started
		select {
		case <-pdf.started:
			close(pdf.release)
			t.Fatal("one account converts two uploads at once")
		case <-time.After(300 * time.Millisecond):
		}
		go submit("account:2")
		select {
		case <-pdf.started:
		case <-time.After(10 * time.Second):
			close(pdf.release)
			t.Fatal("another account's upload waited for the first account")
		}
		close(pdf.release)
		for range 3 {
			if err := <-errs; err != nil {
				t.Errorf("an upload: %v", err)
			}
		}
		if pdf.most != 2 {
			t.Errorf("%d converted at once", pdf.most)
		}
	})
}

// The queue sends a fax from a person's own box only for that person: a
// colleague with fax.send in the department may send from its department
// and shared boxes, not from the person's (decision P107).
func TestOnlyThePersonSendsFromTheirBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		rita := f.account("rita", "rita@fernhill.example", f.main)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE memberships SET role = 'receptionist' WHERE account_id = ?`, rita)
			return err
		})
		f.extension("201", f.main, jana)
		f.ensure()
		team := f.box(Box{DepartmentID: f.main, Name: "Team fax", Kind: KindShared})
		for _, c := range []struct {
			who  int64
			box  Box
			want bool
		}{
			{jana, f.personBox(jana), true},
			{rita, f.personBox(jana), false},
			{rita, team, true},
		} {
			if got, err := MaySendFrom(f.ctx, db, c.who, c.box); err != nil || got != c.want {
				t.Errorf("account %d from %s: %v %v, want %v", c.who, c.box.Name, got, err, c.want)
			}
		}
	})
}
