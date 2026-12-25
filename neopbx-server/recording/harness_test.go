package recording

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// testSecret stands in for the server secret.
const testSecret = "test-only-server-secret-of-some-length"

// testServer is the id of a harness's server.
const testServer = "0123456789abcdef"

var start = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

// harness runs the engine on the fake Asterisk with a recording service on
// a migrated SQLite store.
type harness struct {
	t       *testing.T
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *engine.MemoryDirectory
	journal *engine.MemoryJournal
	eng     *engine.Engine
	svc     *Service
	db      *store.DB
	media   string
	stop    context.CancelFunc
	done    chan struct{}
	ids     int
	alerts  []bool
	// oldAsterisk writes nothing into a mixed file while a key is pressed.
	oldAsterisk bool
	// spool is Asterisk's spool folder as the next server sees it, "" for not.
	spool string
	cfg   engine.Config
}

func newHarness(t *testing.T, rules []Rule, change ...func(*Settings)) *harness {
	t.Helper()
	return newEngineHarness(t, rules, nil, change...)
}

// newEngineHarness is newHarness with a change of the engine's
// configuration, such as routing for calls from a line.
func newEngineHarness(t *testing.T, rules []Rule, engineChange func(*engine.Config), change ...func(*Settings)) *harness {
	t.Helper()
	h := &harness{t: t, clk: clock.NewManual(start), done: make(chan struct{})}
	h.ast = fake.New(h.clk, fake.Options{MediaLength: 4 * time.Second})
	// Asterisk does not always report the end of a recording whose call is over
	h.ast.LoseRecordingEnds()
	h.dir = engine.NewMemoryDirectory()
	h.journal = engine.NewMemoryJournal()
	h.db = storetest.Migrated(t)
	h.media = t.TempDir()
	if err := store.PutConfig(context.Background(), h.db, bridges.KeyServerID, testServer, start); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{Store: h.db, MediaDir: h.media, Secret: testSecret, Now: h.clk.Now,
		Notice: func(key, objection string) ([]string, error) { return []string{"sound:" + key}, nil },
		Alert:  func(_ context.Context, full bool, _ StorageStatus) { h.alerts = append(h.alerts, full) },
		Logger: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	svc.recovered = true // no server was there before
	set := DefaultSettings()
	set.MinFreeBytes = 0
	for _, fn := range change {
		fn(&set)
	}
	if err := SaveSettings(context.Background(), h.db, set, start); err != nil {
		t.Fatal(err)
	}
	h.svc.Sync(context.Background())
	Sort(rules)
	h.svc.rulesV.Store(&rules)
	h.svc.CheckStorage(context.Background())
	h.svc.SetPort(h.ast)
	h.svc.SetFileTime(func() bool { return !h.oldAsterisk })
	// As on a server: the service sees every event, also of recordings
	// that finish after the engine forgot their call.
	h.ast.SetObserver(h.svc.Observe)
	cfg := engine.Config{
		Asterisk: h.ast, Directory: h.dir, Journal: h.journal, Clock: h.clk, RingTimeout: 30 * time.Second,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Companions: h.svc.Companions,
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	if engineChange != nil {
		engineChange(&cfg)
	}
	if cfg.Recordings == nil {
		cfg.Recordings = h.ast // as on a server, also when a test wraps the port
	}
	h.cfg = cfg
	h.runEngine()
	t.Cleanup(func() { h.stop(); <-h.done })
	return h
}

func (h *harness) runEngine() {
	h.t.Helper()
	eng, err := engine.New(h.cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	h.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	h.stop = cancel
	done := make(chan struct{})
	h.done = done
	go func() { _ = eng.Run(ctx); close(done) }()
}

// restart stops the engine and the recording service as a server restart
// does and starts fresh ones on the same Asterisk, store and media folder
// (#2016).
func (h *harness) restart() {
	h.t.Helper()
	h.stop()
	<-h.done
	h.startWith(h.newService())
}

// asteriskForgets drops what Asterisk kept of the recordings, as when it
// stopped too.
func (h *harness) asteriskForgets() {
	h.t.Helper()
	names, err := h.ast.StoredRecordings(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, r := range h.recordings() {
		names = append(names, NamePrefix+r.ID+"-m")
	}
	for _, name := range names {
		if err := h.ast.SetGlobalVariable(h.t.Context(), spanPrefix+spanOf(name), ""); err != nil {
			h.t.Fatal(err)
		}
	}
}

// newService makes the recording service of a restarted server, with the
// rules the running one has.
func (h *harness) newService() *Service {
	h.t.Helper()
	svc, err := New(Options{Store: h.db, MediaDir: h.media, SpoolDir: h.spool, Secret: testSecret, Now: h.clk.Now,
		Notice: func(key, objection string) ([]string, error) { return []string{"sound:" + key}, nil },
		Logger: slog.New(slog.NewTextHandler(testLog{h.t}, nil))})
	if err != nil {
		h.t.Fatal(err)
	}
	rules := h.svc.rules()
	svc.Sync(context.Background())
	svc.rulesV.Store(&rules)
	svc.CheckStorage(context.Background())
	svc.SetPort(h.ast)
	svc.SetFileTime(func() bool { return !h.oldAsterisk })
	h.ast.SetObserver(svc.Observe)
	if err := svc.Preload(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	return svc
}

// startWith starts a new engine with svc as the recording service; the
// engine connects to Asterisk and takes the calls over.
func (h *harness) startWith(svc *Service) {
	h.t.Helper()
	h.svc = svc
	h.cfg.Companions = svc.Companions
	h.runEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

func (h *harness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatal(err)
	}
	h.svc.Sync(ctx)
}

func (h *harness) advance(d time.Duration) {
	h.t.Helper()
	target := h.clk.Now().Add(d)
	for {
		h.settle()
		next, ok := h.clk.Next()
		if !ok || next.After(target) {
			break
		}
		h.clk.Set(next)
	}
	h.clk.Set(target)
	h.settle()
}

func (h *harness) ext(id, number, dept string) engine.Extension {
	x := engine.Extension{ID: id, Number: number, Name: "Ext " + number, DepartmentID: dept}
	h.dir.AddExtension(x)
	return x
}

func (h *harness) phone(x engine.Extension, dev string, b fake.Behaviour) *fake.Phone {
	h.dir.AddDevice(engine.Device{ID: dev, ExtensionID: x.ID, Name: dev})
	return h.ast.AddPhone(engine.EndpointPrefix+dev, asterisk.Party{Name: x.Name, Number: x.Number}, b)
}

// recordings reads every recording row.
func (h *harness) recordings() []Row {
	h.t.Helper()
	rows, _, err := List(context.Background(), h.db, Filter{Scope: "1=1", Limit: 100})
	if err != nil {
		h.t.Fatal(err)
	}
	return rows
}

// file reads a ready recording's file and its WAV header.
func (h *harness) file(r Row) (wavInfo, []int16) {
	h.t.Helper()
	rs, _, err := h.svc.Open(context.Background(), r)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rs.Close()
	data, err := io.ReadAll(rs)
	if err != nil {
		h.t.Fatal(err)
	}
	tmp := filepath.Join(h.t.TempDir(), "f.wav")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		h.t.Fatal(err)
	}
	f, _ := os.Open(tmp)
	defer f.Close()
	info, err := readWAVHeader(f)
	if err != nil {
		h.t.Fatal(err)
	}
	pcm := make([]int16, info.DataBytes/2)
	for i := range pcm {
		off := info.DataOffset + int64(2*i)
		pcm[i] = int16(uint16(data[off]) | uint16(data[off+1])<<8)
	}
	return info, pcm
}

func (h *harness) segments(callID, kind string) []engine.Segment {
	rec, ok := h.journal.Get(callID)
	if !ok {
		h.t.Fatalf("no record of %s", callID)
	}
	var out []engine.Segment
	for _, s := range rec.Segments {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

func (h *harness) assertClean() {
	h.t.Helper()
	h.settle()
	if left := h.ast.Leftovers(); len(left) != 0 {
		h.t.Errorf("left in Asterisk: %v", left)
	}
	st, err := h.eng.Stats(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	if st != (engine.Stats{}) {
		h.t.Errorf("left in the engine: %+v", st)
	}
}

// loud reports whether a stretch of samples holds sound.
func loud(pcm []int16) bool {
	for _, v := range pcm {
		if v > 1000 || v < -1000 {
			return true
		}
	}
	return false
}

func serverRule(mode string, change ...func(*Rule)) Rule {
	r := Rule{ID: "1", Name: "All calls", Enabled: true, AppliesTo: AppliesServer, Direction: DirectionAll, Mode: mode,
		Announcement: AnnounceNone, AllowControl: true}
	for _, fn := range change {
		fn(&r)
	}
	return r
}

type testLog struct{ t *testing.T }

func (w testLog) Write(p []byte) (int, error) {
	w.t.Log(string(p))
	return len(p), nil
}
