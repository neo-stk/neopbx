package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// bumpVersion is "bump-version": the product version lives in VERSION
// and is repeated in the files of versionRules. --verify checks that they
// all name VERSION's version, --sync writes it into those that drifted,
// and --patch, --release and --set X.Y.Z bump it everywhere. --release and
// --set make a release and open its section in CHANGELOG.md. --patch is
// the development build's bump after every push to main: it leaves the
// changelog alone, so entries stay under Unreleased until a release. A
// version may carry a pre-release suffix (1.2.0-rc.1, for a release
// candidate tagged v1.2.0-rc.1). --list-paths prints the files a bump can write,
// for "git add" in the bump workflows.
func bumpVersion(root string, args []string, stdout, stderr io.Writer) int {
	b := versionBump{root: root, stdout: stdout, stderr: stderr, now: time.Now, getenv: os.Getenv}
	code, err := b.run(args)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return code
}

const bumpUsage = `Usage: go run ./cmd/repotool bump-version [--patch | --release | --set X.Y.Z[-rc.N]] [--dry-run] [--verify] [--list-paths]

  --patch       The bump after a push to main, a build below the next release; CHANGELOG.md
                stays as it is: 1.2.0 becomes 1.2.1-dev.1, 1.2.1-dev.1 becomes 1.2.1-dev.2,
                1.2.0-rc.1 becomes 1.2.0-rc.1.dev.1
  --release     Next feature release, year.release.fix: 27.1.3 becomes 27.2.0, the first one of 2028 is
                28.1.0; opens its CHANGELOG.md section
  --set X.Y.Z   Set explicit version, or X.Y.Z-rc.N for a release candidate (1.2.0-rc.1), and open its CHANGELOG.md section
  --verify      Exit 1 if a version file disagrees with VERSION
  --sync        Write VERSION into the version files that drifted (no bump)
  --list-paths  Print managed file paths (one per line) for CI git add
  --dry-run     Print planned version without writing files
`

// nextRelease is the next feature release after major.minor.patch with the
// pre-release suffix (empty, "-dev.N", "-rc.N"). Versions are YY.R.F: the
// release's year, its number in that year and the fix. The first release of
// a year is YY.1.0, and a candidate of YY.R.0 becomes YY.R.0.
func nextRelease(major, minor, patch int, suffix string, now time.Time) string {
	year := now.UTC().Year() % 100
	switch {
	case major < year:
		return fmt.Sprintf("%d.1.0", year)
	case patch == 0 && suffix != "":
		return fmt.Sprintf("%d.%d.0", major, minor)
	}
	return fmt.Sprintf("%d.%d.0", major, minor+1)
}

// reSemver is a version: X.Y.Z, with a pre-release suffix of semver's
// dot-separated identifiers (1.2.0-rc.1) or without.
var reSemver = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// releaseVersion is what --set takes: a release, or a release candidate
// rc.N. Another pre-release name could sort below the builds of the same
// version (beta < dev.1), so the updater would never offer it.
var releaseVersion = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-rc\.[1-9]\d*)?$`)

// devSuffix is a build's counter at the end of a pre-release
var devSuffix = regexp.MustCompile(`(^|\.)dev\.(\d+)$`)

// devBuild is the version of the next build on main after
// major.minor.patch with the pre-release pre: always below the next
// release, so a release made later with --set or --release is newer than
// every build before it. After a release the next patch's first build
// (1.2.1-dev.1), after a pre-release its first build (1.2.0-rc.1.dev.1),
// after a build the next one.
func devBuild(major, minor, patch int, pre string) string {
	if pre == "" {
		return fmt.Sprintf("%d.%d.%d-dev.1", major, minor, patch+1)
	}
	if m := devSuffix.FindStringSubmatchIndex(pre); m != nil {
		n, _ := strconv.Atoi(pre[m[4]:m[5]])
		return fmt.Sprintf("%d.%d.%d-%s%d", major, minor, patch, pre[:m[4]], n+1)
	}
	return fmt.Sprintf("%d.%d.%d-%s.dev.1", major, minor, patch, pre)
}

// versionRule is a file that carries the version: extract reads it (""
// when the file names none), apply writes another.
type versionRule struct {
	path    string
	extract func(content string) string
	apply   func(content, version string) string
}

// versionRules are the files besides VERSION that name the version. Add
// a file here in the pull request that adds the file.
var versionRules = []versionRule{
	{path: "VERSION", extract: strings.TrimSpace, apply: wholeFile},
	{path: "neopbx-server/internal/productversion/VERSION", extract: strings.TrimSpace, apply: wholeFile},
	// The server image's version label
	{path: "docker/Dockerfile", extract: firstGroup(reImageLabel), apply: replaceGroup(reImageLabel)},
	// The image tag compose.yml runs when .env names none
	{path: "install/compose.yml", extract: firstGroup(reServerTag), apply: replaceGroup(reServerTag)},
	// The installer and the Docker manager say which version they are
	{path: "install/install.sh", extract: firstGroup(reScriptVersion), apply: replaceGroup(reScriptVersion)},
	{path: "install/neopbx-docker.sh", extract: firstGroup(reScriptVersion), apply: replaceGroup(reScriptVersion)},
	// The native manager says which version it is; the build it pins to
	// download is written by native-pins, not here
	{path: "install/neopbx.sh", extract: firstGroup(reScriptVersion), apply: replaceGroup(reScriptVersion)},
	// The Helm chart uses appVersion as the default server image tag.
	{path: "deploy/helm/neopbx/Chart.yaml", extract: firstGroup(reChartAppVersion), apply: replaceGroup(reChartAppVersion)},
}

var (
	reImageLabel      = regexp.MustCompile(`org\.opencontainers\.image\.version="([^"\n]*)"`)
	reServerTag       = regexp.MustCompile(`\$\{SERVER_TAG:-([^}\n]*)\}`)
	reChartAppVersion = regexp.MustCompile(`(?m)^appVersion: "([^"\n]*)"$`)
	reScriptVersion   = regexp.MustCompile(`(?m)^VERSION="([^"\n]*)"$`)
)

// firstGroup reads the first match's group, "" without a match.
func firstGroup(re *regexp.Regexp) func(string) string {
	return func(content string) string {
		if m := re.FindStringSubmatch(content); m != nil {
			return m[1]
		}
		return ""
	}
}

// replaceGroup writes the version into the first match's group and leaves
// the rest of the file as it is. A file without a match stays unchanged,
// which --verify then reports.
func replaceGroup(re *regexp.Regexp) func(string, string) string {
	return func(content, version string) string {
		m := re.FindStringSubmatchIndex(content)
		if m == nil {
			return content
		}
		return content[:m[2]] + version + content[m[3]:]
	}
}

const changelogPath = "CHANGELOG.md"

func wholeFile(_, version string) string { return version + "\n" }

// versionBump runs the command; now and getenv are the clock and the
// environment, which tests replace.
type versionBump struct {
	root           string
	stdout, stderr io.Writer
	now            func() time.Time
	getenv         func(string) string
}

func (b versionBump) run(args []string) (int, error) {
	dryRun := slices.Contains(args, "--dry-run")
	prefix := ""
	if dryRun {
		prefix = "[dry-run] "
	}

	if slices.Contains(args, "--list-paths") {
		for _, r := range versionRules {
			fmt.Fprintln(b.stdout, r.path)
		}
		fmt.Fprintln(b.stdout, changelogPath)
		return 0, nil
	}
	if slices.Contains(args, "--verify") {
		return b.verify()
	}
	if slices.Contains(args, "--sync") {
		canonical, err := b.canonical()
		if err != nil {
			return 1, err
		}
		changed, err := b.applyToFiles(canonical, dryRun)
		if err != nil {
			return 1, err
		}
		if len(changed) > 0 {
			fmt.Fprintf(b.stdout, "%sSynced drifted files to VERSION (%s):\n", prefix, canonical)
			for _, f := range changed {
				fmt.Fprintf(b.stdout, "  - %s\n", f)
			}
		} else {
			fmt.Fprintf(b.stdout, "%sAll version files already match VERSION (%s).\n", prefix, canonical)
		}
		return 0, nil
	}

	next := ""
	// Only a release gets a section in the changelog
	release := !slices.Contains(args, "--patch")
	switch {
	case slices.Contains(args, "--patch"), slices.Contains(args, "--release"):
		canonical, err := b.canonical()
		if err != nil {
			return 1, err
		}
		m := reSemver.FindStringSubmatch(canonical)
		major, _ := strconv.Atoi(m[1])
		minor, _ := strconv.Atoi(m[2])
		patch, _ := strconv.Atoi(m[3])
		if slices.Contains(args, "--patch") {
			next = devBuild(major, minor, patch, strings.TrimPrefix(m[4], "-"))
		} else {
			next = nextRelease(major, minor, patch, m[4], b.now())
		}
	default:
		if i := slices.Index(args, "--set"); i >= 0 && i+1 < len(args) && args[i+1] != "" {
			next = strings.TrimSpace(args[i+1])
			if !releaseVersion.MatchString(next) {
				fmt.Fprintln(b.stderr, "Invalid --set version (expected X.Y.Z or X.Y.Z-rc.N):", next)
				return 1, nil
			}
		}
	}
	if next == "" {
		fmt.Fprint(b.stdout, bumpUsage)
		return 1, nil
	}

	old, changed, err := b.apply(next, release, dryRun)
	if err != nil {
		return 1, err
	}
	fmt.Fprintf(b.stdout, "%sVersion %s → %s\n", prefix, old, next)
	if len(changed) > 0 {
		fmt.Fprintf(b.stdout, "%sUpdated files:\n", prefix)
		for _, f := range changed {
			fmt.Fprintf(b.stdout, "  - %s\n", f)
		}
	} else {
		fmt.Fprintf(b.stdout, "%sNo file changes required.\n", prefix)
	}
	return 0, nil
}

// canonical is the version in VERSION.
func (b versionBump) canonical() (string, error) {
	data, err := os.ReadFile(filepath.Join(b.root, "VERSION"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("VERSION file not found")
	}
	if err != nil {
		return "", err
	}
	version := strings.TrimSpace(string(data))
	if !reSemver.MatchString(version) {
		return "", fmt.Errorf("Invalid VERSION file content: %s", version)
	}
	return version, nil
}

// readRule is a rule's file, or false when it does not exist.
func (b versionBump) readRule(r versionRule) (string, bool, error) {
	data, err := os.ReadFile(filepath.Join(b.root, filepath.FromSlash(r.path)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return string(data), err == nil, err
}

func (b versionBump) verify() (int, error) {
	canonical, err := b.canonical()
	if err != nil {
		return 1, err
	}
	var mismatches []string
	for _, r := range versionRules {
		content, ok, err := b.readRule(r)
		switch {
		case err != nil:
			return 1, err
		case !ok:
			mismatches = append(mismatches, fmt.Sprintf("  - %s: expected %s, got (missing file)", r.path, canonical))
		default:
			if v := r.extract(content); v != canonical {
				if v == "" {
					v = "(not found)"
				}
				mismatches = append(mismatches, fmt.Sprintf("  - %s: expected %s, got %s", r.path, canonical, v))
			}
		}
	}
	if len(mismatches) > 0 {
		fmt.Fprintf(b.stderr, "Version mismatch detected (canonical VERSION = %s):\n", canonical)
		for _, m := range mismatches {
			fmt.Fprintln(b.stderr, m)
		}
		return 1, nil
	}
	fmt.Fprintf(b.stdout, "All version files match VERSION (%s).\n", canonical)
	return 0, nil
}

// applyToFiles writes version into every rule's file that exists and
// names another one, and returns those files.
func (b versionBump) applyToFiles(version string, dryRun bool) ([]string, error) {
	var changed []string
	for _, r := range versionRules {
		content, ok, err := b.readRule(r)
		if err != nil {
			return changed, err
		}
		if !ok {
			continue
		}
		if updated := r.apply(content, version); updated != content {
			changed = append(changed, r.path)
			if !dryRun {
				if err := os.WriteFile(filepath.Join(b.root, filepath.FromSlash(r.path)), []byte(updated), 0o644); err != nil {
					return changed, err
				}
			}
		}
	}
	return changed, nil
}

// apply bumps to next: the files, then for a release CHANGELOG.md.
func (b versionBump) apply(next string, release, dryRun bool) (string, []string, error) {
	old, err := b.canonical()
	if err != nil {
		return "", nil, err
	}
	if old == next {
		fmt.Fprintf(b.stdout, "Version already %s; nothing to bump.\n", next)
		return old, nil, nil
	}
	changed, err := b.applyToFiles(next, dryRun)
	if err != nil {
		return old, changed, err
	}
	if !release {
		return old, changed, nil
	}
	updated, err := b.updateChangelog(old, next, dryRun)
	if err != nil {
		return old, changed, err
	}
	if updated {
		changed = append(changed, changelogPath)
	}
	return old, changed, nil
}

// updateChangelog turns the Unreleased section into the new version's
// (or adds one), adds its release link at the end and opens a new
// Unreleased section. A changelog that has the version's section already
// stays as it is.
func (b versionBump) updateChangelog(old, next string, dryRun bool) (bool, error) {
	path := filepath.Join(b.root, changelogPath)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	content := string(data)
	today := b.now().UTC().Format("2006-01-02")
	const unreleased = "## [Unreleased]"
	header := "## [" + next + "] — " + today
	if strings.Contains(content, header) {
		return false, nil
	}
	if strings.Contains(content, unreleased) {
		content = strings.Replace(content, unreleased, header, 1)
	} else {
		content = header + "\n\n### Changed\n- Version bump to " + next + ".\n\n---\n\n" + content
	}
	// The link points at the release in the repository the workflow runs
	// in: the version before is a build on main, which has no tag to
	// compare with
	repository := b.getenv("GITHUB_REPOSITORY")
	if repository == "" {
		repository = "neo-stk/neopbx"
	}
	if !strings.Contains(content, "["+next+"]:") {
		content = strings.TrimRightFunc(content, unicode.IsSpace) + "\n[" + next + "]: https://github.com/" + repository + "/releases/tag/v" + next + "\n"
	}
	content = "## [Unreleased]\n\n### Changed\n- _(none yet)_\n\n---\n\n" + content
	if !dryRun {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return false, err
		}
	}
	return true, nil
}
