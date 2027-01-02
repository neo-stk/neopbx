//go:build browsercalls

// Package browsercalls runs the web caller in Chromium against NeoPBX's
// real Asterisk, call engine and SIP socket, with phones of the phone farm
// at the other end. docs/web-caller.md describes the setup; the specs are
// in web-ui/e2e/calls.
//
// Everything runs on the sandbox's internal Docker network: the test
// process (engine, console server, phones, the control API the specs
// use), Asterisk, and a container from the Playwright image whose
// Chromium runs the specs. Nothing of it has a route out, so ICE and RTP
// can only meet inside the network: Chromium's host candidate and
// Asterisk's.
package browsercalls

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

// Flags for a run by hand: -calls.grep runs only the specs whose title
// matches, -calls.repeat runs each spec that many times.
var (
	grepFlag   = flag.String("calls.grep", "", "run only the browser call specs whose title matches")
	repeatFlag = flag.Int("calls.repeat", 0, "run each browser call spec this many times")
	// -calls.shots names a folder of the host where specs that take
	// screenshots for pull requests and docs (shot() in harness.ts) save
	// them; without it they take none.
	shotsFlag = flag.String("calls.shots", "", "a folder of the host where the specs save their screenshots")
)

// webUI is the web app's folder, which the test container sees read-only:
// its build, the specs and node_modules with Playwright.
const webUI = "../../../web-ui"

func TestMain(m *testing.M) {
	os.Exit(sandbox.MainWith(m, sandbox.Options{ReadOnly: []string{webUI}}))
}

// The people of the test's phone system. Ada calls from the browser.
const (
	browserUser     = "ada"
	browserPassword = "test-only-browser-password"
	// browserDevice is the browser's web device. Its id is a number, as in
	// the console's store, which holds the same device on Ada's extension:
	// so the server's own answers (the emergency check) know it.
	browserDevice = "7001"
	// secondDevice is Ada's second browser (docs/own-devices.md): a page
	// whose client id is secondClient gets it.
	secondDevice = "web2"
	secondClient = "second-browser-000001"
	// deskDevice is a desk phone of Ada's, registered only while a spec
	// moves a call to it.
	deskDevice = "a2"
)

// The people of the video calls (#396): Dana's browser may carry video
// like Ada's; Erik's department has video calls between colleagues off,
// so his browser's endpoint offers audio only. Their pages sign in with
// these test-only passwords (e2e/calls/harness.ts).
const (
	videoUser     = "dana"
	videoPassword = "test-only-dana-password"
	videoDevice   = "7004"
	audioUser     = "erik"
	audioPassword = "test-only-erik-password"
	audioDevice   = "7005"
)

// The door station (#1197): Ada may open its door.
const (
	doorStation = "door"
	doorCode    = "2580"
)

// theDoor is what the engine knows of an extension that is a door.
func theDoor(ext string) (engine.Door, bool) {
	return engine.Door{ExtensionID: doorStation, Code: doorCode, Key: "#", People: map[string]bool{"ada": true}}, ext == doorStation
}

// emergencyOperator answers emergency calls at the carrier's sink.
const emergencyOperator = "operator"

// browserTone is what Chromium's fake microphone plays: a tone of the
// phone farm's table no phone of the test uses (they take the first ones).
const browserTone = 2700

func setup() calls.Setup {
	return calls.Setup{
		Extensions: []calls.Extension{
			{ID: "ada", Number: "201", Name: "Ada Lang", Devices: []calls.Device{{ID: browserDevice, WebRTC: true, Video: true},
				{ID: secondDevice, WebRTC: true}, {ID: deskDevice, Offline: true}}},
			{ID: "ben", Number: "202", Name: "Ben Kohl", Devices: []calls.Device{{ID: "b1"}}},
			{ID: "cleo", Number: "203", Name: "Cleo Brandt", Devices: []calls.Device{{ID: "c1"}}},
			{ID: videoUser, Number: "204", Name: "Dana Wolf", Devices: []calls.Device{{ID: videoDevice, WebRTC: true, Video: true}}},
			{ID: audioUser, Number: "205", Name: "Erik Sommer", Devices: []calls.Device{{ID: audioDevice, WebRTC: true}}},
			{ID: doorStation, Number: "206", Name: "Front door", Devices: []calls.Device{{ID: "door1"}}},
		},
		RingTimeout:  45 * time.Second,
		PhoneTimeout: 20 * time.Second,
		// An emergency call reaches an operator's phone at the carrier
		// through the server's emergency route (#1883)
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: emergencyOperator}}, EmergencyOperator: emergencyOperator},
		Routing: func(p *calls.PBX) *engine.Routing {
			// The emergency service calls Ada back at her number (#2840)
			r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "ada"})
			// An outside line 9, as in the console's store (seedAdasPhone):
			// 9112 is an emergency call only the server knows as one
			r.Outbound = append([]engine.OutboundRule{outsideLine(r.Outbound[0].TrunkIDs)}, r.Outbound...)
			return r
		},
	}
}

// outsideLine is the rule that takes an outside-line 9 off.
func outsideLine(trunks []string) engine.OutboundRule {
	return engine.OutboundRule{ID: "outside-9", Prefix: "9", StripDigits: 1, TrunkIDs: trunks}
}

func TestWebCallerInChromium(t *testing.T) {
	st := startStack(t, setup())
	runPlaywright(t, st.sb, st.ui, st.sb.Network, st.env, *grepFlag, *repeatFlag, "chromium", "autoplay", "firefox")

	// The same browser on a network of its own, where Asterisk is out of
	// reach and only a TURN relay standing in both networks gets the audio
	// through.
	edge := startRelay(t, st.sb, st.db, st.srv, st.ctl)
	st.env["CALLS_URL"], st.env["CALLS_CONTROL"] = edge.url, edge.control
	runPlaywright(t, st.sb, st.ui, edge.network, st.env, *grepFlag, *repeatFlag, "relay")
}

// Browsers never send to UDP port 10080 (their lists of restricted
// ports), so a call whose Asterisk port was 10080 stayed at ICE checking
// without sound: one browser call in 500 with the old range 10000 to
// 10999 (#1201). Here Asterisk has two RTP ports of the default range: the
// lowest even one from 10080 up, and the next. The phone's leg takes one
// and the browser's the other, so with a default range that held 10080
// the browser gets it in every second call, and ten calls fail.
func TestTheDefaultRTPRangeHoldsNoPortBrowsersBlock(t *testing.T) {
	def := astconf.Defaults().System
	first := max(def.RTPPortStart, config.BrowserBlockedPort)
	first += first % 2
	if first+3 > def.RTPPortEnd {
		t.Fatalf("the default range %d-%d has no room from %d", def.RTPPortStart, def.RTPPortEnd, first)
	}
	s := setup()
	s.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
		cfg.System.RTPPortStart, cfg.System.RTPPortEnd = first, first+3
		return nil
	}
	st := startStack(t, s)
	runPlaywright(t, st.sb, st.ui, st.sb.Network, st.env, "a phone calls the browser and both hear each other", 10, "chromium")
}

// stack is the phone system, the console and the control API the specs
// use, and the environment of their container.
type stack struct {
	sb  *sandbox.Sandbox
	ui  string
	db  *store.DB
	srv consoleServer
	ctl controlServer
	env map[string]string
}

func startStack(t *testing.T, s calls.Setup) stack {
	t.Helper()
	ui, err := filepath.Abs(webUI)
	if err != nil {
		t.Fatal(err)
	}
	for _, need := range []string{"build/index.html", "node_modules/@playwright/test/package.json", "e2e/calls/playwright.config.ts"} {
		if _, err := os.Stat(filepath.Join(ui, need)); err != nil {
			t.Fatalf("web-ui/%s is missing: build the web app with NEOPBX_KIT=1 and install its packages first (docs/web-caller.md)", need)
		}
	}
	// The console's store, made first: the engine writes its call journal
	// there too, so the quality summaries the browser sends find their leg.
	dir := t.TempDir()
	db := openStore(t, dir)
	journal := calling.NewJournal(db)
	jctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); journal.Run(jctx) }()
	t.Cleanup(func() { stop(); <-done })
	// The address list, as if Asterisk's module held it: a spec blocks the
	// browser's address (#3205)
	sec := security.New(security.Options{DB: db})
	sec.SetSIPBlocker(&security.SIPBlocker{S: sec, Reason: security.FirewallOff, InModule: func() bool { return true }})
	guests := newVisitors(db)
	s.Engine = func(_ *calls.PBX, cfg *engine.Config) {
		cfg.Journal, cfg.Doors, cfg.Guests = teeJournal{cfg.Journal, journal}, theDoor, guests
		cfg.FromBlocked = func(dev engine.Device, source string) (string, bool) { return sec.FromBlocked(dev.ID, dev.Web, source) }
	}
	s.RunInEngine = guests.queues(t)
	configure := s.Configure
	s.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		guests.slots(cfg)
		if configure == nil {
			return nil
		}
		return configure(p, cfg)
	}
	pbx := calls.Start(t, s)
	sb := pbx.Sandbox
	srv := startConsole(t, sb, pbx, ui, db, sec, guests, dir)
	site := startWebsite(t, guests, srv, pbx)
	ctl := startControl(t, sb, pbx, srv.live, db, sec)
	env := map[string]string{
		"CALLS_URL":      srv.url,
		"CALLS_CONTROL":  ctl.url,
		"CALLS_USER":     browserUser,
		"CALLS_PASSWORD": browserPassword,
		"CALLS_TONE_HZ":  fmt.Sprint(browserTone),
		"CALLS_WAV":      "/tmp/calls/tone.wav",
		"CALLS_SITE":     site,
	}
	return stack{sb: sb, ui: ui, db: db, srv: srv, ctl: ctl, env: env}
}

// teeJournal hands each call record to the harness's journal in memory and
// to the console's store.
type teeJournal struct{ mem, store engine.Journal }

func (j teeJournal) Save(ctx context.Context, rec engine.CallRecord) error {
	if err := j.mem.Save(ctx, rec); err != nil {
		return err
	}
	return j.store.Save(ctx, rec)
}

func openStore(t *testing.T, dir string) *store.DB {
	t.Helper()
	path := filepath.Join(dir, "neopbx.db")
	storetest.CopyMigrated(t, path)
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type consoleServer struct {
	url string
	// live is the console that runs now: a restart replaces it
	live    *liveConsole
	handler http.Handler
	ip      string
	// owner is a client signed in as Ada, adasExtension her extension's id
	// in the store
	owner         *http.Client
	adasExtension string
}

// liveConsole serves the console that runs now. Its restart stops it as
// the server stops for an update: the web caller's sockets close with 4012
// while the SIP keeper holds their connections to Asterisk, and nothing
// answers for the down time. Then a new console takes over on the same
// address, with the same store and keeper (#2356).
type liveConsole struct {
	make func() (*console.Server, error)
	// keeper is the SIP keeper's socket; keeperEnds counts the
	// connections to Asterisk it ended
	keeper     string
	keeperEnds *atomic.Int64
	// devices are the browsers' web devices, account the one of Ada
	devices *sipws.MemoryDevices
	account int64

	mu  sync.Mutex
	srv *console.Server // nil while down
}

func (l *liveConsole) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	srv := l.srv
	l.mu.Unlock()
	if srv == nil {
		http.Error(w, "the server restarts", http.StatusServiceUnavailable)
		return
	}
	srv.ServeHTTP(w, r)
}

// proxy is the web caller's socket of the console that runs now.
func (l *liveConsole) proxy() *sipws.Proxy {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.srv == nil {
		return nil
	}
	return l.srv.WebCaller()
}

// restart stops the console, waits for down and starts a new one.
func (l *liveConsole) restart(down time.Duration) error {
	l.mu.Lock()
	old := l.srv
	l.srv = nil
	l.mu.Unlock()
	if old == nil {
		return errors.New("the console restarts already")
	}
	old.Sockets().Close(console.ShutdownTimeout)
	time.Sleep(down)
	srv, err := l.make()
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.srv = srv
	l.mu.Unlock()
	return nil
}

// startConsole runs the console in the test process on the sandbox
// network, with the web app's build, a SQLite store, an owner account
// for the browser, and the SIP socket wired to the test's Asterisk.
func startConsole(t *testing.T, sb *sandbox.Sandbox, pbx *calls.PBX, ui string, db *store.DB, sec *security.Service, guests *visitors, dir string) consoleServer {
	t.Helper()
	env := map[string]string{
		"NEOPBX_DATA_DIR":         dir,
		"NEOPBX_ASTERISK":         "off",
		"NEOPBX_WEB_UI_DIR":       filepath.Join(ui, "build"),
		"NEOPBX_METRICS":          "off",
		"NEOPBX_TIME_SYNC":        "off",
		"NEOPBX_UPDATE_SOURCE":    updatertest.New(t).Source().Base,
		"NEOPBX_RATE_LIMIT_API":   "100000",
		"NEOPBX_RATE_LIMIT_READ":  "100000",
		"NEOPBX_RATE_LIMIT_WRITE": "100000",
		"NEOPBX_RATE_LIMIT_LOGIN": "100000",
	}
	cfg, err := config.Load(func(k string) string { return env[k] }, nil)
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
	ui2, err := webui.New(webui.Options{Dir: cfg.WebUIDir})
	if err != nil {
		t.Fatal(err)
	}
	devices := sipws.NewMemoryDevices(nil)
	upstream := "ws://" + net.JoinHostPort(pbx.Asterisk.IP, "8088") + "/ws"
	// The SIP keeper holds the web caller's connections to Asterisk, as
	// on a server the installers set up: the sockets attach to it
	ends := new(atomic.Int64)
	live := &liveConsole{keeper: startKeeper(t, upstream, ends), keeperEnds: ends, devices: devices}
	live.make = func() (*console.Server, error) {
		srv, err := console.New(console.Options{
			Config: cfg, Store: db, Bus: events.NewBus(), I18n: bundle, WebUI: ui2, Jobs: jobs.New(),
			Secret: consoleSecret, Version: "0.0.0", Security: sec, Widgets: guests.svc,
			WebCaller: sipws.Options{
				Devices:    devices,
				Upstream:   upstream,
				Keeper:     live.keeper,
				CheckEvery: 500 * time.Millisecond,
			},
		})
		if err == nil {
			// As the server does with its link to the engine (serve.go)
			srv.WebCaller().EndCallsThrough(engineCalls{pbx.Engine()})
			srv.Guests().EndCallsThrough(pbx.Engine())
		}
		return srv, err
	}
	srv, err := live.make()
	if err != nil {
		t.Fatal(err)
	}
	live.srv = srv
	t.Cleanup(func() {
		live.mu.Lock()
		s := live.srv
		live.mu.Unlock()
		if s != nil {
			s.Sockets().Close(5 * time.Second)
		}
	})
	base, pool := serveTLS(t, live, sb.IP)
	id, c := setupOwner(t, base, pool)
	ext := seedAdasPhone(t, c, base, db, id)
	live.account = id
	devices.Add(id, browserDevice, "201", "Ada Lang", pbx.DevicePassword(browserDevice))
	for _, u := range []struct{ user, password, device, number, name string }{
		{videoUser, videoPassword, videoDevice, "204", "Dana Wolf"},
		{audioUser, audioPassword, audioDevice, "205", "Erik Sommer"},
	} {
		devices.Add(addColleague(t, c, base, u.user, u.password), u.device, u.number, u.name, pbx.DevicePassword(u.device))
	}
	devices.AddClient(id, secondClient, secondDevice, "201", "Ada Lang", pbx.DevicePassword(secondDevice))
	return consoleServer{url: base, live: live, handler: live, ip: sb.IP, owner: c, adasExtension: ext}
}

// startKeeper runs a SIP keeper in the test process and returns its
// socket. Its connections to Asterisk come from the test process, as the
// console's direct ones did. ends counts the connections it closed.
func startKeeper(t *testing.T, upstream string, ends *atomic.Int64) string {
	t.Helper()
	// A short folder: a Unix socket's path has room for about 100 bytes
	dir, err := os.MkdirTemp("", "keeper")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	logf := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		if strings.Contains(line, "closed the connection to Asterisk") {
			ends.Add(1)
		}
		t.Log(line)
	}
	k := &sipkeep.Keeper{Upstream: upstream, PeerUID: os.Getuid(), Logf: logf}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { stop(); <-done; _ = os.RemoveAll(dir) })
	return sock
}

// consoleSecret is the browser calls' server secret; the TURN settings are
// sealed with it.
const consoleSecret = "test-only-secret-of-the-browser-calls"

// serveTLS serves the handler on HTTPS at the address, as in production:
// the microphone needs a secure context, and the socket is then wss. The
// certificate is the test's own; Chromium is told to accept it.
func serveTLS(t *testing.T, h http.Handler, ip string) (string, *x509.CertPool) {
	t.Helper()
	cert, pool := selfSigned(t, ip)
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	go func() { _ = hs.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = hs.Close() })
	return "https://" + ln.Addr().String(), pool
}

// setupOwner runs the first-run setup with the browser's account and
// returns its id and a client signed in as it.
func setupOwner(t *testing.T, base string, pool *x509.CertPool) (int64, *http.Client) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	var state struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	getJSON(t, c, base+"/api/auth/state", &state)
	body := fmt.Sprintf(`{"username":%q,"password":%q,"first_name":"Ada","last_name":"Lang","department_name":"Fernhill IT"}`, browserUser, browserPassword)
	req, _ := http.NewRequest(http.MethodPost, base+"/api/setup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", state.Data.CSRFToken)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d", resp.StatusCode)
	}
	var me struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	getJSON(t, c, base+"/api/me", &me)
	var id int64
	if _, err := fmt.Sscan(me.Data.ID, &id); err != nil {
		t.Fatalf("account id %q", me.Data.ID)
	}
	return id, c
}

// seedAdasPhone gives the console's store what the phone farm knows of
// Ada: extension 201 on her account, the browser's web device with the
// farm's id, and the outside line 9 on a line. The server's own answers
// for the browser (POST /api/emergency/check) then read as the engine. It
// returns the extension's id in the store.
func seedAdasPhone(t *testing.T, c *http.Client, base string, db *store.DB, account int64) string {
	t.Helper()
	postJSON(t, c, base, "/api/auth/step-up", map[string]any{"password": browserPassword}, nil)
	var depts struct {
		Data struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	getJSON(t, c, base+"/api/departments", &depts)
	if len(depts.Data.Items) == 0 {
		t.Fatal("no department after the setup")
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	postJSON(t, c, base, "/api/extensions", map[string]any{"number": "201", "name": "Ada Lang",
		"department_id": depts.Data.Items[0].ID, "account_id": fmt.Sprint(account)}, &created)
	ext := created.Data.ID
	postJSON(t, c, base, "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}, &created)
	postJSON(t, c, base, "/api/outbound-rules", map[string]any{"name": "Outside line", "prefix": "9", "strip_digits": 1,
		"trunk_ids": []string{created.Data.ID}}, nil)
	now := store.TimeValue(time.Now())
	if _, err := db.Exec(context.Background(), `INSERT INTO devices (id, extension_id, name, kind, transport, sip_password,
		emergency_caller_id, enabled, created_at, updated_at) VALUES (?, ?, 'Web caller', 'web', 'ws', '', '', 1, ?, ?)`,
		browserDevice, ext, now, now); err != nil {
		t.Fatalf("Ada's web device: %v", err)
	}
	return ext
}

// addColleague makes an account of the setup's department with a
// password, for a second browser in a call (#396), and returns its id.
func addColleague(t *testing.T, c *http.Client, base, username, password string) int64 {
	t.Helper()
	var depts struct {
		Data struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	getJSON(t, c, base+"/api/departments", &depts)
	var made struct {
		Data struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"data"`
	}
	postJSON(t, c, base, "/api/users", map[string]any{"username": username, "password": password, "role": "user",
		"department_id": depts.Data.Items[0].ID}, &made)
	var id int64
	if _, err := fmt.Sscan(made.Data.User.ID, &id); err != nil || id == 0 {
		t.Fatalf("account %s: id %q", username, made.Data.User.ID)
	}
	return id
}

// postJSON sends a write as the client, with its CSRF token, and reads
// the answer into out.
func postJSON(t *testing.T, c *http.Client, base, path string, body, out any) {
	t.Helper()
	var state struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	getJSON(t, c, base+"/api/auth/state", &state)
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", state.Data.CSRFToken)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		msg, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST %s: %d %s", path, resp.StatusCode, msg)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func getJSON(t *testing.T, c *http.Client, u string, out any) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d", u, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
}

// selfSigned makes a certificate for the console's address.
func selfSigned(t *testing.T, ip string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "neopbx browser calls"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP(ip)},
		IsCA:         true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// playwrightImage is the Playwright image of the version web-ui pins.
func playwrightImage(t *testing.T, ui string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(ui, "node_modules/@playwright/test/package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil || pkg.Version == "" {
		t.Fatalf("the version of @playwright/test: %v", err)
	}
	return "mcr.microsoft.com/playwright:v" + pkg.Version + "-noble"
}

// runPlaywright runs the specs of web-ui/e2e/calls of the Playwright
// projects named, in a container of the Playwright image on the network,
// and fails the test when they fail: those whose title matches grep (all
// for ""), each repeat times. The tone file for Chromium's fake microphone
// is uploaded first.
func runPlaywright(t *testing.T, sb *sandbox.Sandbox, ui, network string, env map[string]string, grep string, repeat int, projects ...string) {
	t.Helper()
	limit := max(20*time.Minute, time.Duration(repeat)*5*time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	image := playwrightImage(t, ui)
	if ok, err := sb.Docker.ImageExists(ctx, image); err != nil {
		t.Fatal(err)
	} else if !ok {
		t.Fatalf("no image %s: docker pull %s", image, image)
	}
	vars := []string{"HOME=/tmp", "CI=1", "PLAYWRIGHT_BROWSERS_PATH=/ms-playwright", "NODE_OPTIONS=--no-warnings"}
	for k, v := range env {
		vars = append(vars, k+"="+v)
	}
	binds := []string{ui + ":" + ui + ":ro"}
	if *shotsFlag != "" {
		binds = append(binds, *shotsFlag+":/tmp/calls-shots")
		vars = append(vars, "CALLS_SHOTS=/tmp/calls-shots")
	}
	args := []string{"node_modules/@playwright/test/cli.js", "test", "--config", "e2e/calls/playwright.config.ts", "--pass-with-no-tests"}
	for _, p := range projects {
		args = append(args, "--project", p)
	}
	if grep != "" {
		args = append(args, "--grep", grep)
	}
	if repeat > 1 {
		args = append(args, "--repeat-each", fmt.Sprint(repeat))
	}
	name := sb.Name("chromium")
	id, err := sb.Docker.CreateContainer(ctx, docker.ContainerSpec{
		Name:       name,
		Image:      image,
		Entrypoint: []string{"node"},
		Cmd:        args,
		Env:        vars,
		User:       fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		WorkingDir: ui,
		Labels:     map[string]string{sandbox.LabelRun: sb.Run, "io.neopbx.sandbox.role": "chromium"},
		Network:    network,
		Binds:      binds,
		// /tmp stays the container's own layer, so the tone file uploaded
		// before the start is there; Chromium needs a larger /dev/shm.
		Tmpfs: map[string]string{"/dev/shm": "rw,size=512m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sb.Docker.RemoveContainer(context.Background(), id) })
	tarball, err := docker.Tar([]docker.File{{Path: "calls/tone.wav", Data: toneWAV(browserTone, 10*time.Second), Mode: 0o644, UID: os.Getuid(), GID: os.Getgid()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.Docker.Upload(ctx, id, "/tmp", tarball); err != nil {
		t.Fatal(err)
	}
	if err := sb.Docker.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	out := &testWriter{t: t}
	logs := make(chan error, 1)
	go func() { logs <- sb.Docker.FollowLogs(ctx, id, out, out) }()
	code, err := sb.Docker.WaitContainer(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-logs:
	case <-time.After(10 * time.Second):
	}
	if routes, _, err := sb.Docker.Exec(ctx, id, "cat", "/proc/net/route"); err == nil {
		if err := sandbox.CheckNoDefaultRoute(routes); err != nil {
			t.Errorf("Chromium's container: %v", err)
		}
	}
	if code != 0 {
		t.Fatalf("the browser call specs of %v failed (exit status %d)", projects, code)
	}
}

// testWriter passes the container's output to the test log line by line.
type testWriter struct {
	t    *testing.T
	part string
}

func (w *testWriter) Write(b []byte) (int, error) {
	w.part += string(b)
	for {
		i := strings.IndexByte(w.part, '\n')
		if i < 0 {
			break
		}
		w.t.Log(w.part[:i])
		w.part = w.part[i+1:]
	}
	return len(b), nil
}

// toneWAV is a sine tone as 48 kHz 16-bit mono WAV, for Chromium's
// --use-file-for-fake-audio-capture, which loops it.
func toneWAV(hz float64, d time.Duration) []byte {
	const rate = 48000
	n := int(d.Seconds() * rate)
	data := make([]byte, 44+2*n)
	copy(data[0:], "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(36+2*n))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], rate*2)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(2*n))
	amp := 0.25 * math.MaxInt16
	for i := 0; i < n; i++ {
		v := int16(amp * math.Sin(2*math.Pi*hz*float64(i)/rate))
		binary.LittleEndian.PutUint16(data[44+2*i:], uint16(v))
	}
	return data
}

// engineCalls is the engine as the web caller's sockets know it. The harness
// has no server around the engine, so no login is kept for an app.
type engineCalls struct{ *engine.Engine }

func (engineCalls) KeptLogin(context.Context, string) (link.KeptLogin, bool) {
	return link.KeptLogin{}, false
}
