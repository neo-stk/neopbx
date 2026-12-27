package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
)

// What the commands do when root runs them on the data folder of another
// account. The rights of a process are given up for good, so each command is
// a process of its own: this test binary once more. CI runs these as root
// (.github/workflows/ci.yml); elsewhere they are skipped.

const (
	testCommand   = "NEOPBX_TEST_COMMAND"
	testNoSwitch  = "NEOPBX_TEST_NO_SWITCH"
	rootTestOwner = 4711
)

func init() {
	if os.Getenv(testNoSwitch) != "" {
		// Root of a container without the right to become somebody else
		runtime.LockOSThread()
		for _, right := range []uintptr{unix.CAP_SETUID, unix.CAP_SETGID} {
			if err := unix.Prctl(unix.PR_CAPBSET_DROP, right, 0, 0, 0); err != nil {
				panic(err)
			}
		}
		os.Unsetenv(testNoSwitch)
		panic(syscall.Exec("/proc/self/exe", os.Args, os.Environ()))
	}
	if os.Getenv(testCommand) != "" && len(os.Args) > 1 && os.Args[1] != backupForRootArg {
		os.Exit(runSubcommand(os.Args[1:], os.Stdout, os.Stderr))
	}
}

// rootLab is a data folder of the account rootTestOwner, in a folder of
// root's alone.
type rootLab struct {
	t          *testing.T
	base, data string
}

func newRootLab(t *testing.T) *rootLab {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	isolate(t)
	mask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(mask) })
	base, err := os.MkdirTemp("/var/lib", "neopbx-root-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	l := &rootLab{t: t, base: base, data: base + "/data"}
	l.must(os.Chmod(base, 0o755))
	l.must(os.Mkdir(l.data, 0o700))
	l.must(os.Chown(l.data, rootTestOwner, rootTestOwner))
	t.Setenv("NEOPBX_DATA_DIR", l.data)
	t.Setenv(testCommand, "1")
	// As the server's first start does
	l.run(0, "migrate")
	l.nothingOfRoots()
	return l
}

func (l *rootLab) must(err error) {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
}

func (l *rootLab) run(code int, args ...string) string {
	l.t.Helper()
	cmd := exec.Command("/proc/self/exe", args...)
	cmd.Dir = "/"
	out, _ := cmd.CombinedOutput()
	if got := cmd.ProcessState.ExitCode(); got != code {
		l.t.Fatalf("%v: exit %d, not %d\n%s", args, got, code, out)
	}
	return string(out)
}

func (l *rootLab) file(path, text string) string {
	l.t.Helper()
	l.must(os.WriteFile(path, []byte(text), 0o600))
	return path
}

// folder makes a folder of the account owner.
func (l *rootLab) folder(path string, owner int, mode os.FileMode) string {
	l.t.Helper()
	l.must(os.Mkdir(path, 0o700))
	l.must(os.Chmod(path, mode))
	l.must(os.Lchown(path, owner, owner))
	return path
}

func ownerOf(t *testing.T, path string) int {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		t.Fatal(err)
	}
	return int(st.Uid)
}

// nothingOfRoots checks that the server's account can work with everything in
// its folder.
func (l *rootLab) nothingOfRoots() {
	l.t.Helper()
	l.must(filepath.WalkDir(l.data, func(path string, _ os.DirEntry, err error) error {
		if err == nil && ownerOf(l.t, path) == 0 {
			l.t.Errorf("%s belongs to root", path)
		}
		return err
	}))
}

func (l *rootLab) names(dir string) (names []string) {
	l.t.Helper()
	entries, err := os.ReadDir(dir)
	l.must(err)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// archive is the one backup in dir, and its owner.
func (l *rootLab) archive(dir string) (path string, owner int) {
	l.t.Helper()
	names := l.names(dir)
	if len(names) != 1 {
		l.t.Fatalf("in %s: %v", dir, names)
	}
	path = filepath.Join(dir, names[0])
	if _, err := backup.ReadManifest(path); err != nil {
		l.t.Fatal(err)
	}
	return path, ownerOf(l.t, path)
}

func TestAsRootBackupIntoAFolderOfRoots(t *testing.T) {
	l := newRootLab(t)
	pass := l.file(l.base+"/pass", "a long enough passphrase\n")
	env := l.file(l.base+"/neopbx.env", "NEOPBX_LOG_LEVEL=info\n")
	t.Setenv("NEOPBX_ENV_FILE", env)
	// A backup that is refused leaves none of the folders it made
	l.run(exitFailed, "backup", "--out", l.base+"/new/deep", "--leave-out", "database")
	if _, err := os.Lstat(l.base + "/new"); err == nil {
		t.Error("a refused backup left a new folder")
	}
	// Missing folders are made, also below a link of root's
	l.must(os.Symlink(l.folder(l.base+"/disk", 0, 0o755), l.base+"/link"))
	l.run(0, "backup", "--out", l.base+"/link/nightly/deep", "--passphrase-file", pass)
	path, owner := l.archive(l.base + "/disk/nightly/deep")
	info, err := os.Stat(path)
	l.must(err)
	if owner != 0 || info.Mode() != 0o600 {
		t.Errorf("%s belongs to %d, %v", path, owner, info.Mode())
	}
	m, err := backup.ReadManifest(path)
	l.must(err)
	if !m.Has(backup.ContentSettings) {
		t.Errorf("the settings file only root may read is missing: %+v", m)
	}
	l.nothingOfRoots()
	if left := l.names(l.data + "/backups"); len(left) != 0 {
		t.Errorf("left in the backup folder: %v", left)
	}
}

// In a folder the account has a say in, the account makes the backup, and
// nothing in it is root's.
func TestAsRootBackupIntoAFolderOfTheAccounts(t *testing.T) {
	for name, dir := range map[string]func(l *rootLab) string{
		"the backup folder":            func(l *rootLab) string { return l.data + "/backups" },
		"a new one in the data folder": func(l *rootLab) string { return l.data + "/mine" },
		"its own elsewhere":            func(l *rootLab) string { return l.folder(l.base+"/own", rootTestOwner, 0o700) },
		"one for everybody":            func(l *rootLab) string { return l.folder(l.base+"/all", 0, 0o777) },
	} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			to := dir(l)
			l.run(0, "backup", "--out", to)
			if path, owner := l.archive(to); owner != rootTestOwner {
				t.Errorf("%s belongs to %d", path, owner)
			}
			l.nothingOfRoots()
		})
	}
}

// Root's own folder is not reached over a way the account decides about, and
// the message says which folder works.
func TestAsRootBackupTakesNoWayOfTheAccounts(t *testing.T) {
	for name, way := range map[string]func(l *rootLab, private string) string{
		"a link": func(l *rootLab, private string) string {
			link := l.data + "/link"
			l.must(os.Symlink(private, link))
			l.must(os.Lchown(link, rootTestOwner, rootTestOwner))
			return link
		},
		"a folder of root's in the account's": func(l *rootLab, _ string) string { return l.folder(l.data+"/roots", 0, 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			private := l.folder(l.base+"/private", 0, 0o700)
			to := way(l, private)
			if out := l.run(exitFailed, "backup", "--out", to); !strings.Contains(out, "every folder above it") {
				t.Errorf("said %q", out)
			}
			if got := l.names(private); len(got) != 0 {
				t.Errorf("in root's folder: %v", got)
			}
		})
	}
}

// 1.2.0 left what a restore by root wrote to root. The next restore repairs
// it, and says how the last one ended before that.
func TestAsRootRestoreRepairsWhatBelongsToRoot(t *testing.T) {
	l := newRootLab(t)
	l.run(0, "backup")
	kept, _ := l.archive(l.data + "/backups")
	file := l.base + "/kept.tar"
	raw, err := os.ReadFile(kept)
	l.must(err)
	l.file(file, string(raw))
	l.run(0, "restore", file, "--yes")
	l.nothingOfRoots()
	said := l.run(0, "restore", "--status")
	if !strings.Contains(said, "was restored at") {
		t.Fatalf("said %q", said)
	}

	outside := l.file(l.base+"/outside", "root's")
	l.must(os.Symlink(outside, l.data+"/link"))
	l.must(filepath.WalkDir(l.data, func(path string, _ os.DirEntry, err error) error {
		if err == nil && path != l.data {
			err = os.Lchown(path, 0, 0)
		}
		return err
	}))
	if again := l.run(0, "restore", "--status"); again != said {
		t.Errorf("of root's files: %q, not %q", again, said)
	}
	if out := l.run(0, "restore", file, "--yes"); !strings.Contains(out, "belonged to root") {
		t.Errorf("said %q", out)
	}
	l.nothingOfRoots()
	if ownerOf(t, outside) != 0 {
		t.Error("the file behind a link was given away")
	}
}

// A file with a second name elsewhere is not given away: the restore stops
// and says what to do.
func TestAsRootRestoreGivesNothingAwayFromElsewhere(t *testing.T) {
	l := newRootLab(t)
	l.run(0, "backup")
	kept, _ := l.archive(l.data + "/backups")
	other := l.file(l.base+"/other", "root's")
	l.must(os.Link(other, l.data+"/other"))
	if out := l.run(exitFailed, "restore", kept, "--yes"); !strings.Contains(out, "chown -hR "+strconv.Itoa(rootTestOwner)) {
		t.Errorf("said %q", out)
	}
	if ownerOf(t, other) != 0 {
		t.Error("it was given away")
	}
}

// Root that cannot become the account changes nothing, and still reads.
func TestAsRootWithoutTheRightToSwitch(t *testing.T) {
	l := newRootLab(t)
	l.run(0, "backup")
	kept, _ := l.archive(l.data + "/backups")
	t.Setenv(testNoSwitch, "1")
	for _, args := range [][]string{{"backup", "--out", l.base + "/new/deep"}, {"backup"}, {"restore", kept, "--yes"}, {"migrate"}} {
		if out := l.run(exitFailed, args...); !strings.Contains(out, "Nothing changed") {
			t.Errorf("%v said %q", args, out)
		}
	}
	if got := l.names(l.base); !slices.Equal(got, []string{"data"}) {
		t.Errorf("made: %v", got)
	}
	l.nothingOfRoots()
	l.run(0, "restore", "--status")
	if out := l.run(0, "backup", "list"); !strings.Contains(out, "neopbx-") {
		t.Errorf("the list says %q", out)
	}
}

// The process that makes the backup is the account's, and no other process of
// the account can look into it: its /proc files are root's then.
func TestAsRootBackupRunsAsTheAccountAndKeepsToItself(t *testing.T) {
	for name, out := range map[string]string{"into a folder of root's": "/out", "into the account's": "/data/backups"} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			cmd := exec.Command("/proc/self/exe", "backup", "--out", l.base+out)
			l.must(cmd.Start())
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			environ, seen := -1, 0
			for running := true; running; {
				select {
				case err := <-done:
					l.must(err)
					running = false
				default:
				}
				statuses, _ := filepath.Glob("/proc/[0-9]*/status")
				for _, path := range statuses {
					text, _ := os.ReadFile(path)
					var st unix.Stat_t
					// One that is ending has no memory left to look into
					if strings.Contains(string(text), "Uid:\t"+strconv.Itoa(rootTestOwner)+"\t") && strings.Contains(string(text), "VmRSS:") &&
						unix.Stat(filepath.Dir(path)+"/environ", &st) == nil {
						environ, seen = int(st.Uid), seen+1
					}
				}
			}
			if seen < 5 || environ != 0 {
				t.Errorf("seen %d times as the account, its environment belongs to %d", seen, environ)
			}
		})
	}
}
