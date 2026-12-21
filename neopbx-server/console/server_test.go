package console

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/neodeskapp/neopbx/neopbx-server/console/csrf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

type harness struct {
	t   *testing.T
	srv *Server
	db  *store.DB
}

// newHarness builds the console with a migrated SQLite store, the test
// languages and a small web app build. env sets settings; seams the
// sign-in steps.
func newHarness(t *testing.T, env map[string]string, seams Seams) *harness {
	t.Helper()
	return newHarnessWith(t, env, seams, nil)
}

// newHarnessWith is newHarness with a last say over the options.
func newHarnessWith(t *testing.T, env map[string]string, seams Seams, edit func(*Options)) *harness {
	t.Helper()
	all := map[string]string{}
	maps.Copy(all, env)
	all["NEOPBX_DATA_DIR"] = t.TempDir()
	cfg := testServerConfig(t, all)
	bundle := i18n.New(os.DirFS("testdata/lang"))
	if err := bundle.Load(); err != nil {
		t.Fatal(err)
	}
	var mc *metrics.Collector
	if cfg.Metrics {
		mc = metrics.New(metrics.Settings{HTTP: true, Jobs: true, Version: "9.9.9"})
	}
	db := storetest.Migrated(t)
	o := Options{
		Config: cfg, Store: db, Bus: events.NewBus(), I18n: bundle,
		WebUI:   webui.NewFS(fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}, false),
		Metrics: mc, Jobs: jobs.New(), Secret: "a-test-secret-of-length",
		Version: "9.9.9", Seams: seams,
	}
	if edit != nil {
		edit(&o)
	}
	engineFlows(t, &o)
	srv, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, srv: srv, db: db}
}

func (h *harness) do(method, target string, body string, headers map[string]string) *http.Response {
	h.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, target, rd)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, r)
	return rec.Result()
}

func decode(t *testing.T, res *http.Response) map[string]any {
	t.Helper()
	var out map[string]any
	b, _ := io.ReadAll(res.Body)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("body %q: %v", b, err)
	}
	return out
}

func TestHealth(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	res := h.do("GET", "/api/health", "", nil)
	got := decode(t, res)
	data, _ := got["data"].(map[string]any)
	if res.StatusCode != 200 || got["success"] != true || data["status"] != "ok" || data["product"] != "neopbx" || data["version"] != "9.9.9" || data["store_reachable"] != true || data["asterisk"] != "off" {
		t.Errorf("%d %v", res.StatusCode, got)
	}
	if res.Header.Get("ETag") == "" || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", res.Header)
	}
	_ = h.db.Close()
	res = h.do("GET", "/api/health", "", nil)
	if got := decode(t, res); res.StatusCode != 503 || got["code"] != "store_unreachable" || got["success"] != false {
		t.Errorf("with the store closed: %d %v", res.StatusCode, got)
	}
}

func TestNotFoundAndLanguage(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	res := h.do("GET", "/api/nothing", "", map[string]string{"Accept-Language": "de-DE,de;q=0.9"})
	got := decode(t, res)
	if res.StatusCode != 404 || got["code"] != "not_found" || got["error"] != "Diese Adresse gibt es nicht." {
		t.Errorf("%d %v", res.StatusCode, got)
	}
	res = h.do("GET", "/api/nothing", "", map[string]string{"Cookie": i18n.CookieName + "=en", "Accept-Language": "de"})
	if got := decode(t, res); got["error"] != "This address does not exist." {
		t.Errorf("the cookie did not win: %v", got)
	}
	res = h.do("GET", "/missing.png", "", nil)
	if res.StatusCode != 404 || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("a missing file: %d %v", res.StatusCode, res.Header)
	}
	res = h.do("GET", "/extensions", "", nil)
	if b, _ := io.ReadAll(res.Body); res.StatusCode != 200 || string(b) != "<html>app</html>" {
		t.Errorf("a page of the app: %d %q", res.StatusCode, b)
	}
}

func TestMethodNotAllowedOnAKnownPath(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	res := h.do("DELETE", "/api/health", "", map[string]string{"Authorization": "Bearer x"})
	if res.StatusCode != 405 || res.Header.Get("Allow") != "GET, HEAD" {
		t.Errorf("%d Allow %q", res.StatusCode, res.Header.Get("Allow"))
	}
}

func TestCSRFGateAndBearerWrites(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	h.srv.Deps().Router.Get("/api/test/token", func(w http.ResponseWriter, r *http.Request) { kit.OK(w, r, kit.CSRFToken(r)) })
	h.srv.Deps().Router.Post("/api/test/echo", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if kit.Bind(w, r, &in) {
			kit.OK(w, r, in.Text)
		}
	})
	json := map[string]string{"Content-Type": "application/json"}
	if res := h.do("POST", "/api/test/echo", `{"text":"hi"}`, json); res.StatusCode != 403 || decode(t, res)["code"] != "csrf_invalid" {
		t.Errorf("a write without a token: %d", res.StatusCode)
	}
	tokenRes := h.do("GET", "/api/test/token", "", nil)
	cookie := tokenRes.Cookies()[0]
	token := decode(t, tokenRes)["data"].(string)
	headers := map[string]string{"Content-Type": "application/json", "Cookie": cookie.Name + "=" + cookie.Value, csrf.HeaderName: token}
	if res := h.do("POST", "/api/test/echo", `{"text":"hi"}`, headers); res.StatusCode != 200 || decode(t, res)["data"] != "hi" {
		t.Errorf("a write with the token: %d", res.StatusCode)
	}
	bearer := map[string]string{"Content-Type": "application/json", "Authorization": "Bearer x"}
	if res := h.do("POST", "/api/test/echo", `{"text":"hi"}`, bearer); res.StatusCode != 200 {
		t.Errorf("a bearer write: %d", res.StatusCode)
	}
	form := map[string]string{"Content-Type": "text/plain", "Authorization": "Bearer x"}
	if res := h.do("POST", "/api/test/echo", `text`, form); res.StatusCode != 415 {
		t.Errorf("a body that is not JSON: %d", res.StatusCode)
	}
}

// The seams decide who is signed in and what they may do: here a header
// stands in for the sign-in part.
func TestSeamsReachTheGuards(t *testing.T) {
	seams := Seams{
		Identify: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if name := r.Header.Get("X-Test-User"); name != "" {
					kit.SetIdentity(r, &kit.Identity{UserID: 1, Username: name, Role: name, Language: "de"})
				}
				next.ServeHTTP(w, r)
			})
		},
		Permitted: func(r *http.Request, p string) (bool, error) { return kit.Who(r).Role == "owner", nil },
	}
	h := newHarness(t, nil, seams)
	if res := h.do("GET", "/metrics", "", map[string]string{"X-Test-User": "user"}); res.StatusCode != 403 {
		t.Errorf("signed in without the permission: %d", res.StatusCode)
	}
	if res := h.do("GET", "/metrics", "", map[string]string{"X-Test-User": "owner"}); res.StatusCode != 200 {
		t.Errorf("signed in with the permission: %d", res.StatusCode)
	}
	res := h.do("GET", "/api/nothing", "", map[string]string{"X-Test-User": "user", "Accept-Language": "en"})
	if got := decode(t, res); got["error"] != "Diese Adresse gibt es nicht." {
		t.Errorf("the account's language did not win: %v", got)
	}
}

func TestMetricsRule(t *testing.T) {
	h := newHarness(t, map[string]string{"NEOPBX_METRICS_TOKEN": "scrape-me"}, Seams{})
	h.do("GET", "/api/health", "", nil)
	res := h.do("GET", "/metrics", "", nil)
	if b, _ := io.ReadAll(res.Body); res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") == "" || !strings.Contains(string(b), "Sign-in required") {
		t.Errorf("no token: %d %q", res.StatusCode, b)
	}
	res = h.do("GET", "/metrics", "", map[string]string{"Authorization": "Bearer scrape-me"})
	b, _ := io.ReadAll(res.Body)
	body := string(b)
	if res.StatusCode != 200 || !strings.Contains(body, "neopbx_uptime_seconds") || !strings.Contains(body, `neopbx_build_info{version="9.9.9"} 1`) {
		t.Fatalf("with the token: %d %s", res.StatusCode, body)
	}
	if !strings.Contains(body, `neopbx_http_requests_total{method="GET",route="/api/health",status="2xx"} 1`) {
		t.Errorf("the health request is not counted by its route:\n%s", body)
	}
	public := newHarness(t, map[string]string{"NEOPBX_METRICS_PUBLIC": "on"}, Seams{})
	if res := public.do("GET", "/metrics", "", nil); res.StatusCode != 200 {
		t.Errorf("public: %d", res.StatusCode)
	}
	off := newHarness(t, map[string]string{"NEOPBX_METRICS": "off"}, Seams{})
	if res := off.do("GET", "/metrics", "", map[string]string{"Authorization": "Bearer scrape-me"}); res.StatusCode != 404 {
		t.Errorf("metrics off: %d", res.StatusCode)
	}
}

func TestStringsEndpoint(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	res := h.do("GET", "/api/i18n/strings/de", "", nil)
	got := decode(t, res)
	if res.StatusCode != 200 || got["api_errors"].(map[string]any)["not_found"] != "Diese Adresse gibt es nicht." {
		t.Fatalf("%d %v", res.StatusCode, got)
	}
	etag := res.Header.Get("ETag")
	if res.Header.Get("Cache-Control") != "no-cache" || len(etag) != 18 {
		t.Errorf("Cache-Control %q ETag %q", res.Header.Get("Cache-Control"), etag)
	}
	if again := h.do("GET", "/api/i18n/strings/de", "", map[string]string{"If-None-Match": etag}); again.StatusCode != 304 {
		t.Errorf("with its tag: %d", again.StatusCode)
	}
	pinned := h.do("GET", "/api/i18n/strings/de?v="+strings.Trim(etag, `"`), "", nil)
	if pinned.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("with its revision: %q", pinned.Header.Get("Cache-Control"))
	}
	if res := h.do("GET", "/api/i18n/strings/xx", "", nil); res.StatusCode != 404 || decode(t, res)["code"] != "language_not_found" {
		t.Errorf("unknown language: %d", res.StatusCode)
	}
	langs := decode(t, h.do("GET", "/api/i18n/languages", "", nil))
	list := langs["data"].(map[string]any)["languages"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["code"] != "en" || langs["data"].(map[string]any)["default"] != "en" {
		t.Errorf("languages %v", langs)
	}
}

func TestLargeJSONAnswersAreCompressed(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	h.srv.Deps().Router.Get("/api/test/big", func(w http.ResponseWriter, r *http.Request) { kit.OK(w, r, strings.Repeat("call ", 500)) })
	res := h.do("GET", "/api/test/big", "", map[string]string{"Accept-Encoding": "gzip"})
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding %q", res.Header.Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(zr)
	if !strings.HasPrefix(string(b), `{"success":true,"data":"call call`) {
		t.Errorf("body %.60s", b)
	}
}

func TestRateLimitOnAPIWithoutSignIn(t *testing.T) {
	h := newHarness(t, map[string]string{"NEOPBX_RATE_LIMIT_API": "2"}, Seams{})
	for i := 0; i < 2; i++ {
		if res := h.do("GET", "/api/health", "", nil); res.StatusCode != 200 {
			t.Fatalf("request %d: %d", i, res.StatusCode)
		}
	}
	if res := h.do("GET", "/api/health", "", nil); res.StatusCode != 429 || decode(t, res)["code"] != "rate_limited" {
		t.Errorf("third request: %d", res.StatusCode)
	}
}

// The limits answer in the request's language and say whose requests they
// counted, so a person behind a shared address is not told it was their
// own account (#71, #893).
func TestRateLimitRefusalSpeaksTheRequestLanguageAndNamesTheAddress(t *testing.T) {
	h := newHarness(t, map[string]string{"NEOPBX_RATE_LIMIT_API": "1"}, Seams{})
	de := map[string]string{"Accept-Language": "de"}
	if res := h.do("GET", "/api/health", "", de); res.StatusCode != 200 {
		t.Fatalf("first request: %d", res.StatusCode)
	}
	res := h.do("GET", "/api/health", "", de)
	body := decode(t, res)
	if res.StatusCode != 429 || body["code"] != "rate_limited" || body["limited_by"] != "address" ||
		!strings.Contains(body["error"].(string), "Netzwerkadresse") {
		t.Errorf("second request: %d %v", res.StatusCode, body)
	}
}

func TestBrandingStylesheetAndFavicon(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	res := h.do("GET", "/css/branding.css", "", nil)
	b, _ := io.ReadAll(res.Body)
	css := string(b)
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("%d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	for _, want := range []string{":root[data-theme='light'] {", ":root[data-theme='dark'] {", "\t--bg-primary: #141616;", "\t--accent-blue-muted: rgba(88, 166, 255, 0.15);"} {
		if !strings.Contains(css, want) {
			t.Errorf("the stylesheet lacks %q:\n%s", want, css)
		}
	}
	res = h.do("GET", "/branding/favicon.svg", "", nil)
	b, _ = io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(string(b), "<svg") {
		t.Errorf("favicon: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
}
