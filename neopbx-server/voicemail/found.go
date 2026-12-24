package voicemail

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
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

// Found lists the messages and greetings a restored database does not know
// (package found). A message's file and its copy name their mailbox by id;
// who called is not known any more. A copy from before its name had the id
// has only the number, which may be another person's by now: nobody gets it.
func (s *Service) Found() found.Source { return foundFiles{s} }

type foundFiles struct{ s *Service }

func (foundFiles) Kinds() []string { return []string{found.KindVoicemail, found.KindGreeting} }

var reToken = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// token is what a message's file and its copy have in common.
func token(name string) string {
	name = strings.TrimSuffix(path.Base(filepath.ToSlash(name)), ".wav")
	return name[strings.LastIndex(name, "-")+1:]
}

func (f foundFiles) Find(ctx context.Context, g found.Gap, targets []found.TargetRef) (out []found.Item, not []found.NotLooked, err error) {
	s := f.s
	away, err := s.FilesAway(ctx)
	if err != nil {
		return nil, []found.NotLooked{{Kind: found.KindVoicemail}}, err
	}
	known, err := s.namedFiles(ctx)
	if err != nil {
		return nil, nil, err
	}
	tokens := map[string]bool{}
	for file := range known {
		tokens[token(file)] = true
	}
	now := s.o.Now()
	messages := map[string]*found.Item{}
	var order []string
	add := func(it found.Item) *found.Item {
		tok := strings.TrimPrefix(it.ID, found.KindVoicemail+":")
		if messages[tok] == nil {
			messages[tok] = &it
			order = append(order, tok)
		}
		return messages[tok]
	}
	// Those that came while the drive was away wait on another one, and are
	// all that can be looked at while it is
	dirs := []string{MessagesFolder, WaitingDir}
	if away {
		dirs, targets = dirs[1:], nil
		not = append(not, found.NotLooked{Kind: found.KindVoicemail})
	}
	message := func(file string, info fs.FileInfo) {
		if !strings.HasSuffix(file, ".wav") || tokens[token(file)] {
			return
		}
		box, _ := strconv.ParseInt(path.Base(path.Dir(file)), 10, 64)
		add(found.Item{ID: found.KindVoicemail + ":" + token(file), Kind: found.KindVoicemail, File: file, SizeBytes: info.Size(),
			MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true, Box: box})
	}
	for _, dir := range dirs {
		top, err := s.mediaPath(dir + "/")
		if err != nil {
			return nil, nil, err
		}
		if err := found.Walk(top, now, false, func(p string, info fs.FileInfo) {
			below, _ := filepath.Rel(top, p)
			message(dir+"/"+filepath.ToSlash(below), info)
		}); err != nil {
			return nil, nil, err
		}
	}
	for _, t := range targets {
		list, err := archive.List(ctx, s.o.DB, s.archiveTargets(), t.ID, now)
		if err != nil {
			not = append(not, found.NotLooked{Kind: found.KindVoicemail, Target: t.Name})
			continue
		}
		for _, o := range list {
			at, box, ok := copyName(o.Name)
			if !ok || tokens[token(o.Name)] || !g.Lost(at) {
				continue
			}
			it := add(found.Item{ID: found.KindVoicemail + ":" + token(o.Name), Kind: found.KindVoicemail})
			if !it.AddCopy(t, o.Name, o.SizeBytes, o.Made) {
				continue
			}
			// The name says when it came better than the file does
			if o.Made || !it.OnServer {
				it.MadeAt = httpx.TimeOf(at)
			}
			if !it.OnServer {
				it.Box = box
			}
		}
	}
	for _, tok := range order {
		it := messages[tok]
		if !reToken.MatchString(tok) {
			// Nothing this server wrote
		} else if !it.OnServer && it.Box != 0 && !it.Made {
			it.Reason = found.ReasonUnproven
		} else if b, err := f.box(ctx, s.o.DB, g, it.Box); err == nil {
			it.CanAdopt, it.Into = true, strings.TrimSpace(b.Number+" "+b.Name)
		} else if !errors.Is(err, found.ErrNoOwner) {
			return nil, nil, err
		}
		out = append(out, *it)
	}
	greetings := []string{GreetingsWaitingDir}
	if !away {
		greetings = append(greetings, greetingsFolder)
	}
	for _, dir := range greetings {
		top, err := s.mediaPath(dir + "/")
		if err != nil {
			return nil, nil, err
		}
		if err := found.Walk(top, now, true, func(p string, info fs.FileInfo) {
			if file := dir + "/" + filepath.Base(p); !known[file] {
				out = append(out, found.Item{ID: found.KindGreeting + ":" + path.Base(file), Kind: found.KindGreeting, File: file,
					SizeBytes: found.Size(p), MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true})
			}
		}); err != nil {
			return nil, nil, err
		}
	}
	return out, not, nil
}

// copyName reads the name archiveName made: when the message came and the
// mailbox's id, 0 in a name from before it had one.
func copyName(name string) (at time.Time, box int64, ok bool) {
	parts := strings.Split(name, "-")
	if len(parts) < 5 {
		return at, 0, false
	}
	at, err := time.Parse("20060102-150405", parts[1]+"-"+parts[2])
	if id, is := strings.CutPrefix(parts[4], "box"); is {
		box, _ = strconv.ParseInt(id, 10, 64)
	}
	return at, box, err == nil
}

// box is the mailbox a message goes back to: one from before the restored
// database, as a later one may have the id of one that was lost, and with it
// somebody else's messages.
func (f foundFiles) box(ctx context.Context, q store.Querier, g found.Gap, id int64) (Box, error) {
	if id == 0 {
		return Box{}, found.ErrNoOwner
	}
	b, err := GetBox(ctx, q, id)
	if errors.Is(err, ErrBoxNotFound) || err == nil && b.CreatedAt.After(g.Before()) {
		return Box{}, found.ErrNoOwner
	}
	return b, err
}

func (f foundFiles) Adopt(ctx context.Context, g found.Gap, it found.Item) error {
	s := f.s
	if it.Kind != found.KindVoicemail {
		return found.ErrNoOwner
	}
	targetID, copied := it.Copied()
	var data []byte
	var err error
	file, whole := it.File, true
	if it.OnServer {
		p, perr := s.mediaPath(file)
		if perr != nil {
			return perr
		}
		data, err = os.ReadFile(p)
		if err == nil && copied {
			whole, err = archive.CopyOf(ctx, s.o.DB, s.archiveTargets(), targetID, it.Copy, data, s.o.Now())
		}
	} else {
		file = Folder + "/messages/" + idText(it.Box) + "/" + token(it.Copy) + ".wav"
		data, err = archive.Fetch(ctx, s.o.DB, s.archiveTargets(), targetID, it.Copy, s.o.Now())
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
	d, ok := wavDuration(data)
	if !ok {
		return found.ErrUnreadable
	}
	if !it.OnServer {
		if err := s.writeFile(file, data); err != nil {
			return err
		}
	}
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if has, err := named(ctx, tx, token(file)); err != nil || has {
			return errors.Join(err, gone(has))
		}
		b, err := f.box(ctx, tx, g, it.Box)
		if err != nil {
			return err
		}
		id, err := insertMessage(ctx, tx, Message{BoxID: b.ID, ReceivedAt: it.MadeAt, DurationMS: d.Milliseconds(), SizeBytes: int64(len(data)), file: file})
		if err != nil || !copied {
			return err
		}
		return archive.Adopted(ctx, tx, id, targetID, it.Copy, whole, s.o.Now())
	})
	if err != nil && !it.OnServer && !errors.Is(err, found.ErrGone) {
		s.removeFile(file)
	}
	if err == nil {
		s.Changed()
	}
	return err
}

func gone(is bool) error {
	if is {
		return found.ErrGone
	}
	return nil
}

// named reports whether a message has the file with this token.
func named(ctx context.Context, q store.Querier, tok string) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM voicemail_messages WHERE file LIKE ?`, "%/"+tok+".wav").Scan(&n)
	return n > 0, err
}

func (f foundFiles) Remove(ctx context.Context, it found.Item) error {
	s := f.s
	if it.Kind == found.KindGreeting {
		known, err := s.namedFiles(ctx)
		if err != nil || known[it.File] {
			return errors.Join(err, gone(err == nil))
		}
	} else if tok := strings.TrimPrefix(it.ID, found.KindVoicemail+":"); reToken.MatchString(tok) {
		if has, err := named(ctx, s.o.DB, tok); err != nil || has {
			return errors.Join(err, gone(has))
		}
	}
	if id, ok := it.Copied(); ok {
		if err := archive.RemoveOne(ctx, s.o.DB, s.archiveTargets(), id, it.Copy, s.o.Now()); err != nil {
			return err
		}
	}
	if !it.OnServer {
		return nil
	}
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	for _, file := range bothPlaces(it.File) {
		p, err := s.mediaPath(file)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(p); err != nil {
			return fmt.Errorf("remove %s: %w", file, err)
		}
	}
	return nil
}
