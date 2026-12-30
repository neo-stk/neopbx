package voicemail

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

const testSecret = "voicemail-test-secret-of-some-length"

var start = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

// testLibrary is the catalogue with an English pack that has every sound,
// so a test sees which prompts a call played by their paths.
func testLibrary(t *testing.T) *prompts.Library {
	t.Helper()
	cat := prompts.MustLoad()
	var packs []*pack.Installed
	// A German pack too, for a caller who chose German (#1020)
	for _, lang := range []string{"en", "de"} {
		m := &pack.Manifest{Format: pack.Format, Kind: pack.KindPrompts, Name: lang + "-test", Version: "000000000001", Language: lang, Formats: audio.Formats}
		for _, s := range cat.Sounds(lang) {
			m.Sounds = append(m.Sounds, pack.Sound{ID: s.ID, Key: s.Key, DurationMS: 500})
		}
		sort.Slice(m.Sounds, func(i, j int) bool { return m.Sounds[i].ID < m.Sounds[j].ID })
		packs = append(packs, &pack.Installed{Manifest: m, Dir: "/packs/" + lang})
	}
	lib := prompts.NewLibrary(cat)
	lib.SetPacks(packs)
	return lib
}

// toneWAV is a recording of a 1 kHz tone as Asterisk writes one.
func toneWAV(d time.Duration) []byte {
	n := int(d.Seconds() * 8000)
	pcm := make([]int16, n)
	for i := range pcm {
		pcm[i] = int16(8000 * math.Sin(2*math.Pi*1000*float64(i)/8000))
	}
	return audio.WAVFromPCM(8000, pcm)
}

// recordings is Asterisk's recording folder for the tests: every name
// reads as a recording of the length set for it, or of Length.
type recordings struct {
	mu      sync.Mutex
	Length  time.Duration
	lengths map[string]time.Duration
	deleted []string
	fetched []string
	stored  []string
}

func (r *recordings) StoredRecordings(context.Context) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.stored), nil
}

func (r *recordings) StoredRecording(ctx context.Context, name string, w io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fetched = append(r.fetched, name)
	d := r.Length
	if l, ok := r.lengths[name]; ok {
		d = l
	}
	_, err := w.Write(toneWAV(d))
	return err
}

func (r *recordings) DeleteStoredRecording(ctx context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleted = append(r.deleted, name)
	return nil
}

func (r *recordings) wasDeleted(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.deleted {
		if d == name {
			return true
		}
	}
	return false
}

// lamps records what the service set.
type lamps struct {
	mu  sync.Mutex
	set map[int64][2]int
}

func (l *lamps) SetMessages(ctx context.Context, ext int64, n, o int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.set == nil {
		l.set = map[int64][2]int{}
	}
	l.set[ext] = [2]int{n, o}
	return nil
}

func (l *lamps) of(ext int64) ([2]int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v, ok := l.set[ext]
	return v, ok
}

// auditRow is an entry the service wrote.
type auditRow struct {
	action  string
	box     int64
	details map[string]any
}

// harness runs the engine on the fake Asterisk with the voicemail service
// on a real store.
type harness struct {
	t       *testing.T
	ctx     context.Context
	clk     *clock.Manual
	ast     *fake.Fake
	db      *store.DB
	dir     *engine.MemoryDirectory
	journal *engine.MemoryJournal
	eng     *engine.Engine
	svc     *Service
	rec     *recordings
	lamps   *lamps
	media   string
	ids     int
	// restart ends the engine and starts the next server's on the calls that are up.
	restart func()

	mu     sync.Mutex
	audits []auditRow
}

type extension struct {
	id     int64
	number string
}

// With a forwarding source, the forwarding part rings the extensions and
// applies their rules, as in the server.
func newHarness(t *testing.T, fwd ...*forwarding.MemorySource) *harness {
	t.Helper()
	return newHarnessWith(t, nil, fwd...)
}

// newHarnessWith is newHarness with a change of the engine's
// configuration, such as routing for calls from a line.
func newHarnessWith(t *testing.T, change func(*engine.Config), fwd ...*forwarding.MemorySource) *harness {
	t.Helper()
	h := &harness{t: t, ctx: context.Background(), clk: clock.NewManual(start), db: storetest.Migrated(t),
		rec: &recordings{Length: 5 * time.Second, lengths: map[string]time.Duration{}}, lamps: &lamps{}, media: t.TempDir()}
	h.ast = fake.New(h.clk, fake.Options{MediaLength: time.Second})
	h.dir = engine.NewMemoryDirectory()
	h.journal = engine.NewMemoryJournal()
	lib := testLibrary(t)
	svc, err := New(Options{DB: h.db, Secret: testSecret, MediaDir: h.media, Library: func() *prompts.Library { return lib },
		Now: h.clk.Now, FetchTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	svc.SetAudit(func(ctx context.Context, q store.Querier, action string, b Box, details map[string]any) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.audits = append(h.audits, auditRow{action: action, box: b.ID, details: details})
		return nil
	})
	dests := engine.NewDestinations(30 * time.Second)
	if len(fwd) > 0 {
		forwarding.Register(dests, forwarding.Options{Source: fwd[0], RingTimeout: 20 * time.Second})
	}
	svc.Register(dests)
	codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*97", Feature: FeatureMenu}, {Code: "*4", Feature: FeatureLeave}})
	svc.RegisterDialCodes(codes)
	cfg := engine.Config{
		Asterisk: h.ast, Directory: numbersDirectory{h.dir, h.db}, Journal: h.journal, Clock: h.clk, Destinations: dests, Next: svc.Next, DialCodes: codes,
		Logger:      slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		RingTimeout: 20 * time.Second,
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	if change != nil {
		change(&cfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	svcDone := make(chan struct{})
	run := func() (stop func()) {
		eng, err := engine.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		h.eng = eng
		svc.SetCalls(eng)
		ctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { _ = eng.Run(ctx); close(done) }()
		return func() { cancel(); <-done }
	}
	stop := run()
	h.restart = func() { stop(); stop = run(); h.ast.Tell(asterisk.ConnectionRestored{}) }
	go func() { _ = svc.Run(ctx); close(svcDone) }()
	t.Cleanup(func() {
		cancel()
		stop()
		<-svcDone
		svc.Wait()
	})
	svc.Attach(h.rec, h.lamps, nil)
	return h
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

// extension adds an extension with one device (resource dev-<device>) to
// the store and the directory, and reads the boxes again.
func (h *harness) extension(number, name, device string, b fake.Behaviour) (extension, *fake.Phone) {
	h.t.Helper()
	now := store.TimeValue(start)
	id, err := h.db.Insert(h.ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES (?, 1, ?, ?, ?)`, number, name, now, now)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.db.Exec(h.ctx, `INSERT INTO numbers (number, kind, owner_id, department_id, created_at) VALUES (?, 'extension', ?, 1, ?)`, number, id, now); err != nil {
		h.t.Fatal(err)
	}
	ext := engine.Extension{ID: idText(id), Number: number, Name: name, DepartmentID: "1"}
	h.dir.AddExtension(ext)
	h.dir.AddDevice(engine.Device{ID: device, ExtensionID: ext.ID, Name: name})
	p := h.ast.AddPhone("dev-"+device, asterisk.Party{Name: name, Number: number}, b)
	h.refresh()
	return extension{id: id, number: number}, p
}

func (h *harness) refresh() {
	h.t.Helper()
	if err := h.svc.Refresh(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}

// box returns the box of an extension.
func (h *harness) box(x extension) Box {
	h.t.Helper()
	b, err := BoxOfExtension(h.ctx, h.db, x.id)
	if err != nil {
		h.t.Fatal(err)
	}
	return b
}

func (h *harness) sync() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
	defer cancel()
	for {
		if err := h.eng.Sync(ctx); err != nil {
			h.t.Fatal(err)
		}
		if h.svc.pending.Load() == 0 {
			if err := h.eng.Sync(ctx); err != nil {
				h.t.Fatal(err)
			}
			if h.svc.pending.Load() == 0 {
				return
			}
		}
		if ctx.Err() != nil {
			h.t.Fatal("background work of the engine did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

// advance moves the clock one timer at a time and settles after each.
func (h *harness) advance(d time.Duration) {
	h.t.Helper()
	end := h.clk.Now().Add(d)
	for {
		h.sync()
		next, ok := h.clk.Next()
		if !ok || next.After(end) {
			break
		}
		h.clk.Set(next)
	}
	h.clk.Set(end)
	h.sync()
}

// until settles the engine until cond holds; work the engine handed to
// the background (the store, the recording) finishes in real time.
func (h *harness) until(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		h.sync()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s; actions: %s", what, strings.Join(h.ast.Actions(), "\n"))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// playing reports whether a playback with a sound of the key is running
// or ran: the fake lists every play request.
func (h *harness) played(fragment string) bool {
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.Contains(a, fragment) {
			return true
		}
	}
	return false
}

// recording reports whether a recording of the call runs.
func (h *harness) recordingStarted(call string) bool {
	return h.ast.Did("record neopbx-vm-" + call)
}

func (h *harness) messages(b Box) []Message {
	h.t.Helper()
	list, _, err := ListMessages(h.ctx, h.db, b.ID, MessageFilter{}, 100, 0)
	if err != nil {
		h.t.Fatal(err)
	}
	return list
}

func (h *harness) audited(action string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range h.audits {
		if a.action == action {
			return true
		}
	}
	return false
}

// auditDetails returns the details of the last audit entry of action.
func (h *harness) auditDetails(action string) map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.audits) - 1; i >= 0; i-- {
		if h.audits[i].action == action {
			return h.audits[i].details
		}
	}
	return nil
}

// journalHas reports whether a call of the journal has a segment that
// ended with result.
func (h *harness) journalHas(result string) bool {
	for _, rec := range h.journal.All() {
		for _, s := range rec.Segments {
			if s.Result == result {
				return true
			}
		}
	}
	return false
}

// putMessage stores a message with a file, as a caller would have left it.
func (h *harness) putMessage(b Box, from string, at time.Time, heard bool) Message {
	h.t.Helper()
	data := toneWAV(3 * time.Second)
	m := Message{BoxID: b.ID, CallerNumber: from, ReceivedAt: httpxTime(at), DurationMS: 3000, SizeBytes: int64(len(data))}
	m.file = Folder + "/messages/" + idText(b.ID) + "/" + randomToken(6) + ".wav"
	if err := h.svc.writeFile(m.file, data); err != nil {
		h.t.Fatal(err)
	}
	id, err := insertMessage(h.ctx, h.db, m)
	if err != nil {
		h.t.Fatal(err)
	}
	m.ID = id
	if heard {
		if err := setHeard(h.ctx, h.db, id, true, 0, at); err != nil {
			h.t.Fatal(err)
		}
	}
	h.refresh()
	h.svc.Changed()
	return m
}

func (h *harness) fileExists(rel string) bool {
	p, err := h.svc.mediaPath(rel)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func (h *harness) setSettings(change func(*Settings)) {
	h.t.Helper()
	s, err := LoadSettings(h.ctx, h.db)
	if err != nil {
		h.t.Fatal(err)
	}
	change(&s)
	if _, err := s.Check(); err != nil {
		h.t.Fatal(err)
	}
	if err := h.db.InTx(h.ctx, func(tx *store.Tx) error { return SaveSettings(h.ctx, tx, s, start) }); err != nil {
		h.t.Fatal(err)
	}
	h.refresh()
}

func (h *harness) setPIN(b Box, pin string) {
	h.t.Helper()
	hash, err := h.svc.pins.Hash(pin)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := setPIN(h.ctx, h.db, b.ID, hash, start); err != nil {
		h.t.Fatal(err)
	}
	h.refresh()
}

func (h *harness) patch(b Box, p Patch) {
	h.t.Helper()
	if err := h.db.InTx(h.ctx, func(tx *store.Tx) error { return UpdateBox(h.ctx, tx, b, p, []string{"en", "de"}, start) }); err != nil {
		h.t.Fatal(err)
	}
	h.refresh()
}

// dtmf sends keys one at a time, settling after each.
func (h *harness) dtmf(p *fake.Phone, keys string) {
	h.t.Helper()
	for _, k := range keys {
		if !p.SendDTMF(string(k)) {
			h.t.Fatalf("the phone has no call to send %q on", k)
		}
		h.sync()
	}
}

type txT = *store.Tx

type destination = calling.Destination

// tx runs fn in a transaction of the harness's store.
func tx(t *testing.T, h *harness, fn func(tx txT) error) {
	t.Helper()
	if err := h.db.InTx(h.ctx, fn); err != nil {
		t.Fatal(err)
	}
}

// convertTone is a greeting upload of a tone, converted.
func convertTone(t *testing.T) media.Converted {
	t.Helper()
	c, err := media.Convert(context.Background(), toneWAV(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// numbersDirectory answers the numbers of other kinds from the number
// space, as core calling's directory does: a shared box's number.
type numbersDirectory struct {
	*engine.MemoryDirectory
	db *store.DB
}

func (d numbersDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	var kind string
	var owner int64
	err := d.db.QueryRow(ctx, `SELECT kind, owner_id FROM numbers WHERE number = ? AND kind <> 'extension'`, number).Scan(&kind, &owner)
	if err == nil {
		return engine.Destination{Kind: engine.DestinationKind(kind), ID: idText(owner), Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}
