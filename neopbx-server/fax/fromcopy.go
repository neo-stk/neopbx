package fax

import (
	"context"
	"errors"
	"os"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// fromCopy reads the PDF of a fax that is gone from the server, as after a
// restore without the faxes, from its copy in the archive (#2903). The copy's
// name has to have the box's id and the fax's token, and the copy the size and
// the hash of the document. The document is put back, unless its drive is away.
func (s *Service) fromCopy(ctx context.Context, f Fax) ([]byte, error) {
	pdf, err := archive.ReadBack(ctx, s.o.DB, s.archive.Load(), f.ID, f.FileBytes, func(name string) bool {
		c, ok := readCopyName(name)
		return ok && c.box == f.BoxID && c.token == f.file
	})
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logging.Logf("fax", "WARN: the document of fax %d is gone and its copy could not be read: %v", f.ID, err)
		}
		return nil, ErrNoDocument
	}
	if away, err := s.FilesAway(ctx); err != nil || away {
		return pdf, nil
	}
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	// A deletion removes the files under the same lock after its row
	if known, err := folders(ctx, s.o.DB, `SELECT file FROM faxes WHERE id = ?`, f.ID); err != nil || len(known) == 0 {
		return nil, errors.Join(err, ErrNoDocument)
	}
	if err := writeInto(s.folder(f.file), map[string][]byte{pdfName: pdf}); err != nil {
		logging.Logf("fax", "WARN: the document of fax %d could not be put back: %v", f.ID, err)
	}
	return pdf, nil
}
