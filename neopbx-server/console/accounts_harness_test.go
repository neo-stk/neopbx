package console

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

func init() {
	auth.UseTestCost()
	backup.UseTestCost()
}

// clock is a clock the tests move.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// server is the console with the sign-in part on a migrated database,
// the real language files and a clock the test moves.
type server struct {
	t     *testing.T
	srv   *Server
	db    *store.DB
	clock *clock
}

// eachDB runs fn on SQLite and, with NEOPBX_TEST_POSTGRES_DSN, PostgreSQL.
func eachDB(t *testing.T, fn func(t *testing.T, db *store.DB)) {
	storetest.EachMigrated(t, fn)
}

func newServer(t *testing.T, db *store.DB, env map[string]string) *server {
	t.Helper()
	return newServerWith(t, db, env, nil)
}

func testServerConfig(t *testing.T, env map[string]string) *config.Config {
	t.Helper()
	if env["NEOPBX_UPDATE_SOURCE"] == "" {
		env["NEOPBX_UPDATE_SOURCE"] = updatertest.New(t).Source().Base
	}
	cfg, err := config.Load(func(key string) string { return env[key] }, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// newServerWith is newServer with a last say over the options.
func newServerWith(t *testing.T, db *store.DB, env map[string]string, edit func(*Options)) *server {
	t.Helper()
	all := map[string]string{
		"NEOPBX_DATA_DIR":         t.TempDir(),
		"NEOPBX_RATE_LIMIT_API":   "100000",
		"NEOPBX_RATE_LIMIT_READ":  "100000",
		"NEOPBX_RATE_LIMIT_WRITE": "100000",
		"NEOPBX_RATE_LIMIT_LOGIN": "100000",
		"NEOPBX_METRICS":          "off",
	}
	for k, v := range env {
		all[k] = v
	}
	cfg := testServerConfig(t, all)
	bundle := consoleLanguages(t).Copy()
	c := &clock{t: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)}
	o := Options{
		Config: cfg, Store: db, Bus: events.NewBus(), I18n: bundle,
		WebUI: webui.NewFS(fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}, false),
		Jobs:  jobs.New(), Secret: "a-test-secret-of-length", Version: "9.9.9", Now: c.Now,
	}
	o.Pictures = pictures.New(db, c.Now)
	// A picture still being taken ends before the database closes
	t.Cleanup(o.Pictures.Wait)
	if edit != nil {
		edit(&o)
	}
	engineFlows(t, &o)
	srv, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return &server{t: t, srv: srv, db: db, clock: c}
}

// client is a browser or a script: it keeps cookies, fetches the CSRF
// token before each write, and comes from its own address.
type client struct {
	s       *server
	t       *testing.T
	cookies map[string]*http.Cookie
	ip      string
	bearer  string
	headers map[string]string
	// noCSRF sends writes without fetching a token
	noCSRF bool
	// ownStepUp leaves the step-up that making an API token takes to the
	// test; otherwise do sees to it
	ownStepUp bool
	https     bool
	// deadline ends each request's context after this long, so a request
	// that waits on a lock fails instead of holding the test (0: none)
	deadline time.Duration
	// hangUp ends each request's context with the first statement after
	// the audit entry of its change, as a caller does that closes the
	// connection without waiting for the answer
	hangUp bool
	// ctx is the context of each request, for a caller that leaves at a
	// moment of the test's choosing (nil: one that stays)
	ctx context.Context
}

func (s *server) client(ip string) *client {
	return &client{s: s, t: s.t, cookies: map[string]*http.Cookie{}, ip: ip, headers: map[string]string{}}
}

// answer is a decoded answer.
type answer struct {
	status int
	header http.Header
	body   map[string]any
	raw    []byte
}

func (a answer) code() string {
	c, _ := a.body["code"].(string)
	return c
}

// errText is the refusal's sentence.
func (a answer) errText() string {
	e, _ := a.body["error"].(string)
	return e
}

func (a answer) data() map[string]any {
	d, _ := a.body["data"].(map[string]any)
	return d
}

func (a answer) items() []any {
	l, _ := a.data()["items"].([]any)
	return l
}

func (c *client) send(method, path string, body any, csrfToken string) answer {
	c.t.Helper()
	var rd io.Reader
	if raw, ok := body.([]byte); ok {
		rd = bytes.NewReader(raw)
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	target := path
	if c.https {
		target = "https://pbx.example" + path
	}
	r := httptest.NewRequest(method, target, rd)
	if c.ctx != nil {
		r = r.WithContext(c.ctx)
	}
	if c.deadline > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), c.deadline)
		defer cancel()
		r = r.WithContext(ctx)
	}
	r.RemoteAddr = net.JoinHostPort(c.ip, "40000")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, ck := range c.cookies {
		r.AddCookie(ck)
	}
	if csrfToken != "" {
		r.Header.Set("X-CSRF-Token", csrfToken)
	}
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	for k, v := range c.headers {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	if c.hangUp {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		r = r.WithContext(ctx)
		var written atomic.Bool
		defer c.s.db.SetQueryHook(func(_ context.Context, query string) {
			if written.Load() {
				cancel()
			}
			if strings.HasPrefix(query, "INSERT INTO audit_log") {
				written.Store(true)
			}
		})()
	}
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	for _, ck := range res.Cookies() {
		if ck.MaxAge < 0 || ck.Value == "" {
			delete(c.cookies, ck.Name)
		} else {
			c.cookies[ck.Name] = ck
		}
	}
	raw, _ := io.ReadAll(res.Body)
	if res.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err == nil {
			raw, _ = io.ReadAll(zr)
		}
	}
	out := answer{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

// token fetches the CSRF token for the next write.
func (c *client) token() string {
	a := c.send("GET", "/api/auth/state", nil, "")
	tok, _ := a.data()["csrf_token"].(string)
	return tok
}

// do sends a request; a write gets the CSRF token first unless the client
// uses a bearer token.
func (c *client) do(method, path string, body any) answer {
	c.t.Helper()
	tok := ""
	if method != "GET" && method != "HEAD" && c.bearer == "" && !c.noCSRF {
		tok = c.token()
	}
	if method == "POST" && path == "/api/tokens" && c.bearer == "" && !c.ownStepUp {
		defer c.steppedUp()()
	}
	return c.send(method, path, body, tok)
}

// steppedUp gives the client's session a step-up for one request, by any
// clock the server has, and answers what puts back the one it had: many
// tests need an API token and are not about how it is made.
func (c *client) steppedUp() func() {
	c.t.Helper()
	ck := c.cookies[session.CookieName]
	if ck == nil {
		return func() {}
	}
	ctx, hash := context.Background(), auth.HashToken(ck.Value)
	var before sql.NullString
	if err := c.s.db.QueryRow(ctx, `SELECT step_up_at FROM sessions WHERE token_hash = ?`, hash).Scan(&before); errors.Is(err, sql.ErrNoRows) {
		return func() {}
	} else if err != nil {
		c.t.Fatal(err)
	}
	set := func(at any) {
		if _, err := c.s.db.Exec(ctx, `UPDATE sessions SET step_up_at = ? WHERE token_hash = ?`, at, hash); err != nil {
			c.t.Fatal(err)
		}
	}
	set(store.TimeValue(time.Date(2999, 1, 1, 0, 0, 0, 0, time.UTC)))
	return func() { set(before) }
}

// want fails the test when the answer's status is not status.
func (a answer) want(t *testing.T, status int, what string) answer {
	t.Helper()
	if a.status != status {
		t.Fatalf("%s: %d %s, want %d", what, a.status, a.raw, status)
	}
	return a
}

const ownerPassword = "owner-password-1"

// setup runs the first-run setup and returns the owner's signed-in client.
func (s *server) setup() *client {
	s.t.Helper()
	c := s.client("192.0.2.10")
	c.do("POST", "/api/setup", map[string]any{"username": "olivia", "password": ownerPassword, "first_name": "Olivia", "department_name": "Head office"}).
		want(s.t, 201, "setup")
	return c
}

// addUser makes an account through the API and returns its id.
func (s *server) addUser(by *client, username, department, role string) string {
	s.t.Helper()
	body := map[string]any{"username": username, "password": username + "-password", "role": role}
	if department != "" {
		body["department_id"] = department
	}
	a := by.do("POST", "/api/users", body).want(s.t, 201, "add "+username)
	return a.data()["user"].(map[string]any)["id"].(string)
}

// login signs in from a new client.
func (s *server) login(username, password, ip string) *client {
	s.t.Helper()
	c := s.client(ip)
	c.do("POST", "/api/auth/login", map[string]any{"username": username, "password": password}).want(s.t, 200, "login "+username)
	return c
}

// department makes a department and returns its id.
func (s *server) department(by *client, name string) string {
	s.t.Helper()
	return by.do("POST", "/api/departments", map[string]any{"name": name}).want(s.t, 201, "department "+name).data()["id"].(string)
}

// stepUp proves the password again.
func (c *client) stepUp(password string) {
	c.t.Helper()
	c.do("POST", "/api/auth/step-up", map[string]any{"password": password}).want(c.t, 200, "step-up")
}

func defaultDepartment(t *testing.T, owner *client) string {
	t.Helper()
	for _, d := range owner.do("GET", "/api/departments", nil).want(t, 200, "departments").items() {
		m := d.(map[string]any)
		if m["is_default"] == true {
			return m["id"].(string)
		}
	}
	t.Fatal("no default department")
	return ""
}

func hasPrefix(s, p string) bool { return strings.HasPrefix(s, p) }

// langFiles are the console's language files, read once for the whole
// package: parsing all of them takes most of a second, and every test
// server gets a copy with a default language of its own.
var langFiles struct {
	once   sync.Once
	bundle *i18n.Bundle
	err    error
}

func consoleLanguages(t *testing.T) *i18n.Bundle {
	t.Helper()
	langFiles.once.Do(func() {
		langFiles.bundle = i18n.New(os.DirFS("static/files/lang"))
		langFiles.err = langFiles.bundle.Load()
	})
	if langFiles.err != nil {
		t.Fatal(langFiles.err)
	}
	return langFiles.bundle
}

// engineFlows gives a console with a phone system the call flow store the
// engine would run flows from, as serve does.
func engineFlows(t *testing.T, o *Options) {
	t.Helper()
	if o.PBX == nil || o.CallFlows != nil {
		return
	}
	flows, err := callflows.New(o.Store, o.Secret)
	if err != nil {
		t.Fatal(err)
	}
	rt := &callflows.Runtime{Flows: flows}
	rt.Drafts = flows.DraftRunning
	flows.Runtime = rt
	o.CallFlows = flows
}
