package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Download fetches the release's binary for goos and goarch into
// dir/neopbx-server, checks its size and SHA-256 against the manifest and
// runs its "version", which must name the release's version (and commit,
// when the manifest has one). It answers the file's path. Only the account
// that runs the download may write dir: whoever can change the file
// between the check and the swap chooses the binary.
func (s Source) Download(ctx context.Context, rel *Release, dir, goos, goarch string) (string, error) {
	f, err := rel.Manifest.For(goos, goarch)
	if err != nil {
		return "", err
	}
	address, ok := rel.Asset(f.Name)
	if !ok {
		return "", fmt.Errorf("%w: the release has no %s", ErrBadManifest, f.Name)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	path := filepath.Join(dir, Product)
	tmp := path + ".part"
	_ = os.Remove(tmp)
	body, err := s.open(ctx, s.client(), address)
	if err != nil {
		return "", err
	}
	defer body.Close()
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o750)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(body, f.SizeBytes+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("%w: %v", ErrSource, err)
	}
	if n != f.SizeBytes || hexSum(h.Sum(nil)) != f.SHA256 {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("%w: %s", ErrBadBinary, f.Name)
	}
	if err := checkVersion(ctx, tmp, rel.Manifest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// checkVersion runs "<bin> version" and reads "neopbx-server X.Y.Z" and,
// when the manifest names a commit, "(commit" after it.
func checkVersion(ctx context.Context, bin string, m *Manifest) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: it does not start here: %v", ErrBadBinary, err)
	}
	fields := strings.Fields(out.String())
	if len(fields) < 2 || fields[0] != Product || fields[1] != m.Version {
		return fmt.Errorf("%w: it says %q", ErrBadBinary, strings.TrimSpace(out.String()))
	}
	if m.Commit != "" && (len(fields) < 3 || !strings.HasPrefix(strings.TrimPrefix(fields[2], "("), shortCommit(m.Commit))) {
		return fmt.Errorf("%w: it says %q, the release is commit %s", ErrBadBinary, strings.TrimSpace(out.String()), m.Commit)
	}
	return nil
}

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// UpdatesDir is the folder of downloads, requests and outcomes.
func UpdatesDir(dataDir string) string { return filepath.Join(dataDir, "updates") }

// Paths are the files beside the running binary.
type Paths struct {
	Binary, Prev, Pending string
}

// PathsOf derives the paths beside exe after resolving links.
func PathsOf(exe string) (Paths, error) {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if !filepath.IsAbs(exe) {
		return Paths{}, fmt.Errorf("the binary's path %q is not absolute", exe)
	}
	info, err := os.Stat(exe)
	if err != nil {
		return Paths{}, err
	}
	if !info.Mode().IsRegular() {
		return Paths{}, fmt.Errorf("%s is not a regular file", exe)
	}
	return Paths{Binary: exe, Prev: exe + ".prev", Pending: exe + ".update-pending.json"}, nil
}

// Writable reports whether the binary's folder takes new files, which a
// swap needs.
func (p Paths) Writable() bool {
	f, err := os.CreateTemp(filepath.Dir(p.Binary), ".neopbx-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return true
}

// Swap puts the binary at staged in the running binary's place. The
// running binary is linked (or copied) to .prev first; the new file is
// copied next to it and renamed over it, so the running process keeps its
// file and every failure before the rename leaves the old binary in place.
// It answers the SHA-256 of .prev.
func Swap(p Paths, staged string) (string, error) {
	prevSum, err := fileSum(p.Binary)
	if err != nil {
		return "", err
	}
	_ = os.Remove(p.Prev + ".tmp")
	if err := os.Link(p.Binary, p.Prev+".tmp"); err != nil {
		if err := copyFile(p.Binary, p.Prev+".tmp"); err != nil {
			return "", fmt.Errorf("keep the running binary: %w", err)
		}
	}
	// The one before that comes back when this update fails (RollBack)
	// A link, so there is a .prev at every moment
	_ = os.Remove(p.older())
	_ = os.Link(p.Prev, p.older())
	if err := os.Rename(p.Prev+".tmp", p.Prev); err != nil {
		_ = os.Remove(p.older())
		_ = os.Remove(p.Prev + ".tmp")
		return "", fmt.Errorf("keep the running binary: %w", err)
	}
	next := filepath.Join(filepath.Dir(p.Binary), "."+filepath.Base(p.Binary)+".new."+strconv.Itoa(os.Getpid()))
	_ = os.Remove(next)
	if err := copyFile(staged, next); err != nil {
		_ = os.Rename(p.older(), p.Prev)
		return "", fmt.Errorf("copy the new binary: %w", err)
	}
	if err := os.Rename(next, p.Binary); err != nil {
		_ = os.Remove(next)
		_ = os.Rename(p.older(), p.Prev)
		return "", fmt.Errorf("put the new binary in place: %w", err)
	}
	syncDir(filepath.Dir(p.Binary))
	return prevSum, nil
}

// RollBack puts .prev back in the binary's place after checking it is the
// file the swap kept.
func RollBack(p Paths, prevSum string) error {
	sum, err := fileSum(p.Prev)
	if err != nil {
		return fmt.Errorf("the previous binary: %w", err)
	}
	if prevSum != "" && sum != prevSum {
		return errors.New("the previous binary changed since the update")
	}
	next := filepath.Join(filepath.Dir(p.Binary), "."+filepath.Base(p.Binary)+".back."+strconv.Itoa(os.Getpid()))
	_ = os.Remove(next)
	if err := copyFile(p.Prev, next); err != nil {
		return err
	}
	if err := os.Rename(next, p.Binary); err != nil {
		_ = os.Remove(next)
		return err
	}
	// The failed update goes without a trace: beside the binary lies again
	// what lay there before it, so its kept database still has its server
	_ = os.Rename(p.older(), p.Prev)
	syncDir(filepath.Dir(p.Binary))
	return nil
}

// older is where a swap puts the .prev it replaces, until the update is
// through.
func (p Paths) older() string { return p.Binary + ".older" }

// Settled removes it: the update is through.
func (p Paths) Settled() { _ = os.Remove(p.older()) }

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hexSum(h.Sum(nil)), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}
