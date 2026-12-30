package chat

// The daily chat archive (docs/chat.md, Archive): every day the server
// writes the day before to a backup target, one file per day. The file is
// a gzip-compressed tar with
//
//	transcripts.json        the day's messages per conversation, in the
//	                        JSON of the transcript export (Transcript)
//	files/<id>/<name>       the files of those messages, by the id the
//	                        transcript names
//
// encrypted with age like the backups when the backup schedule has a
// passphrase (chat-YYYY-MM-DD.tar.gz.age), plain otherwise
// (chat-YYYY-MM-DD.tar.gz), in chat-archive/<server id>/ on the target.
// Conversations with people outside always go; the chats of colleagues
// with each other only with ArchiveTeamChats, and only their messages
// from when that was switched on.
//
// chat.archive_through holds the last day written. Switching the archive
// on sets it to the day before, so the archive starts with that day and
// nothing older goes. A run writes every day after it up to yesterday,
// oldest first and at most maxArchiveDays, and moves the mark after each,
// so a day missed (server off, target down) is caught up. Retention keeps
// what the archive takes until it is written (RetentionRule).

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// Archive is what the archive needs from the backup part.
type Archive struct {
	// Target reads the settings of a backup target; an error for one that
	// is gone, off or whose secrets do not open.
	Target        func(ctx context.Context, id int64) (target.Settings, error)
	TargetOptions target.Options
	// Passphrase is the backup schedule's passphrase, "" for none.
	Passphrase func(ctx context.Context) (string, error)
	// ServerID is this server's id, which names the archive's folder on
	// the target, so servers that share a target keep apart.
	ServerID func(ctx context.Context) (string, error)
	// DataDir is the server's data folder (copies.Place.DataDir).
	DataDir string
	// TempDir holds a day's file until it is on the target; "" is the
	// system's.
	TempDir string
	// Zone is the server's time zone, which decides where a day begins;
	// nil is serverzone.Location.
	Zone func() *time.Location
}

// The archive's state in server_config. Retention waits for the mark,
// and Admin home reads the mark and the last error (#519).
const (
	keyArchiveThrough = "chat.archive_through"
	keyArchiveRunAt   = "chat.archive_last_run_at"
	keyArchiveError   = "chat.archive_last_error"
	// keyArchiveTeamSince is when the team chats were switched on (RFC
	// 3339): their messages from before stay out.
	keyArchiveTeamSince = "chat.archive_team_since"
	// keyArchiveEncrypted: the archive was saved, or last written, with a
	// passphrase, so it may not go plain until a save confirms it.
	keyArchiveEncrypted = "chat.archive_encrypted"
	// keyArchiveSecondName is a day's file the last run wrote under a
	// second name, because the target had a file of that day already.
	keyArchiveSecondName = "chat.archive_second_name"
	// keyArchiveLastFile, with the target's id behind it, is the last file
	// written to a target: the one that has to be there while the folder
	// has no marker (package copies).
	keyArchiveLastFile = "chat.archive_last_file."
)

// ArchiveDir is the archive's folder on the target, next to the backups;
// each server writes into a folder of its id below it.
const ArchiveDir = "chat-archive"

var archiveNames = regexp.MustCompile(`^chat-[0-9]{4}-[0-9]{2}-[0-9]{2}(-[0-9]{1,4})?\.tar\.gz(\.age)?$`)

const dayFormat = "2006-01-02"

// maxArchiveDays is the most days one run writes; the next run goes on.
const maxArchiveDays = 30

// archiveAfter is how long after midnight yesterday is written, so a
// message stamped just before midnight is in the database by then.
const archiveAfter = 5 * time.Minute

// ErrArchivePassphraseGone stops the archive: it was saved encrypted and
// the backup schedule has no passphrase any more. A save that confirms it
// (archive_without_encryption) writes it plain from then on.
var ErrArchivePassphraseGone = errors.New("the backup schedule has no passphrase any more; give it one again, or choose Archive without encryption from now on in Chat settings")

// ArchiveStatus is how far the archive got.
type ArchiveStatus struct {
	// ArchivedThrough is the last day written (YYYY-MM-DD in the server's
	// time zone), "" before the first.
	ArchivedThrough string      `json:"archived_through"`
	LastRunAt       *httpx.Time `json:"last_run_at"`
	// LastError is why the last run stopped, "" when it went through.
	LastError string `json:"last_error"`
	// Failed: the last run stopped with an error.
	Failed bool `json:"failed"`
	// SecondName is a file the last run that wrote days wrote under a
	// second name, because the target held a file of that day already.
	SecondName string `json:"second_name"`
	// SavedEncrypted: the archive may only be written encrypted until a
	// save confirms going plain.
	SavedEncrypted bool `json:"-"`
}

// ReadArchiveStatus reads the archive's state.
func ReadArchiveStatus(ctx context.Context, q store.Querier) (ArchiveStatus, error) {
	var st ArchiveStatus
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?, ?, ?, ?)`,
		keyArchiveThrough, keyArchiveRunAt, keyArchiveError, keyArchiveSecondName, keyArchiveEncrypted)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		switch k {
		case keyArchiveThrough:
			st.ArchivedThrough = v
		case keyArchiveRunAt:
			if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
				at := httpx.TimeOf(t)
				st.LastRunAt = &at
			}
		case keyArchiveError:
			st.LastError = v
		case keyArchiveSecondName:
			st.SecondName = v
		case keyArchiveEncrypted:
			st.SavedEncrypted = v == "1"
		}
	}
	st.Failed = st.LastError != ""
	return st, rows.Err()
}

// ArchiveFileName is the name of a day's file on the target; n above 1 is
// the second (third, ...) name of a day whose file was there already.
func ArchiveFileName(day time.Time, n int, encrypted bool) string {
	name := "chat-" + day.Format(dayFormat)
	if n > 1 {
		name += "-" + strconv.Itoa(n)
	}
	name += ".tar.gz"
	if encrypted {
		name += ".age"
	}
	return name
}

// SaveArchive notes a save of the archive's settings, before what was
// saved and after what is saved now (WriteSettings writes the settings
// themselves); encrypted is whether the backup schedule has a passphrase
// now. Switching the archive on starts it with today: the mark goes to
// yesterday, so nothing older goes and days it was off are not caught up.
// Another target keeps the mark. Switching the team chats on (the box, or
// the archive with the box ticked) starts them now.
func (s *Service) SaveArchive(ctx context.Context, tx *store.Tx, before, after Settings, encrypted bool) error {
	if after.ArchiveTargetID == "" {
		return nil
	}
	now := s.now()
	put := func(k, v string) error { return store.PutConfig(ctx, tx, k, v, now) }
	if before.ArchiveTargetID == "" {
		today := dayOf(now.In(s.archiveZone()))
		for k, v := range map[string]string{keyArchiveThrough: today.AddDate(0, 0, -1).Format(dayFormat), keyArchiveError: "", keyArchiveSecondName: ""} {
			if err := put(k, v); err != nil {
				return err
			}
		}
	} else if before.ArchiveTargetID != after.ArchiveTargetID {
		if err := put(keyArchiveError, ""); err != nil {
			return err
		}
	}
	if after.ArchiveTeamChats && (before.ArchiveTargetID == "" || !before.ArchiveTeamChats) {
		if err := put(keyArchiveTeamSince, now.Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return put(keyArchiveEncrypted, boolText(encrypted))
}

func (s *Service) archiveZone() *time.Location {
	if a := s.o.Archive; a != nil && a.Zone != nil {
		return a.Zone()
	}
	return serverzone.Location()
}

// dayOf is the start of t's day in t's zone.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// nextDay is the start of the day after day.
func nextDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, day.Location())
}

// RunArchive writes the days after the mark up to yesterday to the
// target, at most maxArchiveDays. It answers how many days it went
// through (a day without messages writes no file); an error stops at the
// day that failed, which the next run tries again.
func (s *Service) RunArchive(ctx context.Context) (int, error) {
	if s.o.Archive == nil {
		return 0, nil
	}
	if err := s.lookAgain(ctx); err != nil {
		return 0, err
	}
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil || st.ArchiveTargetID == "" {
		return 0, err
	}
	a := s.o.Archive
	loc := s.archiveZone()
	now := s.now().In(loc)
	today := dayOf(now)
	last := today.AddDate(0, 0, -1)
	if now.Before(today.Add(archiveAfter)) {
		last = last.AddDate(0, 0, -1)
	}
	if err := s.learnLastFile(ctx, st.ArchiveTargetID); err != nil && ctx.Err() == nil {
		logging.Logf("chat", "WARN: look for the archive's last file: %v", err)
	}
	first, err := s.firstArchiveDay(ctx, today)
	if err != nil || first.After(last) {
		return 0, err
	}
	if end := first.AddDate(0, 0, maxArchiveDays-1); last.After(end) {
		last = end
	}
	written := 0
	err = func() error {
		state, err := ReadArchiveStatus(ctx, s.o.DB)
		if err != nil {
			return err
		}
		id, _ := strconv.ParseInt(st.ArchiveTargetID, 10, 64)
		passphrase, err := a.Passphrase(ctx)
		if err != nil {
			return err
		}
		if passphrase == "" && state.SavedEncrypted {
			return ErrArchivePassphraseGone
		}
		if passphrase != "" && !state.SavedEncrypted {
			// Written encrypted once, the archive does not go plain
			// again without a save.
			if err := store.PutConfig(ctx, s.o.DB, keyArchiveEncrypted, "1", s.now()); err != nil {
				return err
			}
		}
		var since time.Time
		if st.ArchiveTeamChats {
			if v, ok, err := s.o.DB.GetConfig(ctx, keyArchiveTeamSince); err != nil {
				return err
			} else if ok {
				since, _ = time.Parse(time.RFC3339Nano, v)
			}
		}
		tg, err := s.openArchive(ctx, id)
		if err != nil {
			return err
		}
		defer tg.Close()
		have, err := tg.List(ctx)
		if err != nil {
			return err
		}
		taken := map[string]bool{}
		for _, o := range have {
			taken[o.Name] = true
		}
		second := ""
		for day := first; !day.After(last); day = nextDay(day) {
			name, err := s.archiveDay(ctx, tg, day, since, passphrase, taken)
			if err != nil {
				return fmt.Errorf("%s: %w", day.Format(dayFormat), err)
			}
			if name != "" && name != ArchiveFileName(day, 1, passphrase != "") {
				logging.Logf("chat", "WARN: the chat archive of %s was on the target already; wrote %s", day.Format(dayFormat), name)
				second = name
			}
			if err := s.noteArchive(ctx, day, "", &second, st.ArchiveTargetID, name); err != nil {
				return err
			}
			written++
		}
		return nil
	}()
	if err != nil && ctx.Err() == nil {
		if nerr := s.noteArchive(ctx, time.Time{}, err.Error(), nil, "", ""); nerr != nil {
			logging.Logf("chat", "ERROR: note the archive's error: %v", nerr)
		}
	}
	return written, err
}

// firstArchiveDay is the day after the mark. Without a mark (the settings
// written by hand) the archive starts today, like a switch on.
func (s *Service) firstArchiveDay(ctx context.Context, today time.Time) (time.Time, error) {
	mark, ok, err := s.o.DB.GetConfig(ctx, keyArchiveThrough)
	if err != nil {
		return time.Time{}, err
	}
	if ok && mark != "" {
		d, err := time.ParseInLocation(dayFormat, mark, today.Location())
		if err != nil {
			return time.Time{}, fmt.Errorf("the archive's mark %q: %w", mark, err)
		}
		return d.AddDate(0, 0, 1), nil
	}
	return today, store.PutConfig(ctx, s.o.DB, keyArchiveThrough, today.AddDate(0, 0, -1).Format(dayFormat), s.now())
}

// openArchive opens the archive's folder on the target id. One that is not
// the folder with the files written before is copies.ErrAway: a day written
// beside them would count as archived, and retention would delete its chats
// (#2812).
func (s *Service) openArchive(ctx context.Context, id int64) (target.Target, error) {
	a := s.o.Archive
	set, err := a.Target(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.ServerID == nil {
		return nil, errors.New("the archive has no server id")
	}
	server, err := a.ServerID(ctx)
	if err != nil {
		return nil, err
	}
	if server == "" || strings.ContainsAny(server, "/\\.") {
		return nil, fmt.Errorf("the server's id %q does not name a folder", server)
	}
	p := copies.Place{TargetID: id, Sub: ArchiveDir + "/" + server, Names: archiveNames, DataDir: a.DataDir, Expected: func() ([]string, error) {
		name, ok, err := s.o.DB.GetConfig(ctx, keyArchiveLastFile+strconv.FormatInt(id, 10))
		if err != nil || !ok {
			return nil, err
		}
		return []string{name}, nil
	}}
	return p.Open(ctx, s.o.DB, set, a.TargetOptions, s.now())
}

// learnLastFile notes the newest file on the target when the server does not
// know which one it wrote last there, as with an archive from before it kept
// that, and marks the folder. It runs also with no day to write, so the time
// in which an empty mount point looks like an archive without files ends with
// the first run that reaches the target.
func (s *Service) learnLastFile(ctx context.Context, targetID string) error {
	if _, known, err := s.o.DB.GetConfig(ctx, keyArchiveLastFile+targetID); err != nil || known {
		return err
	}
	id, _ := strconv.ParseInt(targetID, 10, 64)
	tg, err := s.openArchive(ctx, id)
	if err != nil {
		return err
	}
	have, err := tg.List(ctx)
	tg.Close()
	if err != nil || len(have) == 0 {
		return err
	}
	if err := store.PutConfig(ctx, s.o.DB, keyArchiveLastFile+targetID, have[0].Name, s.now()); err != nil {
		return err
	}
	if tg, err = s.openArchive(ctx, id); err != nil {
		return err
	}
	return tg.Close()
}

// lookAgain opens the folders of targets that were away, also one the
// archive no longer writes to, so Admin home names it no longer than that.
func (s *Service) lookAgain(ctx context.Context) error {
	places, err := copies.AwayPlaces(ctx, s.o.DB)
	if err != nil {
		return err
	}
	for _, p := range places {
		if p.Feature != ArchiveDir {
			continue
		}
		if t, err := s.openArchive(ctx, p.TargetID); err == nil {
			t.Close()
		}
	}
	return nil
}

// noteArchive stores a run: a day written moves the mark and clears the
// error, and second (when not nil) is the run's file under a second name;
// file is what the day wrote to the target, "" for a day without messages.
// An error keeps the mark.
func (s *Service) noteArchive(ctx context.Context, day time.Time, failure string, second *string, targetID, file string) error {
	now := s.now()
	return s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if !day.IsZero() {
			if err := store.PutConfig(ctx, tx, keyArchiveThrough, day.Format(dayFormat), now); err != nil {
				return err
			}
		}
		if file != "" {
			if err := store.PutConfig(ctx, tx, keyArchiveLastFile+targetID, file, now); err != nil {
				return err
			}
		}
		if second != nil {
			if err := store.PutConfig(ctx, tx, keyArchiveSecondName, *second, now); err != nil {
				return err
			}
		}
		if err := store.PutConfig(ctx, tx, keyArchiveRunAt, now.Format(time.RFC3339Nano), now); err != nil {
			return err
		}
		return store.PutConfig(ctx, tx, keyArchiveError, cut(failure, 500), now)
	})
}

// archiveDay writes one day's file to the target under a name taken does
// not hold yet, and answers the name. A day without messages writes none
// and answers "". Team chats go with since set, from since on.
func (s *Service) archiveDay(ctx context.Context, tg target.Target, day, since time.Time, passphrase string, taken map[string]bool) (string, error) {
	n := 1
	for taken[ArchiveFileName(day, n, false)] || taken[ArchiveFileName(day, n, true)] {
		n++
	}
	name := ArchiveFileName(day, n, passphrase != "")
	// A conversation deleted while the file was made is left out: the
	// file is made again without it.
	for try := 0; ; try++ {
		ids, path, err := s.dayFile(ctx, day, since, passphrase)
		if err == nil && len(ids) > 0 {
			beforeArchiveUpload()
			var gone bool
			if gone, err = s.goneConversations(ctx, ids); err == nil && gone {
				os.Remove(path)
				if try < 3 {
					continue
				}
				err = errors.New("conversations were deleted while the day was written")
			}
		}
		if err == nil && len(ids) > 0 {
			if err = tg.Put(ctx, name, path); err == nil {
				taken[name] = true
			}
		}
		if path != "" {
			os.Remove(path)
		}
		if err != nil || len(ids) == 0 {
			return "", err
		}
		return name, nil
	}
}

// beforeArchiveUpload runs between making a day's file and its upload;
// the tests delete a conversation there.
var beforeArchiveUpload = func() {}

// goneConversations reports whether a conversation of ids was deleted.
func (s *Service) goneConversations(ctx context.Context, ids []int64) (bool, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	var n int
	err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations WHERE id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, args...).Scan(&n)
	return n != len(ids), err
}

// dayFile makes a day's file in the temporary folder, one conversation
// at a time, and answers the conversations in it and the file's path. A
// day without messages makes none.
func (s *Service) dayFile(ctx context.Context, day, since time.Time, passphrase string) (ids []int64, path string, err error) {
	day1 := nextDay(day)
	ids, err = s.dayConversations(ctx, day, day1, since)
	if err != nil || len(ids) == 0 {
		return nil, "", err
	}
	// transcripts.json first goes to a file of its own: tar needs its
	// size before its content.
	js, err := os.CreateTemp(s.o.Archive.TempDir, "chat-archive-*.json")
	if err != nil {
		return nil, "", err
	}
	defer os.Remove(js.Name())
	defer js.Close()
	files, err := s.writeTranscripts(ctx, js, day, since, ids)
	if err != nil {
		return nil, "", err
	}
	size, err := js.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, "", err
	}
	if _, err := js.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	tmp, err := os.CreateTemp(s.o.Archive.TempDir, "chat-archive-*.tmp")
	if err != nil {
		return nil, "", err
	}
	path = tmp.Name()
	defer tmp.Close()
	var out io.Writer = tmp
	var enc io.WriteCloser
	if passphrase != "" {
		if enc, err = backup.Encrypt(tmp, passphrase); err != nil {
			return nil, path, err
		}
		out = enc
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	if err := addToTar(tw, "transcripts.json", size, js, day1); err != nil {
		return nil, path, err
	}
	for _, f := range files {
		if err := s.addArchiveFile(ctx, tw, f, day1); err != nil {
			return nil, path, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, path, err
	}
	if err := gz.Close(); err != nil {
		return nil, path, err
	}
	if enc != nil {
		if err := enc.Close(); err != nil {
			return nil, path, err
		}
	}
	return ids, path, tmp.Close()
}

// writeTranscripts writes transcripts.json of a day to w, one
// conversation after the other, and answers the files of its messages.
// The JSON is a dayFile.
func (s *Service) writeTranscripts(ctx context.Context, w io.Writer, day, since time.Time, ids []int64) ([]File, error) {
	bw := bufio.NewWriter(w)
	head, err := json.Marshal(day.Format(dayFormat))
	if err != nil {
		return nil, err
	}
	zone, err := json.Marshal(day.Location().String())
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(bw, "{\n  \"day\": %s,\n  \"time_zone\": %s,\n  \"conversations\": [", head, zone)
	var files []File
	for i, id := range ids {
		t, err := s.dayTranscript(ctx, id, day, nextDay(day), since)
		if err != nil {
			return nil, err
		}
		raw, err := json.MarshalIndent(t, "    ", "  ")
		if err != nil {
			return nil, err
		}
		if i > 0 {
			bw.WriteString(",")
		}
		bw.WriteString("\n    ")
		bw.Write(raw)
		for _, m := range t.Messages {
			files = append(files, m.Attachments...)
		}
	}
	bw.WriteString("\n  ]\n}\n")
	return files, bw.Flush()
}

// dayFile is transcripts.json of a day's file.
type dayFile struct {
	Day           string       `json:"day"`
	TimeZone      string       `json:"time_zone"`
	Conversations []Transcript `json:"conversations"`
}

// dayFilter is the condition on m (the message) and c (its conversation)
// of what the archive takes from from to to: conversations with people
// outside, and with since set the team chats' messages from since on.
func dayFilter(from, to, since time.Time) (string, []any) {
	where := ` m.created_at >= ? AND m.created_at < ?`
	args := []any{store.TimeValue(from), store.TimeValue(to)}
	if since.IsZero() {
		return where + ` AND c.kind = '` + KindExternal + `'`, args
	}
	return where + ` AND (c.kind = '` + KindExternal + `' OR m.created_at >= ?)`, append(args, store.TimeValue(since))
}

// dayConversations lists the conversations with messages that go from
// from to to, by id.
func (s *Service) dayConversations(ctx context.Context, from, to, since time.Time) ([]int64, error) {
	where, args := dayFilter(from, to, since)
	rows, err := s.o.DB.Query(ctx, `SELECT DISTINCT m.conversation_id FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id
		WHERE`+where+` ORDER BY m.conversation_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// dayTranscript reads a conversation and its messages that go from from
// to to, oldest first.
func (s *Service) dayTranscript(ctx context.Context, id int64, from, to, since time.Time) (Transcript, error) {
	cv, err := s.archiveConversation(ctx, id)
	if err != nil {
		return Transcript{}, err
	}
	where, args := dayFilter(from, to, since)
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+` FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id
		WHERE m.conversation_id = ? AND`+where+` ORDER BY m.id`, append([]any{id}, args...)...)
	if err != nil {
		return Transcript{}, err
	}
	var list []messageRow
	for rows.Next() {
		r, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return Transcript{}, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Transcript{}, err
	}
	out := Transcript{Conversation: cv, Messages: []Message{}}
	for _, r := range list {
		m, err := s.fill(ctx, s.o.DB, r, 0)
		if err != nil {
			return out, err
		}
		m.EditableUntil = nil
		out.Messages = append(out.Messages, m)
	}
	return out, nil
}

// archiveConversation is a conversation as nobody in particular sees it:
// a direct conversation is titled with both people, and what belongs to a
// reader (read mark, unread count, abilities) is left out.
func (s *Service) archiveConversation(ctx context.Context, id int64) (Conversation, error) {
	c, err := getConversationRow(ctx, s.o.DB, id)
	if err != nil {
		return Conversation{}, err
	}
	cv, err := s.view(ctx, s.o.DB, Viewer{}, c, Access{})
	if err != nil {
		return cv, err
	}
	cv.Role, cv.Muted, cv.UnreadCount, cv.LastReadID, cv.Can, cv.LastMessage = "", false, 0, "", Abilities{}, nil
	if c.Kind == KindDirect {
		rows, err := s.o.DB.Query(ctx, `SELECT account_id FROM chat_members WHERE conversation_id = ? ORDER BY account_id`, id)
		if err != nil {
			return cv, err
		}
		var accounts []int64
		for rows.Next() {
			var a int64
			if err := rows.Scan(&a); err != nil {
				rows.Close()
				return cv, err
			}
			accounts = append(accounts, a)
		}
		rows.Close()
		var names []string
		for _, a := range accounts {
			if p, err := personOf(ctx, s.o.DB, a); err == nil {
				names = append(names, p.Name)
			}
		}
		slices.Sort(names)
		cv.Peer, cv.Title = nil, strings.Join(names, ", ")
	}
	return cv, nil
}

// addArchiveFile copies a message's file into the day's file as
// files/<id>/<name>. A file that is gone from the disk is left out and
// logged, so one lost file does not stop the archive.
func (s *Service) addArchiveFile(ctx context.Context, tw *tar.Writer, f File, at time.Time) error {
	var token string
	if err := s.o.DB.QueryRow(ctx, `SELECT token FROM chat_files WHERE id = ?`, mustParseID(f.ID)).Scan(&token); err != nil {
		return err
	}
	in, err := os.Open(s.filePath(token))
	if errors.Is(err, os.ErrNotExist) {
		logging.Logf("chat", "WARN: the archive leaves out chat file %s: it is not on the disk", f.ID)
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	return addToTar(tw, "files/"+f.ID+"/"+archiveEntryName(f.Name), info.Size(), in, at)
}

func addToTar(tw *tar.Writer, name string, size int64, r io.Reader, at time.Time) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: at, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err := io.CopyN(tw, r, size)
	return err
}

// archiveEntryName makes a file's name safe as one part of a path.
func archiveEntryName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, filepath.Base(name))
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

func mustParseID(id string) int64 {
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// RunArchiveJob runs the archive a minute after the start, which catches
// up on the days the server was off, and then every hour: the day before
// goes out within the first hour after midnight, and a day that failed is
// tried again an hour later.
func (s *Service) RunArchiveJob(ctx context.Context) {
	wait := time.NewTimer(time.Minute)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		if n, err := s.RunArchive(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("chat", "ERROR: the chat archive: %v", err)
		} else if n > 0 {
			logging.Logf("chat", "the chat archive wrote %d days", n)
		}
		wait.Reset(time.Hour)
	}
}

// archiveWait is what of the chat waits for the archive (#519): with the
// archive on and a mark, the messages it would take from the start of
// the day after the mark on. Those of conversations with people outside
// always; those of the team chats only with ArchiveTeamChats, from team
// on. Messages before the archive's start are at or before its mark, so
// none of them waits; without a mark (settings written by hand) the
// archive starts today, and nothing older waits either.
type archiveWait struct {
	from time.Time
	team time.Time
}

// archiveWaits reads what waits for the archive; false with the archive
// off or without a mark.
func (s *Service) archiveWaits(ctx context.Context) (archiveWait, bool, error) {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil || st.ArchiveTargetID == "" {
		return archiveWait{}, false, err
	}
	mark, ok, err := s.o.DB.GetConfig(ctx, keyArchiveThrough)
	if err != nil || !ok || mark == "" {
		return archiveWait{}, false, err
	}
	d, err := time.ParseInLocation(dayFormat, mark, s.archiveZone())
	if err != nil {
		return archiveWait{}, false, fmt.Errorf("the archive's mark %q: %w", mark, err)
	}
	w := archiveWait{from: nextDay(d)}
	if st.ArchiveTeamChats {
		if v, ok, err := s.o.DB.GetConfig(ctx, keyArchiveTeamSince); err != nil {
			return w, false, err
		} else if ok {
			w.team, _ = time.Parse(time.RFC3339Nano, v)
		}
	}
	return w, true, nil
}

// ArchiveWaitsFrom is the moment from which on the archive has not
// written the conversations with people outside yet (the start of the
// day after its mark); false with the archive off. The live chat's
// retention of website visitors keeps a visitor with messages from then
// on.
func (s *Service) ArchiveWaitsFrom(ctx context.Context) (time.Time, bool, error) {
	w, ok, err := s.archiveWaits(ctx)
	return w.from, ok, err
}

// RetentionRule is the chat's retention for the housekeeping job:
// messages older than chat.retention_days are deleted, and their files
// with them (SweepFiles), except the messages the archive has not written
// yet and would take (archiveWait), which stay until it has. Switching
// the archive off releases them.
func (s *Service) RetentionRule() housekeeping.Rule {
	return housekeeping.Rule{Name: "chat messages", Table: "chat_messages", Column: "created_at",
		Keep: s.Keeps, Unless: s.retentionWaits}
}

// Keeps is how long the chat keeps messages, 0 for ever. What is written in
// meetings goes by it too.
func (s *Service) Keeps(ctx context.Context) time.Duration {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil || st.RetentionDays <= 0 {
		return 0
	}
	return time.Duration(st.RetentionDays) * 24 * time.Hour
}

// retentionWaits is the condition on chat_messages of the messages that
// wait for the archive, "" for none.
func (s *Service) retentionWaits(ctx context.Context) (string, []any, error) {
	w, ok, err := s.archiveWaits(ctx)
	if err != nil || !ok {
		return "", nil, err
	}
	external := `conversation_id IN (SELECT id FROM chat_conversations WHERE kind = '` + KindExternal + `')`
	if w.team.IsZero() {
		return `created_at >= ? AND ` + external, []any{store.TimeValue(w.from)}, nil
	}
	return `created_at >= ? AND (` + external + ` OR created_at >= ?)`, []any{store.TimeValue(w.from), store.TimeValue(w.team)}, nil
}

// NotArchivedDays counts the days after the archive's mark up to
// yesterday that hold messages the archive would take: what switching it
// off leaves unwritten for good, and to retention. 0 with the archive off
// or up to date.
func (s *Service) NotArchivedDays(ctx context.Context) (int, error) {
	w, ok, err := s.archiveWaits(ctx)
	if err != nil || !ok {
		return 0, err
	}
	today := dayOf(s.now().In(w.from.Location()))
	if !w.from.Before(today) {
		return 0, nil
	}
	// The first such message, so a mark far behind costs one query per
	// day from there on only.
	where, args := dayFilter(w.from, today, w.team)
	var first httpx.Time
	if err := s.o.DB.QueryRow(ctx, `SELECT MIN(m.created_at) FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id WHERE`+where,
		args...).Scan(&first); err != nil {
		return 0, err
	}
	if first.IsZero() {
		return 0, nil
	}
	n := 0
	for day := dayOf(first.In(w.from.Location())); day.Before(today); day = nextDay(day) {
		where, args := dayFilter(day, nextDay(day), w.team)
		var one int
		err := s.o.DB.QueryRow(ctx, `SELECT 1 FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id WHERE`+where+` LIMIT 1`, args...).Scan(&one)
		switch {
		case err == nil:
			n++
		case !errors.Is(err, sql.ErrNoRows):
			return n, err
		}
	}
	return n, nil
}

// ArchiveLag is how far the archive is behind, for Admin home (#519).
type ArchiveLag struct {
	// Days are the days after the mark up to yesterday, not written yet.
	Days int
	// Late: yesterday, or an older day, is not written although it is
	// due: a run failed with it, or it is two hours past its time
	// (archiveAfter) and no run wrote it, or the days are two or more.
	Late   bool
	Status ArchiveStatus
}

// lateAfter is how long after archiveAfter a day not written makes the
// archive late without a failed run: the job runs every hour.
const lateAfter = 2 * time.Hour

// ReadArchiveLag reads how far the archive is behind at now, with days
// in loc (the server's time zone); nothing with the archive off.
func ReadArchiveLag(ctx context.Context, db *store.DB, now time.Time, loc *time.Location) (ArchiveLag, error) {
	var lag ArchiveLag
	st, err := ReadSettings(ctx, db)
	if err != nil || st.ArchiveTargetID == "" {
		return lag, err
	}
	if lag.Status, err = ReadArchiveStatus(ctx, db); err != nil || lag.Status.ArchivedThrough == "" {
		return lag, err
	}
	mark, err := time.ParseInLocation(dayFormat, lag.Status.ArchivedThrough, loc)
	if err != nil {
		return lag, fmt.Errorf("the archive's mark %q: %w", lag.Status.ArchivedThrough, err)
	}
	today := dayOf(now.In(loc))
	yesterday := today.AddDate(0, 0, -1)
	for day := nextDay(mark); !day.After(yesterday); day = nextDay(day) {
		lag.Days++
	}
	lag.Late = lag.Days >= 2 || lag.Days == 1 && (lag.Status.Failed || !now.Before(today.Add(archiveAfter+lateAfter)))
	return lag, nil
}
