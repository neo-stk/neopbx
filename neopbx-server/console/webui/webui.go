// Package webui serves the web app: the build of web-ui, a SvelteKit
// single page app.
//
// A Host answers GET and HEAD requests that no route of the server took:
//
//   - Files of the build under <app dir>/immutable/ (_app or _ui) have a
//     hash in their names and are cached for a year. Other files of the
//     build are cached for an hour. Every file carries Last-Modified and an
//     ETag made of its size and time, and a request that names them gets
//     304. A .gz file next to a file is sent instead when the client takes
//     gzip. A large file may be in the build as its .gz alone: it is
//     unpacked for a client that does not.
//   - Every other address without a file extension gets the app's page,
//     index.html, never cached. The page's Content-Security-Policy comes
//     from the <meta> tag SvelteKit writes, plus what a tag cannot set.
//   - /api/, /ws/ and /metrics never get the page.
//   - A build made for a base path (NEOPBX_UI_BASE=/pbx) is answered under
//     it too: /pbx/_ui/... is the file _ui/..., /pbx/phone the page. Its
//     base (Base) is read from the page SvelteKit wrote, so the server's
//     redirects stay under it without a setting of their own (#2563).
//
// The build is the one in the binary, which cmd/embed-webui copies into
// dist/ before go build, or a build folder on disk (NEOPBX_WEB_UI_DIR).
// Both answer the same for the same build, since every embedded file
// keeps the time it had on disk. A binary built without the step has no
// build: it answers / with a short page that says so, and nothing else.
package webui

import (
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/embedfs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// dist is the build the binary carries. Without cmd/embed-webui it holds
// only the placeholder.
//
//go:embed all:dist
var dist embed.FS

var embedded = sync.OnceValues(func() (*embedfs.FS, error) {
	return embedfs.New(dist, "dist", time.Unix(0, 0))
})

// Options configure a Host.
type Options struct {
	// Dir is a build folder on disk; empty means the build in the binary.
	Dir string
	// HTTPS adds upgrade-insecure-requests to the page's policy.
	HTTPS bool
}

// Host serves one build of the web app.
type Host struct {
	files fs.FS
	https bool
	// fromDisk reads index.html at every request, so a new build shows
	// without a restart.
	fromDisk bool

	mu   sync.Mutex
	page *page
	// pages are the patterns of routes.json; pagesRead says they were
	// looked for (a build in the binary is read once).
	pages     []*regexp.Regexp
	pagesRead bool
}

type page struct {
	html    []byte
	csp     string
	base    string
	modTime time.Time
}

// New makes a Host. A build folder that does not exist is an error; a
// binary without a build is not.
func New(opts Options) (*Host, error) {
	h := &Host{https: opts.HTTPS}
	if opts.Dir != "" {
		info, err := os.Stat(opts.Dir)
		if err != nil {
			return nil, fmt.Errorf("web app build %s: %w", opts.Dir, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("web app build %s is no folder", opts.Dir)
		}
		h.files, h.fromDisk = os.DirFS(opts.Dir), true
		return h, nil
	}
	build, err := embedded()
	if err != nil {
		return nil, err
	}
	if !build.Empty() {
		h.files = build
	}
	return h, nil
}

// NewFS makes a Host for the build in fsys, for tests.
func NewFS(fsys fs.FS, https bool) *Host {
	return &Host{files: fsys, https: https, fromDisk: true}
}

// HasBuild reports whether the Host has a build to serve.
func (h *Host) HasBuild() bool { return h.files != nil }

// HasPage reports whether the build has a page at the path p (a query is
// ignored). known is false when the Host cannot tell: there is no build,
// or the build has no routes.json, the list of its pages that the web
// app's build writes next to index.html. The navigation uses this to leave
// out entries whose page is not built yet.
func (h *Host) HasPage(p string) (has, known bool) {
	if h == nil || h.files == nil {
		return false, false
	}
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	h.mu.Lock()
	if !h.pagesRead || h.fromDisk {
		h.pages, h.pagesRead = readPages(h.files), true
	}
	pages := h.pages
	h.mu.Unlock()
	if pages == nil {
		return false, false
	}
	for _, re := range pages {
		if re.MatchString(p) {
			return true, true
		}
	}
	return false, true
}

// readPages reads routes.json: a list of {id, pattern}, each pattern a
// regular expression over the path. It returns nil when the file is
// missing or does not read, and skips a pattern Go cannot compile.
func readPages(files fs.FS) []*regexp.Regexp {
	data, err := fs.ReadFile(files, "routes.json")
	if err != nil {
		return nil
	}
	var list []struct {
		Pattern string `json:"pattern"`
	}
	if json.Unmarshal(data, &list) != nil || len(list) == 0 {
		return nil
	}
	out := make([]*regexp.Regexp, 0, len(list))
	for _, r := range list {
		if re, err := regexp.Compile(r.Pattern); err == nil {
			out = append(out, re)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// serverPath reports a path the web app never answers.
func serverPath(p string) bool {
	for _, prefix := range []string{"/api", "/ws", "/metrics"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

// NoBuildText is the page of a binary without a web app.
const NoBuildText = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>NeoPBX</title></head>
<body><p>This NeoPBX server was built without its web console. The API answers under /api.</p>
<p>To get the console, build the web app and run go run ./cmd/embed-webui before go build, or set NEOPBX_WEB_UI_DIR to a build folder.</p></body></html>
`

// Handle answers r when it is for the web app and reports whether it did.
func (h *Host) Handle(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/") || serverPath(p) {
		return false
	}
	if h.files == nil {
		if p != "/" {
			return false
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.WriteBody(w, r, http.StatusOK, "text/html; charset=utf-8", []byte(NoBuildText))
		return true
	}
	// A build for a base path answers under it, and a proxy that takes
	// the base off before the server still reaches the same files
	if base := h.Base(); base != "" && (p == base || strings.HasPrefix(p, base+"/")) {
		if p = strings.TrimPrefix(p, base); p == "" {
			p = "/"
		}
		if serverPath(p) {
			return false
		}
	}
	rel := strings.TrimPrefix(path.Clean(p), "/")
	if rel != "" && rel != "." && !strings.HasSuffix(rel, ".html") {
		if info, err := fs.Stat(h.files, rel); err == nil && !info.IsDir() {
			h.sendFile(w, r, rel, info)
			return true
		}
		if info, err := fs.Stat(h.files, rel+".gz"); err == nil && !info.IsDir() {
			h.sendPacked(w, r, rel, info)
			return true
		}
	}
	if path.Ext(rel) != "" {
		return false
	}
	return h.sendPage(w, r)
}

// ServiceWorker is the web caller's service worker, and
// ServiceWorkerPolicy the Content-Security-Policy it runs under.
const (
	ServiceWorker       = "service-worker.js"
	ServiceWorkerPolicy = "default-src 'none'; connect-src 'self'"
)

// blurWorker is the script that blurs the background of a camera in a
// meeting (docs/meetings.md), and BlurWorkerPolicy what it runs under: a
// worker has the policy of its own script, not the page's. So WebAssembly
// runs there and on no page, and what the worker loads or sends stays here.
var blurWorker = regexp.MustCompile(`^_[^/]+/immutable/workers/blur\.worker-[^/]+\.js$`)

const BlurWorkerPolicy = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'"

// immutable reports a file whose name holds its hash: <_dir>/immutable/...
func immutable(rel string) bool {
	first, rest, ok := strings.Cut(rel, "/")
	return ok && strings.HasPrefix(first, "_") && strings.HasPrefix(rest, "immutable/")
}

// fileETag is the tag of a file: its size and time, so the binary's copy
// and the file on disk have the same tag.
func fileETag(size int64, mod time.Time) string {
	return `W/"` + strconv.FormatInt(size, 16) + "-" + strconv.FormatInt(mod.UnixMilli(), 16) + `"`
}

// fileHead sets what a file is answered with whichever way it is sent.
func fileHead(head http.Header, rel string, info fs.FileInfo) {
	switch {
	case immutable(rel):
		head.Set("Cache-Control", "public, max-age=31536000, immutable")
	case rel == ServiceWorker || rel == "manifest.webmanifest":
		// The web caller's service worker and manifest: a new build must
		// reach installed apps at their next start, not an hour later.
		head.Set("Cache-Control", "no-cache")
		if rel == ServiceWorker {
			// A worker runs under its own script's policy: it fetches the
			// app's files from this origin to cache them, and nothing else.
			head.Set("Content-Security-Policy", ServiceWorkerPolicy)
		}
	default:
		head.Set("Cache-Control", "public, max-age=3600")
	}
	if blurWorker.MatchString(rel) {
		head.Set("Content-Security-Policy", BlurWorkerPolicy)
	}
	if ctype := contentType(rel); ctype != "" {
		head.Set("Content-Type", ctype)
	}
	head.Set("ETag", fileETag(info.Size(), info.ModTime()))
	httpx.AddVary(head, "Accept-Encoding")
}

func acceptsGzip(r *http.Request) bool {
	return httpx.AcceptsGzip(strings.Join(r.Header.Values("Accept-Encoding"), ", "))
}

// sendPacked sends a file the build has as its .gz alone.
func (h *Host) sendPacked(w http.ResponseWriter, r *http.Request, rel string, info fs.FileInfo) {
	f, err := h.files.Open(rel + ".gz")
	if err != nil {
		http.Error(w, "file not readable", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	head := w.Header()
	fileHead(head, rel, info)
	if rs, ok := f.(io.ReadSeeker); ok && acceptsGzip(r) {
		head.Set("Content-Encoding", "gzip")
		http.ServeContent(w, r, "", info.ModTime(), rs)
		return
	}
	plain, err := gzip.NewReader(f)
	if err != nil {
		http.Error(w, "file not readable", http.StatusInternalServerError)
		return
	}
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, plain)
	}
}

func (h *Host) sendFile(w http.ResponseWriter, r *http.Request, rel string, info fs.FileInfo) {
	head := w.Header()
	fileHead(head, rel, info)
	name := rel
	if acceptsGzip(r) {
		if gz, err := fs.Stat(h.files, rel+".gz"); err == nil && !gz.IsDir() {
			head.Set("Content-Encoding", "gzip")
			name = rel + ".gz"
		}
	}
	f, err := h.files.Open(name)
	if err != nil {
		http.Error(w, "file not readable", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, "", info.ModTime(), rs)
		return
	}
	body, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "file not readable", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, "", info.ModTime(), strings.NewReader(string(body)))
}

var types = map[string]string{
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json; charset=utf-8",
	".webmanifest": "application/manifest+json; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".webp":        "image/webp",
	".ico":         "image/x-icon",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".txt":         "text/plain; charset=utf-8",
	".wav":         "audio/wav",
	".mp3":         "audio/mpeg",
	".ogg":         "audio/ogg",
	".wasm":        "application/wasm",
	".tflite":      "application/octet-stream",
}

func contentType(name string) string {
	return types[strings.ToLower(path.Ext(name))]
}

func (h *Host) sendPage(w http.ResponseWriter, r *http.Request) bool {
	p, err := h.currentPage()
	if err != nil {
		return false
	}
	head := w.Header()
	head.Set("Cache-Control", "no-store")
	head.Set("Content-Security-Policy", HeaderPolicy(p.csp, h.https))
	head.Set("Last-Modified", p.modTime.UTC().Format(http.TimeFormat))
	httpx.WriteBody(w, r, http.StatusOK, "text/html; charset=utf-8", p.html)
	return true
}

func (h *Host) currentPage() (*page, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	info, err := fs.Stat(h.files, "index.html")
	if err != nil {
		return nil, err
	}
	if h.page != nil && h.page.modTime.Equal(info.ModTime()) && (!h.fromDisk || int64(len(h.page.html)) == info.Size()) {
		return h.page, nil
	}
	html, err := fs.ReadFile(h.files, "index.html")
	if err != nil {
		return nil, err
	}
	csp, _ := readCSP(string(html))
	h.page = &page{html: html, csp: csp, base: readBase(string(html)), modTime: info.ModTime()}
	return h.page, nil
}

// Base is the path the build was made for (NEOPBX_UI_BASE), such as
// "/pbx": the console's pages are under it. It is "" for a build at the
// root, a binary without a build, and a page whose base this cannot read.
func (h *Host) Base() string {
	if h == nil || h.files == nil {
		return ""
	}
	p, err := h.currentPage()
	if err != nil {
		return ""
	}
	return p.base
}

// baseOf finds the base SvelteKit writes into the page's start script
// (base: "/pbx"). Only plain path segments count, so a page cannot make
// the server's redirects lead elsewhere.
var baseOf = regexp.MustCompile(`\bbase:\s*"((?:/[A-Za-z0-9._~-]+)+)"`)

func readBase(html string) string {
	m := baseOf.FindStringSubmatch(html)
	if m == nil {
		return ""
	}
	for _, seg := range strings.Split(m[1][1:], "/") {
		if seg == "." || seg == ".." {
			return ""
		}
	}
	return m[1]
}

var (
	cspMeta  = regexp.MustCompile(`(?i)<meta http-equiv="content-security-policy" content="([^"]*)"`)
	headOnly = regexp.MustCompile(`^(frame-ancestors|report-uri|sandbox)\b`)
)

// readCSP finds the policy the build wrote into the page's <meta> tag.
func readCSP(html string) (string, bool) {
	m := cspMeta.FindStringSubmatch(html)
	if m == nil {
		return "", false
	}
	policy := strings.NewReplacer("&#39;", "'", "&apos;", "'", "&quot;", `"`, "&amp;", "&").Replace(m[1])
	return policy, true
}

// HeaderPolicy turns the policy of the build's <meta> tag into the
// page's Content-Security-Policy header: the same directives without the
// ones a <meta> tag cannot carry, plus frame-ancestors 'none', plus
// upgrade-insecure-requests with HTTPS. An empty metaPolicy (a build
// without the tag) allows the server's own scripts only.
func HeaderPolicy(metaPolicy string, https bool) string {
	if metaPolicy == "" {
		metaPolicy = "default-src 'self'; script-src 'self'"
	}
	var parts []string
	for _, directive := range strings.Split(metaPolicy, ";") {
		directive = strings.TrimSpace(directive)
		if directive == "" || headOnly.MatchString(directive) {
			continue
		}
		parts = append(parts, directive)
	}
	parts = append(parts, "frame-ancestors 'none'")
	if https {
		parts = append(parts, "upgrade-insecure-requests")
	}
	return strings.Join(parts, "; ")
}
