package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"filippo.io/age"
)

// The archive's entries.
const (
	manifestFile     = "manifest.json"
	payloadPlain     = "payload.tar.gz"
	payloadEncrypted = "payload.tar.gz.age"
	filesFile        = "files.json"
)

// MinPassphraseLength is the shortest passphrase a backup takes.
const MinPassphraseLength = 12

// scryptWorkFactor is age's scrypt cost (2^18, about a second), lower only
// in tests (UseTestCost).
var scryptWorkFactor = 18

// UseTestCost lowers the cost of a new backup's passphrase to 2^10, so
// tests that make backups run fast. Call it from an init function. It
// panics outside a test binary.
func UseTestCost() {
	if !testing.Testing() {
		panic("backup: UseTestCost outside a test")
	}
	scryptWorkFactor = 10
}

// maxScryptWorkFactor is the largest cost a backup may ask for.
const maxScryptWorkFactor = 18

// Errors of an archive that does not read.
var (
	// ErrCorrupt: a checksum does not match, or the file ends early.
	ErrCorrupt = errors.New("the backup file is damaged")
	// ErrPassphrase: the backup is encrypted and the passphrase is wrong
	// or missing.
	ErrPassphrase = errors.New("the passphrase does not open this backup")
	// ErrPassphraseShort: a passphrase for a new backup is too short.
	ErrPassphraseShort = fmt.Errorf("a passphrase needs at least %d characters", MinPassphraseLength)
)

// payloadWriter writes the payload: a gzip-compressed tar, encrypted when
// a passphrase is given, into a file, counting what goes in.
type payloadWriter struct {
	file  *os.File
	sum   hash.Hash
	enc   io.WriteCloser
	gz    *gzip.Writer
	tw    *tar.Writer
	files []FileEntry
	bytes int64
	now   time.Time
}

// untilDone writes to w until ctx ends.
type untilDone struct {
	ctx context.Context
	w   io.Writer
}

func (u untilDone) Write(b []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.w.Write(b)
}

// newPayloadWriter writes into an open, empty file until ctx ends.
func newPayloadWriter(ctx context.Context, f *os.File, passphrase string, now time.Time) (*payloadWriter, error) {
	p := &payloadWriter{file: f, sum: sha256.New(), now: now}
	var w io.Writer = untilDone{ctx, io.MultiWriter(f, p.sum)}
	if passphrase != "" {
		var err error
		if p.enc, err = Encrypt(w, passphrase); err != nil {
			return nil, err
		}
		w = p.enc
	}
	p.gz, _ = gzip.NewWriterLevel(w, gzip.DefaultCompression)
	p.tw = tar.NewWriter(p.gz)
	return p, nil
}

// Encrypt encrypts what is written to w with a passphrase the way a
// backup's payload is: age with scrypt. Other files that go to the backup
// targets (the chat archive) use it, so they are no weaker than the
// backups. Close finishes the encryption.
func Encrypt(w io.Writer, passphrase string) (io.WriteCloser, error) {
	r, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, err
	}
	r.SetWorkFactor(scryptWorkFactor)
	return age.Encrypt(w, r)
}

// addFile copies a file from disk into the payload at name.
func (p *payloadWriter) addFile(name, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return p.addReader(name, f, info.Size(), uint32(info.Mode().Perm()))
}

// addBytes puts data into the payload at name.
func (p *payloadWriter) addBytes(name string, data []byte, mode uint32) error {
	return p.addReader(name, strings.NewReader(string(data)), int64(len(data)), mode)
}

func (p *payloadWriter) addReader(name string, r io.Reader, size int64, mode uint32) error {
	hdr := &tar.Header{Name: name, Mode: int64(mode), Size: size, ModTime: p.now, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
	if err := p.tw.WriteHeader(hdr); err != nil {
		return err
	}
	sum := sha256.New()
	n, err := io.Copy(p.tw, io.TeeReader(io.LimitReader(r, size), sum))
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("%s changed while it was copied", name)
	}
	p.files = append(p.files, FileEntry{Path: name, SizeBytes: size, SHA256: hex.EncodeToString(sum.Sum(nil)), Mode: mode})
	p.bytes += size
	return nil
}

func (p *payloadWriter) addDirEntry(name string, mode uint32) error {
	hdr := &tar.Header{Name: name + "/", Mode: int64(mode), ModTime: p.now, Typeflag: tar.TypeDir, Format: tar.FormatPAX}
	if err := p.tw.WriteHeader(hdr); err != nil {
		return err
	}
	p.files = append(p.files, FileEntry{Path: name, Mode: mode, Dir: true})
	return nil
}

// addTree copies a folder into the payload under name: its folders and
// regular files. Links and other special files are skipped, and so is what
// somebody deletes while the server works on: a recording that is replaced, a
// message whose time is up. The folder itself has to stay the same one, or a
// drive that goes away would pass for deleted files. A settled above zero
// leaves out files that changed within that time.
func (p *payloadWriter) addTree(name, src string, settled time.Duration) error {
	root, err := os.Lstat(src)
	if err != nil {
		return err
	}
	gone := false
	err = filepath.WalkDir(src, func(at string, d fs.DirEntry, err error) (failed error) {
		defer func() {
			if at != src && errors.Is(failed, fs.ErrNotExist) {
				gone, failed = true, nil
			}
		}()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, at)
		if err != nil {
			return err
		}
		dest := name
		if rel != "." {
			dest = path.Join(name, filepath.ToSlash(rel))
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return p.addDirEntry(dest, uint32(info.Mode().Perm()))
		case d.Type().IsRegular():
			if settled > 0 && time.Since(info.ModTime()) < settled {
				return nil
			}
			return p.addFile(dest, at)
		}
		return nil
	})
	if err != nil || !gone {
		return err
	}
	if now, err := os.Lstat(src); err != nil {
		return err
	} else if !os.SameFile(root, now) {
		return fmt.Errorf("the folder %s changed while it was copied", src)
	}
	return nil
}

// close writes files.json as the last entry and finishes the payload.
// files.json comes last because only then are the checksums known; a
// restore reads the whole payload anyway.
// close ends the payload. The file stays open at its end.
func (p *payloadWriter) close() (Blob, error) {
	list, err := json.Marshal(p.files)
	if err != nil {
		return Blob{}, err
	}
	hdr := &tar.Header{Name: filesFile, Mode: 0o600, Size: int64(len(list)), ModTime: p.now, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
	if err := p.tw.WriteHeader(hdr); err != nil {
		return Blob{}, err
	}
	if _, err := p.tw.Write(list); err != nil {
		return Blob{}, err
	}
	if err := p.tw.Close(); err != nil {
		return Blob{}, err
	}
	if err := p.gz.Close(); err != nil {
		return Blob{}, err
	}
	if p.enc != nil {
		if err := p.enc.Close(); err != nil {
			return Blob{}, err
		}
	}
	info, err := p.file.Stat()
	if err != nil {
		return Blob{}, err
	}
	if err := p.file.Sync(); err != nil {
		return Blob{}, err
	}
	return Blob{SizeBytes: info.Size(), SHA256: hex.EncodeToString(p.sum.Sum(nil))}, nil
}

// writeArchive writes the archive into an open, empty file: the manifest,
// then the payload.
func writeArchive(f *os.File, m *Manifest, payload io.Reader) error {
	raw, err := marshalManifest(m)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(f)
	if err := tw.WriteHeader(&tar.Header{Name: manifestFile, Mode: 0o600, Size: int64(len(raw)), ModTime: m.CreatedAt, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return err
	}
	if _, err := tw.Write(raw); err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: m.Payload.File, Mode: 0o600, Size: m.Payload.SizeBytes, ModTime: m.CreatedAt, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return err
	}
	if _, err := io.Copy(tw, payload); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return f.Sync()
}

// maxManifestBytes caps the manifest a reader takes.
const maxManifestBytes = 1 << 20

// ReadManifest reads the manifest of a backup file without reading the
// payload.
func ReadManifest(path string) (*Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return manifestOf(f)
}

// manifestOf is ReadManifest of an open file, read from its start.
func manifestOf(f *os.File) (*Manifest, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return manifestFrom(f)
}

func manifestFrom(r io.Reader) (*Manifest, error) {
	m, _, err := readManifest(tar.NewReader(r))
	return m, err
}

func readManifest(tr *tar.Reader) (*Manifest, []byte, error) {
	hdr, err := tr.Next()
	if err != nil || hdr.Name != manifestFile || hdr.Size > maxManifestBytes {
		return nil, nil, ErrNotBackup
	}
	raw, err := io.ReadAll(io.LimitReader(tr, maxManifestBytes))
	if err != nil {
		return nil, nil, ErrNotBackup
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, ErrNotBackup
	}
	if err := m.check(); err != nil {
		return nil, nil, err
	}
	return &m, raw, nil
}

// maxPayloadFiles caps the entries a payload may have.
const maxPayloadFiles = 1_000_000

// stagedFile makes a file a backup is unpacked into. A variable for the tests.
var stagedFile = func(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// unpackError tells a disk that takes no more from a damaged backup.
func unpackError(err error) error {
	var p *fs.PathError
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return fmt.Errorf("%w: %v", ErrNoSpace, err)
	case errors.As(err, &p) && (p.Op == "write" || p.Op == "close"):
		return err
	}
	return fmt.Errorf("%w: %v", ErrCorrupt, err)
}

// extract checks an open backup file and unpacks its payload into dir, which
// must be empty: the payload's checksum, the passphrase, every file's
// checksum against files.json, and that nothing is outside dir or missing.
// It returns the manifest and the payload's files.
func extract(f *os.File, passphrase, dir string) (*Manifest, []FileEntry, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, err
	}
	outer := tar.NewReader(f)
	m, _, err := readManifest(outer)
	if err != nil {
		return nil, nil, err
	}
	hdr, err := outer.Next()
	if err != nil || hdr.Name != m.Payload.File || hdr.Size != m.Payload.SizeBytes {
		return nil, nil, fmt.Errorf("%w: the payload is missing or has the wrong size", ErrCorrupt)
	}
	// The payload is read twice: once for its checksum, which catches a
	// damaged file before anything is decrypted, then to unpack it.
	start, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.New()
	if n, err := io.Copy(sum, outer); err != nil || n != m.Payload.SizeBytes {
		return nil, nil, fmt.Errorf("%w: the payload ends early", ErrCorrupt)
	}
	if hex.EncodeToString(sum.Sum(nil)) != m.Payload.SHA256 {
		return nil, nil, fmt.Errorf("%w: the payload's checksum does not match the manifest", ErrCorrupt)
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, nil, err
	}
	var r io.Reader = io.LimitReader(f, m.Payload.SizeBytes)
	if m.Encrypted {
		if r, err = decrypt(r, passphrase); err != nil {
			return nil, nil, err
		}
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	tr := tar.NewReader(gz)
	got := map[string]string{}
	dirs := map[string]bool{}
	var list []FileEntry
	// The manifest says how much the files take: a payload that unpacks to
	// more is not one a server made, and could fill the disk
	left := m.FilesBytes
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
		if len(got)+len(dirs) > maxPayloadFiles {
			return nil, nil, fmt.Errorf("%w: too many files", ErrCorrupt)
		}
		// Every entry carries the backup's time, which a passphrase protects
		// and the manifest beside the payload does not: an old backup cannot
		// pass for a newer one
		if !hdr.ModTime.Equal(m.CreatedAt) {
			return nil, nil, fmt.Errorf("%w: the payload was not made at the manifest's time", ErrCorrupt)
		}
		name := strings.TrimSuffix(hdr.Name, "/")
		if name == filesFile {
			raw, err := io.ReadAll(io.LimitReader(tr, 256<<20))
			if err != nil {
				return nil, nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
			}
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, nil, fmt.Errorf("%w: the file list does not read", ErrCorrupt)
			}
			continue
		}
		if !safeName(name) {
			return nil, nil, fmt.Errorf("%w: the path %q leaves the backup", ErrCorrupt, hdr.Name)
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, 0o700); err != nil {
				return nil, nil, err
			}
			dirs[name] = true
		case tar.TypeReg:
			if left -= hdr.Size; left < 0 {
				return nil, nil, fmt.Errorf("%w: the files are larger than the manifest says", ErrCorrupt)
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return nil, nil, err
			}
			out, err := stagedFile(dest)
			if err != nil {
				return nil, nil, unpackError(err)
			}
			h := sha256.New()
			_, err = io.Copy(io.MultiWriter(out, h), tr)
			cerr := out.Close()
			if err != nil {
				return nil, nil, unpackError(err)
			}
			if cerr != nil {
				return nil, nil, unpackError(cerr)
			}
			got[name] = hex.EncodeToString(h.Sum(nil))
		default:
			return nil, nil, fmt.Errorf("%w: %q is not a file or folder", ErrCorrupt, hdr.Name)
		}
	}
	if list == nil {
		return nil, nil, fmt.Errorf("%w: the file list is missing", ErrCorrupt)
	}
	for _, e := range list {
		if e.Dir {
			if !dirs[e.Path] {
				return nil, nil, fmt.Errorf("%w: the folder %s is missing", ErrCorrupt, e.Path)
			}
			_ = os.Chmod(filepath.Join(dir, filepath.FromSlash(e.Path)), fs.FileMode(e.Mode&0o777))
			delete(dirs, e.Path)
			continue
		}
		sum, ok := got[e.Path]
		if !ok {
			return nil, nil, fmt.Errorf("%w: %s is missing", ErrCorrupt, e.Path)
		}
		if sum != e.SHA256 {
			return nil, nil, fmt.Errorf("%w: %s does not match its checksum", ErrCorrupt, e.Path)
		}
		_ = os.Chmod(filepath.Join(dir, filepath.FromSlash(e.Path)), fs.FileMode(e.Mode&0o777))
		delete(got, e.Path)
	}
	if len(got) > 0 || len(dirs) > 0 {
		return nil, nil, fmt.Errorf("%w: the payload holds files its list does not name", ErrCorrupt)
	}
	return m, list, nil
}

// safeName accepts a relative slash path inside the payload's folders.
func safeName(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || part == "." || part == "" {
			return false
		}
	}
	top, _, _ := strings.Cut(name, "/")
	switch top {
	case "database", "keys", "settings", "files":
		return true
	}
	return false
}
