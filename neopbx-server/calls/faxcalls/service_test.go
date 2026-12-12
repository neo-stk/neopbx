//go:build calls

package faxcalls_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// The fax service's queue against the real Asterisk: the faxes of a box in
// a store, sent through the engine with the pages read over the manager
// interface, as the server sends them.

// faxServer is a fax service on a store with one person, Alice, whose box
// sends through the test's engine.
type faxServer struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	s     *fax.Service
	box   fax.Box
	alice int64
	ext   string

	mu  sync.Mutex
	now time.Time
}

func newFaxServer(t *testing.T) *faxServer {
	t.Helper()
	ctx := context.Background()
	db := storetest.SQLite(t)
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	f := &faxServer{t: t, ctx: ctx, db: db, now: time.Now().UTC()}
	dept, err := access.DefaultDepartment(ctx, db)
	must(t, err)
	cs, err := calling.New(db, "test-only-server-secret-of-some-length")
	must(t, err)
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		now := store.TimeValue(f.now)
		f.alice, err = tx.Insert(ctx, `INSERT INTO accounts (username, email, created_at, updated_at) VALUES ('alice', 'alice@fernhill.example', ?, ?)`, now, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, f.alice, dept, now); err != nil {
			return err
		}
		ext, err := cs.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Alice Example", Enabled: true, AccountID: &f.alice})
		if err != nil {
			return err
		}
		f.ext = strconv.FormatInt(ext, 10)
		id, err := fax.CreateBox(ctx, tx, fax.Box{DepartmentID: dept, Name: "Alice's fax", Kind: fax.KindUser, ExtensionID: &ext,
			FaxNumber: carriersim.AddressDID(1)}, f.now)
		f.box.ID = id
		return err
	}))
	f.box, err = fax.GetBox(ctx, db, f.box.ID)
	must(t, err)
	set := fax.DefaultSettings()
	set.Attempts, set.RetryMinutes = 3, 1
	must(t, fax.SaveSettings(ctx, db, set, f.now))
	f.s = fax.New(fax.Options{DB: db, MediaDir: t.TempDir(), SpoolDir: t.TempDir(), Now: f.clock})
	must(t, f.s.Reload(ctx))
	return f
}

func (f *faxServer) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *faxServer) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
	f.s.Wake()
}

// run starts the service's queue against the test's engine.
func (f *faxServer) run(pbx *calls.PBX) {
	f.s.Attach(uploadSender{pbx: pbx})
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { defer close(done); f.s.Run(ctx) }()
	f.t.Cleanup(func() { cancel(); <-done })
}

// uploadSender is the engine for the service: the TIFF the service wrote
// into its media folder goes to Asterisk's container first, as Asterisk
// reads the server's media folder in a real install.
type uploadSender struct{ pbx *calls.PBX }

func (u uploadSender) SendFax(ctx context.Context, req engine.FaxSendRequest) (string, error) {
	data, err := os.ReadFile(req.File)
	if err != nil {
		return "", err
	}
	name := "neopbx-fax/" + filepath.Base(filepath.Dir(req.File)) + ".tif"
	if err := u.pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{name: data}}); err != nil {
		return "", err
	}
	req.File = path.Join("/var/lib", name)
	return u.pbx.Engine().SendFax(ctx, req)
}

func (u uploadSender) CancelFax(ctx context.Context, callID string) error {
	return u.pbx.Engine().CancelFax(ctx, callID)
}

// pngPages are n images of a few lines each.
func pngPages(t *testing.T, n int) [][]byte {
	var out [][]byte
	for i := 0; i < n; i++ {
		img := image.NewGray(image.Rect(0, 0, 850, 1100))
		for y := range 1100 {
			for x := range 850 {
				img.SetGray(x, y, color.Gray{Y: 255})
			}
		}
		for y := 100 + i*100; y < 160+i*100; y++ {
			for x := 100; x < 700; x++ {
				if (x/9+y/20)%4 != 0 {
					img.SetGray(x, y, color.Gray{Y: 0})
				}
			}
		}
		var b bytes.Buffer
		must(t, png.Encode(&b, img))
		out = append(out, b.Bytes())
	}
	return out
}

func (f *faxServer) submit(number string, pages int) fax.Fax {
	f.t.Helper()
	x, err := f.s.Submit(f.ctx, fax.SendInput{Box: f.box, AccountID: f.alice, Language: "en", Number: number, Uploads: pngPages(f.t, pages)},
		func(tx *store.Tx, _ fax.Fax) error { return nil })
	must(f.t, err)
	return x
}

func (f *faxServer) get(id int64) fax.Fax {
	f.t.Helper()
	x, err := fax.GetFax(f.ctx, f.db, id)
	must(f.t, err)
	return f.s.Overlay(x)
}

// waitFax waits until the fax meets cond.
func (f *faxServer) waitFax(ctx context.Context, id int64, cond func(fax.Fax) bool) fax.Fax {
	f.t.Helper()
	for {
		x := f.get(id)
		if cond(x) {
			return x
		}
		select {
		case <-ctx.Done():
			f.t.Fatalf("the fax is %+v", x)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// serviceSetup is the fax setup with Alice's extension as the store has
// it and the manager interface on.
func serviceSetup(f *faxServer) calls.Setup {
	results := make(chan engine.FaxResult, 1)
	setup := faxSetup(false, results, nil)
	setup.Extensions[0].ID = f.ext
	setup.FaxSessions = true
	return setup
}

// A fax machine that is busy gives the fax the state "waiting for the next
// try" with the reason, the time and the try's number; at that time the
// fax goes out.
func TestABusyFaxPeerGivesTheRetryStateThenTheFaxGoesOut(t *testing.T) {
	t.Parallel()
	f := newFaxServer(t)
	pbx := calls.Start(t, serviceSetup(f))
	ctx := faxContext(t)
	f.run(pbx)
	must(t, pbx.Carrier.SetFaxBusy(ctx, 1, true))
	to := carriersim.BusyFaxNumber(1)
	x := f.submit(carriersim.National(to), 2)
	got := f.waitFax(ctx, x.ID, func(x fax.Fax) bool { return x.Stage == fax.StageRetryWait })
	if got.Error != fax.ReasonBusy || got.Attempts != 1 || got.MaxAttempts != 3 || got.NextAttemptAt.Time.Sub(f.clock().Add(time.Minute)).Abs() > time.Millisecond ||
		got.Status != fax.StatusQueued {
		t.Fatalf("waiting for the next try %+v", got)
	}
	must(t, pbx.Carrier.SetFaxBusy(ctx, 1, false))
	f.advance(2 * time.Minute)
	sending := f.waitFax(ctx, x.ID, func(x fax.Fax) bool { return x.Stage == fax.StageSending || x.Stage == fax.StageDone })
	got = f.waitFax(ctx, x.ID, func(x fax.Fax) bool { return x.Stage == fax.StageDone })
	if got.Attempts != 2 || got.PagesDone != 2 || got.Error != "" || sending.Attempts != 2 {
		t.Fatalf("sent %+v (while sending %+v)", got, sending)
	}
	rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Number == carriersim.National(to) && r.Fax != nil })
	must(t, err)
	if rec.Fax.Status != "SUCCESS" || rec.Fax.Pages != 2 {
		t.Fatalf("the far end got %+v", rec.Fax)
	}
	pbx.AssertIdle(ctx)
}

// Cancelling a fax mid-page through the service ends its call, keeps the
// page that went out and tries nothing again.
func TestACancelledFaxKeepsItsPagesAndIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	f := newFaxServer(t)
	pbx := calls.Start(t, serviceSetup(f))
	ctx := faxContext(t)
	f.run(pbx)
	to := carriersim.AudioFaxNumber(5)
	x := f.submit(carriersim.National(to), 3)
	f.waitFax(ctx, x.ID, func(x fax.Fax) bool { return x.Stage == fax.StageSending && x.Page == 2 })
	cur, err := fax.GetFax(ctx, f.db, x.ID)
	must(t, err)
	got, err := f.s.Cancel(ctx, cur, func(tx *store.Tx) error { return nil })
	must(t, err)
	if got.Status != fax.StatusCancelled || got.Stage != fax.StageCancelled || got.PagesDone != 1 || got.Pages != 3 {
		t.Fatalf("cancelled %+v", got)
	}
	rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Number == carriersim.National(to) && r.Fax != nil })
	must(t, err)
	if rec.Fax.Pages != 1 || rec.Fax.Status == "SUCCESS" {
		t.Fatalf("the far end got %+v", rec.Fax)
	}
	f.advance(10 * time.Minute)
	time.Sleep(2 * time.Second)
	records, err := pbx.Carrier.Records(ctx)
	must(t, err)
	n := 0
	for _, r := range records {
		if r.Number == carriersim.National(to) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d calls to the fax machine after cancelling", n)
	}
	if again := f.get(x.ID); again.Status != fax.StatusCancelled {
		t.Fatalf("after the pause %+v", again)
	}
	pbx.AssertIdle(ctx)
}
