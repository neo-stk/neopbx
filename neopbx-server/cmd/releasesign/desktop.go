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
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// desktopProduct is what the desktop app's updater asks of a manifest
// (apps/mobile/lib/features/desktop/updates/desktop_updater.dart), on a
// release tagged desktop-vX.Y.Z (#1519).
const desktopProduct = "neopbx-desktop"

// desktopPackages is what each build job of the release makes: the processor and the kind after the name's
// version and system, as the package scripts write them (apps/mobile/tool/package_*.sh). A job is named
// after its system, with the processor behind it where another job builds for the same system.
var desktopPackages = map[string][]string{
	"linux":         {"amd64.deb", "x86_64.AppImage", "x86_64.rpm"},
	"macos":         {"universal.dmg"},
	"windows":       {"x64.exe", "x64.msi"},
	"windows-arm64": {"arm64.exe", "arm64.msi"},
}

// desktopShipped are the jobs whose packages a release signs and publishes: they are its full set, each
// one there and nothing else.
var desktopShipped = []string{"linux", "macos", "windows", "windows-arm64"}

var (
	desktopVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)
	desktopName    = regexp.MustCompile(`^neopbx-desktop-[A-Za-z0-9._-]{1,120}$`)
	desktopCommit  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// desktopNames is the file names for version of what one job builds, or of the full set that ships ("").
func desktopNames(version, part string) []string {
	var names []string
	for of, packages := range desktopPackages {
		if part != "" && of != part || part == "" && !slices.Contains(desktopShipped, of) {
			continue
		}
		goos, _, _ := strings.Cut(of, "-")
		for _, p := range packages {
			names = append(names, desktopProduct+"-"+version+"-"+goos+"-"+p)
		}
	}
	sort.Strings(names)
	return names
}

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
	if !ok || !slices.ContainsFunc(desktopShipped, func(part string) bool {
		of, _, _ := strings.Cut(part, "-")
		return of == goos && slices.Contains(desktopPackages[part], rest)
	}) {
		return "", "", false
	}
	arch, _, _ = strings.Cut(rest, ".")
	return goos, arch, true
}

// desktopFullSet says what of the full set is missing from names.
func desktopFullSet(names []string, version string) error {
	var missing []string
	for _, want := range desktopNames(version, "") {
		if !slices.Contains(names, want) {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the desktop app %s is not complete without %s", version, strings.Join(missing, ", "))
	}
	return nil
}

// desktopNamesCommand prints the full set's names, of one build job with -os: the release workflow checks
// each build job's packages against it.
func desktopNamesCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("desktop-names", flag.ContinueOnError)
	version := fs.String("version", "", "the release's version")
	system := fs.String("os", "", "one build job: linux, macos, windows or windows-arm64")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !desktopVersion.MatchString(*version) || (*system != "" && desktopPackages[*system] == nil) {
		return errors.New("a -version X.Y.Z and an -os linux, macos, windows or windows-arm64 are needed")
	}
	for _, name := range desktopNames(*version, *system) {
		fmt.Fprintln(stdout, name)
	}
	return nil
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
	if *dir == "" || !desktopVersion.MatchString(*version) || !desktopCommit.MatchString(*commit) {
		return errors.New("-dir, a -version X.Y.Z and the -commit's 40 hex characters are needed")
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
	names := make([]string, 0, len(m.Files))
	for _, f := range m.Files {
		names = append(names, f.Name)
	}
	if err := desktopFullSet(names, *version); err != nil {
		return err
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
	if m.SchemaVersion != 1 || m.Product != desktopProduct || m.Version != *version || !desktopCommit.MatchString(m.Commit) {
		return fmt.Errorf("the manifest is not of the desktop app %s: %s %s", *version, m.Product, m.Version)
	}
	names := make([]string, 0, len(m.Files))
	for _, f := range m.Files {
		names = append(names, f.Name)
	}
	if err := desktopFullSet(names, m.Version); err != nil {
		return err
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
