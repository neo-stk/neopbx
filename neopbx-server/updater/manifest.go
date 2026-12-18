package updater

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Product is the name every manifest must carry.
const Product = "neopbx-server"

// The files of a release besides the binaries.
const (
	ManifestName     = "manifest.json"
	ManifestSigName  = "manifest.json.sig"
	SumsName         = "SHA256SUMS"
	SumsSigName      = "SHA256SUMS.sig"
	maxManifestBytes = 1 << 20
)

// Manifest says what a release is.
type Manifest struct {
	SchemaVersion int       `json:"schema_version"`
	Product       string    `json:"product"`
	Version       string    `json:"version"`
	Commit        string    `json:"commit"`
	CreatedAt     time.Time `json:"created_at"`
	Prerelease    bool      `json:"prerelease"`
	Files         []File    `json:"files"`
}

// File is one binary of a release.
type File struct {
	Name      string `json:"name"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// The errors a check of a release can end in; the routes answer each with
// its own code.
var (
	ErrNoKey        = errors.New("this build has no release key")
	ErrBadSignature = errors.New("the release's signature does not check")
	ErrBadManifest  = errors.New("the release's manifest does not read")
	ErrNoPlatform   = errors.New("the release has no binary for this machine")
	ErrBadBinary    = errors.New("the downloaded binary does not match the manifest")
)

var (
	versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})(-[0-9A-Za-z.-]{1,40})?$`)
	namePattern    = regexp.MustCompile(`^neopbx-server-[a-z0-9]+-[a-z0-9]+$`)
	sumPattern     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Verify checks the signature over data with every key and reads the
// manifest. It fails without a key: an unsigned release is never trusted.
func Verify(data, sig []byte, keys []ed25519.PublicKey) (*Manifest, error) {
	if len(keys) == 0 {
		return nil, ErrNoKey
	}
	if !Signed(data, sig, keys) {
		return nil, ErrBadSignature
	}
	return ParseManifest(data)
}

// Signed reports whether sig is a signature of data by one of the keys.
func Signed(data, sig []byte, keys []ed25519.PublicKey) bool {
	if len(sig) != ed25519.SignatureSize {
		return false
	}
	for _, k := range keys {
		if len(k) == ed25519.PublicKeySize && ed25519.Verify(k, data, sig) {
			return true
		}
	}
	return false
}

// ParseManifest reads and checks a manifest without its signature.
func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) > maxManifestBytes {
		return nil, fmt.Errorf("%w: too large", ErrBadManifest)
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	switch {
	case m.SchemaVersion != 1:
		return nil, fmt.Errorf("%w: schema_version %d", ErrBadManifest, m.SchemaVersion)
	case m.Product != Product:
		return nil, fmt.Errorf("%w: product %q", ErrBadManifest, m.Product)
	case !versionPattern.MatchString(m.Version):
		return nil, fmt.Errorf("%w: version %q", ErrBadManifest, m.Version)
	case len(m.Files) == 0:
		return nil, fmt.Errorf("%w: no files", ErrBadManifest)
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		if !namePattern.MatchString(f.Name) || f.Name != Product+"-"+f.OS+"-"+f.Arch || seen[f.Name] ||
			!sumPattern.MatchString(f.SHA256) || f.SizeBytes <= 0 || f.SizeBytes > 1<<30 {
			return nil, fmt.Errorf("%w: file %q", ErrBadManifest, f.Name)
		}
		seen[f.Name] = true
	}
	return &m, nil
}

// For is the release's binary for a platform.
func (m *Manifest) For(goos, goarch string) (File, error) {
	for _, f := range m.Files {
		if f.OS == goos && f.Arch == goarch {
			return f, nil
		}
	}
	return File{}, ErrNoPlatform
}

// Sums is the text of SHA256SUMS for files (name to hex SHA-256), in the
// form sha256sum writes and "sha256sum -c" reads.
func Sums(files map[string]string) []byte {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var b bytes.Buffer
	for _, n := range names {
		fmt.Fprintf(&b, "%s  %s\n", files[n], n)
	}
	return b.Bytes()
}

// ParseSums reads SHA256SUMS into name to sum.
func ParseSums(text []byte) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(text))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		sum, name, ok := strings.Cut(line, "  ")
		if !ok || !sumPattern.MatchString(sum) || name == "" || strings.ContainsAny(name, "/\\ ") {
			return nil, fmt.Errorf("SHA256SUMS: line %q does not read", line)
		}
		out[name] = sum
	}
	return out, sc.Err()
}

// Compare compares two versions X.Y.Z with an optional pre-release after
// a hyphen: -1, 0 or 1. A pre-release comes before its release; two
// pre-releases compare as SemVer says (comparePre). ok is false when
// either does not read.
func Compare(a, b string) (cmp int, ok bool) {
	pa, ra, okA := split(a)
	pb, rb, okB := split(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1, true
			}
			return 1, true
		}
	}
	switch {
	case ra == rb:
		return 0, true
	case ra == "":
		return 1, true
	case rb == "":
		return -1, true
	}
	return comparePre(ra, rb), true
}

// comparePre compares two pre-releases identifier by identifier, split at
// the dots: two numbers as numbers (rc.9 before rc.10), a number before a
// word, two words as text; when one runs out first it comes first
// (rc.1 before rc.1.dev.1).
func comparePre(a, b string) int {
	ia, ib := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(ia) && i < len(ib); i++ {
		na, errA := strconv.ParseUint(ia[i], 10, 64)
		nb, errB := strconv.ParseUint(ib[i], 10, 64)
		switch {
		case errA == nil && errB == nil:
			if na != nb {
				return cmpOf(na < nb)
			}
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		case ia[i] != ib[i]:
			return cmpOf(ia[i] < ib[i])
		}
	}
	switch {
	case len(ia) == len(ib):
		return 0
	case len(ia) < len(ib):
		return -1
	}
	return 1
}

func cmpOf(less bool) int {
	if less {
		return -1
	}
	return 1
}

func split(v string) ([3]int, string, bool) {
	var out [3]int
	if !versionPattern.MatchString(v) {
		return out, "", false
	}
	core, pre, _ := strings.Cut(v, "-")
	for i, p := range strings.Split(core, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, "", false
		}
		out[i] = n
	}
	return out, pre, true
}

func hexSum(sum []byte) string { return hex.EncodeToString(sum) }
