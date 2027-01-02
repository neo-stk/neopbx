// Package updatertest is a release source for tests: a server that answers
// like GitHub's releases API, releases signed with a test key, and
// binaries that are shell scripts answering "version".
package updatertest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// TestKey is the signing key of the tests, the same in every run. It
// signs nothing outside tests.
func TestKey() ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("neopbx updater test key, never a release key"))
	return ed25519.NewKeyFromSeed(seed[:])
}

// Script is a binary for a test: a shell script that prints what the
// server's "version" prints and, run without arguments, exits with status.
func Script(version, commit string, status int) []byte {
	line := "neopbx-server " + version
	if commit != "" {
		line += " (" + commit + ", 2026-12-06T00:00:00.000Z)"
	}
	return fmt.Appendf(nil, "#!/bin/sh\nif [ \"$1\" = version ]; then echo %q; exit 0; fi\nexit %d\n", line, status)
}

// Server is the fake release source.
type Server struct {
	*httptest.Server
	Key ed25519.PrivateKey

	mu       sync.Mutex
	releases []release
	files    map[string][]byte
	// Requests counts the requests per path.
	Requests map[string]int
	slow     map[string]time.Duration
	refused  bool
}

// RefuseTheAPI makes the API answer 403, as GitHub does at its limits. The page's
// downloads go on.
func (s *Server) RefuseTheAPI() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused = true
}

type release struct {
	tag        string
	prerelease bool
	names      []string
}

// New starts a source; it stops with the test.
func New(t testing.TB) *Server {
	s := &Server{Key: TestKey(), files: map[string][]byte{}, Requests: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Source is an updater.Source on this server that trusts the test key.
func (s *Server) Source() updater.Source {
	return updater.Source{Base: s.URL + "/repos/neo-stk/neopbx", Web: s.URL + "/neo-stk/neopbx", Keys: []ed25519.PublicKey{s.Key.Public().(ed25519.PublicKey)}}
}

// Add publishes a release with the binary for the running platform,
// signed with the server's key. It answers the manifest's bytes.
func (s *Server) Add(version, commit string, prerelease bool, binary []byte) []byte {
	name := updater.Product + "-" + runtime.GOOS + "-" + runtime.GOARCH
	sum := sha256.Sum256(binary)
	m := updater.Manifest{SchemaVersion: 1, Product: updater.Product, Version: version, Commit: commit,
		CreatedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), Prerelease: prerelease,
		Files: []updater.File{{Name: name, OS: runtime.GOOS, Arch: runtime.GOARCH, SizeBytes: int64(len(binary)), SHA256: hex.EncodeToString(sum[:])}}}
	data, _ := json.MarshalIndent(m, "", "  ")
	tag := "v" + version
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[tag+"/"+name] = binary
	s.files[tag+"/"+updater.ManifestName] = data
	s.files[tag+"/"+updater.ManifestSigName] = ed25519.Sign(s.Key, data)
	s.releases = append(s.releases, release{tag: tag, prerelease: prerelease, names: []string{name, updater.ManifestName, updater.ManifestSigName}})
	return data
}

// List changes how GitHub lists a release as a pre-release, not what its
// signed manifest says.
func (s *Server) List(version string, prerelease bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.releases {
		if s.releases[i].tag == "v"+version {
			s.releases[i].prerelease = prerelease
		}
	}
}

// AddAsset attaches one more file to a release that Add published.
func (s *Server) AddAsset(version, name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tag := "v" + version
	s.files[tag+"/"+name] = data
	for i := range s.releases {
		if s.releases[i].tag == tag {
			s.releases[i].names = append(s.releases[i].names, name)
		}
	}
}

// SlowDownload makes the download of one file of a release pause for d
// after its first half, as a slow line does.
func (s *Server) SlowDownload(version, name string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.slow == nil {
		s.slow = map[string]time.Duration{}
	}
	s.slow["v"+version+"/"+name] = d
}

// Replace changes a file of a release after it was signed.
func (s *Server) Replace(version, name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["v"+version+"/"+name] = data
}

// Remove takes a file of a release away, though the release still lists it.
func (s *Server) Remove(version, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, "v"+version+"/"+name)
}

// BinaryName is the release's binary for the running platform.
func BinaryName() string { return updater.Product + "-" + runtime.GOOS + "-" + runtime.GOARCH }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Requests[r.URL.Path]++
	const base = "/repos/neo-stk/neopbx/releases"
	type asset struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int    `json:"size"`
	}
	type rel struct {
		Tag        string  `json:"tag_name"`
		Draft      bool    `json:"draft"`
		Prerelease bool    `json:"prerelease"`
		HTMLURL    string  `json:"html_url"`
		Assets     []asset `json:"assets"`
	}
	view := func(x release) rel {
		out := rel{Tag: x.tag, Prerelease: x.prerelease, HTMLURL: "https://github.com/neo-stk/neopbx/releases/tag/" + x.tag}
		for _, n := range x.names {
			out.Assets = append(out.Assets, asset{Name: n, URL: s.URL + "/download/" + x.tag + "/" + n, Size: len(s.files[x.tag+"/"+n])})
		}
		return out
	}
	const page = "/neo-stk/neopbx/releases"
	if rest, ok := strings.CutPrefix(r.URL.Path, page+"/latest/download/"); ok {
		for i := len(s.releases) - 1; i >= 0; i-- {
			if !s.releases[i].prerelease {
				http.Redirect(w, r, "/download/"+s.releases[i].tag+"/"+rest, http.StatusFound)
				return
			}
		}
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, page+"/download/"); ok {
		http.Redirect(w, r, "/download/"+rest, http.StatusFound)
		return
	}
	switch {
	case s.refused && strings.HasPrefix(r.URL.Path, "/repos/"):
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message": "API rate limit exceeded"}`))
	case r.URL.Path == base:
		out := []rel{}
		for i := len(s.releases) - 1; i >= 0; i-- {
			out = append(out, view(s.releases[i]))
		}
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasPrefix(r.URL.Path, base+"/tags/"):
		tag := strings.TrimPrefix(r.URL.Path, base+"/tags/")
		for _, x := range s.releases {
			if x.tag == tag {
				_ = json.NewEncoder(w).Encode(view(x))
				return
			}
		}
		http.NotFound(w, r)
	case strings.HasPrefix(r.URL.Path, "/download/"):
		name := strings.TrimPrefix(r.URL.Path, "/download/")
		data, ok := s.files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if d := s.slow[name]; d > 0 {
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			_, _ = w.Write(data[:len(data)/2])
			http.NewResponseController(w).Flush()
			time.Sleep(d)
			data = data[len(data)/2:]
		}
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}
