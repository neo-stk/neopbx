package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// desktopProduct is what the desktop app's updater asks of a manifest
// (apps/mobile/lib/features/desktop/updates/desktop_updater.dart), on a
// release tagged desktop-vX.Y.Z (#1519).
const desktopProduct = "neopbx-desktop"

var (
	desktopSystems = map[string]bool{"windows": true, "macos": true, "linux": true}
	desktopVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)
	desktopName    = regexp.MustCompile(`^neopbx-desktop-[A-Za-z0-9._-]{1,120}$`)
)

// desktopFile reads the system and the processor from a desktop package's
// name, as the package scripts write it:
// neopbx-desktop-<version>-<os>-<arch>.<kind>.
func desktopFile(name, version string) (goos, arch string, ok bool) {
	if !desktopName.MatchString(name) {
		return "", "", false
	}
	rest, ok := strings.CutPrefix(name, desktopProduct+"-"+version+"-")
	if !ok {
		return "", "", false
	}
	goos, rest, ok = strings.Cut(rest, "-")
	if !ok || !desktopSystems[goos] {
		return "", "", false
	}
	arch, kind, ok := strings.Cut(rest, ".")
	if !ok || arch == "" || kind == "" {
		return "", "", false
	}
	return goos, arch, true
}

// desktop writes manifest.json and manifest.json.sig for the desktop app's
// packages in -dir, signed with RELEASE_SIGNING_KEY. Any other file there is
// refused: a release holds the packages and nothing else.
func desktop(args []string, getenv func(string) string, stdout io.Writer) error {
	fs := flag.NewFlagSet("desktop", flag.ContinueOnError)
	dir := fs.String("dir", "", "folder of the release's packages")
	version := fs.String("version", "", "the release's version (X.Y.Z, the tag desktop-vX.Y.Z)")
	commit := fs.String("commit", "", "the release's commit")
	pre := fs.Bool("prerelease", false, "a pre-release (the updater's prerelease channel)")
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
	if *dir == "" || !desktopVersion.MatchString(*version) {
		return errors.New("-dir and a -version X.Y.Z are needed")
	}
	entries, err := os.ReadDir(*dir)
	if err != nil {
		return err
	}
	m := updater.Manifest{SchemaVersion: 1, Product: desktopProduct, Version: *version, Commit: *commit,
		CreatedAt: time.Now().UTC().Truncate(time.Second), Prerelease: *pre, Files: []updater.File{}}
	for _, e := range entries {
		name := e.Name()
		if name == updater.ManifestName || name == updater.ManifestSigName {
			continue
		}
		goos, arch, ok := desktopFile(name, *version)
		if !e.Type().IsRegular() || !ok {
			return fmt.Errorf("%s is no package of the desktop app %s", name, *version)
		}
		sum, size, err := fileSum(filepath.Join(*dir, name))
		if err != nil {
			return err
		}
		m.Files = append(m.Files, updater.File{Name: name, OS: goos, Arch: arch, SizeBytes: size, SHA256: sum})
	}
	if len(m.Files) == 0 {
		return fmt.Errorf("no packages of the desktop app %s in %s", *version, *dir)
	}
	sort.Slice(m.Files, func(i, j int) bool { return m.Files[i].Name < m.Files[j].Name })
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{
		updater.ManifestName:    data,
		updater.ManifestSigName: ed25519.Sign(key, data),
	} {
		if err := os.WriteFile(filepath.Join(*dir, name), content, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "Signed the desktop app %s: %d packages\n", *version, len(m.Files))
	return nil
}

// desktopVerify checks a desktop release as the app's updater does: the
// signature with -key, the product, the version, and each package's name,
// size and sum.
func desktopVerify(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("desktop-verify", flag.ContinueOnError)
	dir := fs.String("dir", "", "folder of the release's packages")
	keyFile := fs.String("key", "", "the public key (PEM)")
	version := fs.String("version", "", "the version the release must have")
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
	data, err := os.ReadFile(filepath.Join(*dir, updater.ManifestName))
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(filepath.Join(*dir, updater.ManifestSigName))
	if err != nil {
		return err
	}
	if !updater.Signed(data, sig, keys) {
		return updater.ErrBadSignature
	}
	var m updater.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m.SchemaVersion != 1 || m.Product != desktopProduct || m.Version != *version || len(m.Files) == 0 {
		return fmt.Errorf("the manifest is not of the desktop app %s: %s %s", *version, m.Product, m.Version)
	}
	for _, f := range m.Files {
		goos, arch, ok := desktopFile(f.Name, m.Version)
		if !ok || goos != f.OS || arch != f.Arch {
			return fmt.Errorf("%s: its name and its system or processor differ", f.Name)
		}
		sum, size, err := fileSum(filepath.Join(*dir, f.Name))
		if err != nil {
			return err
		}
		if sum != f.SHA256 || size != f.SizeBytes {
			return fmt.Errorf("%s does not match the manifest", f.Name)
		}
	}
	fmt.Fprintf(stdout, "%s %s: the signature and %d packages check\n", m.Product, m.Version, len(m.Files))
	return nil
}
