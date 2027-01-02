package pbx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

const testPassword = "test-only-ari-password-0123456789"

// testLink is the fake Asterisk as the service's Link: Run forwards the
// fake's events, connect sends the first ConnectionRestored, and Info
// answers what the test set.
type testLink struct {
	*fake.Fake
	out chan asterisk.Event

	mu        sync.Mutex
	info      ari.Info
	reloadErr map[string]error
	running   bool
	stopped   bool
}

func newTestLink(clk clock.Clock) *testLink {
	return &testLink{Fake: fake.New(clk, fake.Options{}), out: make(chan asterisk.Event, 64), reloadErr: map[string]error{}}
}

func (l *testLink) Events() <-chan asterisk.Event { return l.out }

func (l *testLink) Run(ctx context.Context) error {
	l.mu.Lock()
	l.running = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.running, l.stopped = false, true
		l.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-l.Fake.Events():
			select {
			case l.out <- ev:
			case <-ctx.Done():
				return nil
			}
		}
	}
}

// connect is the first connect of the client: Asterisk has been running
// since startedAt.
func (l *testLink) connect(startedAt time.Time) {
	l.setStarted(startedAt)
	l.out <- asterisk.ConnectionRestored{}
}

func (l *testLink) setStarted(at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.info = ari.Info{Version: "24.0.0", StartedAt: at, ReloadedAt: at}
}

func (l *testLink) Info(ctx context.Context) (ari.Info, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.info, nil
}

func (l *testLink) ReloadModule(ctx context.Context, name string) error {
	l.mu.Lock()
	err := l.reloadErr[name]
	l.mu.Unlock()
	if err != nil {
		return err
	}
	return l.Fake.ReloadModule(ctx, name)
}

// testControl is Asterisk's remote console: it records the commands, or
// says Asterisk does not run.
type testControl struct {
	mu       sync.Mutex
	commands []string
	down     bool
	// mute makes every command fail as an Asterisk that runs but does not
	// answer (a timeout)
	mute bool
	// hang, when set, holds each command until it is closed; entered
	// gets a value as a command starts to wait.
	hang    chan struct{}
	entered chan struct{}
	// reply, when set, is what a command prints
	reply func(command string) string
}

func (c *testControl) Command(ctx context.Context, command string) (string, error) {
	c.mu.Lock()
	hang, entered := c.hang, c.entered
	c.mu.Unlock()
	if hang != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-hang
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return "", fmt.Errorf("%w: test", ErrNotRunning)
	}
	if c.mute {
		return "", fmt.Errorf("test: %w", context.DeadlineExceeded)
	}
	c.commands = append(c.commands, command)
	if c.reply != nil {
		return c.reply(command), nil
	}
	return "", nil
}

func (c *testControl) Send(ctx context.Context, command string) error {
	_, err := c.Command(ctx, command)
	return err
}

func (c *testControl) got() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.commands...)
}

// withoutLooks leaves out the commands that only ask what Asterisk can do.
func withoutLooks(commands []string) []string {
	return slices.DeleteFunc(slices.Clone(commands), func(c string) bool {
		return c == listTransports || c == OpusPaths || c == "core waitfullybooted"
	})
}

// testSource is a Source the test edits.
type testSource struct {
	mu    sync.Mutex
	model Model
	err   error
	// fill, when set, runs on each model handed out, as a Part's Fill
	fill func(ctx context.Context, m *Model)
}

func (s *testSource) Model(ctx context.Context) (Model, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Model{}, s.err
	}
	m := s.model
	m.Asterisk.System.LocalNetworks = append([]string(nil), m.Asterisk.System.LocalNetworks...)
	if s.fill != nil {
		s.fill(ctx, &m)
	}
	return m, nil
}

func (s *testSource) edit(f func(m *Model)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.model)
}

func defaultSettings(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(func(k string) string {
		if k == "NEOPBX_DATA_DIR" {
			return "/srv/neopbx"
		}
		return ""
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

type harness struct {
	t       *testing.T
	svc     *Service
	link    *testLink
	control *testControl
	src     *testSource
	clk     *clock.Manual
	dir     string
	mc      *metrics.Collector
}

var testStart = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

func newHarness(t *testing.T, change ...func(*Options)) *harness {
	t.Helper()
	return newHarnessIn(t, t.TempDir(), change...)
}

// newHarnessIn is a harness over a configuration folder, for a restart of
// the server over the files an earlier start wrote.
func newHarnessIn(t *testing.T, dir string, change ...func(*Options)) *harness {
	t.Helper()
	clk := clock.NewManual(testStart)
	h := &harness{
		t:       t,
		link:    newTestLink(clk),
		control: &testControl{},
		clk:     clk,
		dir:     dir,
		mc:      metrics.New(metrics.Settings{Asterisk: true}),
	}
	cfg := defaultSettings(t)
	cfg.AsteriskConfigDir = h.dir
	h.src = &testSource{model: Model{Asterisk: SystemConfig(cfg, testPassword, Modules())}}
	o := Options{
		ConfigDir: h.dir, Source: h.src, Link: h.link, Control: h.control,
		Metrics: h.mc.Asterisk(), Clock: clk,
		Debounce: 500 * time.Millisecond, MaxDelay: 2 * time.Second,
	}
	for _, f := range change {
		f(&o)
	}
	svc, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	return h
}

func (h *harness) start() {
	h.svc.Start(context.Background())
	h.t.Cleanup(h.svc.Stop)
	h.waitApplies(1)
}

// testWait bounds a wait for something that does happen: the condition
// ends the wait, and the bound only stops a test that would hang. The
// service's loop runs on its own goroutine and is slower on a busy
// machine; a bound of a few seconds failed there (#2342).
const testWait = time.Minute

// eventually waits for cond, at most testWait.
func (h *harness) eventually(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(testWait)
	for !cond() {
		if time.Now().After(deadline) {
			h.t.Fatalf("%s did not happen within %s", what, testWait)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (h *harness) waitApplies(n int64) {
	h.t.Helper()
	h.eventually(fmt.Sprintf("apply %d", n), func() bool { return h.svc.applies.Load() >= n })
}

func (h *harness) status() Status {
	return h.svc.Status(context.Background())
}

// connect makes the link come up with Asterisk started at startedAt and
// waits until the service has handled the connect.
func (h *harness) connect(startedAt time.Time) {
	h.t.Helper()
	n := h.svc.connects.Load()
	h.link.connect(startedAt)
	h.eventually("the connect", func() bool { return h.svc.connects.Load() > n })
}

func (h *harness) file(name string) string {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.dir, name))
	if err != nil {
		h.t.Fatal(err)
	}
	return string(b)
}

// change edits the model and lets the service apply it after the
// debounce.
func (h *harness) change(f func(m *Model)) {
	h.t.Helper()
	n := h.svc.applies.Load()
	h.src.edit(f)
	h.svc.Changed()
	h.clk.Advance(500 * time.Millisecond)
	h.waitApplies(n + 1)
}

// metric reads one value of the link's metrics.
func (h *harness) metric(name string) float64 {
	h.t.Helper()
	fams, err := h.mc.Registry().Gather()
	if err != nil {
		h.t.Fatal(err)
	}
	for _, f := range fams {
		if f.GetName() == name {
			m := f.GetMetric()[0]
			if m.GetGauge() != nil {
				return m.GetGauge().GetValue()
			}
			return m.GetCounter().GetValue()
		}
	}
	h.t.Fatalf("no metric %s", name)
	return 0
}

// First start: Asterisk is not up yet. The service writes every file,
// reloads nothing, and the first connect finds Asterisk started after the
// files were written, so nothing is pending and no restart is needed.
func TestFirstStartWritesEverythingAndReloadsNothing(t *testing.T) {
	h := newHarness(t)
	h.control.down = true
	h.start()
	for _, name := range []string{astconf.FileAsterisk, astconf.FileModules, astconf.FilePJSIP, astconf.FileARI, astconf.FileHTTP, astconf.FileExtensions} {
		if _, err := os.Stat(filepath.Join(h.dir, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !strings.Contains(h.file(astconf.FileARI), testPassword) {
		t.Error("ari.conf lacks the ARI password")
	}
	if !strings.Contains(h.file(astconf.FileHTTP), "bindaddr = 127.0.0.1") {
		t.Errorf("http.conf:\n%s", h.file(astconf.FileHTTP))
	}
	st := h.status()
	if !st.Enabled || st.Connected || st.Config.Revision == "" || !st.Config.Checked || !st.Config.MatchesDisk || st.Config.LastError != nil {
		t.Errorf("status after the first apply: %+v", st)
	}
	if len(st.Config.ReloadPending) == 0 {
		t.Error("no reload pending while Asterisk does not run")
	}
	h.connect(time.Now().Add(time.Second))
	st = h.status()
	if !st.Connected || st.Asterisk == nil || st.Asterisk.Version != "24.0.0" {
		t.Errorf("status after the connect: %+v", st)
	}
	if len(st.Config.ReloadPending) != 0 || st.Restart.Needed {
		t.Errorf("pending %v, restart %+v", st.Config.ReloadPending, st.Restart)
	}
	if got := h.link.Reloads(); len(got) != 0 {
		t.Errorf("reloaded %v after a start that read the files", got)
	}
	if h.metric("neopbx_asterisk_connected") != 1 || h.metric("neopbx_asterisk_config_applies_total") != 1 {
		t.Error("metrics do not follow")
	}
}

// A change reloads only the modules whose files changed, over ARI, and a
// second apply of the same model changes nothing.
func TestAChangeReloadsOnlyWhatChanged(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	before := h.status().Config.Revision
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	if got := h.link.Reloads(); !reflect.DeepEqual(got, []string{"res_rtp_asterisk.so"}) {
		t.Errorf("reloaded %v", got)
	}
	if !strings.Contains(h.file(astconf.FileRTP), "rtpend = 11999") {
		t.Errorf("rtp.conf:\n%s", h.file(astconf.FileRTP))
	}
	st := h.status()
	if st.Config.Revision == before || st.Restart.Needed {
		t.Errorf("revision %s (before %s), restart %+v", st.Config.Revision, before, st.Restart)
	}
	res, err := h.svc.Apply(context.Background())
	if err != nil || len(res.Changes) != 0 || len(res.Reloaded) != 0 || res.Revision != st.Config.Revision {
		t.Errorf("an apply without a change: %+v %v", res, err)
	}
	if got := h.link.Reloads(); len(got) != 1 {
		t.Errorf("reloaded again: %v", got)
	}
}

// Changes close together are applied once, after the debounce; a stream
// of changes is applied at the latest after MaxDelay.
func TestChangesAreDebounced(t *testing.T) {
	h := newHarness(t)
	h.start()
	for i := 0; i < 3; i++ {
		h.src.edit(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11000 + i })
		h.svc.Changed()
	}
	h.clk.Advance(499 * time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	if n := h.svc.applies.Load(); n != 1 {
		t.Fatalf("%d applies before the debounce ended", n)
	}
	h.clk.Advance(time.Millisecond)
	h.waitApplies(2)
	if !strings.Contains(h.file(astconf.FileRTP), "rtpend = 11002") {
		t.Error("the last change is not in the file")
	}

	// A change every 400 ms never leaves 500 ms of quiet; MaxDelay (2 s)
	// applies the fifth one with the others.
	for i := 0; i < 5; i++ {
		h.src.edit(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12000 + i })
		h.svc.Changed()
		h.clk.Advance(400 * time.Millisecond)
		if i < 4 {
			time.Sleep(10 * time.Millisecond)
			if n := h.svc.applies.Load(); n != 2 {
				t.Fatalf("applied after %d changes, before MaxDelay", i+1)
			}
		}
	}
	h.waitApplies(3)
	if !strings.Contains(h.file(astconf.FileRTP), "rtpend = 12004") {
		t.Error("the last change is not in the file")
	}
}

// A model that does not pass validation writes nothing: the old files and
// the old revision stay, the error is reported, and the next good model
// clears it.
func TestAnInvalidModelLeavesTheOldFiles(t *testing.T) {
	h := newHarness(t)
	h.start()
	rtp := h.file(astconf.FileRTP)
	rev := h.status().Config.Revision
	h.change(func(m *Model) {
		m.Asterisk.System.RTPPortEnd = 11999
		m.Asterisk.System.ExternalAddress = "not a host name"
	})
	st := h.status()
	if st.Config.LastError == nil || st.Config.LastError.Code != ErrCodeInvalid || !strings.Contains(st.Config.LastError.Detail, "system.external_address") {
		t.Fatalf("last error %+v", st.Config.LastError)
	}
	if h.file(astconf.FileRTP) != rtp || st.Config.Revision != rev {
		t.Error("a refused model changed the files")
	}
	if _, err := h.svc.Apply(context.Background()); !errors.As(err, new(*ApplyError)) {
		t.Errorf("Apply: %v", err)
	}
	if h.metric("neopbx_asterisk_config_apply_failures_total") != 2 {
		t.Error("failures are not counted")
	}
	h.change(func(m *Model) { m.Asterisk.System.ExternalAddress = "pbx.example.com" })
	if st := h.status(); st.Config.LastError != nil || st.Config.Revision == rev {
		t.Errorf("after the fix: %+v", st.Config)
	}
}

// A write that fails leaves every old file in place and reports it.
func TestAFailedWriteLeavesTheOldFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	h := newHarness(t)
	h.start()
	rtp := h.file(astconf.FileRTP)
	if err := os.Chmod(h.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(h.dir, 0o750) })
	h.src.edit(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	_, err := h.svc.Apply(context.Background())
	var ae *ApplyError
	if !errors.As(err, &ae) || ae.Code != ErrCodeWrite {
		t.Fatalf("Apply: %v", err)
	}
	if h.file(astconf.FileRTP) != rtp {
		t.Error("rtp.conf changed")
	}
	if st := h.status(); st.Config.LastError == nil || st.Config.LastError.Code != ErrCodeWrite {
		t.Errorf("status %+v", st.Config)
	}
}

// A module that does not reload is reported; the files are written and
// the revision moves on.
func TestAFailedReloadIsReported(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.link.mu.Lock()
	h.link.reloadErr["res_rtp_asterisk.so"] = &asterisk.Error{Op: "reload module", Kind: asterisk.ErrFailed, Status: 409}
	h.link.mu.Unlock()
	rev := h.status().Config.Revision
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	st := h.status()
	if st.Config.LastError == nil || st.Config.LastError.Code != ErrCodeReload || !strings.Contains(st.Config.LastError.Detail, "res_rtp_asterisk.so") {
		t.Errorf("last error %+v", st.Config.LastError)
	}
	if st.Config.Revision == rev || !strings.Contains(h.file(astconf.FileRTP), "11999") {
		t.Error("the files of a failed reload were not kept")
	}
}

// An Asterisk from before the module that limits SIP requests does not know
// it (404): nothing is owed and nothing is reported (#409).
func TestAnOlderAsteriskWithoutTheRequestLimitTakesTheRest(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.link.mu.Lock()
	h.link.reloadErr[astconf.ModuleLimits] = &asterisk.Error{Op: "reload module", Kind: asterisk.ErrNotFound, Status: 404}
	h.link.mu.Unlock()
	h.change(func(m *Model) { m.Asterisk.RequestLimit.PhonePerSecond = 30 })
	if st := h.status(); st.Config.LastError != nil {
		t.Errorf("last error %+v", st.Config.LastError)
	}
	if !strings.Contains(h.file(astconf.FileLimits), "phone_per_second = 30") {
		t.Error("the limit was not written")
	}
}

// A module that did not reload is reloaded again without another change:
// a reload is never left owed, so a failsafe change (its emergency
// numbers) reaches Asterisk once it reloads again.
func TestAFailedReloadIsRetried(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.link.mu.Lock()
	h.link.reloadErr["res_rtp_asterisk.so"] = &asterisk.Error{Op: "reload module", Kind: asterisk.ErrFailed, Status: 409}
	h.link.mu.Unlock()
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	if st := h.status(); st.Config.LastError == nil || st.Config.LastError.Code != ErrCodeReload {
		t.Fatalf("last error %+v", st.Config.LastError)
	}
	h.link.mu.Lock()
	delete(h.link.reloadErr, "res_rtp_asterisk.so")
	h.link.mu.Unlock()
	h.clk.Advance(3 * time.Second)
	h.eventually("the owed reload to be done", func() bool {
		p, err := astconf.ReadPending(h.dir)
		return err == nil && p.Empty() && h.status().Config.LastError == nil
	})
}

// A reload Asterisk keeps refusing is tried again later each time: after
// 2, 4, 8, 16 and 32 seconds, then every minute; one that works starts
// over (P153b).
func TestARefusedReloadIsRetriedLessOftenUpToAMinute(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.link.mu.Lock()
	h.link.reloadErr["res_rtp_asterisk.so"] = &asterisk.Error{Op: "reload module", Kind: asterisk.ErrFailed, Status: 409}
	h.link.mu.Unlock()
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	backoff := func() time.Duration {
		h.svc.cmu.Lock()
		defer h.svc.cmu.Unlock()
		return h.svc.reloadBackoff
	}
	for _, want := range []time.Duration{2, 4, 8, 16, 32, 60, 60} {
		want *= time.Second
		if got := backoff(); got != want {
			t.Fatalf("backoff %s, want %s", got, want)
		}
		applies := h.svc.applies.Load()
		h.clk.Advance(want - time.Millisecond)
		time.Sleep(50 * time.Millisecond)
		if h.svc.applies.Load() != applies {
			t.Fatalf("applied again before %s", want)
		}
		h.clk.Advance(time.Millisecond)
		h.eventually("the next try", func() bool { return h.svc.applies.Load() > applies })
	}
	h.link.mu.Lock()
	delete(h.link.reloadErr, "res_rtp_asterisk.so")
	h.link.mu.Unlock()
	h.clk.Advance(time.Minute)
	h.eventually("the reload to work and the backoff to start over", func() bool { return backoff() == 0 && h.status().Config.LastError == nil })
}

// The restart astconf owes for a transport change shows in every apply's
// result until a connect to an Asterisk that started after the files were
// written settles it.
func TestAConnectSettlesTheRestartTheFilesOwe(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.change(func(m *Model) { m.Asterisk.System.UDP.Port, m.Asterisk.System.TCP.Port = 5070, 5070 })
	res, err := h.svc.Apply(context.Background())
	if err != nil || !res.RestartNeeded || !reflect.DeepEqual(res.RestartFiles, []string{astconf.FilePJSIPTransport}) {
		t.Fatalf("an apply before the restart: %+v %v", res, err)
	}
	h.link.setStarted(time.Now().Add(time.Second))
	h.link.Disconnect()
	h.link.Reconnect()
	h.eventually("the owed restart to be settled", func() bool {
		p, err := astconf.ReadPending(h.dir)
		return err == nil && p.Empty()
	})
	res, err = h.svc.Apply(context.Background())
	if err != nil || res.RestartNeeded {
		t.Fatalf("an apply after the restart: %+v %v", res, err)
	}
}

// A change of a running transport needs a restart: the reload of
// res_pjsip.so does not take it (#2587). The service says so and why, does
// not restart by itself, restarts through the control socket when asked,
// and sees the restart happen at the next connect.
func TestATransportChangeNeedsARestart(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now().Add(-time.Hour))
	if st := h.status(); !st.Restart.Needed {
		// Asterisk started an hour before the files were written.
		t.Fatalf("files newer than Asterisk need no restart: %+v", st.Restart)
	}
	h.link.setStarted(time.Now())
	h.link.Disconnect()
	h.link.Reconnect()
	h.eventually("the restart check", func() bool { return !h.status().Restart.Needed })

	mark := len(h.control.got())
	h.change(func(m *Model) {
		m.Asterisk.System.UDP.Port, m.Asterisk.System.TCP.Port = 5070, 5070
		m.Asterisk.System.ExternalAddress = "203.0.113.10"
		m.Asterisk.System.InterfaceAddresses = []netip.Addr{netip.MustParseAddr("10.10.10.86")}
	})
	st := h.status()
	if !st.Restart.Needed || !reflect.DeepEqual(st.Restart.Files, []string{astconf.FilePJSIPTransport}) || st.Restart.Since.IsZero() {
		t.Fatalf("restart %+v", st.Restart)
	}
	if !st.Config.NATMediaWarning {
		t.Error("no NAT media warning while Asterisk runs the old transport settings")
	}
	if got := h.link.Reloads(); !reflect.DeepEqual(got, []string{"res_pjsip.so"}) {
		t.Errorf("a transport change reloaded %v, want res_pjsip.so", got)
	}
	// After a reload of res_pjsip.so the service reads the transports
	commands := func() []string {
		return withoutLooks(h.control.got()[mark:])
	}
	if got := commands(); len(got) != 0 {
		t.Errorf("the service restarted by itself: %v", got)
	}
	if err := h.svc.Restart(context.Background(), "later"); err == nil {
		t.Error("an unknown restart mode was taken")
	}
	if err := h.svc.Restart(context.Background(), RestartWhenIdle); err != nil {
		t.Fatal(err)
	}
	if got := commands(); !reflect.DeepEqual(got, []string{"core restart when convenient"}) {
		t.Errorf("commands %v", got)
	}
	if st := h.status(); st.Restart.Scheduled != RestartWhenIdle {
		t.Errorf("scheduled %q", st.Restart.Scheduled)
	}
	time.Sleep(5 * time.Millisecond)
	h.link.setStarted(time.Now())
	h.link.Disconnect()
	h.link.Reconnect()
	h.eventually("the restart to be seen", func() bool {
		st := h.status()
		return !st.Restart.Needed && st.Restart.Scheduled == ""
	})
	if h.status().Config.NATMediaWarning {
		t.Error("NAT media warning after the transport changes took effect")
	}
	if err := h.svc.Restart(context.Background(), RestartNow); err != nil {
		t.Fatal(err)
	}
	if got := h.control.got(); got[len(got)-1] != "core restart now" {
		t.Errorf("commands %v", got)
	}
	h.control.down = true
	if err := h.svc.Restart(context.Background(), RestartNow); !errors.Is(err, ErrNotRunning) {
		t.Errorf("restart without Asterisk: %v", err)
	}
	if h.metric("neopbx_asterisk_restarts_total") != 2 {
		t.Error("restarts are not counted")
	}
}

// Files changed by hand show as drift with what an apply would overwrite;
// the next apply writes them back and leaves custom/ alone.
func TestHandEditedFilesAreReportedAndReplaced(t *testing.T) {
	h := newHarness(t)
	h.start()
	custom := filepath.Join(h.dir, astconf.CustomDir, "pjsip_local.conf")
	if err := os.WriteFile(custom, []byte("; mine\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.dir, astconf.FilePJSIP), []byte("; edited by hand\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(h.dir, astconf.FileRTP)); err != nil {
		t.Fatal(err)
	}
	st := h.status()
	want := []astconf.Change{{File: astconf.FilePJSIP, Kind: "changed"}, {File: astconf.FileRTP, Kind: "added"}}
	if !st.Config.Checked || st.Config.MatchesDisk || !reflect.DeepEqual(st.Config.Drift, want) {
		t.Errorf("drift %+v", st.Config)
	}
	// The log names the files the apply wrote over (#115)
	var logged bytes.Buffer
	previous := log.Writer()
	log.SetOutput(io.MultiWriter(previous, &logged))
	_, err := h.svc.Apply(context.Background())
	log.SetOutput(previous)
	if err != nil {
		t.Fatal(err)
	}
	if want := "WARN: replaced files that were changed by hand since the last apply: " + astconf.FilePJSIP + ", " + astconf.FileRTP +
		" (keep local changes in " + filepath.Join(h.dir, astconf.CustomDir) + ")"; !strings.Contains(logged.String(), want) {
		t.Errorf("the log does not say %q:\n%s", want, logged.String())
	}
	if st := h.status(); !st.Config.MatchesDisk || len(st.Config.Drift) != 0 {
		t.Errorf("after the apply: %+v", st.Config)
	}
	if strings.Contains(h.file(astconf.FilePJSIP), "edited by hand") {
		t.Error("the hand edit stayed")
	}
	if b, _ := os.ReadFile(custom); string(b) != "; mine\n" {
		t.Errorf("custom/ was touched: %q", b)
	}
}

// When the link goes down the status says so and why; a change in between
// reloads through the control socket, or, when Asterisk does not run,
// waits for the next connect.
func TestLinkLostAndRestored(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.link.Disconnect()
	h.eventually("the loss", func() bool { return !h.status().Connected })
	st := h.status()
	if st.LinkError == "" || h.metric("neopbx_asterisk_connected") != 0 {
		t.Errorf("status %+v", st)
	}

	mark := len(h.control.got())
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	if got := withoutLooks(h.control.got()[mark:]); !reflect.DeepEqual(got, []string{"module reload res_rtp_asterisk.so"}) {
		t.Errorf("control commands %v", got)
	}
	h.control.down = true
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11998 })
	if st := h.status(); !reflect.DeepEqual(st.Config.ReloadPending, []string{"res_rtp_asterisk.so"}) || st.Config.LastError != nil {
		t.Errorf("pending %v, error %+v", st.Config.ReloadPending, st.Config.LastError)
	}

	// Asterisk kept running: the pending module reloads after the
	// reconnect.
	n := h.svc.connects.Load()
	h.link.Reconnect()
	h.eventually("the reconnect", func() bool { return h.svc.connects.Load() > n })
	st = h.status()
	if !st.Connected || st.Reconnects != 1 || st.LinkError != "" || len(st.Config.ReloadPending) != 0 {
		t.Errorf("status %+v", st)
	}
	if got := h.link.Reloads(); !reflect.DeepEqual(got, []string{"res_rtp_asterisk.so"}) {
		t.Errorf("reloads %v", got)
	}
	if h.metric("neopbx_asterisk_reconnects_total") != 1 || h.metric("neopbx_asterisk_connected") != 1 {
		t.Error("metrics do not follow")
	}
}

// part adds two users with a phone each, as the extensions part will.
type part struct{}

func (part) Fill(ctx context.Context, m *Model) error {
	for _, u := range []struct{ id, ext, name string }{{"alice", "201", "Alice"}, {"bob", "202", "Bob"}} {
		m.Extensions = append(m.Extensions, engine.Extension{ID: u.id, Number: u.ext, Name: u.name})
		m.Devices = append(m.Devices, engine.Device{ID: u.id + "1", ExtensionID: u.id, Name: u.name})
		m.Asterisk.Devices = append(m.Asterisk.Devices, astconf.Device{
			ID: u.id + "1", Extension: u.ext, DisplayName: u.name, Password: "test-only-device-password",
			Transport: astconf.TransportUDP, Codecs: []string{"alaw"},
		})
	}
	return nil
}

// The engine runs on the link with the directory from the same model: a
// call between two devices of the model counts as active, and online
// endpoints count as registered.
func TestTheEngineUsesTheModel(t *testing.T) {
	h := newHarness(t)
	src := NewSettingsSource(func(context.Context) (*config.Config, error) {
		cfg := defaultSettings(t)
		cfg.AsteriskConfigDir = h.dir
		return cfg, nil
	}, testPassword)
	src.Add(part{})
	h.svc.o.Source = src
	alice := h.link.AddPhone("dev-alice1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	h.link.AddPhone("dev-bob1", asterisk.Party{Name: "Bob", Number: "202"}, fake.Behaviour{})
	h.control.reply = func(command string) string {
		if command != listContacts {
			return ""
		}
		return "  Contact:  dev-alice1/sip:alice1@203.0.113.10 0123456789 Avail 1.0\n  Contact:  dev-bob1/sip:bob1@203.0.113.11 1123456789 Avail 1.0\n"
	}
	h.start()
	if !strings.Contains(h.file(astconf.FilePJSIPDevices), "[dev-alice1]") {
		t.Fatal("the part's device is not in pjsip_devices.conf")
	}
	h.connect(time.Now())
	h.eventually("both phones registered", func() bool { return h.status().RegisteredDevices == 2 })
	alice.Dial("202")
	h.eventually("the call", func() bool { return h.status().ActiveCalls == 1 })
	h.link.Phone("dev-bob1").SetOnline(false)
	h.eventually("bob's phone offline", func() bool { return h.status().RegisteredDevices == 1 })
	h.link.Phone("dev-bob1").SetOnline(true)
	h.eventually("bob's phone back", func() bool { return h.status().RegisteredDevices == 2 })
}

// Stop ends the link, the engine and the loop without a word to
// Asterisk.
func TestStopLeavesAsteriskAlone(t *testing.T) {
	h := newHarness(t)
	h.svc.Start(context.Background())
	h.waitApplies(1)
	h.connect(time.Now())
	// The engine's first connect reads and marks its snapshots in
	// Asterisk: what it sends then is the start's, not the stop's
	h.eventually("the engine's first connect", func() bool { return h.link.Did("set-global NPBX_ADOPTIDX_V=1") })
	ctx, cancel := context.WithTimeout(context.Background(), testWait)
	if err := h.svc.eng.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	before, commands := len(h.link.Actions()), len(h.control.got())
	h.svc.Stop()
	h.link.mu.Lock()
	stopped := h.link.stopped
	h.link.mu.Unlock()
	if !stopped {
		t.Error("the link still runs")
	}
	if _, err := h.svc.eng.Calls(context.Background()); !errors.Is(err, engine.ErrStopped) {
		t.Errorf("the engine still runs: %v", err)
	}
	if got := h.link.Actions(); len(got) != before {
		t.Errorf("the stop sent %v", got[before:])
	}
	// The server asks for the contacts again and again by itself until it has
	// them, also in the moment before the stop. That only reads
	got := slices.DeleteFunc(slices.Clone(h.control.got()[commands:]), func(c string) bool { return c == listContacts })
	if len(got) != 0 {
		t.Errorf("the stop used the control socket: %v", got)
	}
	h.svc.Stop() // twice is fine
}

// A settings change on the event bus counts as a change.
func TestASettingsChangeIsApplied(t *testing.T) {
	h := newHarness(t)
	bus := events.NewBus()
	h.svc.o.Bus = bus
	h.start()
	h.src.edit(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	h.eventually("the subscription", func() bool { return bus.Count() == 1 })
	bus.SettingsChanged(events.SettingsI18n)
	bus.SettingsChanged(events.SettingsConfig)
	h.eventually("the change", func() bool { _, ok := h.svc.due(); return ok })
	h.clk.Advance(time.Second)
	h.waitApplies(2)
	if !strings.Contains(h.file(astconf.FileRTP), "11999") {
		t.Error("the settings change was not applied")
	}
}

// With NEOPBX_ASTERISK off there is no service; a nil one answers as off.
func TestServiceOff(t *testing.T) {
	var s *Service
	if st := s.Status(context.Background()); st.Enabled || st.Connected {
		t.Errorf("status %+v", st)
	}
	if s.Connected() {
		t.Error("connected")
	}
	s.Changed()
	s.Stop()
}

// A status asked for while an apply hangs on a reload answers within the
// wait, without the comparison of the files.
func TestStatusDoesNotWaitForAHangingApply(t *testing.T) {
	h := newHarness(t)
	h.start()
	hang := make(chan struct{})
	h.control.mu.Lock()
	h.control.hang, h.control.entered = hang, make(chan struct{}, 1)
	h.control.mu.Unlock()
	n := h.svc.applies.Load()
	h.src.edit(func(m *Model) { m.Asterisk.System.RTPPortStart = 10100 })
	h.svc.Changed()
	h.clk.Advance(500 * time.Millisecond)
	select {
	case <-h.control.entered:
	case <-time.After(testWait):
		t.Fatal("the apply did not reach the reload")
	}
	begin := time.Now()
	st := h.status()
	if took := time.Since(begin); took > 3*statusFilesWait {
		t.Errorf("the status took %v", took)
	}
	if !st.Enabled || st.Config.Checked {
		t.Errorf("status during a hanging apply: %+v", st.Config)
	}
	close(hang)
	h.waitApplies(n + 1)
	if st := h.status(); !st.Config.Checked || !st.Config.MatchesDisk {
		t.Errorf("status after the apply: %+v", st.Config)
	}
}

// The status names the first trunk of the failsafe's emergency route and
// says when it cannot carry the emergency caller ID (decision P42).
func TestStatusSaysWhenTheFirstEmergencyTrunkHidesTheCallerID(t *testing.T) {
	h := newHarness(t)
	h.start()
	if e := h.status().Emergency; e == nil || e.TrunkID != "" {
		t.Fatalf("without a route: %+v", e)
	}
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{
			ID: "7", Mode: astconf.TrunkRegister, Host: "203.0.113.20", Transport: astconf.TransportUDP,
			Username: "3023125", Password: "test-only-trunk-password", FromUser: "3023125", Codecs: []string{"alaw"},
		})
		m.Asterisk.Emergency.Route = []astconf.EmergencyHop{{TrunkID: "7", CallerID: "+493023125000"}}
	})
	if e := h.status().Emergency; e == nil || e.TrunkID != "7" || e.CarriesCallerID {
		t.Fatalf("a trunk with from_user and without send_pai: %+v", e)
	}
	h.change(func(m *Model) { m.Asterisk.Trunks[len(m.Asterisk.Trunks)-1].SendPAI = true })
	if e := h.status().Emergency; e == nil || e.TrunkID != "7" || !e.CarriesCallerID {
		t.Fatalf("the trunk with send_pai: %+v", e)
	}
}

// A new block changes pjsip_acl.conf alone: where the firewall already
// drops it, its reload of res_pjsip waits while calls are up and comes
// once they ended (decisions P154, P154a). A change of another SIP file
// still reloads at once.
func TestTheAddressListDoesNotReloadTheSIPModuleWhileCallsAreUp(t *testing.T) {
	h := newHarness(t)
	var up atomic.Bool
	h.svc.busy = func(context.Context) bool { return up.Load() }
	h.svc.SetFirewallCovers(func(netip.Prefix) bool { return true })
	h.start()
	h.connect(time.Now())
	reloadsOf := func(module string) int {
		n := 0
		for _, m := range h.link.Reloads() {
			if m == module {
				n++
			}
		}
		return n
	}

	up.Store(true)
	h.change(func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32"}} })
	if !strings.Contains(h.file(astconf.FilePJSIPACL), "192.0.2.66/32") {
		t.Fatalf("the new block is not in the file:\n%s", h.file(astconf.FilePJSIPACL))
	}
	if n := reloadsOf("res_pjsip.so"); n != 0 {
		t.Fatalf("res_pjsip.so reloaded %d times while a call was up", n)
	}
	// The held reload stays owed on disk, so a restart does not forget it,
	// and it is no failure: no error and no failure retry
	if p, err := astconf.ReadPending(h.dir); err != nil || !slices.Contains(p.Reload, "res_pjsip.so") {
		t.Fatalf("the held reload is not owed on disk: %+v, %v", p, err)
	}
	if st := h.status(); st.Config.LastError != nil {
		t.Fatalf("a held reload reports %+v", st.Config.LastError)
	}
	h.svc.cmu.Lock()
	retry := h.svc.reloadRetry
	h.svc.cmu.Unlock()
	if !retry.IsZero() {
		t.Fatalf("a held reload set the failure retry for %v", retry)
	}
	// The recheck finds the call still up: no reload
	n := h.svc.applies.Load()
	h.clk.Advance(aclRecheck)
	h.waitApplies(n + 1)
	if n := reloadsOf("res_pjsip.so"); n != 0 {
		t.Fatalf("res_pjsip.so reloaded %d times at the recheck while the call was still up", n)
	}
	// Another block while the call is up: still held
	h.change(func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32", "192.0.2.67/32"}} })
	if n := reloadsOf("res_pjsip.so"); n != 0 {
		t.Fatalf("a second block reloaded res_pjsip.so %d times", n)
	}
	// The call ends: the next recheck reloads once
	up.Store(false)
	n = h.svc.applies.Load()
	h.clk.Advance(aclRecheck)
	h.waitApplies(n + 1)
	if n := reloadsOf("res_pjsip.so"); n != 1 {
		t.Fatalf("res_pjsip.so reloaded %d times after the call ended, want 1", n)
	}
	if p, err := astconf.ReadPending(h.dir); err != nil || slices.Contains(p.Reload, "res_pjsip.so") {
		t.Errorf("res_pjsip.so is still owed after its reload: %+v, %v", p, err)
	}
	// Nothing held any more: a later recheck time does nothing
	if _, ok := h.svc.due(); ok {
		t.Error("a recheck is still due after the reload")
	}

	// A device change during a call reloads at once, as before
	up.Store(true)
	h.change(func(m *Model) { m.Asterisk.System.UserAgent = "NeoPBX test" })
	if n := reloadsOf("res_pjsip.so"); n != 2 {
		t.Fatalf("a change of pjsip.conf during a call reloaded res_pjsip.so %d times in all, want 2", n)
	}
}

// A call in Asterisk's failsafe is a call up too: the engine handed it
// over, or it came while the server was away, and the engine's own list
// does not have it. A new block's reload of the SIP module waits for it
// as for the engine's calls, and comes once it ended. A look at Asterisk
// that fails counts as a call up.
func TestTheAddressListWaitsForACallInTheFailsafe(t *testing.T) {
	h := newHarness(t)
	var inFailsafe atomic.Bool
	h.control.mu.Lock()
	h.control.reply = func(command string) string {
		if command == "core show channels concise" && inFailsafe.Load() {
			return "PJSIP/dev-a1-00000001!" + astconf.FailsafeEmergencyContext + "!112!3!Up!Dial!PJSIP/112@trk-7!201!!!3!42!!1797474855.1\n"
		}
		return ""
	}
	h.control.mu.Unlock()
	h.svc.SetFirewallCovers(func(netip.Prefix) bool { return true })
	h.start()
	h.connect(time.Now())
	reloads := func() int {
		n := 0
		for _, m := range h.link.Reloads() {
			if m == "res_pjsip.so" {
				n++
			}
		}
		return n
	}
	inFailsafe.Store(true)
	h.change(func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32"}} })
	if n := reloads(); n != 0 {
		t.Fatalf("res_pjsip.so reloaded %d times while a call was up in the failsafe", n)
	}
	inFailsafe.Store(false)
	h.control.mu.Lock()
	h.control.mute = true
	h.control.mu.Unlock()
	n := h.svc.applies.Load()
	h.clk.Advance(aclRecheck)
	h.waitApplies(n + 1)
	if n := reloads(); n != 0 {
		t.Fatalf("res_pjsip.so reloaded %d times while Asterisk did not answer", n)
	}
	h.control.mu.Lock()
	h.control.mute = false
	h.control.mu.Unlock()
	n = h.svc.applies.Load()
	h.clk.Advance(aclRecheck)
	h.waitApplies(n + 1)
	if n := reloads(); n != 1 {
		t.Fatalf("res_pjsip.so reloaded %d times after the call ended, want 1", n)
	}
}

// A call that comes up in the failsafe between the look and the reload
// holds it too: the server looks once more right before the reload goes
// out (P154f).
func TestASecondLookRightBeforeTheReloadHoldsIt(t *testing.T) {
	h := newHarness(t)
	var looks atomic.Int32
	h.control.mu.Lock()
	h.control.reply = func(command string) string {
		if command == "core show channels concise" && looks.Add(1) > 1 {
			return emergencyFailsafeLine
		}
		return ""
	}
	h.control.mu.Unlock()
	h.svc.SetFirewallCovers(func(netip.Prefix) bool { return true })
	h.start()
	h.connect(time.Now())
	before := looks.Load()
	h.change(func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32"}} })
	if looks.Load()-before < 2 {
		t.Fatalf("%d looks before the reload, want 2", looks.Load()-before)
	}
	for _, m := range h.link.Reloads() {
		if m == "res_pjsip.so" {
			t.Fatal("res_pjsip.so reloaded under a call that came up before the reload")
		}
	}
	if !h.svc.ACLHeld() {
		t.Error("the reload is not held")
	}
}

// A reload held for the firewall reaches Asterisk when the server
// restarts with Asterisk still running and calls still up, whether the
// firewall still drops the block then or not: the new server does not take
// Asterisk's list to be the file (decision P154c).
func TestAReloadHeldForTheFirewallGoesOutWhenTheServerRestarts(t *testing.T) {
	for _, firewallAfter := range []bool{false, true} {
		t.Run(fmt.Sprintf("firewall after the restart %v", firewallAfter), func(t *testing.T) {
			acl := func(deny ...string) func(m *Model) {
				return func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: deny} }
			}
			busy := func(context.Context) bool { return true }
			first := newHarness(t)
			first.svc.busy = busy
			first.svc.SetFirewallCovers(func(p netip.Prefix) bool { return p.String() == "192.0.2.67/32" })
			first.start()
			started := time.Now().Add(-2 * time.Hour)
			first.connect(started)
			first.change(acl("192.0.2.66/32"))
			before := len(first.link.Reloads())
			first.change(acl("192.0.2.66/32", "192.0.2.67/32"))
			if len(first.link.Reloads()) != before {
				t.Fatalf("the block the firewall drops was not held: %v", first.link.Reloads())
			}
			first.svc.Stop()

			h := newHarnessIn(t, first.dir)
			h.svc.busy = busy
			h.svc.SetFirewallCovers(func(p netip.Prefix) bool { return firewallAfter && p.String() == "192.0.2.67/32" })
			h.src.edit(acl("192.0.2.66/32", "192.0.2.67/32"))
			h.start()
			h.connect(started)
			pjsip := func() int {
				n := 0
				for _, m := range h.link.Reloads() {
					if m == "res_pjsip.so" {
						n++
					}
				}
				for _, c := range h.control.got() {
					if c == "module reload res_pjsip.so" {
						n++
					}
				}
				return n
			}
			h.eventually("the new server's reload of res_pjsip.so", func() bool { return pjsip() > 0 })
			if p, err := astconf.ReadPending(h.dir); err != nil || slices.Contains(p.Reload, "res_pjsip.so") {
				t.Errorf("res_pjsip.so is still owed after the new server's reload: %+v, %v", p, err)
			}
		})
	}
}

// startHeldServer holds a block reload for calls on a first server, stops
// it and starts a second one on the same folder whose Asterisk answers the
// look for failsafe calls with line while inFailsafe is set; firewall says
// whether the firewall drops the held block after the restart.
func startHeldServer(t *testing.T, firewall bool, line string, inFailsafe *atomic.Bool) (*harness, func() int) {
	t.Helper()
	acl := func(deny ...string) func(m *Model) {
		return func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: deny} }
	}
	first := newHarness(t)
	first.svc.busy = func(context.Context) bool { return true }
	first.svc.SetFirewallCovers(func(p netip.Prefix) bool { return p.String() == "192.0.2.67/32" })
	first.start()
	started := time.Now().Add(-2 * time.Hour)
	first.connect(started)
	first.change(acl("192.0.2.66/32"))
	first.change(acl("192.0.2.66/32", "192.0.2.67/32"))
	if p, err := astconf.ReadPending(first.dir); err != nil || !slices.Contains(p.Held, "res_pjsip.so") {
		t.Fatalf("the held reload is not marked held on disk: %+v, %v", p, err)
	}
	first.svc.Stop()

	h := newHarnessIn(t, first.dir)
	h.control.mu.Lock()
	h.control.reply = func(command string) string {
		if command == "core show channels concise" && inFailsafe.Load() {
			return line
		}
		return ""
	}
	h.control.mu.Unlock()
	h.svc.SetFirewallCovers(func(p netip.Prefix) bool { return firewall && p.String() == "192.0.2.67/32" })
	h.src.edit(acl("192.0.2.66/32", "192.0.2.67/32"))
	h.start()
	h.connect(started)
	pjsip := func() int {
		n := 0
		for _, m := range h.link.Reloads() {
			if m == "res_pjsip.so" {
				n++
			}
		}
		for _, c := range h.control.got() {
			if c == "module reload res_pjsip.so" {
				n++
			}
		}
		return n
	}
	h.eventually("the new server's first apply", func() bool { return h.svc.applies.Load() > 0 })
	return h, pjsip
}

const (
	emergencyFailsafeLine = "PJSIP/dev-a1-00000001!neopbx-failsafe-emergency!112!3!Up!Dial!PJSIP/112@trk-7!201!!!3!42!!1797474855.1\n"
	inboundFailsafeLine   = "PJSIP/trk-7-00000002!neopbx-failsafe-inbound!+493023125100!2!Ring!Dial!PJSIP/dev-b1!!!!3!2!!1797474855.2\n"
)

// A reload the server held for calls before it restarted waits, at the
// new server's start, while an emergency call is up in the failsafe, and
// only for that: the start is the moment calls are there, and an
// emergency call is not disturbed to refresh a block list, with the
// firewall or without it. Once the call has ended it goes out (P154e).
func TestAHeldReloadWaitsAtTheStartForAnEmergencyCallInTheFailsafe(t *testing.T) {
	for _, firewall := range []bool{false, true} {
		t.Run(fmt.Sprintf("firewall %v", firewall), func(t *testing.T) {
			var inFailsafe atomic.Bool
			inFailsafe.Store(true)
			h, pjsip := startHeldServer(t, firewall, emergencyFailsafeLine, &inFailsafe)
			if n := pjsip(); n != 0 {
				t.Fatalf("res_pjsip.so reloaded %d times while an emergency call was up in the failsafe", n)
			}
			if r := h.svc.ACLHeldReason(); r != ACLHeldForCalls {
				t.Errorf("held for %q", r)
			}
			inFailsafe.Store(false)
			n := h.svc.applies.Load()
			h.clk.Advance(aclRecheck)
			h.waitApplies(n + 1)
			h.eventually("the reload after the call", func() bool { return pjsip() == 1 })
			if p, err := astconf.ReadPending(h.dir); err != nil || slices.Contains(p.Reload, "res_pjsip.so") || len(p.Held) != 0 {
				t.Errorf("still owed after the reload: %+v, %v", p, err)
			}
		})
	}
}

// A call that came in on a line and waits in the failsafe at the start is
// an ordinary call: it does not hold the reload held before the restart
// (P154f), so an outside caller cannot.
func TestAnInboundCallInTheFailsafeDoesNotHoldTheReloadAtTheStart(t *testing.T) {
	var inFailsafe atomic.Bool
	inFailsafe.Store(true)
	h, pjsip := startHeldServer(t, true, inboundFailsafeLine, &inFailsafe)
	h.eventually("the reload at the start", func() bool { return pjsip() == 1 })
}

// The start hold is for the list that was held at the restart alone: a
// new block that no firewall drops goes out at once, as before (P154f).
func TestANewBlockDuringTheStartHoldFollowsTheOrdinaryRule(t *testing.T) {
	var inFailsafe atomic.Bool
	inFailsafe.Store(true)
	h, pjsip := startHeldServer(t, false, emergencyFailsafeLine, &inFailsafe)
	if n := pjsip(); n != 0 {
		t.Fatalf("res_pjsip.so reloaded %d times while an emergency call was up in the failsafe", n)
	}
	h.change(func(m *Model) {
		m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32", "192.0.2.67/32", "198.51.100.9/32"}}
	})
	h.eventually("the new block's reload", func() bool { return pjsip() == 1 })
}

// An engine that cannot be asked for its calls may have some: the held
// reload waits as for a call (P154e).
func TestAnEngineThatCannotBeAskedCountsAsACallUp(t *testing.T) {
	ast := fake.New(clock.NewManual(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)), fake.Options{})
	eng, err := engine.New(engine.Config{Asterisk: ast, Directory: engine.NewMemoryDirectory(), Journal: engine.NewMemoryJournal()})
	if err != nil {
		t.Fatal(err)
	}
	s := NewControlOnly(&testControl{}, nil)
	s.eng = eng
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if !s.callsUp(ctx) {
		t.Error("an engine that does not answer counts as no call")
	}
}

// Looks at Asterisk that keep failing hold the reload as a call up would,
// and after ten minutes the server says it holds it because Asterisk does
// not answer; an answer ends that. An Asterisk that is not running has no
// call: nothing to reload into (P154e, P154f).
func TestFailingLooksAtTheFailsafeAreNamedAfterTenMinutes(t *testing.T) {
	ctrl := &testControl{mute: true}
	s := NewControlOnly(ctrl, nil)
	manual := clock.NewManual(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	s.clock = manual
	s.st.aclHeld = true
	ctx := context.Background()
	if !s.failsafeUp(ctx, false) {
		t.Fatal("a look Asterisk does not answer counts as no call")
	}
	manual.Advance(failsafeLookStuck - time.Minute)
	s.failsafeUp(ctx, false)
	if r := s.ACLHeldReason(); r != ACLHeldForCalls {
		t.Fatalf("after nine minutes held for %q", r)
	}
	manual.Advance(2 * time.Minute)
	s.failsafeUp(ctx, false)
	if r := s.ACLHeldReason(); r != ACLHeldNoAnswer {
		t.Fatalf("after eleven minutes held for %q", r)
	}
	ctrl.mu.Lock()
	ctrl.mute, ctrl.down = false, true
	ctrl.mu.Unlock()
	if s.failsafeUp(ctx, false) {
		t.Error("an Asterisk that is not running counts as a call")
	}
	if r := s.ACLHeldReason(); r != ACLHeldForCalls {
		t.Errorf("with Asterisk not running held for %q", r)
	}
}

// An engine that cannot be asked for its calls holds the reload as a call
// up would, and after ten minutes the server says so (P154f).
func TestAnEngineThatCannotBeAskedIsNamedAfterTenMinutes(t *testing.T) {
	ast := fake.New(clock.NewManual(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)), fake.Options{})
	eng, err := engine.New(engine.Config{Asterisk: ast, Directory: engine.NewMemoryDirectory(), Journal: engine.NewMemoryJournal()})
	if err != nil {
		t.Fatal(err)
	}
	s := NewControlOnly(&testControl{}, nil)
	manual := clock.NewManual(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	s.clock, s.eng = manual, eng
	s.st.aclHeld = true
	ask := func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		return s.callsUp(ctx)
	}
	if !ask() {
		t.Fatal("an engine that does not answer counts as no call")
	}
	manual.Advance(failsafeLookStuck + time.Minute)
	ask()
	if r := s.ACLHeldReason(); r != ACLHeldNoEngine {
		t.Fatalf("after eleven minutes held for %q", r)
	}
}

// Only the context column counts: an ordinary call whose dialplan names a
// failsafe context in its data is no call in the failsafe.
func TestOnlyTheContextColumnNamesAFailsafeCall(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{"PJSIP/dev-a1-00000001!neopbx-devices!s!4!Up!GotoIf!$[\"${NPBX_DIALLED:0:4}\" = \"3651\"]?neopbx-failsafe-devices,${NPBX_DIALLED:4},1!201!!!3!42!!1797474855.1", false},
		{"PJSIP/dev-a1-00000001!neopbx-devices!112!1!Up!Stasis!neopbx!neopbx-failsafe-emergency!!!3!42!!1797474855.1", false},
		{"PJSIP/dev-a1-00000001!" + astconf.FailsafeEmergencyContext + "!112!3!Up!Dial!PJSIP/112@trk-7!201!!!3!42!!1797474855.1", true},
		{"PJSIP/trk-7-00000002!" + astconf.FailsafeInboundContext + "!+493023125100!2!Ring!Dial!PJSIP/dev-b1!!!!3!2!!1797474855.2", true},
		{"PJSIP/trk-7-00000002!" + astconf.FailsafeLoopContext + "!+493023125100!2!Ring!Gosub!!!!!3!2!!1797474855.2", true},
	} {
		if got := failsafeChannelIn(c.line + "\n"); got != c.want {
			t.Errorf("%s: %v, want %v", c.line, got, c.want)
		}
	}
}

// Only new blocks the firewall drops already wait for a moment without
// calls. A removed block, a new allowed network, a block without the
// firewall, or one the firewall does not hold yet reloads res_pjsip at
// once, calls or not (decision P154a).
func TestAnUnblockOrABlockTheFirewallDoesNotDropReloadsAtOnce(t *testing.T) {
	h := newHarness(t)
	h.svc.busy = func(context.Context) bool { return true }
	covered := map[string]bool{}
	var firewall atomic.Bool
	h.svc.SetFirewallCovers(func(p netip.Prefix) bool { return firewall.Load() && covered[p.String()] })
	h.start()
	h.connect(time.Now())
	reloads := func() int {
		n := 0
		for _, m := range h.link.Reloads() {
			if m == "res_pjsip.so" {
				n++
			}
		}
		return n
	}
	step := func(what string, acl astconf.ACL, wantReload bool) {
		t.Helper()
		before := reloads()
		h.change(func(m *Model) { m.Asterisk.ACL = acl })
		if got := reloads() - before; got != map[bool]int{true: 1, false: 0}[wantReload] {
			t.Fatalf("%s during a call: res_pjsip.so reloaded %d times, want reload %v", what, got, wantReload)
		}
	}
	// Without the firewall a new block takes effect at once, as before
	step("a block without the firewall", astconf.ACL{Deny: []string{"192.0.2.66/32"}}, true)
	// With it, a block it holds waits; one it does not hold yet does not
	firewall.Store(true)
	covered["192.0.2.67/32"] = true
	step("a block the firewall drops", astconf.ACL{Deny: []string{"192.0.2.66/32", "192.0.2.67/32"}}, false)
	step("a block the firewall does not hold yet", astconf.ACL{Deny: []string{"192.0.2.66/32", "192.0.2.67/32", "192.0.2.68/32"}}, true)
	// The office is unblocked: at once, also while a held block waits
	covered["192.0.2.69/32"] = true
	step("another block the firewall drops", astconf.ACL{Deny: []string{"192.0.2.66/32", "192.0.2.67/32", "192.0.2.68/32", "192.0.2.69/32"}}, false)
	step("an unblock", astconf.ACL{Deny: []string{"192.0.2.67/32", "192.0.2.68/32", "192.0.2.69/32"}}, true)
	if strings.Contains(h.file(astconf.FilePJSIPACL), "192.0.2.66/32") {
		t.Fatalf("the unblocked address is still in the file:\n%s", h.file(astconf.FilePJSIPACL))
	}
	// A new allowed network takes effect at once, alone or with a block
	step("a new allowed network", astconf.ACL{Deny: []string{"192.0.2.67/32", "192.0.2.68/32", "192.0.2.69/32"}, Permit: []string{"198.51.100.0/24"}}, true)
	covered["192.0.2.70/32"] = true
	step("a block the firewall drops with a new allowed network",
		astconf.ACL{Deny: []string{"192.0.2.67/32", "192.0.2.68/32", "192.0.2.69/32", "192.0.2.70/32"}, Permit: []string{"198.51.100.0/24", "203.0.113.0/24"}}, true)
}

// Music on hold that a start of the server made readable again is
// reloaded once Asterisk is connected, unless Asterisk started after it
// and read it then (#1885). The server restarts over files it wrote
// before, so its start reloads nothing of its own.
func TestAnOwedReloadOfTheMusicOnHoldFollowsTheConnect(t *testing.T) {
	for name, c := range map[string]struct {
		owed    bool
		started time.Duration
		want    int
	}{
		"Asterisk ran before":               {true, -time.Hour, 1},
		"Asterisk started after":            {true, time.Hour, 0},
		"nothing owed, Asterisk ran before": {false, -time.Hour, 0},
	} {
		t.Run(name, func(t *testing.T) {
			first := newHarness(t)
			first.start()
			first.connect(time.Now().Add(-2 * time.Hour))
			first.svc.Stop()

			h := newHarnessIn(t, first.dir)
			if c.owed {
				h.svc.OweReload("res_musiconhold.so")
			}
			h.start()
			h.connect(time.Now().Add(c.started))
			reloads := func() int {
				n := 0
				for _, m := range h.link.Reloads() {
					if m == "res_musiconhold.so" {
						n++
					}
				}
				return n
			}
			if c.want > 0 {
				h.eventually("the music on hold reload", func() bool { return reloads() == c.want })
				return
			}
			time.Sleep(200 * time.Millisecond)
			if n := reloads(); n != 0 {
				t.Errorf("reloaded the music on hold %d times", n)
			}
		})
	}
}

// Asterisk that starts again while a reload of its list is held reads the
// files, the held blocks too: nothing is held any more, and the server
// neither applies nor reloads for it after the calls end (decision P154d).
func TestAsteriskThatStartsAgainEndsAHeldReload(t *testing.T) {
	h := newHarness(t)
	var busy atomic.Bool
	busy.Store(true)
	h.svc.busy = func(context.Context) bool { return busy.Load() }
	h.svc.SetFirewallCovers(func(p netip.Prefix) bool { return p.String() == "192.0.2.67/32" })
	h.start()
	h.connect(time.Now().Add(-time.Hour))
	h.change(func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32"}} })
	pjsip := func() int {
		n := 0
		for _, m := range h.link.Reloads() {
			if m == "res_pjsip.so" {
				n++
			}
		}
		for _, c := range h.control.got() {
			if c == "module reload res_pjsip.so" {
				n++
			}
		}
		return n
	}
	before := pjsip()
	h.change(func(m *Model) { m.Asterisk.ACL = astconf.ACL{Deny: []string{"192.0.2.66/32", "192.0.2.67/32"}} })
	if pjsip() != before || !h.svc.ACLHeld() {
		t.Fatal("the block the firewall drops was not held")
	}
	time.Sleep(20 * time.Millisecond)
	// Asterisk started after the files were written
	h.connect(time.Now().Add(time.Second))
	h.eventually("the held reload to end with Asterisk's start", func() bool { return !h.svc.ACLHeld() })
	busy.Store(false)
	applies := h.svc.applies.Load()
	for range 4 {
		h.clk.Advance(aclRecheck + time.Second)
		time.Sleep(100 * time.Millisecond)
	}
	if n := h.svc.applies.Load() - applies; n != 0 || pjsip() != before {
		t.Errorf("after Asterisk read the list: %d applies, %d reloads of res_pjsip.so", n, pjsip()-before)
	}
}

// A line whose host name came to lead to the loopback address since it
// was saved is left out of the next apply, and the rest still applies:
// one provider's DNS does not hold back every change (#112). The engine
// takes the line as down, and the line comes back by itself once the
// name leads elsewhere again.
func TestAnApplyLeavesOutALineWhoseNameLeadsToTheServer(t *testing.T) {
	h := newHarness(t)
	var loop atomic.Bool
	h.svc.o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		if loop.Load() && name == "sip.example.net" {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
	}
	h.start()
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks,
			astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "sip.example.net", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}},
			astconf.Trunk{ID: "8", Mode: astconf.TrunkAddress, Host: "other.example.net", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
		m.Asterisk.Emergency.Route = []astconf.EmergencyHop{{TrunkID: "7", CallerID: "+493023125000"}, {TrunkID: "8", CallerID: "+493023125000"}}
	})
	if !strings.Contains(h.file(astconf.FilePJSIPTrunks), "[trk-7]") || len(h.svc.LeftOut()) != 0 {
		t.Fatal("the line is missing while its name leads to the provider")
	}

	loop.Store(true)
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 })
	st := h.status()
	if st.Config.LastError != nil {
		t.Fatalf("the apply stopped: %+v", st.Config.LastError)
	}
	if !strings.Contains(h.file(astconf.FileRTP), "rtpend = 12002") {
		t.Error("the other change did not apply")
	}
	if strings.Contains(h.file(astconf.FilePJSIPTrunks), "[trk-7]") || !strings.Contains(h.file(astconf.FilePJSIPTrunks), "[trk-8]") {
		t.Error("the left-out line is still in pjsip.conf, or the other line went with it")
	}
	if a, out := h.svc.LeftOut()["7"]; !out || a.String() != "127.0.0.1" || !h.svc.trunkDown("7") || h.svc.trunkDown("8") {
		t.Errorf("left out %v; down 7 %v, 8 %v", h.svc.LeftOut(), h.svc.trunkDown("7"), h.svc.trunkDown("8"))
	}
	if e := st.Emergency; e == nil || e.TrunkID != "8" {
		t.Errorf("the failsafe's emergency route still starts on the left-out line: %+v", e)
	}

	loop.Store(false)
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12004 })
	if !strings.Contains(h.file(astconf.FilePJSIPTrunks), "[trk-7]") || len(h.svc.LeftOut()) != 0 || h.svc.trunkDown("7") {
		t.Error("the line did not come back once its name was right")
	}
}

// A line whose name got no answer when the configuration was written is in
// it, and the name is looked up again soon after, without a change: when it
// leads to this server, the line is taken out. It stays out while the name
// gets no answer, and comes back once it leads elsewhere (#2810).
func TestANameWithoutAnAnswerIsLookedUpAgain(t *testing.T) {
	h := newHarness(t)
	var addr atomic.Pointer[string] // nil: the resolver does not answer
	var asked atomic.Int64
	h.svc.o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		if name != "sip.example.net" {
			return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
		}
		asked.Add(1)
		if a := addr.Load(); a != nil {
			return []netip.Addr{netip.MustParseAddr(*a)}, nil
		}
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
	h.start()
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks,
			astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "sip.example.net", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}},
			astconf.Trunk{ID: "8", Mode: astconf.TrunkAddress, Host: "other.example.net", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	})
	in := func(id string) bool { return strings.Contains(h.file(astconf.FilePJSIPTrunks), "[trk-"+id+"]") }
	if !in("7") || !in("8") {
		t.Fatal("a name without an answer keeps lines out of the configuration")
	}
	// recheck lets the time to the next lookup pass, once its timer is set
	recheck := func() {
		t.Helper()
		before := asked.Load()
		h.eventually("the name is looked up again", func() bool {
			h.clk.Advance(nameRecheck)
			return asked.Load() > before
		})
	}

	// No answer still: nothing is applied for it
	applies := h.svc.applies.Load()
	recheck()
	recheck()
	if n := h.svc.applies.Load(); n != applies {
		t.Errorf("%d applies for a name that does not answer", n-applies)
	}

	loop, provider := "127.0.0.1", "203.0.113.21"
	addr.Store(&loop)
	recheck()
	h.eventually("the line is taken out", func() bool {
		h.clk.Advance(time.Second)
		return !in("7") && len(h.svc.LeftOut()) == 1
	})
	if !in("8") || !h.svc.trunkDown("7") {
		t.Error("the other line went with it, or the engine still uses the line")
	}

	addr.Store(nil)
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 })
	// An apply for an earlier lookup may come before the change's own
	h.eventually("the other change applies", func() bool {
		h.clk.Advance(time.Second)
		return strings.Contains(h.file(astconf.FileRTP), "rtpend = 12002")
	})
	if a := h.svc.LeftOut()["7"]; in("7") || a.String() != loop {
		t.Errorf("the line is back while nothing says where its name leads: left out %v", h.svc.LeftOut())
	}

	addr.Store(&provider)
	recheck()
	h.eventually("the line comes back", func() bool {
		h.clk.Advance(time.Second)
		return in("7") && len(h.svc.LeftOut()) == 0
	})
}

// An outbound proxy that leads to this server stays out of the addresses a
// line's calls come from while its name gets no answer (#2810).
func TestAProxyThatLedToTheServerStaysNoSourceWithoutAnAnswer(t *testing.T) {
	h := newHarness(t)
	var silent atomic.Bool
	h.svc.o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		switch {
		case name != "proxy.example.net":
			return []netip.Addr{netip.MustParseAddr("203.0.113.30")}, nil
		case silent.Load():
			return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	h.start()
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "sip.example.net",
			OutboundProxy: "proxy.example.net", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	})
	source := func() bool { return strings.Contains(h.file(astconf.FilePJSIPTrunks), "match = 127.0.0.1\n") }
	if source() {
		t.Fatal("the proxy is a source while it leads to the server")
	}
	silent.Store(true)
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 })
	if source() {
		t.Error("the proxy is a source while nothing says where it leads")
	}
}

// An apply leaves the registrar of a line behind a proxy out of the
// addresses its calls come from while the name has no DNS records, and
// takes the proxy's (#2656).
func TestAnApplyKnowsALineBehindAProxyByTheProxy(t *testing.T) {
	h := newHarness(t)
	h.svc.o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		if name == "sip-domain.example.net" {
			return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
		}
		return []netip.Addr{netip.MustParseAddr("203.0.113.30")}, nil
	}
	h.start()
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "sip-domain.example.net",
			OutboundProxy: "proxy.example.net", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	})
	conf := h.file(astconf.FilePJSIPTrunks)
	if !strings.Contains(conf, "endpoint = trk-7\nmatch = 203.0.113.30\n") || strings.Contains(conf, "example.net\nmatch") || strings.Contains(conf, "match = sip-domain") {
		t.Errorf("the line's calls are matched by:\n%s", conf)
	}
}

// A change whose apply failed because the store did not answer reaches
// Asterisk once the store answers again, with no further change (#287):
// the service tries again after a second, then two, up to 30 seconds.
func TestAnApplyTheStoreFailedIsTriedAgain(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.src.mu.Lock()
	h.src.err = errors.New("test: the store does not answer")
	h.src.mu.Unlock()
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	if e := h.status().Config.LastError; e == nil || e.Code != ErrCodeSource {
		t.Fatalf("the apply while the store fails: %+v", e)
	}
	// Still failing at the first retry: the next waits longer
	n := h.svc.applies.Load()
	h.clk.Advance(time.Second)
	h.waitApplies(n + 1)
	h.src.mu.Lock()
	h.src.err = nil
	h.src.mu.Unlock()
	n = h.svc.applies.Load()
	h.clk.Advance(2 * time.Second)
	h.waitApplies(n + 1)
	if !strings.Contains(h.file(astconf.FileRTP), "rtpend = 11999") {
		t.Errorf("the change did not reach Asterisk after the store came back:\n%s", h.file(astconf.FileRTP))
	}
	if e := h.status().Config.LastError; e != nil {
		t.Errorf("last error after the retry: %+v", e)
	}
}

// A line the provider refused signs in at once when an apply brings it a
// new login, since Asterisk waits five minutes after a refusal (#922). A
// change of anything else, or a new login of a line that is signed in,
// sends nothing.
func TestARefusedLineSignsInAtOnceWithANewPassword(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{
			ID: "7", Mode: astconf.TrunkRegister, Host: "203.0.113.20", Transport: astconf.TransportUDP,
			Username: "3023125", Password: "test-only-wrong-password", FromUser: "3023125", Codecs: []string{"alaw"},
		}, astconf.Trunk{
			ID: "8", Mode: astconf.TrunkRegister, Host: "203.0.113.21", Transport: astconf.TransportUDP,
			Username: "3023126", Password: "test-only-trunk-password", FromUser: "3023126", Codecs: []string{"alaw"},
		})
	})
	regs := map[string]string{"trk-7": "Rejected", "trk-8": "Registered"}
	h.svc.regs.Store(&regs)
	sent := func(name string) bool {
		return slices.Contains(h.control.got(), "pjsip send register "+name)
	}
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 11999 })
	h.change(func(m *Model) { m.Asterisk.Trunks[len(m.Asterisk.Trunks)-1].Password = "test-only-new-password" })
	time.Sleep(200 * time.Millisecond)
	if sent("trk-7") || sent("trk-8") {
		t.Fatalf("a sign-in without a new login of a refused line: %v", h.control.got())
	}
	h.change(func(m *Model) { m.Asterisk.Trunks[len(m.Asterisk.Trunks)-2].Password = "test-only-right-password" })
	h.eventually("the refused line's sign-in", func() bool { return sent("trk-7") })
}

// A restart astconf owes for pjsip.conf, whose endpoint_identifier_order
// Asterisk reads only at start, shows in the status (#113) until a connect
// to an Asterisk that started after the files were written settles it.
func TestTheStatusShowsARestartOwedForPJSIPConf(t *testing.T) {
	dir := t.TempDir()
	first := newHarnessIn(t, dir)
	first.start()
	first.connect(time.Now())
	first.svc.Stop()
	// An older server wrote another order
	path := filepath.Join(dir, astconf.FilePJSIP)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(b), "endpoint_identifier_order = username,ip", "endpoint_identifier_order = ip,username", 1)
	if old == string(b) {
		t.Fatal("pjsip.conf has no endpoint_identifier_order to change")
	}
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarnessIn(t, dir)
	h.start()
	h.connect(time.Now().Add(-time.Hour))
	if _, err := h.svc.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.status(); !st.Restart.Needed || !slices.Contains(st.Restart.Files, astconf.FilePJSIP) || st.Restart.Since.IsZero() {
		t.Fatalf("the restart owed for pjsip.conf: %+v", st.Restart)
	}
	h.link.setStarted(time.Now().Add(time.Second))
	h.link.Disconnect()
	h.link.Reconnect()
	h.eventually("the owed restart to be settled", func() bool { return !h.status().Restart.Needed })
}

// listingControl is a control socket that also lists the PJSIP endpoints
// (astconf.EndpointLister): the ones in the files, or stale ones.
type listingControl struct {
	*testControl
	dir   string
	stale []string
}

func (c *listingControl) PJSIPEndpoints(context.Context) ([]string, error) {
	c.mu.Lock()
	stale := c.stale
	c.mu.Unlock()
	if stale != nil {
		return stale, nil
	}
	files := astconf.Files{}
	for _, name := range []string{astconf.FilePJSIPDevices, astconf.FilePJSIPTrunks} {
		b, err := os.ReadFile(filepath.Join(c.dir, name))
		if err != nil {
			return nil, err
		}
		files[name] = b
	}
	return astconf.RenderedEndpoints(files), nil
}

// A reload of res_pjsip.so that Asterisk reports as done but that did not
// take effect (it kept its old endpoints) fails the apply and stays owed,
// and the retry settles it once Asterisk runs the endpoints of the files
// (#113).
func TestAReloadThatDidNotTakeEffectStaysOwed(t *testing.T) {
	h := newHarness(t)
	lc := &listingControl{testControl: h.control, dir: h.dir}
	h.svc.o.Control = lc
	h.start()
	h.connect(time.Now())
	lc.mu.Lock()
	lc.stale = []string{}
	lc.mu.Unlock()
	h.change(func(m *Model) {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{
			ID: "7", Mode: astconf.TrunkRegister, Host: "203.0.113.20", Transport: astconf.TransportUDP,
			Username: "3023125", Password: "test-only-trunk-password", FromUser: "3023125", Codecs: []string{"alaw"},
		})
	})
	st := h.status()
	if e := st.Config.LastError; e == nil || e.Code != ErrCodeReload || !strings.Contains(e.Detail, "missing trk-7") {
		t.Fatalf("the reload that kept the old endpoints: %+v", e)
	}
	if p, err := astconf.ReadPending(h.dir); err != nil || !slices.Contains(p.Reload, "res_pjsip.so") {
		t.Errorf("res_pjsip.so is not owed: %+v %v", p, err)
	}
	lc.mu.Lock()
	lc.stale = nil
	lc.mu.Unlock()
	n := h.svc.applies.Load()
	h.clk.Advance(2 * time.Second)
	h.waitApplies(n + 1)
	if e := h.status().Config.LastError; e != nil {
		t.Errorf("after the retry: %+v", e)
	}
}
