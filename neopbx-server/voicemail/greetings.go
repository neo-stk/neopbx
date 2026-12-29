package voicemail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// WriteGreetingFiles writes a converted greeting into a new folder of the
// media folder (voicemail/greetings/<token>): sound.<format> in every
// format Asterisk plays, sound.wav for the browser, and the original. It
// returns the folder; the caller stores it with PutGreeting and removes
// it with RemoveFiles when the row is not stored. While the drive with the
// greetings is away it is ErrGreetingsAway.
func (s *Service) WriteGreetingFiles(ctx context.Context, c media.Converted, original []byte) (string, error) {
	if err := s.TakesGreetings(ctx); err != nil {
		return "", err
	}
	return s.writeGreeting(greetingsFolder, c, original)
}

// TakesGreetings is ErrGreetingsAway while the drive with the greetings is
// away. Nobody calls it inside a transaction.
func (s *Service) TakesGreetings(ctx context.Context) error {
	here, err := s.greetingsHere(ctx, true)
	if err == nil && !here {
		return ErrGreetingsAway
	}
	return err
}

func (s *Service) writeGreeting(parent string, c media.Converted, original []byte) (string, error) {
	rel := parent + "/" + randomToken(12)
	dir, err := s.mediaPath(rel)
	if err != nil {
		return "", err
	}
	if err := mkdir(dir); err != nil {
		return "", err
	}
	write := func(name string, data []byte) error {
		return os.WriteFile(filepath.Join(dir, name), data, 0o640)
	}
	for f, data := range c.Encoded.Files {
		if err := write("sound."+f, data); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	if err := write("original."+c.Ext, original); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return rel, nil
}

// PutGreeting stores a greeting of a box in the transaction and returns
// the folder of the greeting it replaced, for RemoveFiles after the
// commit. A temporary greeting switches the temporary greeting on, without
// a time that is over.
func PutGreeting(ctx context.Context, tx *store.Tx, boxID int64, kind, folder, ext, source string, durationMS, by int64, now time.Time) (string, error) {
	if !validGreeting(kind) {
		return "", ErrGreetingKind
	}
	old, err := putGreeting(ctx, tx, Greeting{BoxID: boxID, Kind: kind, Source: source, DurationMS: durationMS,
		CreatedAt: httpx.TimeOf(now), folder: folder, original: "original." + ext}, by)
	if err != nil {
		return "", err
	}
	if kind == GreetingTemporary {
		if _, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET temporary_greeting = 1,
			temporary_until = CASE WHEN temporary_until > ? THEN temporary_until END WHERE id = ?`, store.TimeValue(now), boxID); err != nil {
			return "", err
		}
	}
	return old, nil
}

// RecordedName is the media of the name an extension's person recorded for
// their voicemail, "" for none, from memory: an IVR menu reads it out to a
// caller who dials by name.
func (s *Service) RecordedName(extensionID string) string {
	id, ok := parseID(extensionID)
	snap := s.current()
	if !ok || snap == nil {
		return ""
	}
	if folder := snap.names[id]; folder != "" {
		return s.soundRef(folder + "/sound.wav")
	}
	return ""
}

// CopyGreeting gives a box the greeting from of another box, with files of
// its own, so a change of either leaves the other alone. It returns the
// new folder, which the caller removes with RemoveFiles when the
// transaction is not committed, and the folder of the greeting it
// replaced, to remove after the commit. The caller asks TakesGreetings before
// the transaction.
func (s *Service) CopyGreeting(ctx context.Context, tx *store.Tx, from Greeting, boxID, by int64, now time.Time) (folder, old string, err error) {
	src, err := s.mediaPath(from.folder)
	if err != nil {
		return "", "", err
	}
	folder = Folder + "/greetings/" + randomToken(12)
	dst, err := s.mediaPath(folder)
	if err != nil {
		return "", "", err
	}
	entries, err := os.ReadDir(src)
	if err == nil {
		err = mkdir(dst)
	}
	for _, f := range entries {
		if err != nil {
			break
		}
		err = copyGreetingFile(filepath.Join(src, f.Name()), filepath.Join(dst, f.Name()))
	}
	if err == nil {
		old, err = PutGreeting(ctx, tx, boxID, from.Kind, folder, strings.TrimPrefix(from.original, "original."), from.Source, from.DurationMS, by, now)
	}
	if err != nil {
		_ = os.RemoveAll(dst)
		return "", "", err
	}
	return folder, old, nil
}

// copyGreetingFile links a greeting's file into another folder, or copies
// it where the file system takes no link. A greeting's file is never
// written again, only removed with its folder.
func copyGreetingFile(from, to string) error {
	if os.Link(from, to) == nil {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o640)
}

// ExtensionBox reads the box of an extension, and makes it when the
// extension has none yet.
func ExtensionBox(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) (Box, error) {
	set, err := LoadSettings(ctx, tx)
	if err != nil {
		return Box{}, err
	}
	id, err := EnsureBox(ctx, tx, extensionID, set.DefaultDelivery, now)
	if err != nil {
		return Box{}, err
	}
	return GetBox(ctx, tx, id)
}

// DeleteGreeting removes a greeting in the transaction and returns its
// folder. Without its temporary greeting a box plays the others again.
func DeleteGreeting(ctx context.Context, tx *store.Tx, boxID int64, kind string, now time.Time) (string, error) {
	folder, err := deleteGreeting(ctx, tx, boxID, kind)
	if err != nil {
		return "", err
	}
	if kind == GreetingTemporary {
		if _, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET temporary_greeting = 0 WHERE id = ?`, boxID); err != nil {
			return "", err
		}
	}
	return folder, nil
}

// GetGreeting reads one greeting.
func GetGreeting(ctx context.Context, q store.Querier, boxID int64, kind string) (Greeting, error) {
	return greetingRow(ctx, q, boxID, kind)
}

// GreetingFile is the path of a greeting's file the browser plays (a
// 16 kHz WAV made from the converted sound) or of its original.
func (s *Service) GreetingFile(g Greeting, original bool) (string, error) {
	if original {
		return s.mediaPath(g.folder + "/" + g.original)
	}
	return s.mediaPath(g.folder + "/sound.sln16")
}

// saveGreetingRecording fetches a greeting recorded by phone, converts it
// like an upload and stores it.
func (s *Service) saveGreetingRecording(ctx context.Context, b Box, kind, name string, by int64) error {
	s.mu.Lock()
	rec := s.recordings
	s.mu.Unlock()
	if rec == nil {
		return errors.New("no link to Asterisk")
	}
	defer s.byPhoneDone(name)
	data, err := s.fetchComplete(ctx, rec, name)
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := rec.DeleteStoredRecording(dctx, name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			logging.Logf("voicemail", "WARN: removing the recording %s from Asterisk: %v", name, err)
		}
	}()
	if err != nil {
		return err
	}
	conv, err := media.Convert(ctx, data)
	if err != nil {
		return fmt.Errorf("the greeting does not convert: %w", err)
	}
	folder, err := s.WriteGreetingFiles(ctx, conv, data)
	if errors.Is(err, ErrGreetingsAway) {
		// Somebody on the phone spoke it already, so it waits (#2917)
		folder, err = s.waitingGreeting(ctx, conv, data)
	}
	if err != nil {
		return err
	}
	var old string
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if old, err = PutGreeting(ctx, tx, b.ID, kind, folder, conv.Ext, SourcePhone, conv.Encoded.DurationMS, by, s.o.Now()); err != nil {
			return err
		}
		return s.writeAudit(ctx, tx, "voicemail.greeting_recorded", b, map[string]any{"kind": kind, "duration_ms": conv.Encoded.DurationMS, "by": "phone"})
	})
	if err != nil {
		s.removeFile(folder)
		return err
	}
	// A recorded name is read out by IVR menus too (RecordedName)
	s.Changed()
	s.RemoveFiles(old)
	s.PublishBoxUpdated(ctx, b.ID)
	return nil
}

// recordGreeting is the application of a greeting asked for in the
// console: the person's phone rang, they answered, and now they speak the
// greeting after the tone.
type recordGreetingApp struct {
	voice
	s         *Service
	req       greetingRequest
	box       Box
	rec       string
	recording bool
	saving    bool
}

func (s *Service) recordGreeting(req greetingRequest) engine.Application {
	return &recordGreetingApp{s: s, req: req}
}

func (a *recordGreetingApp) Name() string { return "voicemail_greeting" }

func (a *recordGreetingApp) Enter(c *engine.Call) {
	snap := a.s.current()
	if snap == nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	b, ok := snap.boxes[a.req.boxID]
	if !ok {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.box = b
	a.player = a.s.player(snap, b)
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.StartSegment(SegmentKind, "")
	a.alone(c, func(c *engine.Call) {
		a.say(c, a.record, say("voicemail.record_after_tone"), say("tone.beep"))
	})
}

func (a *recordGreetingApp) record(c *engine.Call) {
	a.rec = a.s.byPhone(greetingPrefix + c.ID + "-1")
	err := c.StartRecording(c.Caller(), asterisk.RecordRequest{Name: a.rec, Format: RecordFormat, IfExists: "overwrite",
		TerminateOn: "#", MaxDuration: greetingLimit, MaxSilence: greetingQuiet})
	if err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.recording = true
}

func (a *recordGreetingApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg != nil && leg == c.Caller() && leg.Gone {
		// The caller hung up: voicemail took the call.
		c.End(OutcomeVoicemail, engine.EndedByCaller, asterisk.CauseNormal)
		return
	}
	switch e := ev.(type) {
	case asterisk.RecordingFinished:
		if a.recording && e.Recording.Name == a.rec {
			a.recording, a.saving = false, true
			box, kind, name, by := a.box, a.req.kind, a.rec, a.req.accountID
			a.s.background(c, a.s.o.FetchTimeout+10*time.Second, func(ctx context.Context) error {
				return a.s.saveGreetingRecording(ctx, box, kind, name, by)
			}, func(c *engine.Call, err error) {
				a.saving = false
				done := func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) }
				if err != nil {
					c.Logger().Warn("voicemail could not save a greeting", "err", err)
					a.say(c, done, say("error.technical"))
					return
				}
				a.say(c, done, say("voicemail.greeting_saved"))
			})
		}
		return
	case asterisk.RecordingFailed:
		if a.recording && e.Recording.Name == a.rec {
			a.recording = false
			c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		}
		return
	}
	a.event(c, leg, ev)
}

func (a *recordGreetingApp) Timer(c *engine.Call, name string) { a.timer(c, name) }

// Leave keeps a greeting the person spoke before they hung up.
func (a *recordGreetingApp) Leave(c *engine.Call) {
	a.stop(c)
	if a.recording {
		a.recording = false
		box, kind, name, by := a.box, a.req.kind, a.rec, a.req.accountID
		a.s.jobs.Add(1)
		go func() {
			defer a.s.jobs.Done()
			ctx, cancel := context.WithTimeout(context.Background(), a.s.o.FetchTimeout+10*time.Second)
			defer cancel()
			if err := a.s.saveGreetingRecording(ctx, box, kind, name, by); err != nil {
				logging.Logf("voicemail", "WARN: the greeting recorded by phone was not saved: %v", err)
			}
		}()
	}
}
