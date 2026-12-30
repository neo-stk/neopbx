package webui

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var built = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func testBuild() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                              {Data: []byte(`<html><head><meta http-equiv="content-security-policy" content="script-src &#39;self&#39; &#39;sha256-abc&#39;; frame-ancestors &#39;self&#39;"></head><body>app</body></html>`), ModTime: built},
		"_app/immutable/entry/start.abc123.js":    {Data: []byte("console.log(1)"), ModTime: built},
		"_app/immutable/entry/start.abc123.js.gz": {Data: gzipped("console.log(1)"), ModTime: built},
		"favicon.svg":                             {Data: []byte("<svg/>"), ModTime: built},
		"version.json":                            {Data: []byte(`{"v":1}`), ModTime: built},
		"other.html":                              {Data: []byte("x"), ModTime: built},
		"service-worker.js":                       {Data: []byte("self.x=1"), ModTime: built},
		"manifest.webmanifest":                    {Data: []byte(`{"name":"NeoPBX"}`), ModTime: built},
	}
}

func gzipped(s string) []byte {
	var b strings.Builder
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write([]byte(s))
	_ = zw.Close()
	return []byte(b.String())
}

func serve(h *Host, method, target string, headers map[string]string) (*http.Response, bool) {
	r := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	ok := h.Handle(rec, r)
	return rec.Result(), ok
}

func TestPagesGetTheAppWithItsPolicy(t *testing.T) {
	h := NewFS(testBuild(), true)
	for _, target := range []string{"/", "/extensions", "/extensions/101/devices", "/other"} {
		res, ok := serve(h, "GET", target, nil)
		body, _ := io.ReadAll(res.Body)
		if !ok || res.StatusCode != 200 || !strings.Contains(string(body), "<body>app</body>") {
			t.Errorf("%s: handled %v, status %d, body %q", target, ok, res.StatusCode, body)
			continue
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", target, res.Header.Get("Cache-Control"))
		}
		want := "script-src 'self' 'sha256-abc'; frame-ancestors 'none'; upgrade-insecure-requests"
		if got := res.Header.Get("Content-Security-Policy"); got != want {
			t.Errorf("%s: policy %q, want %q", target, got, want)
		}
	}
}

func TestServerPathsAndMissingFilesAreNotTheApp(t *testing.T) {
	h := NewFS(testBuild(), false)
	for _, target := range []string{"/api/health", "/api", "/ws/live", "/metrics", "/missing.png", "/other.html"} {
		if _, ok := serve(h, "GET", target, nil); ok && target != "/other.html" {
			t.Errorf("%s was answered by the web app", target)
		}
	}
	if _, ok := serve(h, "POST", "/extensions", nil); ok {
		t.Error("a POST got the page")
	}
	// An .html file of the build is never sent as a file: the address is a page
	res, ok := serve(h, "GET", "/other.html", nil)
	if ok {
		body, _ := io.ReadAll(res.Body)
		if string(body) == "x" {
			t.Error("other.html went out as a file")
		}
	}
}

func TestFilesAreCachedAndRevalidated(t *testing.T) {
	h := NewFS(testBuild(), false)
	res, ok := serve(h, "GET", "/_app/immutable/entry/start.abc123.js", nil)
	body, _ := io.ReadAll(res.Body)
	if !ok || res.StatusCode != 200 || string(body) != "console.log(1)" {
		t.Fatalf("immutable file: %v %d %q", ok, res.StatusCode, body)
	}
	if res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" || res.Header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("headers %v", res.Header)
	}
	if res.Header.Get("Last-Modified") != built.Format(http.TimeFormat) {
		t.Errorf("Last-Modified %q", res.Header.Get("Last-Modified"))
	}
	tag := res.Header.Get("ETag")
	again, _ := serve(h, "GET", "/_app/immutable/entry/start.abc123.js", map[string]string{"If-None-Match": tag})
	if again.StatusCode != http.StatusNotModified {
		t.Errorf("with its tag: %d", again.StatusCode)
	}
	other, _ := serve(h, "GET", "/favicon.svg", nil)
	if other.Header.Get("Cache-Control") != "public, max-age=3600" || other.Header.Get("Content-Type") != "image/svg+xml" {
		t.Errorf("plain file headers %v", other.Header)
	}
}

func TestTheServiceWorkerAndManifestAreRevalidatedEveryTime(t *testing.T) {
	h := NewFS(testBuild(), false)
	for target, ctype := range map[string]string{"/service-worker.js": "text/javascript; charset=utf-8", "/manifest.webmanifest": "application/manifest+json; charset=utf-8"} {
		res, ok := serve(h, "GET", target, nil)
		if !ok || res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-cache" || res.Header.Get("Content-Type") != ctype {
			t.Errorf("%s: %v %d %v", target, ok, res.StatusCode, res.Header)
		}
	}
	// The worker fetches the app's files to cache them: its policy lets it
	// reach its own origin and nothing more.
	res, _ := serve(h, "GET", "/service-worker.js", nil)
	if got := res.Header.Get("Content-Security-Policy"); got != "default-src 'none'; connect-src 'self'" {
		t.Errorf("the worker's policy %q", got)
	}
}

func TestGzipVariantGoesToClientsThatTakeIt(t *testing.T) {
	h := NewFS(testBuild(), false)
	res, _ := serve(h, "GET", "/_app/immutable/entry/start.abc123.js", map[string]string{"Accept-Encoding": "gzip"})
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding %q", res.Header.Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	if string(plain) != "console.log(1)" {
		t.Errorf("unzipped %q", plain)
	}
}

func TestWithoutABuildOnlyTheRootSaysSo(t *testing.T) {
	h := &Host{}
	res, ok := serve(h, "GET", "/", nil)
	body, _ := io.ReadAll(res.Body)
	if !ok || res.StatusCode != 200 || !strings.Contains(string(body), "built without its web console") {
		t.Errorf("root: %v %d %q", ok, res.StatusCode, body)
	}
	if _, ok := serve(h, "GET", "/extensions", nil); ok {
		t.Error("a page address was answered without a build")
	}
}

func TestTheBinaryWithoutTheEmbedStepHasNoBuild(t *testing.T) {
	h, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	build, _ := embedded()
	if h.HasBuild() == build.Empty() {
		t.Errorf("HasBuild %v for an embedded build that is empty: %v", h.HasBuild(), build.Empty())
	}
	if _, err := New(Options{Dir: "/no/such/build"}); err == nil {
		t.Error("a missing build folder was taken")
	}
}

// The navigation asks the build which pages it has: routes.json lists
// them as patterns, and a build without the list cannot tell.
func TestHasPageFollowsTheBuildsRoutes(t *testing.T) {
	routes := `[
	{"id": "/(console)", "pattern": "^\\/$"},
	{"id": "/(console)/users", "pattern": "^\\/users\\/?$"},
	{"id": "/(console)/users/[id]", "pattern": "^\\/users\\/([^/]+?)\\/?$"},
	{"id": "/(console)/settings", "pattern": "^\\/settings\\/?$"}
]`
	h := NewFS(fstest.MapFS{
		"index.html":  {Data: []byte("<html>app</html>")},
		"routes.json": {Data: []byte(routes)},
	}, false)
	for path, want := range map[string]bool{
		"/": true, "/users": true, "/users/": true, "/users/7": true, "/settings?tab=backups": true,
		"/ring-groups": false, "/users/7/keys": false, "/settingsx": false,
	} {
		has, known := h.HasPage(path)
		if !known || has != want {
			t.Errorf("HasPage(%q) = %v (known %v), want %v", path, has, known, want)
		}
	}

	without := NewFS(fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}, false)
	if has, known := without.HasPage("/users"); has || known {
		t.Errorf("a build without routes.json: has %v, known %v, want neither", has, known)
	}
	broken := NewFS(fstest.MapFS{"index.html": {Data: []byte("x")}, "routes.json": {Data: []byte("{")}}, false)
	if _, known := broken.HasPage("/users"); known {
		t.Error("a routes.json that does not read must leave the navigation whole")
	}
	var none *Host
	if _, known := none.HasPage("/"); known {
		t.Error("no host knows no pages")
	}
}

// A build made for a base path names it in its start script: the Host
// reads it and answers the build under it, and still at the root, where
// a proxy that takes the base off sends it (#2563). Server paths stay out
// under the base too, and a page whose base is no plain path has none.
func TestABuildForABasePathIsServedUnderIt(t *testing.T) {
	b := testBuild()
	b["index.html"] = &fstest.MapFile{Data: []byte(`<html><body>app<script>__sveltekit_x = { base: "/pbx", assets: "" };</script></body></html>`), ModTime: built}
	h := NewFS(b, false)
	if got := h.Base(); got != "/pbx" {
		t.Fatalf("base %q", got)
	}
	for _, target := range []string{"/pbx", "/pbx/", "/pbx/phone", "/phone"} {
		res, ok := serve(h, "GET", target, nil)
		body, _ := io.ReadAll(res.Body)
		if !ok || !strings.Contains(string(body), "app") {
			t.Errorf("%s: handled %v, status %d", target, ok, res.StatusCode)
		}
	}
	for _, target := range []string{"/pbx/_app/immutable/entry/start.abc123.js", "/_app/immutable/entry/start.abc123.js"} {
		res, ok := serve(h, "GET", target, nil)
		body, _ := io.ReadAll(res.Body)
		if !ok || string(body) != "console.log(1)" {
			t.Errorf("%s: handled %v, body %q", target, ok, body)
		}
	}
	for _, target := range []string{"/pbx/api/health", "/pbx/ws/live", "/pbx/missing.png"} {
		if _, ok := serve(h, "GET", target, nil); ok {
			t.Errorf("%s was answered by the web app", target)
		}
	}
	for page, want := range map[string]string{
		`base: ""`: "", `base: "/a/../b"`: "", `base: "//evil.example"`: "", `base: "/pbx/x"`: "/pbx/x", `nothing`: "",
	} {
		if got := readBase("<script>{ " + page + " }</script>"); got != want {
			t.Errorf("%s: base %q, want %q", page, got, want)
		}
	}
	if got := NewFS(testBuild(), false).Base(); got != "" {
		t.Errorf("a build at the root has the base %q", got)
	}
}

// A large file is in the build as its .gz alone: a client that takes gzip gets
// it as it is, another one unpacked.
func TestAFileThatIsOnlyThereCompressed(t *testing.T) {
	build := testBuild()
	name := "_app/immutable/workers/assets/x.wasm"
	build[name+".gz"] = &fstest.MapFile{Data: gzipped("wasm code"), ModTime: built}
	h := NewFS(build, false)
	for _, c := range []struct{ method, takes, encoding, body string }{
		{"GET", "gzip", "gzip", string(gzipped("wasm code"))},
		{"GET", "identity", "", "wasm code"},
		{"HEAD", "identity", "", ""},
	} {
		res, ok := serve(h, c.method, "/"+name, map[string]string{"Accept-Encoding": c.takes})
		body, _ := io.ReadAll(res.Body)
		if !ok || res.StatusCode != 200 || string(body) != c.body || res.Header.Get("Content-Encoding") != c.encoding ||
			res.Header.Get("Content-Type") != "application/wasm" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
			t.Errorf("%+v: %d %q %v", c, res.StatusCode, body, res.Header)
		}
	}
}

// WebAssembly runs in the worker that blurs a camera's background, which
// reaches no other server, and on no page.
func TestOnlyTheBlurWorkerMayRunWebAssembly(t *testing.T) {
	build := testBuild()
	for _, name := range []string{"_app/immutable/workers/blur.worker-Ab1.js", "_app/immutable/workers/other-Ab1.js", "blur.worker-Ab1.js"} {
		build[name] = &fstest.MapFile{Data: []byte("1"), ModTime: built}
	}
	h := NewFS(build, false)
	for target, want := range map[string]string{
		"/_app/immutable/workers/blur.worker-Ab1.js": "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'",
		"/_app/immutable/workers/other-Ab1.js":       "",
		"/blur.worker-Ab1.js":                        "",
	} {
		if res, _ := serve(h, "GET", target, nil); res.Header.Get("Content-Security-Policy") != want {
			t.Errorf("%s: %q", target, res.Header.Get("Content-Security-Policy"))
		}
	}
	if res, _ := serve(h, "GET", "/meet/abc", nil); strings.Contains(res.Header.Get("Content-Security-Policy"), "unsafe-eval") {
		t.Error("the meeting page may run WebAssembly")
	}
}
