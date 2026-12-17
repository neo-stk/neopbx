package console

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// pbxLink is the fake Asterisk as the link: connected from the start.
type pbxLink struct {
	*fake.Fake
	out chan asterisk.Event
}

func (l *pbxLink) Events() <-chan asterisk.Event { return l.out }

func (l *pbxLink) Run(ctx context.Context) error {
	select {
	case l.out <- asterisk.ConnectionRestored{}:
	case <-ctx.Done():
	}
	<-ctx.Done()
	return nil
}

func (l *pbxLink) Info(context.Context) (ari.Info, error) {
	return ari.Info{Version: "24.0.0", StartedAt: time.Now().Add(time.Hour)}, nil
}

// pbxControl is Asterisk's remote console, up or not.
type pbxControl struct {
	mu   sync.Mutex
	down bool
	sent []string
}

func (c *pbxControl) Command(_ context.Context, cmd string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return "", fmt.Errorf("%w: test", pbx.ErrNotRunning)
	}
	c.sent = append(c.sent, cmd)
	return "", nil
}

func (c *pbxControl) Send(ctx context.Context, command string) error {
	_, err := c.Command(ctx, command)
	return err
}

// pbxSource gives the server's default model, with an external address
// the test can set.
type pbxSource struct {
	mu       sync.Mutex
	dir      string
	external string
}

func (s *pbxSource) Model(context.Context) (pbx.Model, error) {
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx", "NEOPBX_ASTERISK_CONFIG_DIR": s.dir}[k]
	}, nil)
	if err != nil {
		return pbx.Model{}, err
	}
	s.mu.Lock()
	cfg.ExternalAddress = s.external
	s.mu.Unlock()
	return pbx.Model{Asterisk: pbx.SystemConfig(cfg, "test-only-ari-password-0123456789", pbx.Modules())}, nil
}

// newPBXService starts the link on the fake Asterisk with a temp folder.
func newPBXService(t *testing.T) (*pbx.Service, *pbxControl, *pbxSource) {
	t.Helper()
	dir := t.TempDir()
	src := &pbxSource{dir: dir}
	control := &pbxControl{}
	svc, err := pbx.New(pbx.Options{
		ConfigDir: dir, Source: src, Control: control,
		Link: &pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	return svc, control, src
}

// newPBXServer is the console with the sign-in part and the link (nil
// for NEOPBX_ASTERISK off).
func newPBXServer(t *testing.T, svc *pbx.Service) *server {
	t.Helper()
	return newServerWith(t, storetest.Migrated(t), nil, func(o *Options) { o.PBX = svc })
}

type pbxHarness struct {
	*harness
}

// call sends a request from addr, a write with a bearer header so the
// CSRF gate lets it through.
func (h *pbxHarness) call(method, target, body, addr string, headers map[string]string) (*http.Response, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, target, rd)
	r.RemoteAddr = addr
	if method != http.MethodGet {
		r.Header.Set("Authorization", "Bearer test")
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, r)
	res := rec.Result()
	return res, decode(h.t, res)
}

const local, remote = "127.0.0.1:40000", "192.0.2.10:40000"

var pbxRoutes = []struct {
	method, path string
	body         any
}{
	{"GET", "/api/pbx/status", nil},
	{"POST", "/api/pbx/apply", nil},
	{"POST", "/api/pbx/restart", map[string]any{"when": "idle"}},
}

// Only a signed-in account with server.config gets in, from this machine
// too.
func TestPBXRoutesNeedServerConfig(t *testing.T) {
	svc, _, _ := newPBXService(t)
	s := newPBXServer(t, svc)
	owner := s.setup()
	s.addUser(owner, "ursula", defaultDepartment(t, owner), "user")
	user := s.login("ursula", "ursula-password", "192.0.2.11")
	for _, ip := range []string{"127.0.0.1", "::1"} {
		anon := s.client(ip)
		for _, c := range pbxRoutes {
			if a := anon.do(c.method, c.path, c.body); a.status != 401 || a.code() != "session_required" {
				t.Errorf("%s %s without a sign-in from %s: %d %s", c.method, c.path, ip, a.status, a.raw)
			}
		}
	}
	for _, c := range pbxRoutes {
		if a := user.do(c.method, c.path, c.body); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("%s %s as a user: %d %s", c.method, c.path, a.status, a.raw)
		}
		if a := owner.do(c.method, c.path, c.body); a.status >= 300 {
			t.Errorf("%s %s as the owner: %d %s", c.method, c.path, a.status, a.raw)
		}
	}
}

func TestPBXRoutesWithAnAccountSystemNeedThePermission(t *testing.T) {
	var asked []string
	seams := Seams{
		Identify: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Test-User") != "" {
					kit.SetIdentity(r, &kit.Identity{UserID: 1, Username: r.Header.Get("X-Test-User")})
				}
				next.ServeHTTP(w, r)
			})
		},
		Permitted: func(r *http.Request, p string) (bool, error) {
			asked = append(asked, p)
			return kit.Who(r).Username == "admin", nil
		},
	}
	svc, _, _ := newPBXService(t)
	h := &pbxHarness{harness: newHarnessWith(t, nil, seams, func(o *Options) { o.PBX = svc })}
	if res, _ := h.call("GET", "/api/pbx/status", "", local, nil); res.StatusCode != 401 {
		t.Errorf("this machine without a sign-in, accounts present: %d", res.StatusCode)
	}
	if res, got := h.call("GET", "/api/pbx/status", "", remote, map[string]string{"X-Test-User": "bob"}); res.StatusCode != 403 || got["code"] != "permission_denied" {
		t.Errorf("without the permission: %d %v", res.StatusCode, got)
	}
	if res, _ := h.call("GET", "/api/pbx/status", "", remote, map[string]string{"X-Test-User": "admin"}); res.StatusCode != 200 {
		t.Errorf("with the permission: %d", res.StatusCode)
	}
	if len(asked) == 0 || asked[0] != "server.config" {
		t.Errorf("asked for %v", asked)
	}
}

func TestPBXStatusApplyAndRestart(t *testing.T) {
	svc, control, src := newPBXService(t)
	s := newPBXServer(t, svc)
	owner := s.setup()
	var data map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for {
		a := owner.do("GET", "/api/pbx/status", nil)
		data = a.data()
		link, _ := data["link"].(map[string]any)
		cfg, _ := data["config"].(map[string]any)
		if link != nil && link["connected"] == true && cfg != nil && cfg["revision"] != nil && data["asterisk"] != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %d %s", a.status, a.raw)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cfg := data["config"].(map[string]any)
	if data["enabled"] != true || cfg["matches_disk"] != true || cfg["last_error"] != nil || data["asterisk"].(map[string]any)["version"] != "24.0.0" {
		t.Errorf("status %v", data)
	}
	anon := s.client("192.0.2.12")
	if a := anon.do("GET", "/api/health", nil); a.status != 200 || a.data()["asterisk"] != "connected" {
		t.Errorf("health %d %s", a.status, a.raw)
	}

	// A removed file is drift, and the apply writes it again.
	if err := os.Remove(filepath.Join(src.dir, "rtp.conf")); err != nil {
		t.Fatal(err)
	}
	drift := owner.do("GET", "/api/pbx/status", nil).data()["config"].(map[string]any)
	if drift["matches_disk"] != false || fmt.Sprint(drift["drift"]) != "[map[file:rtp.conf kind:missing]]" {
		t.Errorf("drift %v", drift)
	}
	if a := owner.do("POST", "/api/pbx/apply", nil); a.status != 200 || len(a.data()["changes"].([]any)) != 1 {
		t.Errorf("apply after a removal: %d %s", a.status, a.raw)
	}

	// An apply without a change changes nothing; a refused model answers
	// 422 and the status names the field.
	a := owner.do("POST", "/api/pbx/apply", nil)
	if d := a.data(); a.status != 200 || len(d["changes"].([]any)) != 0 || d["revision"] != cfg["revision"] {
		t.Errorf("apply %d %s", a.status, a.raw)
	}
	src.mu.Lock()
	src.external = "not a host"
	src.mu.Unlock()
	owner.headers["Accept-Language"] = "de"
	a = owner.do("POST", "/api/pbx/apply", nil)
	delete(owner.headers, "Accept-Language")
	if msg, _ := a.body["error"].(string); a.status != 422 || a.code() != "config_invalid" || !strings.Contains(msg, "gültige") {
		t.Errorf("a refused model: %d %s", a.status, a.raw)
	}
	last, _ := owner.do("GET", "/api/pbx/status", nil).data()["config"].(map[string]any)["last_error"].(map[string]any)
	if last == nil || last["code"] != "config_invalid" || !strings.Contains(last["detail"].(string), "system.external_address") || last["message"] == "" {
		t.Errorf("last error %v", last)
	}

	// Restart: the mode is checked, the command goes to the control
	// socket, a missing Asterisk answers 503.
	if a := owner.do("POST", "/api/pbx/restart", map[string]any{"when": "later"}); a.status != 400 || a.code() != "invalid_when" {
		t.Errorf("a wrong mode: %d %s", a.status, a.raw)
	}
	// "now" ends every call: a browser session proves the password first
	// (decision P26)
	if a := owner.do("POST", "/api/pbx/restart", map[string]any{"when": "now"}); a.status != 403 || a.code() != "step_up_required" {
		t.Errorf("now without a step-up: %d %s", a.status, a.raw)
	}
	owner.stepUp(ownerPassword)
	a = owner.do("POST", "/api/pbx/restart", map[string]any{"when": "now"})
	if d := a.data(); a.status != 202 || d["when"] != "now" || d["requested_at"] == nil {
		t.Errorf("restart %d %s", a.status, a.raw)
	}
	control.mu.Lock()
	sent := append([]string(nil), control.sent...)
	control.down = true
	control.mu.Unlock()
	if len(sent) == 0 || sent[len(sent)-1] != "core restart now" {
		t.Errorf("sent %v", sent)
	}
	if a := owner.do("POST", "/api/pbx/restart", map[string]any{"when": "idle"}); a.status != 503 || a.code() != "asterisk_not_running" {
		t.Errorf("without Asterisk: %d %s", a.status, a.raw)
	}
	if r := owner.do("GET", "/api/pbx/status", nil).data()["restart"].(map[string]any); r["scheduled"] != "now" {
		t.Errorf("restart status %v", r)
	}

	// Each change is in the audit log, with the owner as the actor.
	got := map[string]map[string]any{}
	for _, it := range owner.do("GET", "/api/audit-log?action=pbx.", nil).want(t, 200, "audit log").items() {
		e := it.(map[string]any)
		if e["actor_name"] != "olivia" {
			t.Errorf("audit entry by %v", e["actor_name"])
		}
		got[e["action"].(string)], _ = e["details"].(map[string]any)
	}
	if got["pbx.config_applied"]["files"] != float64(1) || got["pbx.config_apply_failed"]["error"] != "config_invalid" || got["pbx.restart_requested"]["when"] != "now" {
		t.Errorf("audit entries %v", got)
	}
}

// With NEOPBX_ASTERISK off the status says so and the writes refuse.
func TestPBXStatusWarnsAboutPrivateNATMedia(t *testing.T) {
	svc, _, src := newPBXService(t)
	owner := newPBXServer(t, svc).setup()
	for _, tc := range []struct {
		external string
		warning  any
	}{
		{"10.10.10.86", "Bei Anrufen außerhalb deiner lokalen Netze kann Asterisk weiterhin eine private Audio-Adresse ankündigen."},
		{"", nil},
	} {
		src.mu.Lock()
		src.external = tc.external
		src.mu.Unlock()
		owner.do("POST", "/api/pbx/apply", nil).want(t, 200, "apply")
		owner.headers["Accept-Language"] = "de"
		cfg := owner.do("GET", "/api/pbx/status", nil).want(t, 200, "status").data()["config"].(map[string]any)
		if got, ok := cfg["nat_media_warning"]; !ok || got != tc.warning {
			t.Errorf("NAT warning with external address %q = %v, want %v", tc.external, got, tc.warning)
		}
	}
}

func TestPBXRoutesWithAsteriskOff(t *testing.T) {
	s := newPBXServer(t, nil)
	owner := s.setup()
	a := owner.do("GET", "/api/pbx/status", nil)
	if d := a.data(); a.status != 200 || d["enabled"] != false || d["link"] != nil || d["config"] != nil {
		t.Errorf("status %d %s", a.status, a.raw)
	}
	if a := s.client("192.0.2.12").do("GET", "/api/health", nil); a.data()["asterisk"] != "off" {
		t.Errorf("health %s", a.raw)
	}
	for _, c := range pbxRoutes[1:] {
		if a := owner.do(c.method, c.path, c.body); a.status != 409 || a.code() != "asterisk_off" || a.body["error"] != "This server runs without Asterisk." {
			t.Errorf("%s: %d %s", c.path, a.status, a.raw)
		}
	}
}

// An API token with server.config restarts at once without a step-up, so
// scripts and the command line keep working (decision P26).
func TestPBXRestartNowWithAToken(t *testing.T) {
	svc, control, _ := newPBXService(t)
	s := newPBXServer(t, svc)
	owner := s.setup()
	made := owner.do("POST", "/api/tokens", map[string]any{"name": "restarts", "permissions": []string{"server.config"}}).want(t, 201, "token").data()
	script := s.client("192.0.2.70")
	script.bearer = made["token"].(string)
	control.mu.Lock()
	before := len(control.sent)
	control.mu.Unlock()
	if a := script.do("POST", "/api/pbx/restart", map[string]any{"when": "now"}); a.status != 202 {
		t.Fatalf("token restart now: %d %s", a.status, a.raw)
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	// The service's own polls go on beside the request (#2280): the restart
	// is among what was sent after it, not always the last command
	if !slices.Contains(control.sent[before:], "core restart now") {
		t.Errorf("sent %v", control.sent)
	}
}
