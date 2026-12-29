package pbxcli

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// testToken has the shape of a NeoPBX token: npt_, an id of 12
// characters, _ and a secret of 40.
const testToken = "npt_" + "abcdefghjkmn" + "_" + "Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7Q7"

// testSecret is the part of testToken that must never be printed.
var testSecret = testToken[len("npt_abcdefghjkmn_"):]

// testTableJSON is a command table for the routes the server will have,
// so the engine's behaviour is tested apart from what main has today.
const testTableJSON = `{
  "groups": [
    {"name": "server", "summary": "The server itself."},
    {"name": "extensions", "summary": "Extensions and their devices."},
    {"name": "users", "summary": "The people who sign in."}
  ],
  "commands": [
    {"name": "server health", "summary": "Check the server.", "route": "GET /api/health", "public": true},
    {"name": "server info", "summary": "Show the server's version.", "route": "GET /api/server/info"},
    {"name": "extensions list", "summary": "List the extensions.", "route": "GET /api/extensions", "list": true, "permission": "extension.view",
     "columns": ["id", "number", "name"],
     "flags": [{"name": "search", "in": "query", "type": "string", "help": "only extensions whose number or name holds this"},
               {"name": "status", "in": "query", "type": "string", "enum": ["available", "away", "dnd"], "help": "only extensions in this status"}]},
    {"name": "extensions get", "summary": "Show one extension.", "route": "GET /api/extensions/{id}", "permission": "extension.view",
     "args": [{"name": "id", "help": "the extension's id"}]},
    {"name": "extensions update", "summary": "Change an extension.", "route": "PATCH /api/extensions/{id}", "permission": "extension.edit",
     "args": [{"name": "id", "help": "the extension's id"}],
     "flags": [{"name": "name", "in": "body", "type": "string", "help": "the name callers see"},
               {"name": "ring-seconds", "field": "ring_seconds", "in": "body", "type": "int", "help": "how long the devices ring"},
               {"name": "recording", "in": "body", "type": "bool", "help": "record every call"},
               {"name": "groups", "in": "body", "type": "list", "help": "the ring groups, by id"}]},
    {"name": "extensions delete", "summary": "Delete an extension.", "route": "DELETE /api/extensions/{id}", "permission": "extension.delete",
     "destructive": true, "args": [{"name": "id", "help": "the extension's id"}]},
    {"name": "extensions call", "summary": "Make the extension's phones call a number.", "route": "POST /api/extensions/{id}/call", "permission": "call.make",
     "exec": true, "args": [{"name": "id", "help": "the extension's id"}],
     "flags": [{"name": "to", "in": "body", "type": "string", "required": true, "help": "the number to call"}]},
    {"name": "extensions credentials", "summary": "Show the SIP login of an extension's device.", "route": "GET /api/extensions/{id}/credentials", "permission": "extension.secrets",
     "secrets": true, "args": [{"name": "id", "help": "the extension's id"}]},
    {"name": "users create", "summary": "Add a user.", "route": "POST /api/users", "permission": "user.edit", "changes_access": true,
     "flags": [{"name": "username", "in": "body", "type": "string", "required": true, "help": "the name to sign in with"},
               {"name": "role", "in": "body", "type": "string", "required": true, "help": "the role"},
               {"name": "password", "in": "body", "type": "string", "secret": true, "required": true, "help": "the first password"}]},
    {"name": "users rename", "summary": "Rename a user.", "route": "POST /api/users/{id}/rename", "permission": "user.edit",
     "args": [{"name": "id", "help": "the user's id"}],
     "flags": [{"name": "name", "in": "body", "type": "string", "required": true, "help": "the new display name"}]}
  ],
  "excluded": [
    {"route": "GET /api/i18n/strings/{code}", "reason": "The console's texts, which only the web app needs."}
  ]
}`

func testTable(t *testing.T) *Table {
	t.Helper()
	tab, err := Parse([]byte(testTableJSON))
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

// fakeServer answers like the NeoPBX API and keeps every request.
type fakeServer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []*http.Request
	body []string
	// answer gives the status and JSON for a request; nil answers 200
	// {"success":true,"data":{...}}
	answer func(r *http.Request) (int, string)
	// redirect is the Location of the answers, "" for none
	redirect string
}

func newFake(t *testing.T) *fakeServer {
	f := &fakeServer{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, r)
		f.body = append(f.body, string(b))
		f.mu.Unlock()
		status, body := 200, `{"success":true,"data":{"id":"x1","name":"Front desk"}}`
		if f.answer != nil {
			status, body = f.answer(r)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if f.redirect != "" {
			w.Header().Set("Location", f.redirect)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeServer) seen() []string {
	var out []string
	for _, r := range f.reqs {
		line := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			line += "?" + r.URL.RawQuery
		}
		out = append(out, line)
	}
	return out
}

// cliRun are the settings of one run of the command line in a test.
type cliRun struct {
	table    *Table
	env      map[string]string
	stdin    string
	terminal bool
	zone     *time.Location
	local    map[string]LocalCommand
	config   func() (string, error)
	openFD   func(int) (io.ReadCloser, error)
}

func (c cliRun) run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	dir := t.TempDir()
	e := &Env{
		Stdin: strings.NewReader(c.stdin), Stdout: &out, Stderr: &errOut,
		Getenv:        func(k string) string { return c.env[k] },
		UserConfigDir: func() (string, error) { return dir, nil },
		Terminal:      func(any) bool { return c.terminal },
		ReadSecret:    func() (string, error) { return strings.TrimSpace(c.stdin), nil },
		Version:       "test",
		Zone:          c.zone,
		Local:         c.local,
		OpenFD:        c.openFD,
	}
	if c.config != nil {
		e.UserConfigDir = c.config
	}
	tab := c.table
	if tab == nil {
		var err error
		if tab, err = Load(); err != nil {
			t.Fatal(err)
		}
	}
	code = run(tab, args, e)
	return code, out.String(), errOut.String()
}

// runTest runs the command line on the test table.
func runTest(t *testing.T, env map[string]string, stdin string, args ...string) (int, string, string) {
	t.Helper()
	return cliRun{table: testTable(t), env: env, stdin: stdin}.run(t, args...)
}

func envFor(f *fakeServer) map[string]string {
	return map[string]string{EnvURL: f.srv.URL, EnvToken: testToken}
}

func TestTheTableIsValidAndCoversItsGroups(t *testing.T) {
	tab, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(tab.Commands) == 0 {
		t.Fatal("no commands")
	}
	used := map[string]bool{}
	for _, c := range tab.Commands {
		used[c.Group()] = true
		text := c.Summary + c.Description
		if strings.Contains(text, "\u2014") || strings.Contains(text, " -- ") || strings.Contains(text, " \u00b7 ") {
			t.Errorf("%s: dashes or dots in the summary: %q", c.Name, c.Summary)
		}
		if !strings.HasSuffix(c.Summary, ".") {
			t.Errorf("%s: the summary is no sentence: %q", c.Name, c.Summary)
		}
	}
	for _, g := range tab.Groups {
		if !used[g.Name] {
			t.Errorf("group %s has no command", g.Name)
		}
	}
	// A broken table is refused
	for _, bad := range []string{
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x/{id}"}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x/{id}","args":[{"name":"other","help":"h"}]}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x","flags":[{"name":"url","in":"query","type":"string","help":"h"}]}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x","flags":[{"name":"limit","in":"query","type":"int","help":"h"}]}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x","flags":[{"name":"n","in":"body","type":"string","help":"h"}]}]}`,
		`{"groups":[],"commands":[{"name":"g a","summary":"s.","route":"GET /x"}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x"},{"name":"g a","summary":"s.","route":"GET /y"}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x","destructive":true}]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"POST /x","list":true}]}`,
		`{"groups":[{"name":"login","summary":"s"}],"commands":[]}`,
		`{"groups":[{"name":"g","summary":"s"}],"commands":[],"surprise":1}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse took %s", bad)
		}
	}
}

// Every command, argument and flag says what it is: --help, the reference
// and the MCP tools have no empty text.
func TestEveryCommandHasHelpText(t *testing.T) {
	for _, tab := range []*Table{mustLoad(t), testTable(t)} {
		for _, c := range tab.Commands {
			if strings.TrimSpace(c.Summary) == "" {
				t.Errorf("%s has no summary", c.Name)
			}
			for _, a := range c.Args {
				if strings.TrimSpace(a.Help) == "" {
					t.Errorf("%s <%s> has no help", c.Name, a.Name)
				}
			}
			for _, f := range c.Flags {
				if strings.TrimSpace(f.Help) == "" {
					t.Errorf("%s --%s has no help", c.Name, f.Name)
				}
			}
		}
		for _, g := range tab.Groups {
			if strings.TrimSpace(g.Summary) == "" {
				t.Errorf("group %s has no summary", g.Name)
			}
		}
	}
	for _, e := range mustLoad(t).Excluded {
		if len(strings.TrimSpace(e.Reason)) < 20 {
			t.Errorf("%s: the reason %q says too little", e.Route, e.Reason)
		}
	}
}

func mustLoad(t *testing.T) *Table {
	t.Helper()
	tab, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

func TestACommandBuildsItsRequest(t *testing.T) {
	f := newFake(t)
	env := envFor(f)
	code, _, stderr := runTest(t, env, "", "--json", "extensions", "list", "--search", "front desk", "--status", "away", "-q", "x=1")
	if code != 0 {
		t.Fatalf("extensions list: %d %s", code, stderr)
	}
	r := f.reqs[0]
	if r.Method != "GET" || r.URL.Path != "/api/extensions" || r.URL.Query().Get("search") != "front desk" || r.URL.Query().Get("status") != "away" || r.URL.Query().Get("x") != "1" {
		t.Errorf("request %s %s", r.Method, r.URL)
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken || r.Header.Get("Cookie") != "" || !strings.HasPrefix(r.Header.Get("User-Agent"), "neopbx-cli/") {
		t.Errorf("headers %v", r.Header)
	}
	// Path arguments are escaped, typed flags typed, -F takes JSON
	code, _, stderr = runTest(t, env, "", "extensions", "update", "a/b c", "--name", "Front desk", "--ring-seconds", "25", "--recording",
		"--groups", "g1, g2", "-F", "pinned=true", "-f", "note=ann")
	if code != 0 {
		t.Fatalf("extensions update: %d %s", code, stderr)
	}
	r = f.reqs[1]
	if r.Method != "PATCH" || r.URL.EscapedPath() != "/api/extensions/a%2Fb%20c" || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("request %s %s %s", r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type"))
	}
	var body map[string]any
	json.Unmarshal([]byte(f.body[1]), &body)
	groups, _ := body["groups"].([]any)
	if body["name"] != "Front desk" || body["ring_seconds"] != float64(25) || body["recording"] != true || body["pinned"] != true || body["note"] != "ann" || len(groups) != 2 || groups[1] != "g2" {
		t.Errorf("body %s", f.body[1])
	}
	// A write without fields sends no body
	if code, _, stderr := runTest(t, env, "", "extensions", "delete", "x1", "--yes"); code != 0 || f.body[2] != "" || f.reqs[2].Header.Get("Content-Type") != "" {
		t.Errorf("delete: %d %s, body %q", code, stderr, f.body[2])
	}
}

func TestMistakesAreUsageErrorsAndSendNothing(t *testing.T) {
	f := newFake(t)
	env := envFor(f)
	for _, args := range [][]string{
		{"extensions", "get"},                                   // missing argument
		{"extensions", "get", "1", "2"},                         // one too many
		{"extensions", "list", "--status", "maybe"},             // not in the enum
		{"extensions", "list", "--nope", "x"},                   // unknown flag
		{"extensons", "list"},                                   // unknown group
		{"extensions", "lst"},                                   // unknown action
		{"users", "create", "--username", "ann"},                // required flag missing
		{"extensions", "delete", "123"},                         // destructive without --yes, not on a terminal
		{"extensions", "list", "-F", "x=not json"},              // -F takes JSON
		{"extensions", "list", "--timeout", "never"},            // a duration
		{"extensions", "update", "1", "--ring-seconds", "soon"}, // an int flag
		{"extensions", "list", "--limit", "0"},                  // a page holds at least one row
		{"extensions", "list", "--offset", "-1"},                // no negative offset
		{"extensions", "get", "1", "--all"},                     // no list
		{"extensions", "list", "--json", "--value", "id"},
		{"extensions", "get", "1", "-f", "x=1"}, // a body for a read
	} {
		if code, _, stderr := runTest(t, env, "", args...); code != ExitUsage || stderr == "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	if len(f.reqs) != 0 {
		t.Errorf("%d requests were sent: %v", len(f.reqs), f.seen())
	}
	if code, _, stderr := runTest(t, env, "", "extensons", "list"); code != ExitUsage || !strings.Contains(stderr, `Did you mean "extensions"`) {
		t.Errorf("no suggestion: %s", stderr)
	}
}

// The exit status follows the HTTP status, and the sentence the server
// sent (in the account's language) is what the person reads, with its
// code for scripts.
func TestExitStatusesAndTheServersSentence(t *testing.T) {
	f := newFake(t)
	status := 200
	sentence := "Diese Nebenstelle gibt es nicht."
	f.answer = func(*http.Request) (int, string) {
		return status, `{"success":false,"error":"` + sentence + `","code":"extension_not_found"}`
	}
	env := envFor(f)
	for s, want := range map[int]int{401: ExitAuth, 403: ExitForbidden, 404: ExitNotFound, 400: ExitRejected, 409: ExitRejected, 413: ExitRejected,
		422: ExitRejected, 429: ExitRateLimited, 500: ExitServer, 503: ExitServer, 200: ExitFailed, 418: ExitFailed} {
		status = s
		code, stdout, stderr := runTest(t, env, "", "extensions", "get", "1")
		line := fmt.Sprintf("neopbx: %s (HTTP %d, extension_not_found)\n", sentence, s)
		if code != want || stderr != line || stdout != "" {
			t.Errorf("HTTP %d: exit %d, want %d; stderr %q, want %q", s, code, want, stderr, line)
		}
	}
	// --json also prints the whole answer on standard output
	status = 404
	if code, stdout, _ := runTest(t, env, "", "extensions", "get", "1", "--json"); code != ExitNotFound || !strings.Contains(stdout, `"code": "extension_not_found"`) {
		t.Errorf("--json of a refusal: %d %s", code, stdout)
	}
	// A text answer of a proxy is shown when it is short, its status when not
	f.answer = func(*http.Request) (int, string) { return 502, "<html>bad gateway</html>" }
	if code, _, stderr := runTest(t, env, "", "extensions", "get", "1"); code != ExitServer || !strings.Contains(stderr, "Bad Gateway (HTTP 502)") {
		t.Errorf("a proxy's page: %d %s", code, stderr)
	}
	// A redirect is not followed: the token could go elsewhere
	redirected := 0
	f.answer = func(r *http.Request) (int, string) {
		if r.URL.Path == "/elsewhere" {
			redirected++
			return 200, `{"success":true,"data":[]}`
		}
		return 302, `{}`
	}
	f.redirect = "/elsewhere"
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != ExitFailed || !strings.Contains(stderr, "redirect to /elsewhere") || redirected != 0 {
		t.Errorf("redirect: %d %s, followed %d times", code, stderr, redirected)
	}
	f.redirect = ""
	// Nobody there
	env[EnvURL] = "http://127.0.0.1:1"
	if code, _, _ := runTest(t, env, "", "extensions", "list"); code != ExitNetwork {
		t.Errorf("no server: %d", code)
	}
}

// The token never shows: not in output, errors, --verbose, config or whoami.
func TestTheTokenIsNeverPrinted(t *testing.T) {
	f := newFake(t)
	f.answer = func(r *http.Request) (int, string) {
		if r.URL.Path == currentTokenPath {
			return 200, `{"success":true,"data":{"api_token":{"id":"abcdef","name":"ci","full":true,"read_only":false,"expires_at":"2027-01-01T00:00:00.000Z"},"account":{"username":"ann","system_role":"system_admin","memberships":[]},"permissions":["extension.view"]}}`
		}
		return 401, `{"success":false,"error":"The API token is not valid.","code":"token_invalid"}`
	}
	env := envFor(f)
	for _, args := range [][]string{
		{"extensions", "list", "--verbose"}, {"whoami"}, {"whoami", "--json"}, {"config"}, {"config", "--json"}, {"extensions", "list", "--json"},
		{"api", "GET", "/api/x?token=" + "y", "--verbose"},
	} {
		_, stdout, stderr := runTest(t, env, "", args...)
		if strings.Contains(stdout+stderr, testSecret) {
			t.Errorf("%v printed the token:\n%s\n%s", args, stdout, stderr)
		}
	}
	if _, out, _ := runTest(t, env, "", "config"); !strings.Contains(out, "token: npt_abcdefghjkmn_…") || !strings.Contains(out, "token_from: "+EnvToken) {
		t.Errorf("config does not name the token's start and source:\n%s", out)
	}
}

// A token saved for one server never goes to another one.
func TestASavedTokenStaysWithItsServer(t *testing.T) {
	saved := newFake(t)
	other := newFake(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	if err := saveConfig(cfg, &Config{URL: saved.srv.URL, Token: testToken}); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(cfg)
		if info.Mode().Perm() != 0o600 {
			t.Errorf("config file mode %o", info.Mode().Perm())
		}
	}
	env := map[string]string{EnvConfig: cfg}
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != 0 || len(saved.reqs) != 1 || saved.reqs[0].Header.Get("Authorization") != "Bearer "+testToken {
		t.Fatalf("with the saved server: %d %s", code, stderr)
	}
	env[EnvURL] = other.srv.URL
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != ExitAuth || !strings.Contains(stderr, "belongs to") {
		t.Errorf("another server: %d %s", code, stderr)
	}
	if code, _, _ := runTest(t, env, "", "--url", other.srv.URL, "extensions", "list"); code != ExitAuth {
		t.Errorf("--url another server: %d", code)
	}
	// A public command goes to the other server, but without the token
	if code, _, stderr := runTest(t, env, "", "server", "health"); code != 0 || len(other.reqs) != 1 || other.reqs[0].Header.Get("Authorization") != "" {
		t.Errorf("a public command to another server: %d %s", code, stderr)
	}
	// With a token of its own the other server is fine
	env[EnvToken] = testToken
	if code, _, _ := runTest(t, env, "", "extensions", "list"); code != 0 || len(other.reqs) != 2 {
		t.Errorf("other server with its own token: %d, %d requests", code, len(other.reqs))
	}
}

// A config file others may read or that is not a file is refused before
// anything is sent, and login does not write into one.
func TestTheConfigFileMustBePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits mean nothing on Windows; private_windows_test.go checks the access list")
	}
	f := newFake(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	saveConfig(cfg, &Config{URL: f.srv.URL, Token: testToken})
	for _, mode := range []os.FileMode{0o644, 0o640, 0o602} {
		os.Chmod(cfg, mode)
		code, _, stderr := runTest(t, map[string]string{EnvConfig: cfg}, "", "extensions", "list")
		if code != ExitConfig || !strings.Contains(stderr, "chmod 600") || len(f.reqs) != 0 {
			t.Errorf("mode %o: %d %s, %d requests", mode, code, stderr, len(f.reqs))
		}
	}
	code, _, stderr := runTest(t, map[string]string{EnvConfig: cfg}, testToken+"\n", "login", "--url", f.srv.URL)
	if code != ExitConfig || !strings.Contains(stderr, "chmod 600") || len(f.reqs) != 0 {
		t.Errorf("login into an open config file: %d %s", code, stderr)
	}
	os.Chmod(cfg, 0o600)
	if code, _, stderr := runTest(t, map[string]string{EnvConfig: cfg}, "", "extensions", "list"); code != 0 {
		t.Errorf("mode 600: %d %s", code, stderr)
	}
	if code, _, _ := runTest(t, map[string]string{EnvConfig: t.TempDir()}, "", "extensions", "list"); code != ExitConfig {
		t.Errorf("a folder as the config file: %d", code)
	}
}

// The config file the command line writes passes its own check, and a
// file of another account is refused.
func TestTheSavedConfigPassesTheCheck(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.json")
	if err := saveConfig(cfg, &Config{URL: "https://pbx.example.com", Token: testToken}); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfig(cfg); err != nil || c.Token != testToken {
		t.Errorf("own config: %+v %v", c, err)
	}
	other := "/etc/passwd"
	if runtime.GOOS == "windows" {
		other = filepath.Join(os.Getenv("SystemRoot"), "System32", "kernel32.dll")
	}
	if os.Getuid() == 0 {
		t.Skip("root owns /etc/passwd")
	}
	if _, err := loadConfig(other); !errors.Is(err, ErrConfigOpen) {
		t.Errorf("%s as the config: %v", other, err)
	}
}

func TestPlainHTTPIsForThisMachineOnly(t *testing.T) {
	env := map[string]string{EnvURL: "http://pbx.example.com", EnvToken: testToken}
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != ExitUsage || !strings.Contains(stderr, "plain HTTP") {
		t.Errorf("plain HTTP to another machine: %d %s", code, stderr)
	}
	for _, bad := range []string{"pbx.example.com", "ftp://pbx", "https://user:pw@pbx.example.com", "https://pbx/?a=1"} {
		env[EnvURL] = bad
		if code, _, _ := runTest(t, env, "", "extensions", "list"); code != ExitUsage {
			t.Errorf("%q: exit %d", bad, code)
		}
	}
	env = map[string]string{EnvURL: "https://pbx.example.com", EnvToken: "ndt_" + strings.Repeat("A", 40)}
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != ExitAuth || !strings.Contains(stderr, "npt_") {
		t.Errorf("a token without npt_: %d %s", code, stderr)
	}
	if code, _, stderr := runTest(t, map[string]string{EnvURL: "https://pbx.example.com"}, "", "extensions", "list"); code != ExitAuth || !strings.Contains(stderr, "no API token") {
		t.Errorf("no token: %d %s", code, stderr)
	}
}

// A command for a public route runs without a token; one for a route that
// needs a sign-in does not.
func TestPublicCommandsNeedNoToken(t *testing.T) {
	f := newFake(t)
	f.answer = func(*http.Request) (int, string) {
		return 200, `{"success":true,"data":{"status":"ok","version":"0.0.7","store_reachable":true}}`
	}
	env := map[string]string{EnvURL: f.srv.URL}
	code, out, stderr := cliRun{env: env}.run(t, "server", "health")
	if code != 0 || !strings.Contains(out, "status: ok") || f.reqs[0].Header.Get("Authorization") != "" {
		t.Errorf("server health without a token: %d %q %s", code, out, stderr)
	}
	if code, _, _ := runTest(t, env, "", "server", "info"); code != ExitAuth || len(f.reqs) != 1 {
		t.Errorf("a command that needs a sign-in, without a token: %d", code)
	}
}

func tokenAnswer(r *http.Request) (int, string) {
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		return 401, `{"success":false,"error":"The API token is not valid.","code":"token_invalid"}`
	}
	return 200, `{"success":true,"data":{"api_token":{"id":"abcdef","name":"ci","full":false,"read_only":true,"expires_at":null},"account":{"username":"ann","system_role":"","memberships":[{"department_name":"Sales","role":"manager","role_label":"Manager"}]},"permissions":["extension.view"]}}`
}

// A role shows by its name, the key only when the server sends no name
// (#119).
func TestRolesShowTheirNamesAndFallBackToTheKey(t *testing.T) {
	var info tokenInfo
	if err := json.Unmarshal([]byte(`{"account":{"system_role":"system_admin","system_role_label":"System admin","memberships":[`+
		`{"department_name":"Sales","role":"manager","role_label":"Manager"},{"department_name":"Support","role":"night_shift","role_label":""}]}}`), &info); err != nil {
		t.Fatal(err)
	}
	if got, want := info.roles(), "System admin; Manager in Sales; night_shift in Support"; got != want {
		t.Errorf("roles = %q, want %q", got, want)
	}
}

func TestLoginChecksTheTokenAndSavesIt(t *testing.T) {
	f := newFake(t)
	f.srv.Close()
	f.srv = httptest.NewUnstartedServer(f.srv.Config.Handler)
	f.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	f.answer = tokenAnswer
	ca := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.srv.Certificate().Raw}), 0o600)
	cfg := filepath.Join(t.TempDir(), "neopbx", "config.json")
	env := map[string]string{EnvConfig: cfg}
	if code, _, stderr := runTest(t, env, "", "login", "--url", f.srv.URL, testToken); code != ExitUsage || !strings.Contains(stderr, "history") {
		t.Errorf("token as an argument: %d %s", code, stderr)
	}
	if code, _, stderr := runTest(t, env, "npt_wrongwrongwrong"+strings.Repeat("A", 30)+"\n", "login", "--url", f.srv.URL, "--ca-cert", ca); code != ExitAuth || !strings.Contains(stderr, "The API token is not valid. (HTTP 401, token_invalid)") {
		t.Errorf("wrong token: %d %s", code, stderr)
	}
	if _, err := os.Stat(cfg); err == nil {
		t.Error("a refused token was saved")
	}
	// The server's own certificate, trusted with --ca-cert and saved
	if code, _, stderr := runTest(t, env, testToken+"\n", "login", "--url", f.srv.URL); code != ExitNetwork || !strings.Contains(stderr, "certificate") {
		t.Errorf("a certificate nobody trusts: %d %s", code, stderr)
	}
	code, stdout, stderr := runTest(t, env, testToken+"\n", "login", "--url", f.srv.URL+"/", "--insecure", "--ca-cert", ca)
	if code != 0 || !strings.Contains(stdout, "Signed in to "+f.srv.URL+" as ann (Manager in Sales) with the token \"ci\" (npt_abcdef_…)") || !strings.Contains(stderr, "--insecure is not saved") || strings.Contains(stdout+stderr, testSecret) {
		t.Fatalf("login: %d %s %s", code, stdout, stderr)
	}
	last := f.reqs[len(f.reqs)-1]
	if last.URL.Path != currentTokenPath || last.Header.Get("Authorization") != "Bearer "+testToken {
		t.Errorf("login asked %s with %q", last.URL.Path, last.Header.Get("Authorization"))
	}
	saved, err := loadConfig(cfg)
	if err != nil || saved.Token != testToken || saved.URL != f.srv.URL || saved.CACert != ca {
		t.Errorf("saved %+v, %v", saved, err)
	}
	if b, _ := os.ReadFile(cfg); strings.Contains(string(b), "insecure") {
		t.Errorf("--insecure was saved: %s", b)
	}
	if info, _ := os.Stat(cfg); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", info.Mode().Perm())
	}
	// The saved certificate is used without --insecure; whoami reads the
	// token in use; logout --revoke revokes it, then forgets it
	if code, out, _ := runTest(t, env, "", "whoami"); code != 0 || !strings.Contains(out, "Access:      read only, limited to the token's permissions") || !strings.Contains(out, "from the config file") {
		t.Errorf("whoami: %d %s", code, out)
	}
	f.answer = func(r *http.Request) (int, string) {
		if r.Method == "DELETE" {
			return 200, `{"success":true}`
		}
		return tokenAnswer(r)
	}
	if code, out, stderr := runTest(t, env, "", "logout", "--revoke"); code != 0 || !strings.Contains(out, "Revoked the token") {
		t.Errorf("logout --revoke: %d %s %s", code, out, stderr)
	}
	if last := f.reqs[len(f.reqs)-1]; last.Method != "DELETE" || last.URL.Path != tokenPath+"abcdef" {
		t.Errorf("revoke sent %s %s", last.Method, last.URL.Path)
	}
	if saved, _ := loadConfig(cfg); saved.Token != "" || saved.URL != f.srv.URL {
		t.Errorf("after logout %+v", saved)
	}
	if code, out, _ := runTest(t, env, "", "logout"); code != 0 || !strings.Contains(out, "No token is saved") {
		t.Errorf("second logout: %d %s", code, out)
	}
}

// logout --revoke revokes the saved token on its own server, also when
// the environment names another server and token for the other commands.
func TestLogoutRevokesTheSavedTokenNotTheEnvironments(t *testing.T) {
	saved, other := newFake(t), newFake(t)
	saved.answer = func(r *http.Request) (int, string) {
		if r.Method == "DELETE" {
			return 200, `{"success":true}`
		}
		return tokenAnswer(r)
	}
	cfg := filepath.Join(t.TempDir(), "neopbx", "config.json")
	if err := saveConfig(cfg, &Config{URL: saved.srv.URL, Token: testToken}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{EnvConfig: cfg, EnvURL: other.srv.URL, EnvToken: "npt_otherotherot_" + strings.Repeat("B", 40)}
	if code, out, stderr := runTest(t, env, "", "logout", "--revoke"); code != 0 || !strings.Contains(out, "Revoked the token") {
		t.Errorf("logout --revoke: %d %s %s", code, out, stderr)
	}
	if len(other.reqs) != 0 {
		t.Errorf("the server of the environment got %v", other.seen())
	}
	if got := saved.seen(); len(got) != 2 || got[1] != "DELETE "+tokenPath+"abcdef" || saved.reqs[1].Header.Get("Authorization") != "Bearer "+testToken {
		t.Errorf("the saved server got %v", got)
	}
}

// A server that does not know the token route says so in words.
func TestLoginToAnUnknownServerSaysSo(t *testing.T) {
	f := newFake(t)
	f.answer = func(*http.Request) (int, string) { return 200, `{"success":true,"data":{"status":"ok"}}` }
	env := map[string]string{EnvConfig: filepath.Join(t.TempDir(), "config.json")}
	code, _, stderr := runTest(t, env, testToken+"\n", "login", "--url", f.srv.URL)
	if code != ExitFailed || !strings.Contains(stderr, "NeoPBX server with API tokens") {
		t.Errorf("login to a server without API tokens: %d %s", code, stderr)
	}
}

func TestSecretsComeFromStandardInput(t *testing.T) {
	f := newFake(t)
	code, _, stderr := runTest(t, envFor(f), "s3cret-Pass!\n", "users", "create", "--username", "ann", "--role", "user", "--password-stdin")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var body map[string]any
	json.Unmarshal([]byte(f.body[0]), &body)
	if body["password"] != "s3cret-Pass!" || body["username"] != "ann" || body["role"] != "user" {
		t.Errorf("body %s", f.body[0])
	}
	if code, _, stderr := runTest(t, envFor(f), "", "users", "create", "--username", "ann", "--role", "user", "--password-stdin"); code != ExitUsage || !strings.Contains(stderr, "nothing on standard input") {
		t.Errorf("empty standard input: %d %s", code, stderr)
	}
}

const extensionsPage = `{"success":true,"data":{"items":[{"id":"e1","number":"201","name":"Front desk","note":"line\nbreak"},{"id":"e2","number":"202","name":"Back office"}],"total":2,"limit":50,"offset":0}}`

func TestAnswersAreShownForPeople(t *testing.T) {
	f := newFake(t)
	f.answer = func(r *http.Request) (int, string) {
		switch {
		case r.URL.Path == "/api/extensions":
			return 200, extensionsPage
		case r.URL.Path == "/api/server/info":
			return 200, `{"success":true,"data":{"store":{"dialect":"sqlite","size_bytes":1500000},"version":"0.0.7"}}`
		}
		return 200, `{"success":true}`
	}
	env := envFor(f)
	_, out, _ := runTest(t, env, "", "extensions", "list")
	want := "ID  NUMBER  NAME\ne1  201     Front desk\ne2  202     Back office\n(2 rows)\n"
	if out != want {
		t.Errorf("table:\n%s\nwant:\n%s", out, want)
	}
	_, out, _ = runTest(t, env, "", "server", "info")
	if out != "store.dialect: sqlite\nstore.size_bytes: 1.5 MB\nversion: 0.0.7\n" {
		t.Errorf("record:\n%s", out)
	}
	_, out, _ = runTest(t, env, "", "users", "rename", "1", "--name", "Ann")
	if out != "Done.\n" {
		t.Errorf("write: %q", out)
	}
	_, out, _ = runTest(t, env, "", "--json", "server", "info")
	var v map[string]any
	if json.Unmarshal([]byte(out), &v) != nil || v["success"] != true || !strings.Contains(out, "\n  \"data\": {") {
		t.Errorf("--json: %s", out)
	}
	path := filepath.Join(t.TempDir(), "info.json")
	if code, out, stderr := runTest(t, env, "", "server", "info", "--output", path); code != 0 || out != "" || !strings.Contains(stderr, "Saved") {
		t.Errorf("--output: %d %q %q", code, out, stderr)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version":"0.0.7"`) {
		t.Errorf("--output wrote %q", b)
	}
}

// --value prints the fields as the server sent them, one line per row, a
// tab between fields, for scripts.
func TestValuePrintsPlainFieldsForScripts(t *testing.T) {
	f := newFake(t)
	f.answer = func(r *http.Request) (int, string) {
		if r.URL.Path == "/api/extensions" {
			return 200, extensionsPage
		}
		return 200, `{"success":true,"data":{"status":"ok","version":"0.0.7","size_bytes":1500000,"store":{"dialect":"sqlite"},"tags":["a","b"],"none":null}}`
	}
	env := envFor(f)
	for args, want := range map[string]string{
		"extensions list --value id":                  "e1\ne2\n",
		"extensions list --value number --value name": "201\tFront desk\n202\tBack office\n",
		"extensions list --value note":                "line break\n\n",
		"server info --value status":                  "ok\n",
		"server info --value size_bytes":              "1500000\n",
		"server info --value store.dialect":           "sqlite\n",
		"server info --value tags --value none":       "[\"a\",\"b\"]\t\n",
		"server info --value version --value status":  "0.0.7\tok\n",
	} {
		code, out, stderr := runTest(t, env, "", strings.Fields(args)...)
		if code != 0 || out != want {
			t.Errorf("%s: %d %q, want %q (%s)", args, code, out, want, stderr)
		}
	}
	if code, out, stderr := runTest(t, env, "", "server", "info", "--value", "nope"); code != ExitUsage || out != "" || !strings.Contains(stderr, `no field "nope"`) {
		t.Errorf("a field that is not there: %d %q %s", code, out, stderr)
	}
}

// --limit and --offset go to the server; --all reads page after page
// until the total, and the rows of all pages are shown together.
func TestListFlagsPageThroughTheList(t *testing.T) {
	f := newFake(t)
	const total = 7
	f.answer = func(r *http.Request) (int, string) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit == 0 {
			limit = 3 // the server's default
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var items []string
		for i := offset; i < total && i < offset+limit; i++ {
			items = append(items, fmt.Sprintf(`{"id":"e%d","number":"%d"}`, i+1, 201+i))
		}
		return 200, fmt.Sprintf(`{"success":true,"data":{"items":[%s],"total":%d,"limit":%d,"offset":%d}}`, strings.Join(items, ","), total, limit, offset)
	}
	env := envFor(f)
	code, out, _ := runTest(t, env, "", "extensions", "list", "--limit", "2", "--offset", "2")
	if code != 0 || f.seen()[0] != "GET /api/extensions?limit=2&offset=2" {
		t.Fatalf("--limit --offset: %d %v", code, f.seen())
	}
	if !strings.Contains(out, "e3") || !strings.Contains(out, "e4") || strings.Contains(out, "e5") || !strings.Contains(out, "Rows 3 to 4 of 7. --offset 4 shows the next ones, --all every row.") {
		t.Errorf("one page:\n%s", out)
	}
	f.reqs = nil
	code, out, _ = runTest(t, env, "", "extensions", "list", "--all", "--offset", "1", "--value", "id")
	if code != 0 || out != "e2\ne3\ne4\ne5\ne6\ne7\n" {
		t.Errorf("--all: %d %q", code, out)
	}
	if got := strings.Join(f.seen(), " "); got != "GET /api/extensions?offset=1 GET /api/extensions?offset=4" {
		t.Errorf("--all asked %s", got)
	}
	f.reqs = nil
	code, out, _ = runTest(t, env, "", "extensions", "list", "--all", "--limit", "5", "--json")
	var all struct {
		Data struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(out), &all) != nil || code != 0 || len(all.Data.Items) != 7 || all.Data.Total != 7 || len(f.reqs) != 2 {
		t.Errorf("--all --json: %d %s, %d requests", code, out, len(f.reqs))
	}
	// A page that fails stops the reading, with its exit status
	f.answer = func(r *http.Request) (int, string) {
		if r.URL.Query().Get("offset") != "" {
			return 500, `{"success":false,"error":"The database does not answer.","code":"store_unreachable"}`
		}
		return 200, `{"success":true,"data":{"items":[{"id":"e1"}],"total":2,"limit":1,"offset":0}}`
	}
	if code, out, stderr := runTest(t, env, "", "extensions", "list", "--all"); code != ExitServer || out != "" || !strings.Contains(stderr, "The database does not answer.") {
		t.Errorf("a failing page: %d %q %s", code, out, stderr)
	}
}

// A command that deletes asks first: without a terminal it needs --yes,
// on a terminal the person types yes. Nothing is sent before.
func TestDestructiveCommandsAskFirst(t *testing.T) {
	for _, tab := range []*Table{mustLoad(t), testTable(t)} {
		for _, c := range tab.Commands {
			if !c.Destructive {
				continue
			}
			f := newFake(t)
			args := append(strings.Fields(c.Name), make([]string, len(c.Args))...)
			for i := range c.Args {
				args[2+i] = "x1"
			}
			for _, fl := range c.Flags {
				if fl.Required {
					value := "1"
					if len(fl.Enum) > 0 {
						value = fl.Enum[0]
					}
					args = append(args, "--"+fl.Name, value)
				}
			}
			code, _, stderr := cliRun{table: tab, env: envFor(f)}.run(t, args...)
			if code != ExitUsage || !strings.Contains(stderr, "Add --yes") || len(f.reqs) != 0 {
				t.Errorf("%s without --yes: %d %s, %d requests", c.Name, code, stderr, len(f.reqs))
			}
			code, _, stderr = cliRun{table: tab, env: envFor(f), terminal: true, stdin: "no\n"}.run(t, args...)
			if code != ExitUsage || !strings.Contains(stderr, "Nothing was changed.") || len(f.reqs) != 0 {
				t.Errorf("%s, the person said no: %d %s", c.Name, code, stderr)
			}
			code, _, stderr = cliRun{table: tab, env: envFor(f), terminal: true, stdin: "yes\n"}.run(t, args...)
			if code != 0 || len(f.reqs) != 1 {
				t.Errorf("%s, the person said yes: %d %s", c.Name, code, stderr)
			}
			if code, _, stderr := (cliRun{table: tab, env: envFor(f)}).run(t, append(args, "--yes")...); code != 0 || len(f.reqs) != 2 {
				t.Errorf("%s --yes: %d %s", c.Name, code, stderr)
			}
		}
	}
}

func TestHelpOnEveryLevel(t *testing.T) {
	for _, tab := range []*Table{mustLoad(t), testTable(t)} {
		c := cliRun{table: tab}
		if code, out, _ := c.run(t, "--help"); code != 0 || !strings.Contains(out, "Exit statuses") || !strings.Contains(out, tab.Groups[0].Name) {
			t.Errorf("root help: %d", code)
		}
		if code, _, errOut := c.run(t); code != ExitUsage || !strings.Contains(errOut, "Usage") {
			t.Errorf("no arguments: %d", code)
		}
		for _, g := range tab.Groups {
			if code, out, _ := c.run(t, g.Name, "--help"); code != 0 || !strings.Contains(out, "Actions:") {
				t.Errorf("%s --help: %d", g.Name, code)
			}
		}
		for _, cmd := range tab.Commands {
			code, out, _ := c.run(t, append(strings.Fields(cmd.Name), "--help")...)
			if code != 0 || !strings.Contains(out, "Usage:") || !strings.Contains(out, cmd.Route) || !strings.Contains(out, cmd.Summary) {
				t.Errorf("%s --help: %d", cmd.Name, code)
			}
			for _, f := range cmd.Flags {
				if !strings.Contains(out, "--"+f.Name) {
					t.Errorf("%s --help lacks --%s", cmd.Name, f.Name)
				}
			}
			if cmd.List && !strings.Contains(out, "--all") {
				t.Errorf("%s --help lacks --all", cmd.Name)
			}
		}
		for _, m := range metaNames() {
			if code, out, _ := c.run(t, "help", m); code != 0 || !strings.Contains(out, "Usage") {
				t.Errorf("help %s: %d %q", m, code, out)
			}
			if code, out, _ := c.run(t, m, "--help"); m != "local" && (code != 0 || !strings.Contains(out, "Usage:")) {
				t.Errorf("%s --help: %d %q", m, code, out)
			}
		}
	}
	if code, out, _ := runTest(t, nil, "", "help", "users", "create"); code != 0 || !strings.Contains(out, "(--password-stdin | --password-fd N | --password PASSWORD)") || !strings.Contains(out, "Needs: the permission user.edit.") {
		t.Errorf("help users create: %d\n%s", code, out)
	}
	if code, out, _ := runTest(t, nil, "", "--version"); code != 0 || out != "neopbx test\n" {
		t.Errorf("--version: %d %q", code, out)
	}
}

func TestCompletionKnowsEveryLevel(t *testing.T) {
	tab := testTable(t)
	has := func(list []string, s string) bool { return contains(list, s) }
	if c := completions(tab, []string{"ext"}); !has(c, "extensions") || has(c, "users") {
		t.Errorf("groups: %v", c)
	}
	if c := completions(tab, []string{"lo"}); !has(c, "login") || !has(c, "logout") || !has(c, "local") {
		t.Errorf("commands of the command line: %v", c)
	}
	if c := completions(tab, []string{"extensions", "de"}); len(c) != 1 || c[0] != "delete" {
		t.Errorf("actions: %v", c)
	}
	if c := completions(tab, []string{"extensions", "list", "--st"}); !has(c, "--status") {
		t.Errorf("flags: %v", c)
	}
	if c := completions(tab, []string{"extensions", "list", "--"}); !has(c, "--all") || !has(c, "--limit") || !has(c, "--json") {
		t.Errorf("list and global flags: %v", c)
	}
	if c := completions(tab, []string{"extensions", "get", "--a"}); has(c, "--all") {
		t.Errorf("--all for a command without a list: %v", c)
	}
	if c := completions(tab, []string{"extensions", "list", "--status", ""}); len(c) != 3 || !has(c, "away") {
		t.Errorf("enum values: %v", c)
	}
	if c := completions(tab, []string{"users", "create", "--pass"}); !has(c, "--password-stdin") {
		t.Errorf("secret flags: %v", c)
	}
	if c := completions(tab, []string{"--url", "https://pbx", "ext"}); !has(c, "extensions") {
		t.Errorf("after a global flag with its value: %v", c)
	}
	if c := completions(tab, []string{"--url", "https://pbx", "extensions", ""}); !has(c, "list") {
		t.Errorf("actions after a global flag: %v", c)
	}
	// The real table: every group and every action completes
	real := mustLoad(t)
	for _, cmd := range real.Commands {
		if c := completions(real, []string{cmd.Group()[:2]}); !has(c, cmd.Group()) {
			t.Errorf("%s does not complete its group", cmd.Name)
		}
		if c := completions(real, []string{cmd.Group(), ""}); !has(c, cmd.Action()) {
			t.Errorf("%s does not complete", cmd.Name)
		}
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if code, out, _ := runTest(t, nil, "", "completion", shell); code != 0 || !strings.Contains(out, "neopbx __complete") {
			t.Errorf("completion %s: %d", shell, code)
		}
	}
	if code, _, _ := runTest(t, nil, "", "completion", "powershell"); code != ExitUsage {
		t.Errorf("completion powershell: %d", code)
	}
	if code, out, _ := runTest(t, nil, "", "__complete", "extensions", "li"); code != 0 || out != "list\n" {
		t.Errorf("__complete: %d %q", code, out)
	}
}

func TestLocalRunsTheServerCommands(t *testing.T) {
	var got []string
	local := map[string]LocalCommand{"migrate": {Usage: "migrate [--status]  bring the database to this release", Run: func(args []string, _ io.Reader, stdout, _ io.Writer) int {
		got = args
		fmt.Fprintln(stdout, "migrated")
		return 7
	}}}
	c := cliRun{table: testTable(t), local: local}
	if code, out, _ := c.run(t, "local", "migrate", "--status", "--help"); code != 7 || strings.Join(got, " ") != "--status --help" || out != "migrated\n" {
		t.Errorf("local migrate: %d %v %q", code, got, out)
	}
	if code, _, stderr := c.run(t, "local", "migrat"); code != ExitUsage || !strings.Contains(stderr, `Did you mean "migrate"`) {
		t.Errorf("unknown local command: %d %s", code, stderr)
	}
	if code, _, stderr := c.run(t, "local"); code != ExitUsage || !strings.Contains(stderr, "migrate [--status]") {
		t.Errorf("local alone: %d %s", code, stderr)
	}
}

// Server text never steers the terminal: control characters in a name or
// an error sentence are replaced, in tables, lines and JSON.
func TestControlCharactersNeverReachTheTerminal(t *testing.T) {
	f := newFake(t)
	evil := `evil\u001b]0;owned\u0007\u001b[2J\u009b31m\u007fname`
	raw := "evil\u009b31m\u007fname"
	f.answer = func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/api/extensions":
			return 200, `{"success":true,"data":{"items":[{"id":"1","name":"` + evil + `"}],"total":1}}`
		case "/api/server/info":
			return 200, `{"success":true,"data":{"note":"` + evil + `","raw":"` + raw + `","` + evil + `":1}}`
		}
		return 403, `{"success":false,"error":"` + evil + `","code":"x\u001b[1m"}`
	}
	env := envFor(f)
	clean := func(what, s string) {
		t.Helper()
		if strings.ContainsAny(s, "\x1b\x07\u009b\x7f") {
			t.Errorf("%s holds control characters: %q", what, s)
		}
		if !strings.Contains(s, "evil") {
			t.Errorf("%s lost the text: %q", what, s)
		}
	}
	_, out, _ := runTest(t, env, "", "extensions", "list")
	clean("table", out)
	_, out, _ = runTest(t, env, "", "extensions", "list", "--value", "name")
	clean("value", out)
	_, out, _ = runTest(t, env, "", "server", "info")
	clean("lines", out)
	_, out, _ = runTest(t, env, "", "--json", "server", "info")
	clean("JSON", out)
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Errorf("--json is no longer JSON: %v", err)
	} else if data, _ := v["data"].(map[string]any); data["raw"] != raw {
		t.Errorf("--json changed the values: %q", data["raw"])
	}
	_, _, stderr := runTest(t, env, "", "extensions", "get", "1")
	clean("error", stderr)
}

// "." and ".." are no arguments: a proxy that cleans paths would send
// the request to another route.
func TestDotArgumentsAreRefused(t *testing.T) {
	f := newFake(t)
	env := envFor(f)
	for _, bad := range []string{".", "..", "x/../y"} {
		if code, _, stderr := runTest(t, env, "", "extensions", "get", bad); code != ExitUsage || !strings.Contains(stderr, "cannot be") {
			t.Errorf("%q: %d %s", bad, code, stderr)
		}
	}
	if len(f.reqs) != 0 {
		t.Errorf("%d requests sent", len(f.reqs))
	}
	if code, _, _ := runTest(t, env, "", "extensions", "get", "a.b"); code != 0 || len(f.reqs) != 1 || f.reqs[0].URL.Path != "/api/extensions/a.b" {
		t.Errorf("a dot inside an id: %d", code)
	}
}

// A token from the environment or a flag goes only to an address from the
// environment or a flag: a config file (perhaps one someone else wrote)
// cannot send it elsewhere.
func TestATokenFromTheEnvironmentNeedsItsAddressToo(t *testing.T) {
	f := newFake(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	if err := saveConfig(cfg, &Config{URL: f.srv.URL}); err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte(testToken), 0o600)
	env := map[string]string{EnvConfig: cfg, EnvToken: testToken}
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != ExitUsage || !strings.Contains(stderr, EnvURL) {
		t.Errorf("%s with the config's address: %d %s", EnvToken, code, stderr)
	}
	if code, _, _ := runTest(t, map[string]string{EnvConfig: cfg}, "", "--token-file", tokenFile, "extensions", "list"); code != ExitUsage {
		t.Errorf("--token-file with the config's address: %d", code)
	}
	if len(f.reqs) != 0 {
		t.Errorf("the config's server got %d requests", len(f.reqs))
	}
	env[EnvURL] = f.srv.URL
	if code, _, stderr := runTest(t, env, "", "extensions", "list"); code != 0 {
		t.Errorf("both from the environment: %d %s", code, stderr)
	}
}

// --insecure says so, and a connection that is not checked goes past any
// proxy.
func TestInsecureSkipsTheProxy(t *testing.T) {
	for _, c := range []struct {
		direct bool
		proxy  bool
	}{{true, false}, {false, true}} {
		client, err := httpClient(&Env{}, false, c.direct, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		tr, _ := client.Transport.(*http.Transport)
		if tr == nil || (tr.Proxy != nil) != c.proxy {
			t.Errorf("direct %v: proxy set %v", c.direct, tr != nil && tr.Proxy != nil)
		}
	}
	f := newFake(t)
	if code, _, stderr := runTest(t, envFor(f), "", "extensions", "list", "--insecure"); code != 0 || !strings.Contains(stderr, "not checked") {
		t.Errorf("--insecure: %d %s", code, stderr)
	}
	if _, err := httpClient(&Env{}, false, false, filepath.Join(t.TempDir(), "none.pem"), 0); err == nil {
		t.Error("a CA file that is not there was taken")
	}
}

// With the address and the token given, a config folder that can't be
// found or read is no reason to stop; without a token it is named.
func TestAnAddressAndATokenGivenNeedNoConfigFolder(t *testing.T) {
	f := newFake(t)
	folder := func() (string, error) { return "", errors.New("neither $XDG_CONFIG_HOME nor $HOME are defined") }
	if code, _, stderr := (cliRun{table: testTable(t), env: envFor(f), config: folder}).run(t, "extensions", "list"); code != 0 {
		t.Errorf("address and token from the environment: %d %s", code, stderr)
	}
	if code, _, stderr := (cliRun{table: testTable(t), env: map[string]string{EnvURL: f.srv.URL}, config: folder}).run(t, "extensions", "list"); code != ExitConfig || !strings.Contains(stderr, EnvConfig) {
		t.Errorf("no token and no config folder: %d %s", code, stderr)
	}
}

// Tables and records show times in the zone of the machine with the zone
// named; --json and --value keep the server's text.
func TestTablesShowTimesInTheMachinesZone(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	f := newFake(t)
	f.answer = func(*http.Request) (int, string) {
		return 200, `{"success":true,"data":{"created_at":"2026-11-23T08:01:02.000Z","wait_seconds":7500,"duration_ms":8,"id":"12345"}}`
	}
	c := cliRun{table: testTable(t), env: envFor(f), zone: berlin}
	_, out, _ := c.run(t, "server", "info")
	for _, want := range []string{"created_at: 23 Nov 2026, 09:01 CET", "wait_seconds: 2 hrs 5 mins", "duration_ms: 8 ms", "id: 12345"} {
		if !strings.Contains(out, want) {
			t.Errorf("record lacks %q:\n%s", want, out)
		}
	}
	if _, out, _ := c.run(t, "server", "info", "--value", "created_at"); out != "2026-11-23T08:01:02.000Z\n" {
		t.Errorf("--value changed the time: %q", out)
	}
}

// The api command sends any request, with the token when there is one.
func TestAPISendsAnyRequest(t *testing.T) {
	f := newFake(t)
	code, _, stderr := runTest(t, envFor(f), "", "api", "post", "/api/extensions?dry_run=1", "-f", "number=203", "-F", "ring_seconds=20")
	if code != 0 || f.seen()[0] != "POST /api/extensions?dry_run=1" || f.body[0] != `{"number":"203","ring_seconds":20}` {
		t.Errorf("api post: %d %s %v %s", code, stderr, f.seen(), f.body)
	}
	for _, args := range [][]string{{"api", "GET"}, {"api", "FETCH", "/api/x"}, {"api", "GET", "https://elsewhere/api"}, {"api", "GET", "//elsewhere/api"}, {"api", "GET", "/api/x", "-f", "a=1"}} {
		if code, _, _ := runTest(t, envFor(f), "", args...); code != ExitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
}

func TestOIDCIconFileCommands(t *testing.T) {
	f := newFake(t)
	cli := cliRun{env: map[string]string{EnvURL: f.srv.URL, EnvToken: testToken}}
	path := filepath.Join(t.TempDir(), "icon.svg")
	icon := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	if err := os.WriteFile(path, icon, 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, err := cli.run(t, "oidc", "set-icon", "1", "--file", path); code != 0 {
		t.Fatalf("set icon: %d %s", code, err)
	}
	want := "PUT /api/settings/oidc/providers/1/icon"
	if got := f.seen(); len(got) != 1 || got[0] != want {
		t.Fatalf("requests: %v, want %s", got, want)
	}
	if got := f.reqs[0].Header.Get("Content-Type"); got != "application/octet-stream" || f.body[0] != string(icon) {
		t.Errorf("upload: %q, %q", got, f.body[0])
	}
	if code, _, _ := cli.run(t, "oidc", "set-icon", "1", "--file", path, "--field", "extra=value"); code != ExitUsage {
		t.Errorf("raw upload with a body field: %d", code)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/settings/oidc/providers/1/icon" {
			t.Errorf("download: %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write(icon)
	}))
	t.Cleanup(srv.Close)
	cli.env[EnvURL] = srv.URL
	out := filepath.Join(t.TempDir(), "downloaded.svg")
	if code, _, err := cli.run(t, "oidc", "icon", "1", "--output", out); code != 0 {
		t.Fatalf("download icon: %d %s", code, err)
	}
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, icon) {
		t.Errorf("downloaded %q (%v), want %q", got, err, icon)
	}
}

// calls make sends the number as typed, so the server's plan decides
// about every emergency form ("3651 +33 17", "#31# +49 112"), and the
// command line refuses none of them (P84, #1325).
func TestCallsMakeSendsEveryEmergencyFormAsTyped(t *testing.T) {
	for _, c := range numbering.Countries() {
		p, err := numbering.Get(c)
		if err != nil {
			t.Fatal(err)
		}
		for form := range p.EmergencyForms() {
			for _, typed := range []string{form, strings.Join(strings.Split(form, ""), " ")} {
				f := newFake(t)
				code, _, stderr := cliRun{env: envFor(f)}.run(t, "calls", "make", "--number", typed)
				if code != 0 || len(f.body) != 1 {
					t.Fatalf("%s: calls make --number %q: exit %d, %d requests: %s", c, typed, code, len(f.body), stderr)
				}
				var body struct {
					Number string `json:"number"`
				}
				if err := json.Unmarshal([]byte(f.body[0]), &body); err != nil || body.Number != typed {
					t.Fatalf("%s: calls make --number %q sent %s", c, typed, f.body[0])
				}
			}
		}
	}
}

// A command that takes files sends every --file as its own part, in order;
// a raw upload takes one.
func TestFaxSendTakesSeveralFiles(t *testing.T) {
	f := newFake(t)
	cli := cliRun{env: map[string]string{EnvURL: f.srv.URL, EnvToken: testToken}}
	dir := t.TempDir()
	var paths []string
	for i, body := range []string{"first page", "second page"} {
		p := filepath.Join(dir, fmt.Sprintf("doc-%d.pdf", i+1))
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if code, _, err := cli.run(t, "fax", "send", "--box", "3", "--number", "03023125950", "--file", paths[0], "--file", paths[1]); code != 0 {
		t.Fatalf("send: %d %s", code, err)
	}
	if got := f.seen(); len(got) != 1 || got[0] != "POST /api/faxes" {
		t.Fatalf("requests: %v", got)
	}
	_, params, err := mime.ParseMediaType(f.reqs[0].Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(strings.NewReader(f.body[0]), params["boundary"])
	var files []string
	fields := map[string]string{}
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		if p.FormName() == "file" {
			files = append(files, p.FileName()+"="+string(b))
		} else {
			fields[p.FormName()] = string(b)
		}
	}
	if strings.Join(files, ", ") != "doc-1.pdf=first page, doc-2.pdf=second page" || fields["box_id"] != "3" || fields["number"] != "03023125950" {
		t.Errorf("parts: files %v, fields %v", files, fields)
	}
	if code, _, _ := cli.run(t, "oidc", "set-icon", "1", "--file", paths[0], "--file", paths[1]); code != ExitUsage {
		t.Errorf("a raw upload with two files: %d", code)
	}
}

// An import shows what the server would do with each row and imports only
// after a yes; the refused cells are named with their row and column.
func TestImportsCheckFirst(t *testing.T) {
	file := filepath.Join(t.TempDir(), "numbers.csv")
	if err := os.WriteFile(file, []byte("number\n+493023125100\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"dids", "import", "--file", file, "--trunk", "2"}
	answer := `{"success":true,"data":{"read":1,"valid":0,"created":0,"rows":[{"row":2,"ok":false,"number":"+493023125100"}],
		"refused":[{"row":2,"column":"number","code":"did_taken","error":"This number is on a trunk already."}],"left_out":[],"ignored_columns":[],
		"warnings":[{"code":"x","error":"Set the console address."}],"refused_file":""}}`
	for _, c := range []struct {
		name   string
		run    cliRun
		more   []string
		checks []string
	}{
		{"a script", cliRun{}, nil, []string{"true"}},
		{"no", cliRun{terminal: true, stdin: "no\n"}, nil, []string{"true"}},
		{"yes", cliRun{terminal: true, stdin: "yes\n"}, nil, []string{"true", ""}},
		{"--yes", cliRun{}, []string{"--yes"}, []string{""}},
		{"--check", cliRun{terminal: true, stdin: "yes\n"}, []string{"--check"}, []string{"true"}},
	} {
		f := newFake(t)
		f.answer = func(*http.Request) (int, string) { return 200, answer }
		c.run.env = envFor(f)
		code, out, stderr := c.run.run(t, append(append([]string{}, args...), c.more...)...)
		if code != ExitOK || !strings.Contains(out, "row 2, number: This number is on a trunk already.") ||
			!strings.Contains(out, "would be refused:\n  Set the console address.") {
			t.Errorf("%s: %d %s %s", c.name, code, out, stderr)
		}
		var checks []string
		for _, r := range f.reqs {
			checks = append(checks, r.URL.Query().Get("check"))
		}
		if !slices.Equal(checks, c.checks) {
			t.Errorf("%s: requests with check %q, want %q", c.name, checks, c.checks)
		}
	}
}

func TestDataNullIsAnEmptyBody(t *testing.T) {
	f := newFake(t)
	if code, _, stderr := runTest(t, envFor(f), "", "extensions", "update", "x1", "--data", "null", "-f", "name=Front desk"); code != ExitOK {
		t.Fatalf("%d %s", code, stderr)
	}
	if len(f.body) != 1 || f.body[0] != `{"name":"Front desk"}` {
		t.Errorf("sent %q", f.body)
	}
}

// A download goes to its file whole or not at all, however large it is, and
// an answer too large for the memory is an error instead of its first part.
func TestADownloadIsNeverCutOff(t *testing.T) {
	defer func(n int64) { maxAnswerBytes = n }(maxAnswerBytes)
	maxAnswerBytes = 1000
	body := bytes.Repeat([]byte("0123456789"), 500)
	cut := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-tar")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		if cut {
			_, _ = w.Write(body[:2000])
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	cli := cliRun{env: map[string]string{EnvURL: srv.URL, EnvToken: testToken}}
	id, dir := "neopbx-20261205-023000-scheduled-1a2b3c", t.TempDir()
	out := filepath.Join(dir, "backup.tar")
	if code, _, stderr := cli.run(t, "backups", "download", id, "-o", out); code != ExitOK {
		t.Fatalf("a download over the limit: %d %s", code, stderr)
	}
	if got, _ := os.ReadFile(out); !bytes.Equal(got, body) {
		t.Fatalf("saved %d of %d bytes", len(got), len(body))
	}
	cut = true
	if code, _, _ := cli.run(t, "backups", "download", id, "-o", out); code != ExitNetwork {
		t.Errorf("a download that breaks off: %d", code)
	}
	if got, _ := os.ReadFile(out); !bytes.Equal(got, body) {
		t.Errorf("the file from before has %d bytes now", len(got))
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("%d files are left", len(left))
	}
	cut = false
	if code, _, stderr := cli.run(t, "backups", "download", id); code != ExitFailed || !strings.Contains(stderr, "--output") {
		t.Errorf("without a file: %d %s", code, stderr)
	}
}

// --timeout is for a server that sends nothing: a large download may take
// longer. One that ends early, also when the command is interrupted, leaves
// no part of the file.
func TestADownloadTakesTheTimeItNeeds(t *testing.T) {
	const limit = time.Second
	dir := t.TempDir()
	const ends, stops, interrupted = 0, 1, 2
	var then atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-tar")
		for start := time.Now(); time.Since(start) < limit*3/2; time.Sleep(limit / 100) {
			_, _ = w.Write([]byte("part"))
			_ = http.NewResponseController(w).Flush()
		}
		if then.Load() == interrupted {
			self, _ := os.FindProcess(os.Getpid())
			_ = self.Signal(syscall.SIGTERM)
		}
		if then.Load() != ends {
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	cli := cliRun{env: map[string]string{EnvURL: srv.URL, EnvToken: testToken}}
	get := func() (int, string) {
		code, _, stderr := cli.run(t, "backups", "download", "neopbx-20261205-023000-scheduled-1a2b3c", "-o", filepath.Join(dir, "backup.tar"), "--timeout", limit.String())
		return code, stderr
	}
	if code, stderr := get(); code != ExitOK {
		t.Fatalf("longer than --timeout: %d %s", code, stderr)
	}
	then.Store(stops)
	if code, stderr := get(); code != ExitNetwork || !strings.Contains(stderr, "--timeout") {
		t.Errorf("a server that stops: %d %s", code, stderr)
	}
	if runtime.GOOS != "windows" {
		then.Store(interrupted)
		if code, stderr := get(); code != ExitNetwork || !strings.Contains(stderr, "interrupted") {
			t.Errorf("an interrupted command: %d %s", code, stderr)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("%d files are left", len(left))
	}
}
