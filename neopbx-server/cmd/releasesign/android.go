package main

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// The Android app comes with the desktop app's release (the tag
// desktop-vX.Y.Z): its APK, and a signed list of its own beside the desktop
// app's manifest.json, which no desktop app reads (docs/updates.md, The
// Android app).
const (
	androidProduct     = "neopbx-android"
	androidManifest    = "android-manifest.json"
	androidManifestSig = "android-manifest.json.sig"
	androidPackage     = "org.neopbx.app"
)

// androidCertificate is the SHA-256 of the certificate every APK of ours is
// signed with, as the app has it (lib/features/updates/android_certificate.dart).
//
//go:embed android-certificate.txt
var androidCertificateText string

var (
	// The versions an APK is made for: a release or a release candidate.
	androidVersion = regexp.MustCompile(`^(\d{1,3})\.(\d{1,2})\.(\d{1,2})(?:-rc\.(\d{1,3}))?$`)
	sha256Hex      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// androidFile is one APK in the manifest.
type androidFile struct {
	updater.File
	// VersionCode is Android's own number of the version; an update has a
	// higher one.
	VersionCode int `json:"version_code"`
}

// androidRelease is the signed list of the Android app.
type androidRelease struct {
	SchemaVersion int       `json:"schema_version"`
	Product       string    `json:"product"`
	Version       string    `json:"version"`
	Commit        string    `json:"commit"`
	CreatedAt     time.Time `json:"created_at"`
	Prerelease    bool      `json:"prerelease"`
	// Package and Certificate are what the app asks of the APK before it
	// hands it to Android.
	Package     string        `json:"package"`
	Certificate string        `json:"certificate_sha256"`
	Files       []androidFile `json:"files"`
}

// androidVersionCode is Android's number of a version: the three parts, then
// the candidate's number, or 900 for the release itself, so that it is above
// its candidates. 901 to 999 are free for a store's own builds of a release.
func androidVersionCode(version string) (int, error) {
	m := androidVersion.FindStringSubmatch(version)
	if m == nil {
		return 0, fmt.Errorf("%q is no version X.Y.Z or X.Y.Z-rc.N", version)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	last := 900
	if m[4] != "" {
		last, _ = strconv.Atoi(m[4])
		if last < 1 || last >= 900 {
			return 0, fmt.Errorf("%s: a candidate's number is 1 to 899", version)
		}
	}
	code := (major*10000+minor*100+patch)*1000 + last
	// Android's stores take no more than this
	if code <= 900 || code > 2_100_000_000 {
		return 0, fmt.Errorf("%s has no version code Android takes", version)
	}
	return code, nil
}

func androidName(version string) string { return androidProduct + "-" + version + "-arm64.apk" }

// fingerprint reads a certificate's SHA-256 as apksigner or keytool print it,
// with or without colons.
func fingerprint(text string) (string, error) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		s := strings.ToLower(strings.ReplaceAll(line, ":", ""))
		if !sha256Hex.MatchString(s) {
			break
		}
		return s, nil
	}
	return "", errors.New("no SHA-256 of a certificate")
}

// androidInfoCommand prints what the build and the signing job need for a
// version: its version code, the APK's name and the certificate it must have.
func androidInfoCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("android-info", flag.ContinueOnError)
	version := fs.String("version", "", "the release's version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	code, err := androidVersionCode(*version)
	if err != nil {
		return err
	}
	cert, err := fingerprint(androidCertificateText)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "code=%d\nname=%s\ncertificate=%s\npackage=%s\n", code, androidName(*version), cert, androidPackage)
	return nil
}

// android writes android-manifest.json and its signature for the APK in
// -dir, signed with RELEASE_SIGNING_KEY. The other files there are the
// desktop app's, and stay as they are.
func android(args []string, getenv func(string) string, stdout io.Writer) error {
	fs := flag.NewFlagSet("android", flag.ContinueOnError)
	dir := fs.String("dir", "", "folder with the APK")
	version := fs.String("version", "", "the release's version")
	commit := fs.String("commit", "", "the release's commit")
	certificate := fs.String("certificate", "", "the SHA-256 of the APK's certificate; empty is the release's own")
	pre := fs.Bool("prerelease", false, "a pre-release")
	if err := fs.Parse(args); err != nil {
		return err
	}
	raw := getenv("RELEASE_SIGNING_KEY")
	if strings.TrimSpace(raw) == "" {
		return errors.New("RELEASE_SIGNING_KEY is empty: a release is never published unsigned")
	}
	key, err := updater.ParsePrivateKey([]byte(raw))
	if err != nil {
		return fmt.Errorf("RELEASE_SIGNING_KEY: %w", err)
	}
	if *dir == "" || !desktopCommit.MatchString(*commit) {
		return errors.New("-dir and the -commit's 40 hex characters are needed")
	}
	code, err := androidVersionCode(*version)
	if err != nil {
		return err
	}
	if *pre != strings.Contains(*version, "-") {
		return fmt.Errorf("%s and -prerelease=%v do not go together", *version, *pre)
	}
	if *certificate == "" {
		*certificate = androidCertificateText
	}
	cert, err := fingerprint(*certificate)
	if err != nil {
		return err
	}
	name := androidName(*version)
	path := filepath.Join(*dir, name)
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not there", name)
	}
	sum, size, err := fileSum(path)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(androidRelease{
		SchemaVersion: 1, Product: androidProduct, Version: *version, Commit: *commit,
		CreatedAt: time.Now().UTC().Truncate(time.Second), Prerelease: *pre,
		Package: androidPackage, Certificate: cert,
		Files: []androidFile{{VersionCode: code,
			File: updater.File{Name: name, OS: "android", Arch: "arm64", SizeBytes: size, SHA256: sum}}},
	}, "", "  ")
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{androidManifest: data, androidManifestSig: ed25519.Sign(key, data)} {
		if err := os.WriteFile(filepath.Join(*dir, name), content, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "Signed the Android app %s (version code %d)\n", *version, code)
	return nil
}

// androidVerify checks the Android app's part of a release as the app does:
// the signature, the product, the version and its code, the package, the
// certificate, and the APK's size and sum.
func androidVerify(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("android-verify", flag.ContinueOnError)
	dir := fs.String("dir", "", "folder of the release's files")
	keyFile := fs.String("key", "", "the public key (PEM)")
	version := fs.String("version", "", "the version the release must have")
	certificate := fs.String("certificate", "", "the SHA-256 of the APK's certificate; empty is the release's own")
	if err := fs.Parse(args); err != nil {
		return err
	}
	text, err := os.ReadFile(*keyFile)
	if err != nil {
		return err
	}
	keys, err := updater.ParseKeys(text)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(*dir, androidManifest))
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(filepath.Join(*dir, androidManifestSig))
	if err != nil {
		return err
	}
	if !updater.Signed(data, sig, keys) {
		return updater.ErrBadSignature
	}
	var m androidRelease
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	code, err := androidVersionCode(*version)
	if err != nil {
		return err
	}
	if *certificate == "" {
		*certificate = androidCertificateText
	}
	cert, err := fingerprint(*certificate)
	if err != nil {
		return err
	}
	if m.SchemaVersion != 1 || m.Product != androidProduct || m.Version != *version || !desktopCommit.MatchString(m.Commit) ||
		m.Prerelease != strings.Contains(*version, "-") {
		return fmt.Errorf("the manifest is not of the Android app %s: %s %s", *version, m.Product, m.Version)
	}
	if m.Package != androidPackage || m.Certificate != cert {
		return fmt.Errorf("the manifest names the package %s with the certificate %s", m.Package, m.Certificate)
	}
	if len(m.Files) != 1 || m.Files[0].Name != androidName(*version) || m.Files[0].OS != "android" ||
		m.Files[0].Arch != "arm64" || m.Files[0].VersionCode != code {
		return errors.New("the manifest names other files than the release has")
	}
	sum, size, err := fileSum(filepath.Join(*dir, m.Files[0].Name))
	if err != nil {
		return err
	}
	if sum != m.Files[0].SHA256 || size != m.Files[0].SizeBytes {
		return fmt.Errorf("%s does not match the manifest", m.Files[0].Name)
	}
	fmt.Fprintf(stdout, "%s %s: the signature and the APK check\n", m.Product, m.Version)
	return nil
}
