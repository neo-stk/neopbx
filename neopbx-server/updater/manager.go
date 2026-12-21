package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ActionManager asks the root unit of a native install for the release's
// own copy of neopbx.sh, in place of the one of an earlier release that an
// update from the console leaves (#2596). The request names the running
// version for the log only: the root side takes the version of its own
// binary.
const ActionManager = "manager"

// ManagerName is the native install's manager script, as the release and
// the install folder call it.
const ManagerName = "neopbx.sh"

const maxManagerBytes = 4 << 20

// releasePattern is a version a release can have (docs/updates.md, Making
// a release); the builds of main between them have no release to take the
// script from.
var releasePattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`)

var managerVersionLine = regexp.MustCompile(`^VERSION="([^"]+)"$`)

// ManagerPath is where a native install keeps its manager script:
// /opt/neopbx/neopbx.sh for the binary /opt/neopbx/bin/neopbx-server.
func ManagerPath(binary string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(binary)), ManagerName)
}

// managerVersion is the version a manager script says it is.
func managerVersion(r io.Reader) (string, error) {
	sc := bufio.NewScanner(io.LimitReader(r, maxManagerBytes))
	for sc.Scan() {
		if m := managerVersionLine.FindStringSubmatch(sc.Text()); m != nil {
			return m[1], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("the script names no version")
}

// ManagerBehind reports whether the installed manager script beside binary
// is of an earlier release than version, and which. A missing script, a
// link, a script as new or newer (neopbx.sh went back to the binary
// before) and a version that is no release are left alone.
func ManagerBehind(binary, version string) (string, bool) {
	if !releasePattern.MatchString(version) {
		return "", false
	}
	fd, err := unix.Open(ManagerPath(binary), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	f := os.NewFile(uintptr(fd), ManagerName)
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	have, err := managerVersion(f)
	if err != nil {
		return "", false
	}
	c, ok := Compare(have, version)
	return have, ok && c < 0
}

// RequestManager asks the root unit for this version's manager script when
// the installed one is of an earlier release. It answers that release, ""
// when there is nothing to do.
func (s *Service) RequestManager() (string, error) {
	if s.o.Kind != KindNative || len(s.o.Source.Keys) == 0 {
		return "", nil
	}
	exe, err := s.o.Exe()
	if err != nil {
		return "", err
	}
	p, err := PathsOf(exe)
	if err != nil {
		return "", err
	}
	have, behind := ManagerBehind(p.Binary, s.o.Version)
	if !behind {
		return "", nil
	}
	return have, WriteRequest(s.o.DataDir, Request{Version: s.o.Version, By: Product, At: s.o.Now().UTC(), Action: ActionManager})
}

// dropManagerRequest takes back a waiting request for the manager script,
// which must not keep an admin's request out; the server asks again.
func dropManagerRequest(dataDir string) {
	if r, err := ReadRequest(dataDir); err == nil && r.Action == ActionManager {
		_ = CancelRequest(dataDir)
	}
}

// RenewManager puts the manager script of the running binary's own release
// in place of an earlier release's. It runs as root, and nothing the
// server's account writes has a say in it: the version is the binary's,
// the source is the root-owned settings file's, and the script is the one
// the release's signed SHA256SUMS names. The new script is written beside
// the old one, in the folder only root writes, and renamed over it, so a
// running manager keeps the file it opened.
func (a Apply) RenewManager(ctx context.Context) error {
	logf := a.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	p, err := PathsOf(a.Binary)
	if err != nil {
		return err
	}
	path := ManagerPath(p.Binary)
	have, behind := ManagerBehind(p.Binary, a.Version)
	if !behind {
		logf("%s is not of an earlier release; it stays", path)
		return nil
	}
	script, err := a.Source.manager(ctx, a.Version)
	if err != nil {
		return err
	}
	next := filepath.Join(filepath.Dir(path), "."+ManagerName+".new."+strconv.Itoa(os.Getpid()))
	_ = os.Remove(next)
	if err := writeScript(next, script); err != nil {
		return fmt.Errorf("write the new %s: %w", ManagerName, err)
	}
	if err := os.Rename(next, path); err != nil {
		_ = os.Remove(next)
		return fmt.Errorf("put the new %s in place: %w", ManagerName, err)
	}
	syncDir(filepath.Dir(path))
	logf("%s is the one of %s now; it was of %s", path, a.Version, have)
	return nil
}

func writeScript(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		// Whatever the umask, everybody may read and run it, as the one
		// neopbx.sh puts there
		err = f.Chmod(0o755)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// manager downloads the manager script of the release version. The
// signature of SHA256SUMS says which file it is, and the manifest it
// names, whose signed version was checked, says which release the sums are
// of.
func (s Source) manager(ctx context.Context, version string) ([]byte, error) {
	if len(s.Keys) == 0 {
		return nil, ErrNoKey
	}
	rel, err := s.Exact(ctx, version)
	if err != nil {
		return nil, err
	}
	text, err := s.fetch(ctx, rel, SumsName, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	sig, err := s.fetch(ctx, rel, SumsSigName, 1024)
	if err != nil {
		return nil, err
	}
	if !Signed(text, sig, s.Keys) {
		return nil, ErrBadSignature
	}
	sums, err := ParseSums(text)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	if sums[ManifestName] != rel.manifestSum {
		return nil, fmt.Errorf("%w: %s is of another release than %s", ErrBadManifest, SumsName, version)
	}
	script, err := s.fetch(ctx, rel, ManagerName, maxManagerBytes)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(script)
	if hexSum(sum[:]) != sums[ManagerName] {
		return nil, fmt.Errorf("%w: %s does not match %s", ErrBadManifest, ManagerName, SumsName)
	}
	if says, err := managerVersion(strings.NewReader(string(script))); err != nil || says != version {
		return nil, fmt.Errorf("%w: %s says it is %q, the release is %s", ErrBadManifest, ManagerName, says, version)
	}
	return script, nil
}
