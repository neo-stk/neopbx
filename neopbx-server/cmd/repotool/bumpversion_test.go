package main

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// versionTree is a repository whose files all name version v.
func versionTree(v string) map[string]string {
	return map[string]string{
		"VERSION": v + "\n",
		"neopbx-server/internal/productversion/VERSION": v + "\n",
		"docker/Dockerfile":                             "FROM scratch\nLABEL org.opencontainers.image.title=\"neopbx\" \\\n\torg.opencontainers.image.version=\"" + v + "\"\n",
		"install/compose.yml": "services:\n  server:\n    image: ${SERVER_IMAGE:-ghcr.io/neo-stk/neopbx}:${SERVER_TAG:-" + v + "}\n" +
			"  asterisk:\n    image: ${ASTERISK_IMAGE:-ghcr.io/neo-stk/neopbx-asterisk}:${ASTERISK_TAG:-24.0.0-6f9858e2db1c}\n",
		"install/install.sh":            "#!/bin/bash\nset -eu\n\nVERSION=\"" + v + "\"\necho \"$VERSION\"\n",
		"install/neopbx-docker.sh":      "#!/bin/bash\n# the VERSION=\"0.0.0\" in this comment is not the version\nVERSION=\"" + v + "\"\n",
		"install/neopbx.sh":             "#!/bin/bash\nVERSION=\"" + v + "\"\nPIN_VERSION=\"0.0.1\"\n",
		"deploy/helm/neopbx/Chart.yaml": "apiVersion: v2\nversion: 0.1.0\nappVersion: \"" + v + "\"\n",
		"CHANGELOG.md": "## [Unreleased]\n\n### Added\n- Something new.\n\n---\n\n## [" + v + "] — 2026-12-01\n\n### Changed\n- Older.\n\n" +
			"[" + v + "]: https://github.com/neo-stk/neopbx/compare/v0.9.0...v" + v + "\n",
	}
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for name := range versionTree("0.0.0") {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		got[name] = string(data)
	}
	return got
}

// runBump runs bump-version in root on 5 December 2026 with env as its environment.
func runBump(root string, env map[string]string, args ...string) result {
	return runCommand(func(root string, args []string, stdout, stderr io.Writer) int {
		b := versionBump{root: root, stdout: stdout, stderr: stderr,
			now:    func() time.Time { return time.Date(2026, 12, 5, 23, 30, 0, 0, time.UTC) },
			getenv: func(k string) string { return env[k] }}
		code, err := b.run(args)
		if err != nil {
			io.WriteString(stderr, "Error: "+err.Error()+"\n")
			return 1
		}
		return code
	}, root, args...)
}

func TestBumpVersionVerify(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--verify").want(t, 0, "All version files match VERSION (1.0.4).\n", "")

	writeTree(t, root, map[string]string{"neopbx-server/internal/productversion/VERSION": "1.0.3\n"})
	runBump(root, nil, "--verify").want(t, 1, "", "Version mismatch detected (canonical VERSION = 1.0.4):\n"+
		"  - neopbx-server/internal/productversion/VERSION: expected 1.0.4, got 1.0.3\n")

	if err := os.Remove(filepath.Join(root, "neopbx-server/internal/productversion/VERSION")); err != nil {
		t.Fatal(err)
	}
	runBump(root, nil, "--verify").want(t, 1, "", "Version mismatch detected (canonical VERSION = 1.0.4):\n"+
		"  - neopbx-server/internal/productversion/VERSION: expected 1.0.4, got (missing file)\n")
}

// --patch is the bump after a push to main: every file, not the changelog
func TestBumpVersionPatch(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--patch").want(t, 0, "Version 1.0.4 → 1.0.5-dev.1\nUpdated files:\n"+
		"  - VERSION\n  - neopbx-server/internal/productversion/VERSION\n  - docker/Dockerfile\n  - install/compose.yml\n  - install/install.sh\n  - install/neopbx-docker.sh\n  - install/neopbx.sh\n  - deploy/helm/neopbx/Chart.yaml\n", "")
	want := versionTree("1.0.5-dev.1")
	want["CHANGELOG.md"] = versionTree("1.0.4")["CHANGELOG.md"]
	got := readTree(t, root)
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got[name], content)
		}
	}
}

func TestBumpVersionDryRunWritesNothing(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--patch", "--dry-run").want(t, 0, "[dry-run] Version 1.0.4 → 1.0.5-dev.1\n[dry-run] Updated files:\n"+
		"  - VERSION\n  - neopbx-server/internal/productversion/VERSION\n  - docker/Dockerfile\n  - install/compose.yml\n  - install/install.sh\n  - install/neopbx-docker.sh\n  - install/neopbx.sh\n  - deploy/helm/neopbx/Chart.yaml\n", "")
	if got := readTree(t, root)["VERSION"]; got != "1.0.4\n" {
		t.Errorf("a dry run wrote VERSION: %q", got)
	}
}

// --release makes a release: the Unreleased section becomes the version's
func TestBumpVersionReleaseOpensItsChangelogSection(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--release").want(t, 0, "Version 1.0.4 → 26.1.0\nUpdated files:\n"+
		"  - VERSION\n  - neopbx-server/internal/productversion/VERSION\n  - docker/Dockerfile\n  - install/compose.yml\n  - install/install.sh\n  - install/neopbx-docker.sh\n  - install/neopbx.sh\n  - deploy/helm/neopbx/Chart.yaml\n  - CHANGELOG.md\n", "")
	want := "## [Unreleased]\n\n### Changed\n- _(none yet)_\n\n---\n\n" +
		"## [26.1.0] — 2026-12-05\n\n### Added\n- Something new.\n\n---\n\n## [1.0.4] — 2026-12-01\n\n### Changed\n- Older.\n\n" +
		"[1.0.4]: https://github.com/neo-stk/neopbx/compare/v0.9.0...v1.0.4\n" +
		"[26.1.0]: https://github.com/neo-stk/neopbx/releases/tag/v26.1.0\n"
	if got := readTree(t, root)["CHANGELOG.md"]; got != want {
		t.Errorf("CHANGELOG.md:\n%s\nwant:\n%s", got, want)
	}
}

// In a fork the release link points at the fork
func TestBumpVersionReleaseLinkFollowsTheRepository(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	if r := runBump(root, map[string]string{"GITHUB_REPOSITORY": "someone/fork"}, "--release"); r.code != 0 {
		t.Fatalf("exit code %d: %s", r.code, r.stderr)
	}
	if got := readTree(t, root)["CHANGELOG.md"]; !strings.HasSuffix(got, "[26.1.0]: https://github.com/someone/fork/releases/tag/v26.1.0\n") {
		t.Errorf("CHANGELOG.md ends in:\n%s", got[max(0, len(got)-120):])
	}
}

func TestBumpVersionSync(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--sync").want(t, 0, "All version files already match VERSION (1.0.4).\n", "")

	writeTree(t, root, map[string]string{"neopbx-server/internal/productversion/VERSION": "1.0.1\n"})
	runBump(root, nil, "--sync").want(t, 0, "Synced drifted files to VERSION (1.0.4):\n  - neopbx-server/internal/productversion/VERSION\n", "")
	if got := readTree(t, root); got["neopbx-server/internal/productversion/VERSION"] != "1.0.4\n" || got["CHANGELOG.md"] != versionTree("1.0.4")["CHANGELOG.md"] {
		t.Errorf("after the sync: %q", got)
	}
}

// A release candidate keeps its suffix; the builds after it count below
// the next release
func TestBumpVersionReleaseCandidate(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	if r := runBump(root, nil, "--set", "1.1.0-rc.1"); r.code != 0 {
		t.Fatalf("exit code %d: %s", r.code, r.stderr)
	}
	got := readTree(t, root)
	if got["VERSION"] != "1.1.0-rc.1\n" || !strings.Contains(got["CHANGELOG.md"], "## [1.1.0-rc.1] — 2026-12-05\n") {
		t.Errorf("VERSION %q, CHANGELOG.md:\n%s", got["VERSION"], got["CHANGELOG.md"])
	}
	runBump(root, nil, "--verify").want(t, 0, "All version files match VERSION (1.1.0-rc.1).\n", "")
	runBump(root, nil, "--patch").want(t, 0, "Version 1.1.0-rc.1 → 1.1.0-rc.1.dev.1\nUpdated files:\n"+
		"  - VERSION\n  - neopbx-server/internal/productversion/VERSION\n  - docker/Dockerfile\n  - install/compose.yml\n  - install/install.sh\n  - install/neopbx-docker.sh\n  - install/neopbx.sh\n  - deploy/helm/neopbx/Chart.yaml\n", "")
}

func TestBumpVersionArguments(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--list-paths").want(t, 0, "VERSION\nneopbx-server/internal/productversion/VERSION\ndocker/Dockerfile\n"+
		"install/compose.yml\ninstall/install.sh\ninstall/neopbx-docker.sh\ninstall/neopbx.sh\ndeploy/helm/neopbx/Chart.yaml\nCHANGELOG.md\n", "")
	runBump(root, nil).want(t, 1, bumpUsage, "")
	runBump(root, nil, "--set", "1.2").want(t, 1, "", "Invalid --set version (expected X.Y.Z or X.Y.Z-rc.N): 1.2\n")
	// Another pre-release name could sort below main's builds of the same version
	for _, v := range []string{"1.1.0-beta.1", "1.1.0-rc", "1.1.0-rc.0", "1.1.0-dev.3", "1.1.0-rc.1.dev.1"} {
		runBump(root, nil, "--set", v).want(t, 1, "", "Invalid --set version (expected X.Y.Z or X.Y.Z-rc.N): "+v+"\n")
	}
	runBump(root, nil, "--set", "1.0.4").want(t, 0, "Version already 1.0.4; nothing to bump.\nVersion 1.0.4 → 1.0.4\nNo file changes required.\n", "")
}

func TestBumpVersionNeedsAVersionFile(t *testing.T) {
	root := t.TempDir()
	runBump(root, nil, "--verify").want(t, 1, "", "Error: VERSION file not found\n")
	writeTree(t, root, map[string]string{"VERSION": "one\n"})
	runBump(root, nil, "--patch").want(t, 1, "", "Error: Invalid VERSION file content: one\n")
}

// The repository itself: every version file names VERSION's version
func TestBumpVersionOnTheRepository(t *testing.T) {
	if r := runCommand(bumpVersion, repoRoot(t), "--verify"); r.code != 0 {
		t.Errorf("exit code %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
}

// The files of the Docker install: --verify names each one that drifted
// or lost its version, and a bump changes only the version in them
func TestBumpVersionInstallFiles(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, versionTree("1.0.4"))
	writeTree(t, root, map[string]string{
		"docker/Dockerfile":        strings.Replace(versionTree("1.0.4")["docker/Dockerfile"], `version="1.0.4"`, `version="1.0.3"`, 1),
		"install/compose.yml":      strings.Replace(versionTree("1.0.4")["install/compose.yml"], "SERVER_TAG:-1.0.4", "SERVER_TAG:-dev", 1),
		"install/install.sh":       "#!/bin/bash\necho no version here\n",
		"install/neopbx-docker.sh": strings.Replace(versionTree("1.0.4")["install/neopbx-docker.sh"], `VERSION="1.0.4"`, `VERSION="1.0.2"`, 1),
		"install/neopbx.sh":        strings.Replace(versionTree("1.0.4")["install/neopbx.sh"], `VERSION="1.0.4"`, `VERSION="1.0.1"`, 1),
	})
	runBump(root, nil, "--verify").want(t, 1, "", "Version mismatch detected (canonical VERSION = 1.0.4):\n"+
		"  - docker/Dockerfile: expected 1.0.4, got 1.0.3\n"+
		"  - install/compose.yml: expected 1.0.4, got dev\n"+
		"  - install/install.sh: expected 1.0.4, got (not found)\n"+
		"  - install/neopbx-docker.sh: expected 1.0.4, got 1.0.2\n"+
		"  - install/neopbx.sh: expected 1.0.4, got 1.0.1\n")

	writeTree(t, root, versionTree("1.0.4"))
	runBump(root, nil, "--patch").want(t, 0, "Version 1.0.4 → 1.0.5-dev.1\nUpdated files:\n"+
		"  - VERSION\n  - neopbx-server/internal/productversion/VERSION\n  - docker/Dockerfile\n  - install/compose.yml\n"+
		"  - install/install.sh\n  - install/neopbx-docker.sh\n  - install/neopbx.sh\n  - deploy/helm/neopbx/Chart.yaml\n", "")
	got := readTree(t, root)
	for _, name := range []string{"docker/Dockerfile", "install/compose.yml", "install/install.sh", "install/neopbx-docker.sh", "install/neopbx.sh"} {
		if want := versionTree("1.0.5-dev.1")[name]; got[name] != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got[name], want)
		}
	}
	// The Asterisk tag and the comment keep their numbers
	if !strings.Contains(got["install/compose.yml"], "ASTERISK_TAG:-24.0.0-6f9858e2db1c}") ||
		!strings.Contains(got["install/neopbx-docker.sh"], `# the VERSION="0.0.0" in this comment`) {
		t.Errorf("the bump changed more than the version:\n%s\n%s", got["install/compose.yml"], got["install/neopbx-docker.sh"])
	}
	runBump(root, nil, "--verify").want(t, 0, "All version files match VERSION (1.0.5-dev.1).\n", "")
}

// The version bump writes the server's tag in install/compose.yml on one
// top-level line, which the services name by its anchor: a change to a
// service never edits that line, so a bump on main does not conflict with
// it.
func TestTheComposeFileHoldsTheServersTagOnItsOwnTopLevelLine(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "install", "compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if reServerTag.MatchString(line) {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "x-server-image: &server-image ") {
		t.Errorf("the server's tag should be on the one line x-server-image: &server-image ...; it is on %q", lines)
	}
}

// The builds on main after a release or a release candidate count below
// the next release, so an install of a build is offered that release, and
// the release's tags are not a build's (1.0.0-rc.1)
func TestBuildsAfterAReleaseStayBelowTheNextOne(t *testing.T) {
	for _, c := range []struct{ from, want string }{
		{"1.0.0-rc.1", "1.0.0-rc.1.dev.1"},
		{"1.0.0-rc.1.dev.1", "1.0.0-rc.1.dev.2"},
		{"1.0.0-rc.1.dev.9", "1.0.0-rc.1.dev.10"},
		{"1.0.0", "1.0.1-dev.1"},
		{"1.0.1-dev.1", "1.0.1-dev.2"},
		{"0.0.665", "0.0.666-dev.1"},
	} {
		m := reSemver.FindStringSubmatch(c.from)
		major, _ := strconv.Atoi(m[1])
		minor, _ := strconv.Atoi(m[2])
		patch, _ := strconv.Atoi(m[3])
		if got := devBuild(major, minor, patch, strings.TrimPrefix(m[4], "-")); got != c.want {
			t.Errorf("after %s: %s, want %s", c.from, got, c.want)
		}
		if !reSemver.MatchString(c.want) {
			t.Errorf("%s is not a version the tools take", c.want)
		}
	}
	for _, c := range []struct{ build, release string }{
		{"1.0.0-rc.1.dev.3", "1.0.0-rc.2"},
		{"1.0.0-rc.1.dev.3", "1.0.0"},
		{"1.0.1-dev.4", "1.0.1"},
		{"1.0.0-rc.1", "1.0.0-rc.1.dev.1"},
	} {
		if n, ok := updater.Compare(c.build, c.release); !ok || n >= 0 {
			t.Errorf("Compare(%s, %s) = %d, %v: the update service would not offer the release", c.build, c.release, n, ok)
		}
	}
}

// The year starts a new count, by UTC
func TestNextRelease(t *testing.T) {
	in2027 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	newYearInBerlin := time.Date(2028, 1, 1, 0, 30, 0, 0, time.FixedZone("CET", 3600))
	for _, c := range []struct {
		major, minor, patch int
		suffix              string
		now                 time.Time
		want                string
	}{
		{4, 3, 2, "-dev.2", in2027, "27.1.0"},
		{27, 1, 0, "", in2027, "27.2.0"},
		{27, 1, 4, "-dev.9", in2027, "27.2.0"},
		{27, 2, 0, "-rc.1.dev.3", in2027, "27.2.0"},
		{27, 9, 1, "", in2027, "27.10.0"},
		{27, 9, 1, "", newYearInBerlin, "27.10.0"},
		{27, 9, 1, "", newYearInBerlin.AddDate(0, 0, 1), "28.1.0"},
	} {
		if got := nextRelease(c.major, c.minor, c.patch, c.suffix, c.now); got != c.want {
			t.Errorf("after %d.%d.%d%s on %s: %s, want %s", c.major, c.minor, c.patch, c.suffix, c.now, got, c.want)
		}
	}
}
