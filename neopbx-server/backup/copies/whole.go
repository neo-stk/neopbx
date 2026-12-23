package copies

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Files that arrive while the drive for them is away wait in a folder of the
// server's data folder and move to the drive once it is back: recordings
// (#2873), voicemail, faxes and meeting recordings (#2888). The functions here
// make the move: the first file goes only when the drive has it whole.

// IsWhole reports whether the file is there with the size and the SHA-256.
func IsWhole(ctx context.Context, path string, size int64, sum string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx, f})
	return err == nil && n == size && hex.EncodeToString(h.Sum(nil)) == sum
}

// CopyWhole copies a file and reads the copy back: it appears under its name
// only with the size and the SHA-256 given.
func CopyWhole(ctx context.Context, from, to string, size int64, sum string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".partial"
	out, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	defer out.Close()
	if _, err := io.Copy(out, ctxReader{ctx, in}); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx, out})
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != sum {
		return fmt.Errorf("the copy of %s on the drive is not the file: %d bytes, want %d", filepath.Base(from), n, size)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	// The name has to be on the drive before the other file goes. Not every
	// file system can sync a folder
	if dir, err := os.Open(filepath.Dir(to)); err == nil {
		_ = dir.Sync()
		dir.Close()
	}
	return nil
}

// ctxReader ends a copy when ctx does.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Sum is the size and the SHA-256 of a file.
func Sum(ctx context.Context, path string) (size int64, sum string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	size, err = io.Copy(h, ctxReader{ctx, f})
	return size, hex.EncodeToString(h.Sum(nil)), err
}

// CopyChecked is CopyWhole for a file whose hash nobody noted. want is the
// size it has to have, -1 for any.
func CopyChecked(ctx context.Context, from, to string, want int64) error {
	size, sum, err := Sum(ctx, from)
	if err != nil {
		return err
	}
	if want >= 0 && size != want {
		return fmt.Errorf("%s has %d bytes, want %d", filepath.Base(from), size, want)
	}
	return CopyWhole(ctx, from, to, size, sum)
}
