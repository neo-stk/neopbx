package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultSource is the GitHub API address of the product's repository.
const DefaultSource = "https://api.github.com/repos/neo-stk/neopbx"

// The channels.
const (
	ChannelStable     = "stable"
	ChannelPrerelease = "prerelease"
)

// ErrSource is the error of a release source that cannot be reached or
// answers what it should not.
var ErrSource = errors.New("the release source does not answer")

// Release is a release found at the source, its manifest checked.
type Release struct {
	Tag      string    `json:"tag"`
	Version  string    `json:"version"`
	Manifest *Manifest `json:"-"`
	// PageURL is the release's page with its notes.
	PageURL string `json:"page_url"`
	// assets are the downloads by file name, sizes their sizes as the
	// source states them (unsigned: good for an estimate only).
	assets map[string]string
	sizes  map[string]int64
	// direct is where its files are when the source's list was not to be had.
	direct string
	// manifestSum is the SHA-256 of the checked manifest's bytes (Exact).
	manifestSum string
}

// Asset is the download address of one of the release's files.
func (r *Release) Asset(name string) (string, bool) {
	u, ok := r.assets[name]
	if !ok && r.direct != "" {
		return r.direct + url.PathEscape(name), true
	}
	return u, ok
}

// AssetSize is the size the source states for one of the release's files,
// 0 when it states none.
func (r *Release) AssetSize(name string) int64 { return r.sizes[name] }

// Source finds releases. Base is the repository's API address; a test
// passes its own server.
type Source struct {
	Base string
	// Web is the repository's page, whose downloads have none of the API's
	// limits; empty takes GitHub's for a Base there, and none for another.
	Web    string
	Client *http.Client
	Keys   []ed25519.PublicKey
}

// CheckBase checks a source address: https, or http on a loopback
// address for tests.
func CheckBase(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("not an address")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return errors.New("not https")
}

// apiTimeout bounds a request to the source's API and the download of a
// manifest, its signature or a server binary. Tests make it shorter.
var apiTimeout = 2 * time.Minute

func (s Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: apiTimeout}
}

// bundleClient downloads an appliance bundle, a hundred megabytes and
// more, which a slow line does not fetch in apiTimeout: only the wait for
// the answer is bounded here, the whole by the root unit's context.
func (s Source) bundleClient() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = apiTimeout
	return &http.Client{Transport: t}
}

type ghRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	HTMLURL    string `json:"html_url"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// Newest finds the newest release of a channel whose manifest is signed
// with one of the keys and newer than current. It answers nil when there
// is none. A release whose signature does not check is an error, not a
// release that is skipped: someone replaced its files.
func (s Source) Newest(ctx context.Context, channel, current string) (*Release, error) {
	if err := CheckBase(s.Base); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSource, err)
	}
	var list []ghRelease
	if err := s.getJSON(ctx, strings.TrimSuffix(s.Base, "/")+"/releases?per_page=30", &list); err != nil {
		return s.latest(ctx, channel, current, err)
	}
	var best *ghRelease
	bestVersion := ""
	for i := range list {
		r := &list[i]
		v := strings.TrimPrefix(r.Tag, "v")
		// The stable channel takes no pre-release, by GitHub's list or by
		// its name, which the signed manifest must repeat
		pre := r.Prerelease || strings.Contains(v, "-")
		if r.Draft || (pre && channel != ChannelPrerelease) || !versionPattern.MatchString(v) {
			continue
		}
		if bestVersion != "" {
			if c, _ := Compare(v, bestVersion); c <= 0 {
				continue
			}
		} else if c, ok := Compare(v, current); ok && c <= 0 {
			// A build that is no release ("dev") takes any release.
			continue
		}
		best, bestVersion = r, v
	}
	if best == nil {
		return nil, nil
	}
	rel := &Release{Tag: best.Tag, Version: bestVersion, PageURL: best.HTMLURL, assets: map[string]string{}, sizes: map[string]int64{}}
	for _, a := range best.Assets {
		rel.assets[a.Name], rel.sizes[a.Name] = a.URL, a.Size
	}
	data, err := s.fetch(ctx, rel, ManifestName, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	sig, err := s.fetch(ctx, rel, ManifestSigName, 1024)
	if err != nil {
		return nil, err
	}
	m, err := Verify(data, sig, s.Keys)
	if err != nil {
		return nil, err
	}
	if m.Version != rel.Version {
		return nil, fmt.Errorf("%w: the tag says %s, the manifest %s", ErrBadManifest, rel.Version, m.Version)
	}
	// What is signed decides, not how GitHub lists the release
	if m.Prerelease && channel != ChannelPrerelease {
		return nil, fmt.Errorf("%w: %s is listed as a release, its signed manifest says pre-release", ErrBadManifest, rel.Version)
	}
	rel.Manifest = m
	return rel, nil
}

// Exact finds the release of one version and checks its manifest.
func (s Source) Exact(ctx context.Context, version string) (*Release, error) {
	if err := CheckBase(s.Base); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSource, err)
	}
	if !versionPattern.MatchString(version) {
		return nil, fmt.Errorf("%w: version %q", ErrBadManifest, version)
	}
	var r ghRelease
	if err := s.getJSON(ctx, strings.TrimSuffix(s.Base, "/")+"/releases/tags/v"+url.PathEscape(version), &r); err != nil {
		return s.tagged(ctx, version, err)
	}
	rel := &Release{Tag: r.Tag, Version: version, PageURL: r.HTMLURL, assets: map[string]string{}, sizes: map[string]int64{}}
	for _, a := range r.Assets {
		rel.assets[a.Name], rel.sizes[a.Name] = a.URL, a.Size
	}
	return s.checked(ctx, rel, version)
}

// web is the address of the repository's page without a slash at its end, empty
// when there is none.
func (s Source) web() string {
	if s.Web != "" {
		return strings.TrimSuffix(s.Web, "/")
	}
	if repo, ok := strings.CutPrefix(strings.TrimSuffix(s.Base, "/"), "https://api.github.com/repos/"); ok {
		return "https://github.com/" + repo
	}
	return ""
}

// latest is Newest without the API, which did not answer with why: GitHub's page has
// the newest full release under an address of its own. A release that does not check
// is an error here too; when the page does not answer either, why is.
func (s Source) latest(ctx context.Context, channel, current string, why error) (*Release, error) {
	if s.web() == "" || ctx.Err() != nil {
		return nil, why
	}
	data, err := s.fetch(ctx, &Release{direct: s.web() + "/releases/latest/download/"}, ManifestName, maxManifestBytes)
	if err != nil {
		return nil, why
	}
	// Only which version to look at; its manifest is checked there
	var named struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &named) != nil || !versionPattern.MatchString(named.Version) {
		return nil, why
	}
	if c, ok := Compare(named.Version, current); ok && c <= 0 {
		if channel == ChannelPrerelease {
			return nil, why // only the list names those
		}
		return nil, nil
	}
	rel, err := s.tagged(ctx, named.Version, why)
	if err == nil && rel.Manifest.Prerelease && channel != ChannelPrerelease {
		return nil, fmt.Errorf("%w: %s is the latest release, its signed manifest says pre-release", ErrBadManifest, rel.Version)
	}
	return rel, err
}

// tagged is Exact without the API, which did not answer with why.
func (s Source) tagged(ctx context.Context, version string, why error) (*Release, error) {
	if s.web() == "" || ctx.Err() != nil {
		return nil, why
	}
	tag := "v" + version
	rel, err := s.checked(ctx, &Release{Tag: tag, Version: version, PageURL: s.web() + "/releases/tag/" + url.PathEscape(tag),
		direct: s.web() + "/releases/download/" + url.PathEscape(tag) + "/"}, version)
	if errors.Is(err, ErrSource) {
		return nil, why
	}
	return rel, err
}

// checked reads the manifest of a release of that version and checks it.
func (s Source) checked(ctx context.Context, rel *Release, version string) (*Release, error) {
	data, err := s.fetch(ctx, rel, ManifestName, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	sig, err := s.fetch(ctx, rel, ManifestSigName, 1024)
	if err != nil {
		return nil, err
	}
	m, err := Verify(data, sig, s.Keys)
	if err != nil {
		return nil, err
	}
	if m.Version != version {
		return nil, fmt.Errorf("%w: asked for %s, the manifest says %s", ErrBadManifest, version, m.Version)
	}
	sum := sha256.Sum256(data)
	rel.Manifest, rel.manifestSum = m, hexSum(sum[:])
	return rel, nil
}

func (s Source) getJSON(ctx context.Context, address string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSource, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "neopbx-server")
	res, err := s.client().Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSource, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: HTTP %d%s", ErrSource, res.StatusCode, reason(res.Body))
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(into); err != nil {
		return fmt.Errorf("%w: %v", ErrSource, err)
	}
	return nil
}

// reason is what GitHub says about a refusal, for the log.
func reason(body io.Reader) string {
	var said struct {
		Message string `json:"message"`
	}
	if json.NewDecoder(io.LimitReader(body, 1<<16)).Decode(&said) != nil || said.Message == "" {
		return ""
	}
	line := []rune(strings.Join(strings.Fields(said.Message), " "))
	return ": " + string(line[:min(len(line), 200)])
}

func (s Source) fetch(ctx context.Context, rel *Release, name string, limit int64) ([]byte, error) {
	address, ok := rel.Asset(name)
	if !ok {
		return nil, fmt.Errorf("%w: the release has no %s", ErrBadManifest, name)
	}
	body, err := s.open(ctx, s.client(), address)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSource, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: %s is too large", ErrBadManifest, name)
	}
	return data, nil
}

// open starts a download; the address must be https (or loopback http,
// like the source).
func (s Source) open(ctx context.Context, c *http.Client, address string) (io.ReadCloser, error) {
	if err := CheckBase(address); err != nil && !strings.HasPrefix(address, "https://") {
		return nil, fmt.Errorf("%w: download address %v", ErrSource, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSource, err)
	}
	req.Header.Set("User-Agent", "neopbx-server")
	res, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSource, err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%w: HTTP %d for a download", ErrSource, res.StatusCode)
	}
	return res.Body, nil
}
