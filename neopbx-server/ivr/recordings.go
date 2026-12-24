package ivr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
)

// Recordings keeps the greetings admins upload, as files Asterisk plays:
// 16-bit mono WAV at 8 kHz, one per menu and language, in a folder
// Asterisk reads at the same path (GreetingsFolder in the media folder).
type Recordings struct {
	Dir string
}

// GreetingsFolder is that folder in the media folder.
const GreetingsFolder = "menu-greetings"

// The limits of an upload.
const (
	MaxUploadBytes = 50 << 20
	MaxLength      = media.MaxUploadDuration
)

// name is the file's name without the extension: ivr-<menu>-<language>,
// "default" for the greeting of every language.
func name(menu int64, language string) string {
	if language == "" {
		language = "default"
	}
	return "ivr-" + strconv.FormatInt(menu, 10) + "-" + language
}

// Media is what Asterisk plays for a recording: its path without the
// extension.
func (r *Recordings) Media(menu int64, language string) string {
	return "sound:" + filepath.Join(r.Dir, name(menu, language))
}

// Path is the recording's file.
func (r *Recordings) Path(menu int64, language string) string {
	return filepath.Join(r.Dir, name(menu, language)+".wav")
}

// Save converts an uploaded WAV or MP3 file and keeps it, replacing the
// recording there was (Stage, then Commit).
func (r *Recordings) Save(ctx context.Context, menu int64, language string, upload []byte) error {
	st, err := r.Stage(ctx, menu, language, upload)
	if err != nil {
		return err
	}
	if err := st.Commit(); err != nil {
		st.Discard()
		return err
	}
	return nil
}

// Staged is a converted upload waiting next to the recording it replaces,
// under a temporary name: Commit puts it in place, Discard removes it and
// leaves the recording there was. So a change that fails after the upload
// (its database write) keeps the greeting the menu had (#385), and
// Asterisk never plays half a file.
type Staged struct {
	tmp, path string
}

// Stage converts an uploaded WAV or MP3 file and writes it under a temporary
// name in the recordings' folder.
func (r *Recordings) Stage(ctx context.Context, menu int64, language string, upload []byte) (*Staged, error) {
	if len(upload) > MaxUploadBytes {
		return nil, ErrAudioTooLarge
	}
	out, err := Convert(ctx, upload)
	if err != nil {
		return nil, err
	}
	return r.stage(out, r.Path(menu, language))
}

// stage writes the converted recording out next to path.
func (r *Recordings) stage(out []byte, path string) (*Staged, error) {
	if err := os.MkdirAll(r.Dir, 0o750); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(r.Dir, ".upload-*")
	if err != nil {
		return nil, err
	}
	st := &Staged{tmp: tmp.Name(), path: path}
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		st.Discard()
		return nil, err
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		st.Discard()
		return nil, err
	}
	// On the disk before TakeOver removes the file it came from
	if err := errors.Join(tmp.Sync(), tmp.Close()); err != nil {
		st.Discard()
		return nil, err
	}
	return st, nil
}

// Commit puts the staged file in place of the recording.
func (s *Staged) Commit() error { return os.Rename(s.tmp, s.path) }

// Discard removes the staged file; the recording stays as it was.
func (s *Staged) Discard() { _ = os.Remove(s.tmp) }

// TakeOver moves the recordings of an earlier version from the folder old,
// unless there is a newer one.
func (r *Recordings) TakeOver(old string) error {
	files, err := filepath.Glob(filepath.Join(old, "ivr-*.wav"))
	if err != nil {
		return err
	}
	var errs []error
	for _, from := range files {
		to := filepath.Join(r.Dir, filepath.Base(from))
		if _, err := os.Stat(to); errors.Is(err, os.ErrNotExist) {
			errs = append(errs, r.take(from, to))
			continue
		}
		_ = os.Remove(from)
	}
	return errors.Join(errs...)
}

func (r *Recordings) take(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	st, err := r.stage(b, to)
	if err != nil {
		return err
	}
	if err := st.Commit(); err != nil {
		st.Discard()
		return err
	}
	_ = os.Remove(from)
	return nil
}

// Read returns a recording's file.
func (r *Recordings) Read(menu int64, language string) ([]byte, error) {
	b, err := os.ReadFile(r.Path(menu, language))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrRecordingMissing
	}
	return b, err
}

// Remove deletes a recording; a missing one is no error.
func (r *Recordings) Remove(menu int64, language string) error {
	err := os.Remove(r.Path(menu, language))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RemoveAll deletes every recording of a menu.
func (r *Recordings) RemoveAll(menu int64) error {
	files, err := filepath.Glob(filepath.Join(r.Dir, "ivr-"+strconv.FormatInt(menu, 10)+"-*.wav"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Convert reads an upload, WAV or MP3, as the prompts' own recordings are
// read (media.Convert: silence at the ends cut, the loudness of the sound
// packs), and writes it as a WAV file of 16-bit mono PCM at 8 kHz, the form
// Asterisk plays without converting. Other files, and one of silence, are
// refused with ErrAudioInvalid.
func Convert(ctx context.Context, in []byte) ([]byte, error) {
	c, err := media.Convert(ctx, in)
	switch {
	case errors.Is(err, media.ErrUploadLong):
		return nil, ErrAudioTooLarge
	case errors.Is(err, media.ErrUploadFormat), errors.Is(err, media.ErrUploadSilent):
		return nil, ErrAudioInvalid
	case err != nil:
		return nil, err
	}
	narrow := audio.Resample(audio.DecodeSLN16(c.Encoded.Files[audio.FormatSLN16]), 8000)
	return audio.WAVFromPCM(8000, audio.Int16(narrow.Samples)), nil
}

// Length is how long a converted recording plays.
func Length(wav []byte) time.Duration {
	if len(wav) < 44 {
		return 0
	}
	return time.Duration(len(wav)-44) * time.Second / 16000
}
