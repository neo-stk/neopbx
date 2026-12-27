package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
)

// What the commands do when root runs them on the data folder of another
// account. The rights of a process are given up for good, so each command is
// a process of its own: this test binary once more. CI runs these as root
// (.github/workflows/ci.yml); elsewhere they are skipped.

const (
	testCommand   = "NEOPBX_TEST_COMMAND"
	testWithout   = "NEOPBX_TEST_WITHOUT" // rights that root of a container may not have
	testTools     = "NEOPBX_TEST_TOOLS"   // the second process starts pg_dump
	testLateWrite = "NEOPBX_TEST_LATE_WRITE"
	rootTestOwner = 4711
)

func init() {
	if rights := os.Getenv(testWithout); rights != "" {
		runtime.LockOSThread()
		for _, right := range strings.Fields(rights) {
			if err := unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(must(strconv.Atoi(right))), 0, 0, 0); err != nil {
				panic(err)
			}
		}
		os.Unsetenv(testWithout)
		panic(syscall.Exec("/proc/self/exe", os.Args, os.Environ()))
	}
	if os.Getenv(testCommand) != "" && len(os.Args) > 1 && os.Args[1] == "show-what-a-tool-gets" {
		// What pg_dump would get of this process after it gave up root's rights
		if !loadAsDataOwner(os.Stderr) {
			os.Exit(exitFailed)
		}
		dumpWithStandIn()
		os.Exit(exitOK)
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
	// What a kill left there goes with the next backup
	stale := l.folder(l.base+"/disk/nightly/deep/.work-123", 0, 0o700)
	old := time.Now().Add(-48 * time.Hour)
	l.must(os.Chtimes(stale, old, old))
	l.must(os.Remove(path))
	l.run(0, "backup", "--out", l.base+"/disk/nightly/deep")
	l.archive(l.base + "/disk/nightly/deep")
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
		"one like /tmp":                func(l *rootLab) string { return l.folder(l.base+"/tmp", 0, 0o777|os.ModeSticky) },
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

// Whoever owns a folder the account cannot write to: the file is root's, as in
// the folder of an administrator, on a disk mounted for one, or in a folder of
// root's below /tmp.
func TestAsRootBackupIntoAFolderTheAccountCannotWriteTo(t *testing.T) {
	const administrator = 4712
	for name, dir := range map[string]func(l *rootLab) string{
		"an administrator's": func(l *rootLab) string {
			return l.folder(l.folder(l.base+"/admin", administrator, 0o755)+"/backups", administrator, 0o700)
		},
		"a new one in an administrator's": func(l *rootLab) string { return l.folder(l.base+"/admin", administrator, 0o755) + "/new" },
		"root's below one like /tmp": func(l *rootLab) string {
			return l.folder(l.folder(l.base+"/tmp", 0, 0o777|os.ModeSticky)+"/roots", 0, 0o700)
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			to := dir(l)
			l.run(0, "backup", "--out", to)
			if path, owner := l.archive(to); owner != 0 {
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
		"a folder of root's below one for everybody": func(l *rootLab, _ string) string {
			return l.folder(l.folder(l.base+"/all", 0, 0o777)+"/roots", 0, 0o755)
		},
		"a link of the account's in one like /tmp": func(l *rootLab, private string) string {
			link := l.folder(l.base+"/tmp", 0, 0o777|os.ModeSticky) + "/link"
			l.must(os.Symlink(private, link))
			l.must(os.Lchown(link, rootTestOwner, rootTestOwner))
			return link
		},
		"a link of an administrator's": func(l *rootLab, private string) string {
			link := l.base + "/link"
			l.must(os.Symlink(private, link))
			l.must(os.Lchown(link, 4712, 4712))
			return link
		},
		"an administrator's folder in one like /tmp": func(l *rootLab, _ string) string {
			return l.folder(l.folder(l.base+"/tmp", 0, 0o777|os.ModeSticky)+"/admin", 4712, 0o700)
		},
		"a folder of root's in the account's": func(l *rootLab, _ string) string { return l.folder(l.data+"/roots", 0, 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			private := l.folder(l.base+"/private", 0, 0o700)
			to := way(l, private)
			if out := l.run(exitFailed, "backup", "--out", to); !strings.Contains(out, "such as /root/backups") {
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
	// A chown by hand would give it away: the message names the file and no such command
	if out := l.run(exitFailed, "restore", kept, "--yes"); !strings.Contains(out, l.data+"/other belongs to root") || strings.Contains(out, "chown") {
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
	t.Setenv(testWithout, fmt.Sprint(unix.CAP_SETUID, unix.CAP_SETGID))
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
	// One that may not look into the folder looks as the account
	t.Setenv(testWithout, fmt.Sprint(unix.CAP_DAC_OVERRIDE, unix.CAP_DAC_READ_SEARCH))
	if out := l.run(0, "restore", kept, "--yes"); !strings.Contains(out, "could not be looked into") {
		t.Errorf("the restore says %q", out)
	}
	if out := l.run(0, "restore", "--status"); !strings.Contains(out, "was restored at") {
		t.Errorf("the status says %q", out)
	}
	if out := l.run(0, "backup", "list"); !strings.Contains(out, "neopbx-") {
		t.Errorf("the list says %q", out)
	}
}

// dumpWithStandIn starts pg_dump as a backup does, without a server.
func dumpWithStandIn() {
	out := filepath.Join(os.Getenv("NEOPBX_DATA_DIR"), "dump.sql")
	if _, err := (backup.PostgresTools{BinDir: os.Getenv("NEOPBX_POSTGRES_BIN_DIR")}).Dump(context.Background(), 17, "public",
		"postgres://neopbx@localhost/neopbx", out); err != nil {
		panic(err)
	}
}

// PostgreSQL's program runs as the account, in a session of its own, and gets
// nothing of root's: no open file, no folder and nothing of the environment
// that it does not need. A stand-in writes down what it got.
func TestAsRootToolsGetNothingOfRoots(t *testing.T) {
	for name, args := range map[string][]string{
		"a command's":          {"show-what-a-tool-gets"},
		"the second process's": {"backup", "--out"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			seen := l.file(l.base+"/seen", "")
			l.must(os.Chown(seen, rootTestOwner, rootTestOwner))
			bin := l.folder(l.base+"/bin", 0, 0o755)
			l.file(bin+"/pg_dump", `#!/bin/sh
{
	echo "call ${1%%=*}"
	echo "account $(id -u)"
	echo "folder $(pwd)"
	[ "$(cut -d' ' -f6 "/proc/$$/stat")" = "$$" ] && echo "session its own" || echo "session another's"
	for fd in 3 4 5 6 7 8 9; do [ ! -e "/proc/$$/fd/$fd" ] || echo "open $fd $(readlink "/proc/$$/fd/$fd")"; done
	env | grep -e RESTIC -e PGSSLMODE
} >>`+seen+`
echo "pg_dump (PostgreSQL) 17.0"
`)
			l.must(os.Chmod(bin+"/pg_dump", 0o755))
			t.Setenv("NEOPBX_POSTGRES_BIN_DIR", bin)
			t.Setenv(testTools, "1")
			t.Setenv("RESTIC_PASSWORD", "root's own")
			t.Setenv("PGSSLMODE", "prefer")
			if name == "the second process's" {
				args = append(args, l.base+"/out")
			}
			cmd := exec.Command("/proc/self/exe", args...)
			cmd.Dir = "/root"
			// What root's shell may have open, as with flock in a nightly job
			for range 5 {
				f := must(os.Open(l.file(l.base+"/lock", "")))
				defer f.Close()
				cmd.ExtraFiles = append(cmd.ExtraFiles, f)
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got := fmt.Sprintf("account %d\nfolder /\nsession its own\nPGSSLMODE=prefer\n", rootTestOwner)
			if text := string(must(os.ReadFile(seen))); text != "call --version\n"+got+"call --format\n"+got {
				t.Errorf("it got:\n%s", text)
			}
		})
	}
}

// The account's process has the archive open up to its end: what it writes
// after root gave the file its name is found, and the file goes.
func TestAsRootBackupChecksTheFileAtTheEnd(t *testing.T) {
	l := newRootLab(t)
	t.Setenv(testLateWrite, "1")
	if out := l.run(exitFailed, "backup", "--out", l.base+"/out"); !strings.Contains(out, "is not whole") {
		t.Errorf("said %q", out)
	}
	if got := l.names(l.base + "/out"); len(got) != 0 {
		t.Errorf("left: %v", got)
	}
}

// The process that makes the backup is the account's, no other process of the
// account can look into it at any time, and it holds nothing of root's
// environment and not root's terminal.
func TestAsRootBackupRunsAsTheAccountAndKeepsToItself(t *testing.T) {
	for name, out := range map[string]string{"into a folder of root's": "/out", "into the account's": "/data/backups"} {
		t.Run(name, func(t *testing.T) {
			l := newRootLab(t)
			t.Setenv("RESTIC_PASSWORD", "root's own")
			seen, read := 0, 0
			// More than once: what is to be seen would be there for a moment at the start
			for range 4 {
				cmd := exec.Command("/proc/self/exe", "backup", "--out", l.base+out)
				l.must(cmd.Start())
				done := make(chan error, 1)
				go func() { done <- cmd.Wait() }()
				for running := true; running; {
					select {
					case err := <-done:
						l.must(err)
						running = false
					default:
						s, r := l.look(cmd.Process.Pid)
						seen, read = seen+s, read+r
					}
				}
			}
			if seen < 20 {
				t.Errorf("seen only %d times as the account", seen)
			}
			if read == 0 && name == "into a folder of root's" {
				t.Error("no environment could be read: this test needs the right to (CAP_SYS_PTRACE)")
			}
		})
	}
}

// look checks the processes of the account that there are now, and gives
// their number and how many environments it could read.
func (l *rootLab) look(parent int) (seen, read int) {
	l.t.Helper()
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		dir := "/proc/" + e.Name()
		text, err := os.ReadFile(dir + "/status")
		// One that is ending has no memory left to look into
		if err != nil || !strings.Contains(string(text), "Uid:\t"+strconv.Itoa(rootTestOwner)+"\t") || !strings.Contains(string(text), "VmRSS:") {
			continue
		}
		var st unix.Stat_t
		if unix.Stat(dir+"/environ", &st) != nil {
			continue
		}
		again, err := os.ReadFile(dir + "/status")
		if err != nil || !strings.Contains(string(again), "VmRSS:") {
			continue
		}
		seen++
		if st.Uid != 0 {
			l.t.Errorf("the account can look into its process %s", e.Name())
		}
		if e.Name() == strconv.Itoa(parent) {
			continue // root's own command, which became the account
		}
		if environ, err := os.ReadFile(dir + "/environ"); err == nil && len(environ) > 0 {
			read++
			if strings.Contains(string(environ), "RESTIC") {
				l.t.Errorf("process %s has root's environment", e.Name())
			}
		}
		if sid, err := unix.Getsid(int(must(strconv.Atoi(e.Name())))); err == nil && sid == must(unix.Getsid(0)) {
			l.t.Errorf("process %s is in root's session", e.Name())
		}
	}
	return seen, read
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// What is mounted in the data folder is not the server's to give, also when it
// is on the same disk, and neither is a pipe.
func TestAsRootRestoreEntersNothingMounted(t *testing.T) {
	l := newRootLab(t)
	outside := l.folder(l.base+"/outside", 0, 0o755)
	l.file(outside+"/file", "root's")
	at := l.folder(l.data+"/mounted", rootTestOwner, 0o755)
	if err := unix.Mount(outside, at, "", unix.MS_BIND, ""); err != nil {
		t.Skip("cannot mount here:", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(at, unix.MNT_DETACH) })
	l.must(unix.Mkfifo(l.data+"/pipe", 0o600))
	l.run(0, "backup")
	kept, _ := l.archive(l.data + "/backups")
	if out := l.run(0, "restore", kept, "--yes"); !strings.Contains(out, "2 more belong to root") {
		t.Errorf("said %q", out)
	}
	if ownerOf(t, outside+"/file") != 0 || ownerOf(t, outside) != 0 {
		t.Error("what is mounted was given away")
	}
}

// Root reads how a restore ended from plain files of the folder alone.
func TestAsRootStatusFollowsNothing(t *testing.T) {
	l := newRootLab(t)
	secret := l.file(l.base+"/secret.json", `{"backup_id":"root's own","outcome":"restored"}`)
	l.folder(l.data+"/restore", rootTestOwner, 0o700)
	for name, put := range map[string]func(path string) error{
		"a link": func(path string) error { return os.Symlink(secret, path) },
		"a pipe": func(path string) error { return unix.Mkfifo(path, 0o600) },
	} {
		path := l.data + "/restore/attempt.json"
		l.must(put(path))
		if out := l.run(exitFailed, "restore", "--status"); strings.Contains(out, "root's own") || !strings.Contains(out, "cannot be read") {
			t.Errorf("%s: said %q", name, out)
		}
		l.must(os.Remove(path))
	}
}
