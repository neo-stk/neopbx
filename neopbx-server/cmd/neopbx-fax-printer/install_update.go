//go:build linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The desktop app's update from a deb or rpm (#3229), in three steps:
//
//   - can-install-update, as the person: whether this computer and session
//     can do it at all, so that the app offers nothing that cannot work.
//   - install-update, as root through pkexec (the package's polkit action
//     asks for an administrator's password each time). It takes nothing from
//     the app on trust: no path, address or version comes as an argument.
//     The signed list, its signature and the package come through stdin, so
//     root opens no file the account could change. It keeps them in a folder
//     only root can write, checks them with the key this program carries,
//     says "ready", and waits for the app's "go". Until then a closed stdin
//     cancels; after it nothing does.
//   - finish-update, as root in a systemd unit of its own, so that neither
//     the app's end nor a sign-out leaves the package manager half done: it
//     waits for the app, installs, and leaves a result the account can read.

// What stdin carries: a 4-byte length (big endian) and the list, the same
// for the signature, the package at its signed size, then "go\n".
const (
	maxUpdateList    = 64 << 10
	maxUpdatePackage = 512 << 20
	updateGo         = "go\n"
)

// updateRefused is a reason the app knows: nothing was changed.
type updateRefused string

func (r updateRefused) Error() string { return string(r) }

const (
	refusedCheck      updateRefused = "refused"     // the list, its signature or the package do not check
	refusedVersion    updateRefused = "not_newer"   // the installed version is this one or a newer one
	refusedPolicy     updateRefused = "policy"      // the administrator's policy file holds updates off
	refusedOthers     updateRefused = "others_open" // another person has NeoPBX open
	refusedLocked     updateRefused = "locked"      // another program installs software
	refusedSpace      updateRefused = "no_space"    // the disk is full
	refusedRunning    updateRefused = "app_running" // the app did not end
	refusedCancelled  updateRefused = "cancelled"   // the app took it back
	refusedImpossible updateRefused = "impossible"  // not a system this step works on
	refusedFailed     updateRefused = "failed"
)

// linuxUpdate is the step's view of the computer; the tests have their own.
type linuxUpdate struct {
	app    string // the install folder
	state  string // the step's own folder
	policy string
	proc   string
	root   string // where the way to a folder starts
	owner  int    // who alone may write the folders: root
	keys   []ed25519.PublicKey
	// command gives what a program of the system printed, its errors apart.
	command  func(ctx context.Context, name string, args ...string) (out, errs []byte, err error)
	readlink func(name string) (string, error)
	// locked reports whether another program holds the package database.
	locked func(kind string) bool
	// detach starts finish-update outside the person's session.
	detach func(args []string) error
	// times
	receive, goWait, lockWait, appWait, poll time.Duration
}

func newLinuxUpdate() *linuxUpdate {
	return &linuxUpdate{
		app: "/opt/neopbx", state: "/var/lib/neopbx-desktop", policy: "/etc/neopbx/policy.json", proc: "/proc", root: "/",
		keys: updateKeys(), command: cleanCommand, readlink: os.Readlink, locked: packagesLocked, detach: detachFinish,
		receive: 5 * time.Minute, goWait: 2 * time.Minute, lockWait: time.Minute, appWait: time.Minute, poll: 200 * time.Millisecond,
	}
}

// cleanCommand runs a program of the system by its fixed path, with nothing
// of the caller's environment.
func cleanCommand(ctx context.Context, name string, args ...string) (out, errs []byte, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C", "HOME=/root", "DEBIAN_FRONTEND=noninteractive",
		"NEEDRESTART_SUSPEND=1", "ZYPP_LOCK_TIMEOUT=60"}
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	return o.Bytes(), e.Bytes(), err
}

func installUpdateCmd(args []string) int {
	uid, err := strconv.Atoi(os.Getenv("PKEXEC_UID"))
	if len(args) != 0 || os.Geteuid() != 0 || err != nil {
		fmt.Fprintln(os.Stderr, "install-update runs through pkexec, from the app")
		return 2
	}
	os.Clearenv()
	syscall.Umask(0o077)
	// pkexec has the kernel send SIGTERM when the app ends. The closed stdin says the same, and with it
	// this step still clears up behind itself
	signal.Ignore(syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGPIPE)
	if err := os.Chdir("/"); err != nil {
		return 1
	}
	if exe, err := os.Executable(); err != nil || filepath.Dir(exe) != newLinuxUpdate().app {
		fmt.Println(refusedImpossible)
		return 1
	}
	// Read through the runtime's poller, or a deadline could not end a read
	if err := unix.SetNonblock(0, true); err != nil {
		return 1
	}
	return newLinuxUpdate().install(os.NewFile(0, "stdin"), os.Stdout, uid)
}

func (u *linuxUpdate) install(in *os.File, out io.Writer, uid int) int {
	token, err := u.prepare(in, out, uid)
	if err != nil {
		var r updateRefused
		if !errors.As(err, &r) {
			r = refusedFailed
		}
		if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
			r = refusedSpace
		}
		fmt.Fprintln(os.Stderr, "install-update:", err)
		fmt.Fprintln(out, string(r))
		return 1
	}
	// The unit runs: the app may end now
	fmt.Fprintln(out, "going", token)
	return 0
}

// prepare does everything that needs no quit of the app, and starts the rest.
func (u *linuxUpdate) prepare(in *os.File, out io.Writer, uid int) (token string, err error) {
	kind, err := u.kind()
	if err != nil {
		return "", err
	}
	if err := u.makeState(); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(u.state, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return "", refusedLocked
	}
	if u.finishing() {
		return "", refusedLocked
	}
	u.dropOld()

	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token = hex.EncodeToString(raw)
	dir := filepath.Join(u.state, "update-"+token)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := u.prove(dir); err != nil {
		return "", err
	}

	// A stdin that stands still must not keep the step for ever
	if err := in.SetReadDeadline(time.Now().Add(u.receive)); err != nil {
		return "", err
	}
	// Before the installed version is asked for: rpm does not answer well while its database is locked
	if !u.waitUnlocked(kind) {
		return "", refusedLocked
	}
	from := bufio.NewReader(in)
	version, err := u.receivePackage(from, dir, kind)
	if err != nil {
		return "", err
	}
	if u.others(uid) {
		return "", refusedOthers
	}
	if !u.waitUnlocked(kind) {
		return "", refusedLocked
	}

	fmt.Fprintln(out, "ready")
	if err := in.SetReadDeadline(time.Now().Add(u.goWait)); err != nil {
		return "", err
	}
	word := make([]byte, len(updateGo))
	if _, err := io.ReadFull(from, word); err != nil || string(word) != updateGo {
		return "", refusedCancelled
	}
	// pkexec asked the kernel to end this process with the app. From the "go" on it goes on alone
	if err := unix.Prctl(unix.PR_SET_PDEATHSIG, 0, 0, 0, 0); err != nil {
		return "", err
	}
	if err := u.detach([]string{"finish-update", "--token", token, "--version", version, "--uid", strconv.Itoa(uid)}); err != nil {
		return "", err
	}
	// Only once it holds its lock: until then this step's keeps a second one away
	if !waitFor(20*time.Second, u.poll, func() bool { return u.finishing() || u.finished(token) }) {
		return "", errors.New("the last step did not start")
	}
	return token, nil
}

// finished reports whether finish-update wrote its result for token.
func (u *linuxUpdate) finished(token string) bool {
	text, err := os.ReadFile(filepath.Join(u.state, "result"))
	return err == nil && strings.HasPrefix(string(text), token+" ")
}

// kind is deb or rpm, as the package manager wrote it beside this program.
func (u *linuxUpdate) kind() (string, error) {
	if err := u.prove(u.app); err != nil {
		return "", err
	}
	text, err := os.ReadFile(filepath.Join(u.app, "package-kind"))
	kind := strings.TrimSpace(string(text))
	if err != nil || (kind != "deb" && kind != "rpm") {
		return "", refusedImpossible
	}
	return kind, nil
}

func (u *linuxUpdate) makeState() error {
	if err := os.Mkdir(u.state, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := u.prove(u.state); err != nil {
		return err
	}
	// Whatever the umask was: the account reads the result here
	return os.Chmod(u.state, 0o755)
}

// prove refuses a folder on whose way anyone but root could change
// something: every part of it is a folder and no link, root's, and for
// nobody else to write.
func (u *linuxUpdate) prove(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return errors.New("not a full path")
	}
	for at := dir; ; at = filepath.Dir(at) {
		var st unix.Stat_t
		if err := unix.Lstat(at, &st); err != nil {
			return err
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			return fmt.Errorf("%s is not a folder", at)
		}
		if int(st.Uid) != u.owner && st.Uid != 0 {
			return fmt.Errorf("%s belongs to another account", at)
		}
		// A folder others may write, such as /tmp, holds only as far as its sticky bit goes: not here
		if st.Mode&0o022 != 0 {
			return fmt.Errorf("%s can be written by others", at)
		}
		if n, err := unix.Getxattr(at, "system.posix_acl_access", nil); err == nil && n > 0 {
			return fmt.Errorf("%s has an access list", at)
		}
		if at == u.root || at == "/" {
			return nil
		}
	}
}

// dropOld takes away what a step that was cut off left; the lock is held.
func (u *linuxUpdate) dropOld() {
	left, _ := filepath.Glob(filepath.Join(u.state, "update-*"))
	for _, dir := range left {
		_ = os.RemoveAll(dir)
	}
}

// finishing reports whether an earlier finish-update still runs.
func (u *linuxUpdate) finishing() bool {
	f, err := os.OpenFile(filepath.Join(u.state, "finish.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return true
	}
	defer f.Close()
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil
}

type linuxPolicy struct {
	Updates *bool  `json:"updates"`
	Channel string `json:"update_channel"`
}

// readPolicy is root's own look at the administrator's file; one that
// cannot be read holds updates off here.
func (u *linuxUpdate) readPolicy() (linuxPolicy, error) {
	var p linuxPolicy
	f, err := os.OpenFile(u.policy, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, refusedPolicy
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || int(st.Uid) != u.owner || st.Mode&0o022 != 0 {
		return p, refusedPolicy
	}
	text, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if err != nil || len(text) > 64<<10 || json.Unmarshal(text, &p) != nil {
		return p, refusedPolicy
	}
	if p.Updates != nil && !*p.Updates {
		return p, refusedPolicy
	}
	return p, nil
}

func readPart(from io.Reader, most uint32) ([]byte, error) {
	var n uint32
	if err := binary.Read(from, binary.BigEndian, &n); err != nil {
		return nil, refusedCancelled
	}
	if n == 0 || n > most {
		return nil, refusedCheck
	}
	part := make([]byte, n)
	if _, err := io.ReadFull(from, part); err != nil {
		return nil, refusedCancelled
	}
	return part, nil
}

// receivePackage reads the list, checks it, then takes exactly the package
// it names for this computer, and gives its version.
func (u *linuxUpdate) receivePackage(from io.Reader, dir, kind string) (string, error) {
	policy, err := u.readPolicy()
	if err != nil {
		return "", err
	}
	list, err := readPart(from, maxUpdateList)
	if err != nil {
		return "", err
	}
	sig, err := readPart(from, ed25519.SignatureSize)
	if err != nil {
		return "", err
	}
	m, file, err := signedPackage(list, sig, u.keys, kind, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	if m.Prerelease == nil || *m.Prerelease && policy.Channel != "prerelease" {
		return "", refusedPolicy
	}
	have, err := u.installedVersion(kind)
	if err != nil {
		return "", err
	}
	if !newerVersion(m.Version, have) {
		return "", refusedVersion
	}
	// Twice the package here, and the new files beside the old ones in the install folder. Asked now, while
	// the app still runs: a package manager that finds the disk full half-way can leave a mess
	for where, times := range map[string]uint64{dir: 2, u.app: 4} {
		var fs unix.Statfs_t
		if err := unix.Statfs(where, &fs); err != nil {
			return "", err
		}
		if uint64(fs.Bavail)*uint64(fs.Bsize) < times*uint64(file.Size) {
			return "", refusedSpace
		}
	}
	path := filepath.Join(dir, file.Name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(f, h), from, file.Size); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, os.ErrDeadlineExceeded) {
			return "", refusedCancelled
		}
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(file.SHA256) {
		return "", refusedCheck
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	for name, data := range map[string][]byte{"manifest.json": list, "manifest.json.sig": sig} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return "", err
		}
	}
	return m.Version, u.packageIs(kind, path, m.Version)
}

// signedManifest is the signed list as this step reads it.
type signedManifest struct {
	desktopManifest
	Prerelease *bool `json:"prerelease"`
	Packages   []struct {
		manifestFile
		OS   string `json:"os"`
		Arch string `json:"arch"`
	} `json:"files"`
}

var (
	versionRE     = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-rc\.(\d{1,6}))?$`)
	packageNameRE = regexp.MustCompile(`^neopbx-desktop-[0-9A-Za-z.-]{1,60}-linux-[a-z0-9_]{1,20}\.(deb|rpm)$`)
)

// signedPackage checks the list with keys and gives the one package in it
// for this computer.
func signedPackage(list, sig []byte, keys []ed25519.PublicKey, kind, goarch string) (signedManifest, manifestFile, error) {
	var m signedManifest
	signed := false
	for _, k := range keys {
		signed = signed || len(sig) == ed25519.SignatureSize && ed25519.Verify(k, list, sig)
	}
	if !signed || json.Unmarshal(list, &m) != nil {
		return m, manifestFile{}, refusedCheck
	}
	if m.Schema != 1 || m.Product != "neopbx-desktop" || !versionRE.MatchString(m.Version) {
		return m, manifestFile{}, refusedCheck
	}
	arches := map[string][]string{"amd64": {"amd64", "x86_64", "x64"}, "arm64": {"arm64", "aarch64"}}[goarch]
	for _, f := range m.Packages {
		for _, arch := range arches {
			if f.OS != "linux" || f.Arch != arch || !strings.HasSuffix(f.Name, "."+kind) {
				continue
			}
			if !packageNameRE.MatchString(f.Name) || f.Size <= 0 || f.Size > maxUpdatePackage {
				return m, manifestFile{}, refusedCheck
			}
			return m, f.manifestFile, nil
		}
	}
	return m, manifestFile{}, refusedCheck
}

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

// plainVersion is a package's version as releases write it: packages have
// a candidate as 1.3.0~rc.1.
func plainVersion(v string) string { return strings.Replace(strings.TrimSpace(v), "~", "-", 1) }

// installedVersion is the version the package manager has. One whose last
// install broke off counts too: installing again is what repairs it.
func (u *linuxUpdate) installedVersion(kind string) (string, error) {
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	var out []byte
	var err error
	if kind == "deb" {
		out, _, err = u.command(ctx, "/usr/bin/dpkg-query", "-W", "-f=${db:Status-Status} ${Version}", desktopPackage)
	} else {
		out, _, err = u.command(ctx, "/usr/bin/rpm", "-q", "--qf", "installed %{VERSION}", desktopPackage)
	}
	state, version, _ := strings.Cut(string(out), " ")
	if err != nil || state == "not-installed" || state == "config-files" || !versionRE.MatchString(plainVersion(version)) {
		return "", fmt.Errorf("the installed version is not known: %q %v", out, err)
	}
	return plainVersion(version), nil
}

// packageIs checks that the package calls itself what the list says.
func (u *linuxUpdate) packageIs(kind, path, version string) error {
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	var out []byte
	var err error
	if kind == "deb" {
		out, _, err = u.command(ctx, "/usr/bin/dpkg-deb", "--show", "--showformat=${Package} ${Version}", path)
	} else {
		out, _, err = u.command(ctx, "/usr/bin/rpm", "-qp", "--nosignature", "--qf", "%{NAME} %{VERSION}", path)
	}
	name, v, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	if err != nil || name != desktopPackage || plainVersion(v) != version {
		return refusedCheck
	}
	return nil
}

// processes are the programs that run from the install folder, by account.
func (u *linuxUpdate) processes() map[string][]int {
	found := map[string][]int{}
	entries, _ := os.ReadDir(u.proc)
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		exe, err := u.readlink(filepath.Join(u.proc, e.Name(), "exe"))
		if errors.Is(err, os.ErrPermission) {
			// Even root may not read it everywhere, as in a container: then what it was started as
			line, _ := os.ReadFile(filepath.Join(u.proc, e.Name(), "cmdline"))
			first, _, _ := bytes.Cut(line, []byte{0})
			exe = string(first)
			if real, err := filepath.EvalSymlinks(exe); err == nil && filepath.IsAbs(exe) {
				exe = real
			}
		}
		exe = strings.TrimSuffix(exe, " (deleted)")
		if filepath.Dir(exe) != u.app {
			continue
		}
		if uid, ok := u.account(e.Name()); ok {
			found[filepath.Base(exe)] = append(found[filepath.Base(exe)], uid)
		}
	}
	return found
}

// account is whose process pid is. Not by the folder's owner: that is root
// for a moment while a process ends.
func (u *linuxUpdate) account(pid string) (int, bool) {
	text, err := os.ReadFile(filepath.Join(u.proc, pid, "status"))
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(text), "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "Uid:" {
			uid, err := strconv.Atoi(f[1])
			return uid, err == nil
		}
	}
	return 0, false
}

// others reports whether another person has NeoPBX open. This step itself
// is a neopbx-fax-printer of root's.
func (u *linuxUpdate) others(uid int) bool {
	for name, accounts := range u.processes() {
		for _, account := range accounts {
			if account != uid && (name == "neopbx" || account != 0) {
				return true
			}
		}
	}
	return false
}

// appRuns reports whether the person's app or a fax printer from the
// install folder still runs.
func (u *linuxUpdate) appRuns(uid int) bool {
	for _, accounts := range u.processes() {
		for _, account := range accounts {
			if account == uid {
				return true
			}
		}
	}
	return false
}

func (u *linuxUpdate) waitUnlocked(kind string) bool {
	return waitFor(u.lockWait, u.poll, func() bool { return !u.locked(kind) })
}

func waitFor(most, poll time.Duration, done func() bool) bool {
	for end := time.Now().Add(most); ; time.Sleep(poll) {
		if done() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// packagesLocked asks the kernel who holds the package database's locks.
func packagesLocked(kind string) bool {
	files := []string{"/var/lib/dpkg/lock-frontend", "/var/lib/dpkg/lock"}
	if kind == "rpm" {
		files = []string{"/usr/lib/sysimage/rpm/.rpm.lock", "/var/lib/rpm/.rpm.lock"}
		// zypper holds a file with its process instead
		if text, err := os.ReadFile("/run/zypp.pid"); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(text))); err == nil && pid > 0 && syscall.Kill(pid, 0) == nil {
				return true
			}
		}
	}
	for _, name := range files {
		f, err := os.OpenFile(name, os.O_RDWR|syscall.O_CLOEXEC, 0)
		if err != nil {
			continue
		}
		lock := unix.Flock_t{Type: unix.F_WRLCK}
		err = unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lock)
		_ = f.Close()
		if err == nil && lock.Type != unix.F_UNLCK {
			return true
		}
	}
	return false
}

// detachFinish starts this program's last step outside the person's
// session: as a unit of its own where systemd runs, else as a session of
// its own.
func detachFinish(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		ctx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_, out, err := cleanCommand(ctx, "/usr/bin/systemd-run", append([]string{"--quiet", "--collect",
			"--unit=neopbx-desktop-update", "--description=Update of the NeoPBX desktop app", "--", exe}, args...)...)
		if err != nil {
			return fmt.Errorf("systemd-run: %w: %s", err, bytes.TrimSpace(out))
		}
		return nil
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

var tokenRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

func finishUpdateCmd(args []string) int {
	fs := flag.NewFlagSet("finish-update", flag.ExitOnError)
	token := fs.String("token", "", "the step's folder")
	version := fs.String("version", "", "the version it holds")
	uid := fs.Int("uid", -1, "whose app ends")
	_ = fs.Parse(args)
	if os.Geteuid() != 0 || !tokenRE.MatchString(*token) || !versionRE.MatchString(*version) || *uid < 0 {
		usage()
	}
	syscall.Umask(0o022)
	return newLinuxUpdate().finish(*token, *version, *uid)
}

func (u *linuxUpdate) finish(token, version string, uid int) int {
	reason := "installed"
	if err := u.finishInstall(token, version, uid); err != nil {
		var r updateRefused
		if !errors.As(err, &r) {
			r = refusedFailed
		}
		reason = string(r)
		fmt.Fprintln(os.Stderr, "finish-update:", err)
	}
	_ = os.RemoveAll(filepath.Join(u.state, "update-"+token))
	// Last: the person's waiter starts the app once this is there
	next := filepath.Join(u.state, "result.next")
	_ = os.Remove(next)
	if err := os.WriteFile(next, []byte(token+" "+version+" "+reason+"\n"), 0o644); err != nil {
		return 1
	}
	if err := os.Rename(next, filepath.Join(u.state, "result")); err != nil {
		return 1
	}
	return map[bool]int{true: 0, false: 1}[reason == "installed"]
}

func (u *linuxUpdate) finishInstall(token, version string, uid int) error {
	lock, err := os.OpenFile(filepath.Join(u.state, "finish.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	// A moment's patience: finishing() takes it for an instant to ask
	if !waitFor(5*time.Second, u.poll, func() bool { return unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil }) {
		return refusedLocked
	}
	kind, err := u.kind()
	if err != nil {
		return err
	}
	dir := filepath.Join(u.state, "update-"+token)
	if err := u.prove(dir); err != nil {
		return err
	}
	if !waitFor(u.appWait, u.poll, func() bool { return !u.appRuns(uid) }) {
		return refusedRunning
	}
	if u.others(uid) {
		return refusedOthers
	}
	found, err := filepath.Glob(filepath.Join(dir, "*."+kind))
	if err != nil || len(found) != 1 {
		return refusedCheck
	}
	if err := checkUpdate(dir, filepath.Base(found[0]), version, u.keys); err != nil {
		return refusedCheck
	}
	if !u.waitUnlocked(kind) {
		return refusedLocked
	}
	if err := u.installPackage(kind, found[0]); err != nil {
		return err
	}
	if have, err := u.installedVersion(kind); err != nil || have != version {
		return fmt.Errorf("installed is %s, not %s: %v", have, version, err)
	}
	return nil
}

// managers are how each package manager installs the one file: no question,
// nothing removed for it, and the repositories' own checks as they are.
func managers(kind, file string) [][]string {
	if kind == "deb" {
		return [][]string{{"/usr/bin/apt-get", "-y", "-q", "--no-remove", "-o", "DPkg::Lock::Timeout=60",
			"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "install", file}}
	}
	if _, err := os.Stat("/usr/bin/zypper"); err == nil {
		// The file alone may be unsigned: this step checked it
		return [][]string{{"/usr/bin/zypper", "--non-interactive", "--no-refresh", "install", "--allow-unsigned-rpm", file}}
	}
	// Without the repositories first: an upgrade seldom needs one, and none has to be reached for it
	return [][]string{{"/usr/bin/dnf", "-y", "--disablerepo=*", "install", file}, {"/usr/bin/dnf", "-y", "install", file}}
}

func (u *linuxUpdate) installPackage(kind, file string) error {
	var last error
	for _, cmd := range managers(kind, file) {
		// Never cut off: a package manager that is killed leaves half a system
		out, errs, err := u.command(context.Background(), cmd[0], cmd[1:]...)
		fmt.Fprintf(os.Stderr, "%s\n%s\n%s\n", strings.Join(cmd, " "), bytes.TrimSpace(out), bytes.TrimSpace(errs))
		if err == nil {
			return nil
		}
		last = fmt.Errorf("%s: %w", filepath.Base(cmd[0]), err)
	}
	return last
}

const installUpdateAction = "org.neopbx.app.install-update"

// canInstallUpdateCmd says with 0 that the app may offer the install: the
// system can be changed, its package manager and polkit are there, and
// polkit would ask this session for a password.
func canInstallUpdateCmd() int {
	u := newLinuxUpdate()
	if _, err := u.kind(); err != nil {
		return 1
	}
	for _, dir := range []string{u.app, "/usr", "/var/lib"} {
		var fs unix.Statfs_t
		if err := unix.Statfs(dir, &fs); err != nil || fs.Flags&unix.ST_RDONLY != 0 {
			return 1
		}
	}
	if _, err := os.Stat("/run/ostree-booted"); err == nil {
		return 1
	}
	kind, _ := u.kind()
	for _, name := range []string{"/usr/bin/pkexec", "/usr/bin/pkcheck", managers(kind, "")[0][0]} {
		if _, err := os.Stat(name); err != nil {
			return 1
		}
	}
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	err := exec.CommandContext(ctx, "/usr/bin/pkcheck", "--action-id", installUpdateAction,
		"--process", strconv.Itoa(os.Getppid())).Run()
	var exit *exec.ExitError
	// 2: a password would do; 0: a rule of the administrator's allows it without one
	if err == nil || errors.As(err, &exit) && exit.ExitCode() == 2 {
		return 0
	}
	return 1
}
