package fax

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Found lists the faxes a restored database does not know (package found).
// The name of a copy in the archive says when the fax ended, which way it
// went and its box; the folder of a fax on the server says none of it, so
// one without a copy can only be removed.
func (s *Service) Found() found.Source { return foundFaxes{s} }

type foundFaxes struct{ s *Service }

func (foundFaxes) Kinds() []string { return []string{found.KindFax} }

var (
	reCopy = regexp.MustCompile(`^fax-([0-9]{8}-[0-9]{6})-(in|out)-box([0-9]{1,19})-(?:sha[0-9a-f]{64}-(?:code[0-9a-f]{64}-)?)?([0-9a-f]{32})\.pdf$`)
	rePage = regexp.MustCompile(`/Type\s*/Page[^s]`)
)

type copyName struct {
	at        time.Time
	direction string
	box       int64
	token     string
}

// readCopyName reads the name archiveName made.
func readCopyName(name string) (c copyName, ok bool) {
	m := reCopy.FindStringSubmatch(name)
	if m == nil {
		return c, false
	}
	at, err := time.Parse("20060102-150405", m[1])
	c.at, c.direction, c.token = at, m[2], m[4]
	c.box, _ = strconv.ParseInt(m[3], 10, 64)
	return c, err == nil
}

func (f foundFaxes) Find(ctx context.Context, g found.Gap, targets []found.TargetRef) (out []found.Item, not []found.NotLooked, err error) {
	s := f.s
	if s.o.MediaDir == "" {
		return nil, nil, nil
	}
	// Those that came while the drive was away wait on another one, and are
	// all that can be looked at while it is
	dirs := []string{filepath.Join(s.o.MediaDir, Dir), s.waitingFolder("")}
	if away, err := s.FilesAway(ctx); err != nil {
		return nil, []found.NotLooked{{Kind: found.KindFax}}, err
	} else if away {
		dirs, targets = dirs[1:], nil
		not = append(not, found.NotLooked{Kind: found.KindFax})
	}
	tokens, err := folders(ctx, s.o.DB, `SELECT file FROM faxes`)
	if err != nil {
		return nil, nil, err
	}
	known := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		known[t] = true
	}
	faxes := map[string]*found.Item{}
	var order []string
	add := func(token string) *found.Item {
		if faxes[token] == nil {
			faxes[token] = &found.Item{ID: found.KindFax + ":" + token, Kind: found.KindFax}
			order = append(order, token)
		}
		return faxes[token]
	}
	for _, dir := range dirs {
		if err := found.Walk(dir, s.now(), true, func(path string, info fs.FileInfo) {
			token := filepath.Base(path)
			if !reToken.MatchString(token) || known[token] {
				return
			}
			it := add(token)
			it.File, it.SizeBytes, it.MadeAt, it.OnServer = filepath.Base(dir)+"/"+token, found.Size(path), httpx.TimeOf(info.ModTime()), true
		}); err != nil {
			return nil, nil, err
		}
	}
	// One Asterisk received whose entry was lost before the server read it
	if s.o.SpoolDir != "" {
		if err := found.Walk(filepath.Join(s.o.SpoolDir, Dir), s.now(), false, func(path string, info fs.FileInfo) {
			token, ok := strings.CutSuffix(filepath.Base(path), ".tif")
			if !ok || !reToken.MatchString(token) || known[token] {
				return
			}
			it := add(token)
			if it.SizeBytes += info.Size(); !it.OnServer {
				it.File, it.MadeAt, it.OnServer = Dir+"/"+token+".tif", httpx.TimeOf(info.ModTime()), true
			}
		}); err != nil {
			return nil, nil, err
		}
	}
	for _, t := range targets {
		list, err := archive.List(ctx, s.o.DB, s.archive.Load(), t.ID, s.now())
		if err != nil {
			not = append(not, found.NotLooked{Kind: found.KindFax, Target: t.Name})
			continue
		}
		for _, o := range list {
			c, ok := readCopyName(o.Name)
			if !ok || known[c.token] || !g.Lost(c.at) {
				continue
			}
			it := add(c.token)
			if it.AddCopy(t, o.Name, o.SizeBytes, o.Made) {
				it.MadeAt, it.Box = httpx.TimeOf(c.at), c.box
			}
		}
	}
	for _, token := range order {
		it := faxes[token]
		if it.Copy != "" && !it.Made {
			it.Reason = found.ReasonUnproven
		} else if b, err := f.box(ctx, s.o.DB, g, it.Box); err == nil {
			it.CanAdopt, it.Into = true, strings.TrimSpace(b.Number+" "+b.Name)
		} else if !errors.Is(err, found.ErrNoOwner) {
			return nil, nil, err
		}
		out = append(out, *it)
	}
	return out, not, nil
}

// box is the box a fax goes back to: one from before the restored database,
// as a later one may have the id of one that was lost.
func (f foundFaxes) box(ctx context.Context, q store.Querier, g found.Gap, id int64) (Box, error) {
	if id == 0 {
		return Box{}, found.ErrNoOwner
	}
	b, err := GetBox(ctx, q, id)
	if errors.Is(err, ErrBoxNotFound) || err == nil && b.CreatedAt.After(g.Before()) {
		return Box{}, found.ErrNoOwner
	}
	return b, err
}

func (f foundFaxes) known(ctx context.Context, q store.Querier, token string) error {
	list, err := folders(ctx, q, `SELECT file FROM faxes WHERE file = ?`, token)
	if err == nil && len(list) > 0 {
		return found.ErrGone
	}
	return err
}

func (f foundFaxes) Adopt(ctx context.Context, g found.Gap, it found.Item) error {
	s := f.s
	c, ok := readCopyName(it.Copy)
	targetID, copied := it.Copied()
	if !ok || !copied {
		return found.ErrNoOwner
	}
	var pdf []byte
	var err error
	written, own := false, false
	if it.OnServer {
		if pdf, err = os.ReadFile(s.document(c.token)); err == nil {
			// The name of the copy says whose the fax is, so it has to be one
			// this server made of this document
			own, err = archive.CopyOf(ctx, s.o.DB, s.archive.Load(), targetID, it.Copy, pdf, s.now())
		}
	}
	if err == nil && !own || errors.Is(err, os.ErrNotExist) {
		pdf, err = archive.Fetch(ctx, s.o.DB, s.archive.Load(), targetID, it.Copy, s.now())
		written = err == nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return found.ErrGone
	}
	if errors.Is(err, copies.ErrChanged) {
		return found.ErrChanged
	}
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return found.ErrUnreadable
	}
	if err := f.known(ctx, s.o.DB, c.token); err != nil {
		return err
	}
	if written {
		if it.OnServer {
			// A folder without its document, or with a damaged one
			if err := s.removeFolder(c.token); err != nil {
				return err
			}
		}
		if err := s.writeFiles(ctx, c.token, map[string][]byte{pdfName: pdf}); err != nil {
			_ = s.removeFolder(c.token)
			return err
		}
	}
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := f.known(ctx, tx, c.token); err != nil {
			return err
		}
		b, err := f.box(ctx, tx, g, c.box)
		if err != nil {
			return err
		}
		pages, status, at := max(len(rePage.FindAllIndex(pdf, -1)), 1), StatusReceived, httpx.TimeOf(c.at)
		if c.direction == DirectionOut {
			status = StatusSent
		}
		id, err := insertFax(ctx, tx, Fax{BoxID: b.ID, DepartmentID: b.DepartmentID, Direction: c.direction, Status: status, file: c.token,
			FileBytes: int64(len(pdf)), Pages: pages, PagesDone: pages, MaxAttempts: 1, CreatedAt: at, StartedAt: at})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE faxes SET finished_at = ? WHERE id = ?`, store.TimeValue(c.at), id); err != nil {
			return err
		}
		return archive.Adopted(ctx, tx, id, targetID, it.Copy, true, s.now())
	})
	if err != nil && !it.OnServer && !errors.Is(err, found.ErrGone) {
		_ = s.removeFolder(c.token)
	}
	return err
}

func (f foundFaxes) Remove(ctx context.Context, it found.Item) error {
	s := f.s
	token := strings.TrimPrefix(it.ID, found.KindFax+":")
	if err := f.known(ctx, s.o.DB, token); err != nil {
		return err
	}
	if id, ok := it.Copied(); ok {
		if err := archive.RemoveOne(ctx, s.o.DB, s.archive.Load(), id, it.Copy, s.now()); err != nil {
			return err
		}
	}
	if !it.OnServer {
		return nil
	}
	if s.o.SpoolDir != "" && reToken.MatchString(token) {
		if err := os.Remove(s.spoolFile(token)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return s.removeFolder(token)
}
