package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// releaseKeyPEM is the release key, a copy of neopbx-server/updater/release-key.pub
// (the server's package does not build for Windows); TestTheReleaseKeyIsTheServers
// keeps the two equal.
//
//go:embed release-key.pub
var releaseKeyPEM []byte

// testReleaseKey is a key the CI's package job adds for its own signed
// test update (-ldflags -X, the raw ed25519 key in hex,
// apps/mobile/tool/fax_printer.sh); empty in every release build, which a
// check of the release workflow keeps so (.github/ci/test_ci.py).
var testReleaseKey string

// updateKeys are the keys an update's signed list is checked against.
func updateKeys() []ed25519.PublicKey {
	keys := releaseKeys(releaseKeyPEM)
	if raw, err := hex.DecodeString(testReleaseKey); err == nil && len(raw) == ed25519.PublicKeySize {
		keys = append(keys, ed25519.PublicKey(raw))
	}
	return keys
}

// releaseKeys reads the release keys of releaseKeyPEM; none when the build has none.
func releaseKeys(text []byte) []ed25519.PublicKey {
	var keys []ed25519.PublicKey
	for {
		var block *pem.Block
		block, text = pem.Decode(text)
		if block == nil {
			return keys
		}
		if block.Type != "PUBLIC KEY" {
			continue
		}
		if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
			if pub, ok := k.(ed25519.PublicKey); ok {
				keys = append(keys, pub)
			}
		}
	}
}

// checkUpdateCmd checks a desktop update package against its signed list
// for the administrator's raised update step of an app installed for the
// whole computer (P155): this program runs from the install folder, which
// only administrators can change, so the release key it carries is the
// computer's, not the account's. The step copies the list, its signature
// and the package into a folder only administrators can write and has them
// checked there before it starts the installer. Exit 0: the package is the
// one the signed list names for that version; 3: it is not.
func checkUpdateCmd(args []string) int {
	fs := flag.NewFlagSet("check-update", flag.ExitOnError)
	dir := fs.String("dir", "", "the folder with manifest.json, manifest.json.sig and the package")
	name := fs.String("name", "", "the package's file name in the list")
	version := fs.String("version", "", "the version it must be")
	_ = fs.Parse(args)
	if *dir == "" || *name == "" || *version == "" {
		usage()
	}
	if err := checkUpdate(*dir, *name, *version, updateKeys()); err != nil {
		fmt.Fprintln(os.Stderr, "check-update:", err)
		return 3
	}
	return 0
}

// desktopManifest is what the check reads of a desktop release's signed list.
type desktopManifest struct {
	Schema  int            `json:"schema_version"`
	Product string         `json:"product"`
	Version string         `json:"version"`
	Files   []manifestFile `json:"files"`
}

// manifestFile is one package of a release's signed list.
type manifestFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size_bytes"`
	SHA256 string `json:"sha256"`
}

// signedEntry reads the release's list in dir, checks its signature with
// keys and that it is this product's version, and gives the entry for the
// package name.
func signedEntry(dir, name, version string, keys []ed25519.PublicKey) (manifestFile, error) {
	if name != filepath.Base(name) || strings.ContainsAny(name, `\/:`) {
		return manifestFile{}, errors.New("not a file name")
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return manifestFile{}, err
	}
	sig, err := os.ReadFile(filepath.Join(dir, "manifest.json.sig"))
	if err != nil {
		return manifestFile{}, err
	}
	signed := false
	for _, k := range keys {
		if len(sig) == ed25519.SignatureSize && ed25519.Verify(k, manifest, sig) {
			signed = true
		}
	}
	if !signed {
		return manifestFile{}, errors.New("the list is not signed with the release key")
	}
	var m desktopManifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return manifestFile{}, err
	}
	if m.Schema != 1 || m.Product != "neopbx-desktop" || m.Version != version {
		return manifestFile{}, fmt.Errorf("the list is for %s %s", m.Product, m.Version)
	}
	for _, f := range m.Files {
		if f.Name == name {
			return f, nil
		}
	}
	return manifestFile{}, errors.New("the list names no such package")
}

func checkUpdate(dir, name, version string, keys []ed25519.PublicKey) error {
	f, err := signedEntry(dir, name, version, keys)
	if err != nil {
		return err
	}
	file, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer file.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(file, f.Size+1))
	if err != nil {
		return err
	}
	// The whole hash, every digit
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(f.SHA256) {
		return errors.New("the package is not the one the list names")
	}
	return nil
}

// checkHelperUpdate is what a helper that runs as the account checks itself before it installs anything, whoever
// started it: the package is the one its signed list, beside it, names for that version, and the version is newer
// than the app that runs. The Linux step looks at the installed package instead (install_update.go).
func checkHelperUpdate(pkg, version, running string) error {
	if !newerVersion(version, runningVersion(running)) {
		return fmt.Errorf("%q is not newer than %q, which runs", version, running)
	}
	return checkUpdate(filepath.Dir(pkg), filepath.Base(pkg), version, updateKeys())
}

// runningVersion is the version of the app that runs, as newerVersion reads it: a build between releases
// (X.Y.Z-dev.N) comes before the candidates of the release it names, as in the app (AppVersion).
func runningVersion(v string) string {
	v, _, _ = strings.Cut(v, "+")
	v, _, _ = strings.Cut(v, ".dev.") // X.Y.Z-rc.N.dev.M comes after the candidate N
	if base, _, pre := strings.Cut(v, "-"); pre && !versionRE.MatchString(v) {
		return base + "-rc.0"
	}
	return v
}

var versionRE = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-rc\.(\d{1,6}))?$`)

// newerVersion reports whether a is newer than b, X.Y.Z or X.Y.Z-rc.N.
func newerVersion(a, b string) bool {
	x, y := versionRE.FindStringSubmatch(a), versionRE.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 4; i++ {
		// A release is newer than its candidates
		if i == 4 && (x[i] == "" || y[i] == "") {
			return x[i] == "" && y[i] != ""
		}
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// releaseBuildCmd fails for a program that carries CI's test key: the release's build runs it on what it packed.
func releaseBuildCmd() int {
	if testReleaseKey != "" {
		fmt.Fprintln(os.Stderr, "release-build: this program takes updates signed with a test key")
		return 1
	}
	fmt.Println("release-build: this program takes the release key only")
	return 0
}
