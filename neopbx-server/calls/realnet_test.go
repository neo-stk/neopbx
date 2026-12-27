//go:build calls

package calls_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
	"github.com/neodeskapp/neopbx/neopbx-server/realnet"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

// The real-network smoke test (package realnet) against the carrier
// simulator playing a provider without a template: a registrar that is a
// SIP domain reached only through an outbound proxy, that takes the
// caller's number only in P-Asserted-Identity in the national form, and
// that puts the dialled number into P-Called-Party-ID. Everything runs as
// on a test server: the console with its API, the link to Asterisk with
// the engine (package pbx) and core calling's store, with the trunk made
// through the command line with its password on standard input.

// The provider's made-up account. The password is made per run.
const (
	realnetLogin = "plusnet-test-login"
	realnetMain  = "+493023125010"
	realnetOther = "+493023125011"
)

// realnetServer is the server side of the test.
type realnetServer struct {
	// emergencyDialled hears of the engine's emergency calls, once set
	emergencyDialled atomic.Pointer[func(engine.EmergencyDial)]
	t                *testing.T
	pbx              *calls.PBX
	db               *store.DB
	calls            *calling.Store
	svc              *pbx.Service
	url              string
	log              *lockedBuffer
	setup            string // the setup job's token
	base             astconf.Config
}

// lockedBuffer collects the process log while the test runs.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// storeSource is the link's model: the harness's system settings with core
// calling's part of the store, and only trunks that send to the simulator.
type storeSource struct {
	base    astconf.Config
	calls   *calling.Store
	allowed []string
}

func (s *storeSource) Model(ctx context.Context) (pbx.Model, error) {
	m := pbx.Model{Asterisk: s.base}
	m.Asterisk.Devices, m.Asterisk.Trunks, m.Asterisk.Hints = nil, nil, nil
	m.Asterisk.Emergency, m.Asterisk.InboundFallback = astconf.Emergency{}, astconf.InboundFallback{}
	if err := s.calls.Part().Fill(ctx, &m); err != nil {
		return m, err
	}
	if err := calls.CheckTrunkHosts(m.Asterisk, s.allowed); err != nil {
		return m, err
	}
	return m, nil
}

// syncLink is the ARI client of the link; a reload first copies the
// link's configuration folder into the Asterisk container, where the
// server would share the folder.
type syncLink struct {
	*ari.Client
	dir string
	ast *sandbox.Asterisk
}

func (l syncLink) ReloadModule(ctx context.Context, module string) error {
	if err := syncConfig(ctx, l.dir, l.ast); err != nil {
		return err
	}
	return l.Client.ReloadModule(ctx, module)
}

// cliControl is Asterisk's console for the link, through the container.
type cliControl struct {
	dir string
	ast *sandbox.Asterisk
}

func (c cliControl) Command(ctx context.Context, cmd string) (string, error) {
	if strings.HasPrefix(cmd, "module reload") {
		if err := syncConfig(ctx, c.dir, c.ast); err != nil {
			return "", err
		}
	}
	return c.ast.CLI(ctx, cmd)
}

func (c cliControl) Send(ctx context.Context, cmd string) error {
	_, err := c.Command(ctx, cmd)
	return err
}

func syncConfig(ctx context.Context, dir string, ast *sandbox.Asterisk) error {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		files[filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil {
		return err
	}
	return ast.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: files})
}

// startRealnetServer starts the server against the simulated provider;
// change, when given, alters the provider.
func startRealnetServer(t *testing.T, password string, change ...func(*carriersim.ProviderTrunk)) *realnetServer {
	t.Helper()
	ctx := context.Background()
	s := &realnetServer{t: t, db: storetest.Migrated(t), log: &lockedBuffer{}}
	// The process log, kept to search it for the password
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, s.log))
	t.Cleanup(func() { log.SetOutput(prev) })
	const secret = "test-only-server-secret-of-the-realnet-test"
	var err error
	if s.calls, err = calling.New(s.db, secret); err != nil {
		t.Fatal(err)
	}
	provider := &carriersim.ProviderTrunk{
		User: realnetLogin, Password: password, Numbers: []string{realnetMain, realnetOther},
		CallerIDHeader: "pai", CallerIDFormat: "national", CalledHeader: "P-Called-Party-ID",
	}
	for _, fn := range change {
		fn(provider)
	}
	s.pbx = calls.Start(t, calls.Setup{
		Carrier:      &carriersim.Options{Provider: provider},
		NoEngine:     true,
		RingTimeout:  45 * time.Second,
		PhoneTimeout: 60 * time.Second,
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			s.base = *cfg
			src := &storeSource{base: s.base, calls: s.calls, allowed: []string{p.Carrier.IP()}}
			m, err := src.Model(ctx)
			if err != nil {
				return err
			}
			*cfg = m.Asterisk
			return nil
		},
	})
	sim := s.pbx.Carrier

	// The link writes into a folder of its own, which starts with the
	// files the harness gave Asterisk
	dir := t.TempDir()
	files, err := astconf.Render(s.pbx.Config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := astconf.Apply(ctx, dir, files, nil, astconf.Options{}); err != nil {
		t.Fatal(err)
	}
	client, err := ari.New(ari.Config{URL: "http://" + net.JoinHostPort(s.pbx.Asterisk.IP, "8088") + "/ari",
		Username: astconf.ARIUser, Password: s.pbx.Config.System.ARIPassword,
		MinBackoff: 100 * time.Millisecond, MaxBackoff: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	journal := calling.NewJournal(s.db)
	s.svc, err = pbx.New(pbx.Options{
		ConfigDir: dir, Source: &storeSource{base: s.base, calls: s.calls, allowed: []string{sim.IP()}},
		Link: syncLink{Client: client, dir: dir, ast: s.pbx.Asterisk}, Control: cliControl{dir: dir, ast: s.pbx.Asterisk},
		Directory: s.calls.Directory(), Routing: s.calls.Directory(), Features: s.calls.Features(), Journal: journal,
		RingTimeout: 45 * time.Second, Debounce: 100 * time.Millisecond,
		Tune: func(c *engine.Config) {
			c.EmergencyDialled = func(d engine.EmergencyDial) {
				if fn := s.emergencyDialled.Load(); fn != nil {
					(*fn)(d)
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.calls.OnChange(s.svc.Changed)
	s.calls.SetApply(func(ctx context.Context) error { _, err := s.svc.Apply(ctx); return err })
	runCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); journal.Run(runCtx) }()
	go func() { defer wg.Done(); s.calls.Directory().Run(runCtx) }()
	s.svc.Start(runCtx)
	t.Cleanup(func() {
		s.svc.Stop()
		stop()
		wg.Wait()
	})

	// The console with the API
	env := map[string]string{
		"NEOPBX_DATA_DIR": t.TempDir(), "NEOPBX_ASTERISK": "off", "NEOPBX_METRICS": "off", "NEOPBX_TIME_SYNC": "off",
		"NEOPBX_RATE_LIMIT_API": "100000", "NEOPBX_RATE_LIMIT_READ": "100000", "NEOPBX_RATE_LIMIT_WRITE": "100000",
		"NEOPBX_UPDATE_SOURCE": updatertest.New(t).Source().Base,
	}
	cfg, err := config.Load(func(k string) string { return env[k] }, nil)
	if err != nil {
		t.Fatal(err)
	}
	staticFiles, err := static.Files("")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.New(static.Sub(staticFiles, "lang"))
	if err := bundle.Load(); err != nil {
		t.Fatal(err)
	}
	ui, err := webui.New(webui.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The console with a phone system takes the engine's call flows, as
	// serve hands them over
	flows, err := callflows.New(s.db, secret)
	if err != nil {
		t.Fatal(err)
	}
	rt := &callflows.Runtime{Flows: flows}
	rt.Drafts = flows.DraftRunning
	flows.Runtime = rt
	srv, err := console.New(console.Options{Config: cfg, Store: s.db, Bus: events.NewBus(), I18n: bundle, WebUI: ui,
		Jobs: jobs.New(), Secret: secret, Version: "0.0.0", PBX: s.svc, Calling: s.calls, CallFlows: flows})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	t.Cleanup(func() { _ = hs.Close() })
	s.url = "http://" + ln.Addr().String()

	// The owner, and the setup job's token as neopbx-server api-token
	// create makes it (that command has its own test)
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		_, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "owner", SystemRole: "owner"}, time.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s.setup = s.token("setup", "trunk.edit", "trunk.view", "number.view", "server.config", "extension.view", "route.view")
	return s
}

// token makes a scoped API token of the owner.
func (s *realnetServer) token(name string, perms ...string) string {
	s.t.Helper()
	ctx := context.Background()
	a, _, err := authn.FindAccount(ctx, s.db, "owner")
	if err != nil {
		s.t.Fatal(err)
	}
	g, err := access.Load(ctx, s.db, a.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	full, _, err := admintoken.NewStore(s.db, nil).Create(ctx, admintoken.New{AccountID: a.ID, Name: name, Permissions: perms,
		ExpiresAt: time.Now().Add(24 * time.Hour), Holds: g.Permissions()})
	if err != nil {
		s.t.Fatal(err)
	}
	return full
}

// cli runs the command line as the setup job would over ssh: the address
// and the token from the environment, secrets on standard input.
func (s *realnetServer) cli(stdin string, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	env := map[string]string{pbxcli.EnvURL: s.url, pbxcli.EnvToken: s.setup}
	dir := s.t.TempDir()
	code := pbxcli.Main(args, &pbxcli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
		Getenv: func(k string) string { return env[k] }, UserConfigDir: func() (string, error) { return dir, nil },
		Terminal: func(any) bool { return false }, Version: "test",
	})
	return code, out.String(), errOut.String()
}

// settings writes the settings file the setup job writes, with the
// realnet token's file next to it.
func (s *realnetServer) settings(dir, trunkID string, cap int) string {
	s.t.Helper()
	tok := filepath.Join(dir, "token")
	if err := os.WriteFile(tok, []byte(s.token("realnet", "call.view", "device.edit", "extension.delete", "extension.edit",
		"extension.view", "number.edit", "number.view", "route.edit", "route.view", "server.config", "trunk.view", "trunk.edit")+"\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"url": s.url, "token_file": tok, "trunk_id": trunkID,
		"own_numbers": []string{realnetMain, realnetOther}, "allowed_numbers": []string{"+493023125020"},
		"call_number": realnetMain, "present_number": realnetOther, "daily_call_cap": cap,
		"sip_address": net.JoinHostPort(s.pbx.Asterisk.IP, "5060"), "phone_ip": s.pbx.Sandbox.IP,
	})
	p := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		s.t.Fatal(err)
	}
	return p
}

func checkOutcome(t *testing.T, res *realnet.Result, want string) {
	t.Helper()
	t.Logf("%s %s to %s\n%s", res.Mode, res.StartedAt, res.EndedAt, res.Summary())
	if res.Outcome != want {
		t.Fatalf("outcome %s, want %s:\n%s", res.Outcome, want, res.Summary())
	}
}

func TestRealnetSetupProbeAndSmokeAgainstTheSimulator(t *testing.T) {
	t.Parallel()
	password := "test-only-trunk-" + fmt.Sprint(time.Now().UnixNano())
	s := startRealnetServer(t, password)
	sim := s.pbx.Carrier
	ctx := context.Background()

	// 1. The setup job makes the trunk, the password on standard input
	// and nowhere on the command line. Its caller ID mode is a guess the
	// probe corrects.
	settings, _ := json.Marshal(map[string]any{
		"mode": "register", "host": sim.ProviderDomain(), "outbound_proxy": sim.IP(), "outbound_proxy_port": 5060,
		"username": realnetLogin, "auth_username": realnetLogin, "from_domain": sim.ProviderDomain(),
		"caller_id_mode": "from", "number_format": "e164",
	})
	// The settings hold the login, so they come on standard input too, the
	// line before the password
	args := []string{"trunks", "create", "--name", "Plusnet test", "--template", "generic", "--transport", "udp",
		"--numbers", realnetMain + "," + realnetOther, "--main-number", realnetMain,
		"--settings-stdin", "--password-stdin", "--value", "id"}
	code, out, errOut := s.cli(string(settings)+"\n"+password+"\n", args...)
	if code != 0 {
		t.Fatalf("trunks create: %d %s %s", code, out, errOut)
	}
	trunkID := strings.TrimSpace(out)
	for _, a := range args {
		if strings.Contains(a, password) || strings.Contains(a, realnetLogin) {
			t.Fatal("the password or the login is on the command line")
		}
	}
	reg, cancelReg := context.WithTimeout(ctx, 90*time.Second)
	defer cancelReg()
	if err := sim.WaitRegistered(reg, realnetLogin+"@"+sim.ProviderDomain()); err != nil {
		t.Fatalf("the trunk did not register through the proxy: %v", err)
	}
	// A new password through a file descriptor would work the same way;
	// here the update takes it on standard input again
	if code, out, errOut := s.cli(password+"\n", "trunks", "update", trunkID, "--password-stdin"); code != 0 {
		t.Fatalf("trunks update: %d %s %s", code, out, errOut)
	}

	dir := t.TempDir()
	path := s.settings(dir, trunkID, 10)
	loaded, err := realnet.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	opts := realnet.Options{Settings: loaded, Wait: 60 * time.Second}

	// 2. The probe finds the caller ID mode the provider takes and keeps
	// it. The provider calls the registered contact with the number in
	// P-Called-Party-ID, which the default place reads, so the first place
	// already works (#1308)
	probe := opts
	probe.Probe, probe.Apply = true, true
	res := realnet.Run(ctx, probe)
	checkOutcome(t, res, realnet.Passed)
	want := realnet.FoundSettings{CallerIDMode: "pai", NumberFormat: "national", InboundSource: "request_uri", Applied: true}
	if res.Found == nil || *res.Found != want {
		t.Fatalf("found %+v:\n%s", res.Found, res.Summary())
	}
	var tr struct {
		Settings map[string]any `json:"settings"`
	}
	if code, out, _ := s.cli("", "trunks", "show", trunkID, "--json"); code != 0 {
		t.Fatalf("trunks show: %d", code)
	} else {
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		json.Unmarshal([]byte(out), &env)
		json.Unmarshal(env.Data, &tr)
	}
	if tr.Settings["caller_id_mode"] != "pai" || tr.Settings["inbound_source"] != "request_uri" {
		t.Errorf("the trunk after the probe: %v", tr.Settings)
	}
	probeCalls := len(res.Attempts)

	// 3. The smoke run passes with them
	res = realnet.Run(ctx, opts)
	checkOutcome(t, res, realnet.Passed)
	names := map[string]string{}
	for _, c := range res.Checks {
		names[c.Name] = c.Outcome
	}
	for _, n := range []string{"registration", "emergency route for 110", "emergency route for 112", "route of the test call",
		"call", "audio to the calling phone", "audio to the called phone", "caller ID", "journal", "clean up"} {
		if names[n] != realnet.Passed {
			t.Errorf("check %q: %q\n%s", n, names[n], res.Summary())
		}
	}
	recs := waitRecords(t, s.pbx, placedCalls(probeCalls+1, ""))
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	var fromPBX []carriersim.Record
	for _, r := range recs {
		if r.Source == "pbx" {
			fromPBX = append(fromPBX, r)
		}
		if r.Emergency() {
			t.Errorf("the simulator saw an emergency call: %+v", r)
		}
		if dialled, _ := plan.Received(r.Number, numbering.FormatE164NoPlus); r.Source == "pbx" && dialled != realnetMain {
			t.Errorf("a call to another number: %+v", r)
		}
	}
	if len(fromPBX) != probeCalls+1 {
		t.Errorf("%d calls from NeoPBX, want %d", len(fromPBX), probeCalls+1)
	}
	if last := fromPBX[len(fromPBX)-1]; last.CallerID != "accepted" {
		t.Errorf("the smoke call's caller ID: %+v", last)
	}

	// 4. With the cap reached, a run refuses and dials nothing
	capped := s.settings(t.TempDir(), trunkID, 1)
	cs, err := realnet.LoadSettings(capped)
	if err != nil {
		t.Fatal(err)
	}
	counter := &realnet.Counter{Path: cs.CounterPath(), Cap: 1}
	if _, err := counter.Take(); err != nil {
		t.Fatal(err)
	}
	res = realnet.Run(ctx, realnet.Options{Settings: cs, Wait: 60 * time.Second})
	checkOutcome(t, res, realnet.Refused)

	// 5. Asked to dial a number off the list, a run refuses before it
	// does anything
	off := opts
	off.Call = "+493023125099"
	res = realnet.Run(ctx, off)
	checkOutcome(t, res, realnet.Refused)
	if len(res.Checks) != 1 {
		t.Errorf("a refused number got checks: %s", res.Summary())
	}
	n := 0
	for _, r := range waitRecords(t, s.pbx, placedCalls(probeCalls+1, "")) {
		if r.Source == "pbx" {
			n++
		}
	}
	if n != probeCalls+1 {
		t.Errorf("the refused runs dialled: %d calls from NeoPBX", n)
	}

	// 6. Nothing of the test is left: extensions, rules, DID destinations
	var left struct {
		Data struct {
			Total int `json:"total"`
		} `json:"data"`
	}
	for _, list := range [][]string{{"extensions", "list"}, {"call-rules", "list-outbound"}} {
		code, out, errOut := s.cli("", append(list, "--json")...)
		if code != 0 {
			t.Logf("%v: %d %s", list, code, errOut)
			continue
		}
		json.Unmarshal([]byte(out), &left)
		if left.Data.Total != 0 {
			t.Errorf("%v: %d left after the runs", list, left.Data.Total)
		}
	}

	// 7. The password is in no log, no answer, no audit entry and no file
	// the runs wrote
	searched := map[string]string{"the process log": s.log.String(), "the command line's output": out + errOut}
	for _, d := range []string{dir, filepath.Dir(capped)} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(d, e.Name()))
			searched[filepath.Join(d, e.Name())] = string(b)
		}
	}
	rows, err := s.db.Query(ctx, `SELECT action, details FROM audit_log`)
	if err != nil {
		t.Fatal(err)
	}
	var audit strings.Builder
	for rows.Next() {
		var action, details string
		if err := rows.Scan(&action, &details); err != nil {
			t.Fatal(err)
		}
		audit.WriteString(action + " " + details + "\n")
	}
	rows.Close()
	searched["the audit log"] = audit.String()
	if !strings.Contains(audit.String(), "trunk.created") {
		t.Errorf("no audit entry for the trunk:\n%s", audit.String())
	}
	for _, f := range []string{"messages", "full.log", "carrier.log"} {
		for _, a := range []*sandbox.Asterisk{s.pbx.Asterisk, sim.Asterisk()} {
			if text, err := a.ReadFile(ctx, filepath.Join(sandbox.LogDir, f)); err == nil {
				searched[a.Name+":"+f] = text
			}
		}
	}
	for where, text := range searched {
		if strings.Contains(text, password) {
			t.Errorf("the password is in %s", where)
		}
	}
	for _, where := range []string{"the process log", "the command line's output", "the audit log"} {
		if strings.Contains(searched[where], realnetLogin) {
			t.Errorf("the login is in %s", where)
		}
	}
	// The result file holds neither the login nor the provider's hosts nor
	// a whole number
	result, _ := os.ReadFile(loaded.ResultPath())
	for _, leak := range []string{realnetLogin, sim.ProviderDomain(), sim.IP(), "23125010", "23125011"} {
		if strings.Contains(string(result), leak) {
			t.Errorf("the result file holds %q:\n%s", leak, result)
		}
	}
}

// TestRealnetProbeStepsPastPlacesWithoutTheNumber (#1345): a provider that
// calls with digits of its own (an account number) in the request, and so
// in To, and the number only in P-Called-Party-ID. The default place reads
// those digits, which are no number of the trunk, and To holds the same:
// the probe must step past both and keep the header.
func TestRealnetProbeStepsPastPlacesWithoutTheNumber(t *testing.T) {
	t.Parallel()
	password := "test-only-trunk-" + fmt.Sprint(time.Now().UnixNano())
	s := startRealnetServer(t, password, func(p *carriersim.ProviderTrunk) { p.RequestUser = "4711" })
	sim := s.pbx.Carrier
	ctx := context.Background()

	settings, _ := json.Marshal(map[string]any{
		"mode": "register", "host": sim.ProviderDomain(), "outbound_proxy": sim.IP(), "outbound_proxy_port": 5060,
		"username": realnetLogin, "auth_username": realnetLogin, "from_domain": sim.ProviderDomain(),
		"caller_id_mode": "pai", "number_format": "national",
	})
	args := []string{"trunks", "create", "--name", "Plusnet digits", "--template", "generic", "--transport", "udp",
		"--numbers", realnetMain + "," + realnetOther, "--main-number", realnetMain,
		"--settings-stdin", "--password-stdin", "--value", "id"}
	code, out, errOut := s.cli(string(settings)+"\n"+password+"\n", args...)
	if code != 0 {
		t.Fatalf("trunks create: %d %s %s", code, out, errOut)
	}
	trunkID := strings.TrimSpace(out)
	reg, cancelReg := context.WithTimeout(ctx, 90*time.Second)
	defer cancelReg()
	if err := sim.WaitRegistered(reg, realnetLogin+"@"+sim.ProviderDomain()); err != nil {
		t.Fatalf("the trunk did not register through the proxy: %v", err)
	}

	loaded, err := realnet.LoadSettings(s.settings(t.TempDir(), trunkID, 10))
	if err != nil {
		t.Fatal(err)
	}
	res := realnet.Run(ctx, realnet.Options{Settings: loaded, Wait: 60 * time.Second, Probe: true, Apply: true})
	checkOutcome(t, res, realnet.Passed)
	want := realnet.FoundSettings{CallerIDMode: "pai", NumberFormat: "national", InboundSource: "header", InboundHeader: "P-Called-Party-ID", Applied: true}
	if res.Found == nil || *res.Found != want {
		t.Fatalf("found %+v:\n%s", res.Found, res.Summary())
	}
	// The places before the header were tried and carried no number of
	// the trunk.
	tried := map[string]bool{}
	for _, a := range res.Attempts {
		if a.InboundSource != "header" {
			if a.NumberArrived {
				t.Errorf("the number arrived at %s: %+v", a.InboundSource, a)
			}
			tried[a.InboundSource] = true
		}
	}
	if !tried["request_uri"] || !tried["to"] {
		t.Errorf("the probe did not step through the places before the header:\n%s", res.Summary())
	}
}
