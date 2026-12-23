package fax

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// Where the files of faxes live:
//
//	<media>/fax/<token>/fax.pdf  every fax, received or sent, as PDF
//	<media>/fax/<token>/fax.tif  a fax to send, until it is sent or given up
//	<spool>/fax/<token>.tif      a fax Asterisk receives, until the server read it
//	<data>/fax-waiting/<token>/  the files of a fax that came or was sent
//	                             while the drive with the others was away
//	                             (WaitingDir)
//
// The media folder is the server's and Asterisk reads it (SendFAX); the
// spool folder is Asterisk's and the server reads and removes the files
// through Asterisk's group (docs/fax.md, docs/install.md).
const (
	// Dir is the folder of faxes in the media folder and in the spool.
	Dir     = "fax"
	pdfName = "fax.pdf"
	tifName = "fax.tif"
)

var reToken = regexp.MustCompile(`^[0-9a-f]{32}$`)

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// folder is the folder of a fax in the media folder; "" for a token that
// is not one of ours, so a value from the database never names another
// path.
func (s *Service) folder(token string) string {
	if !reToken.MatchString(token) || s.o.MediaDir == "" {
		return ""
	}
	return filepath.Join(s.o.MediaDir, Dir, token)
}

// spoolFile is where Asterisk writes a received fax.
func (s *Service) spoolFile(token string) string {
	return filepath.Join(s.o.SpoolDir, Dir, token+".tif")
}

// writeFiles writes a fax's files into a new folder. While the drive with the
// faxes is away that is one in WaitingDir; Asterisk, which reads only the media
// folder, finds the pages of a fax to send there too.
func (s *Service) writeFiles(ctx context.Context, token string, files map[string][]byte) error {
	dir := s.folder(token)
	if dir == "" {
		return errors.New("fax: no media folder")
	}
	away, err := s.FilesAway(ctx)
	if err != nil {
		return err
	}
	if !away {
		return writeFolder(dir, files)
	}
	var size int64
	for _, data := range files {
		size += int64(len(data))
	}
	if s.o.DiskFull != nil && s.o.DiskFull(ctx, size) {
		return errNoRoom
	}
	if err := writeFolder(s.waitingFolder(token), files); err != nil {
		return err
	}
	if tif, sends := files[tifName]; sends {
		return writeFolder(dir, map[string][]byte{tifName: tif})
	}
	return nil
}

// writeFolder writes files into the new folder dir, 0640 so Asterisk reads
// them through its group.
func writeFolder(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o2750); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o2750); err != nil {
		return err
	}
	return writeInto(dir, files)
}

// writeInto is writeFolder for a folder that may be there.
func writeInto(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o2750); err != nil {
		return err
	}
	for name, data := range files {
		tmp := filepath.Join(dir, "."+name+".tmp")
		if err := os.WriteFile(tmp, data, 0o640); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// removeFolder removes a fax's folder; a missing one is fine.
func (s *Service) removeFolder(token string) error {
	dir := s.folder(token)
	if dir == "" {
		return nil
	}
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	for _, dir := range []string{dir, s.waitingFolder(token)} {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("fax: remove %s: %w", token, err)
		}
	}
	s.pages.ready().pictures.forget(token)
	return nil
}

// Document reads the PDF of a fax, also one that is gone from the server and
// has a copy in the archive (fromCopy).
func (s *Service) Document(ctx context.Context, f Fax) ([]byte, error) {
	if s.folder(f.file) == "" || !f.HasDocument {
		return nil, ErrNoDocument
	}
	data, err := os.ReadFile(s.document(f.file))
	if errors.Is(err, os.ErrNotExist) {
		data, err = os.ReadFile(s.document(f.file)) // it moved to its drive meanwhile
	}
	if errors.Is(err, os.ErrNotExist) {
		return s.fromCopy(ctx, f)
	}
	return data, err
}
