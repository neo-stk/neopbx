// Package media keeps the server's media folder: the sound packs it
// installs from their archives, the prompts admins upload, and music on
// hold. Asterisk plays every file from there by its absolute path, so the
// folder is shared with Asterisk, which reads it through its group:
//
//	<media>/sounds/<pack>-<version>/   installed sound packs (package pack)
//	<media>/custom/<token>/            one uploaded recording: sound.<format>
//	                                   for every format, and original.wav or
//	                                   original.mp3 as it came
//	<media>/moh/default                the default music on hold class: a link
//	                                   to the music pack's folder, or a short
//	                                   chime the server makes when there is
//	                                   no music pack
//
// Folders are made with mode 2750 (the group of the media folder is kept)
// and files with 0640, and every start gives what the server owns that
// group and those modes again. docs/prompts.md describes the folder and
// its owner.
package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// Names inside the media folder.
const (
	SoundsDir = "sounds"
	CustomDir = "custom"
	MOHDir    = "moh"
	// DefaultMusic is the music pack the default class plays.
	DefaultMusic = "music-default"
)

// Levels of uploaded recordings: the same as the sound packs', so an
// admin's recording is as loud as the prompts around it.
const (
	UploadLUFS        = -20
	UploadCeilingDBFS = -3
	MaxUploadBytes    = 20 << 20
	MaxUploadDuration = 10 * time.Minute
)

// Service is the media folder of one server.
type Service struct {
	dir  string
	from string
	db   *store.DB
	lib  *prompts.Library

	// repaired is how many folders and files the start put right.
	repaired int
	// packsMissing are the sound packs the start could not install.
	packsMissing []string

	// mu keeps uploads, reverts and reloads of the custom recordings in
	// order, so the library never misses one. behind is set while the
	// library lacks a change, because the last reload failed.
	mu     sync.Mutex
	behind bool
}

// Open makes the media folder, installs the sound packs of
// cfg.SoundPacksDir, loads the custom recordings from the store and sets
// up the default music on hold. Problems with packs or music are logged
// and do not stop the server: calls then play what is there.
func Open(ctx context.Context, cfg *config.Config, db *store.DB, cat *prompts.Catalogue) (*Service, error) {
	s := &Service{dir: cfg.MediaDir, from: cfg.SoundPacksDir, db: db, lib: prompts.NewLibrary(cat)}
	for _, d := range []string{s.dir, filepath.Join(s.dir, SoundsDir), filepath.Join(s.dir, CustomDir), filepath.Join(s.dir, MOHDir)} {
		if err := mkdir(d); err != nil {
			return nil, fmt.Errorf("media: %w", err)
		}
	}
	// A folder a pack left with the server's own group keeps music on
	// hold silent: what the server owns gets Asterisk's group and the
	// modes again at every start (#1885)
	fixed, err := repair(s.dir)
	if err != nil {
		logging.Logf("media", "WARN: Asterisk may not read the whole media folder: %v", err)
	}
	if fixed > 0 {
		s.repaired = fixed
		logging.Logf("media", "gave %d folders and files of the media folder Asterisk's group and modes", fixed)
	}
	installed, err := pack.Sync(s.from, filepath.Join(s.dir, SoundsDir))
	for _, p := range installed {
		logging.Logf("media", "installed the sound pack %s", p.Manifest.Dir())
	}
	if err != nil {
		s.packsMissing = pack.Missing(s.from, filepath.Join(s.dir, SoundsDir))
		logging.Logf("media", "WARN: sound packs from %s: %v", s.from, err)
	}
	if err := s.LoadPacks(); err != nil {
		logging.Logf("media", "WARN: %v", err)
	}
	if err := s.Reload(ctx); err != nil {
		return nil, err
	}
	if err := s.linkMusic(); err != nil {
		logging.Logf("media", "WARN: music on hold: %v", err)
	}
	if err := s.sweep(ctx); err != nil {
		logging.Logf("media", "WARN: clearing old recordings: %v", err)
	}
	for name, missing := range s.lib.Check() {
		logging.Logf("media", "WARN: the sound pack %s lacks %d sounds of the catalogue, such as %s", name, len(missing), missing[0])
	}
	return s, nil
}

// New is a service over a folder without installing anything, for tests.
func New(dir string, db *store.DB, lib *prompts.Library) *Service {
	return &Service{dir: dir, db: db, lib: lib}
}

// mkdir makes a folder with mode 2750: Asterisk's group reads it, and
// what is made inside keeps the group.
func mkdir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSetgid == 0 || st.Mode().Perm() != 0o750 {
		// A folder another user owns (a bind mount) may refuse; it still
		// works when its owner set it up.
		_ = os.Chmod(dir, 0o750|os.ModeSetgid)
	}
	return nil
}

// Library is what calls play.
func (s *Service) Library() *prompts.Library { return s.lib }

// Dir is the media folder.
func (s *Service) Dir() string { return s.dir }

// Repaired is how many folders and files of the media folder the start
// gave Asterisk's group and modes again; Asterisk then reloads its music
// on hold, which it could not read before (#1885).
func (s *Service) Repaired() int { return s.repaired }

// PacksMissing names the sound packs the server's start could not install;
// the home page names them (#3065).
func (s *Service) PacksMissing() []string { return s.packsMissing }

// MusicProblem names the first folder or file of the default music on
// hold that Asterisk cannot read through the media folder's group, "" when
// it reads them all. The home page names it (#1885).
func (s *Service) MusicProblem() (string, error) { return s.musicProblem() }

// MusicOnHoldDir is the folder of the default music on hold class.
func (s *Service) MusicOnHoldDir() string { return filepath.Join(s.dir, MOHDir, "default") }

// LoadPacks reads the installed packs into the library.
func (s *Service) LoadPacks() error {
	list, err := pack.List(filepath.Join(s.dir, SoundsDir))
	s.lib.SetPacks(list)
	if err != nil {
		return fmt.Errorf("installed sound packs: %w", err)
	}
	return nil
}

// Reload reads the custom recordings from the store into the library.
func (s *Service) Reload(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadLocked(ctx)
}

// CompaniesChanged reads the recordings again after multi-company mode went
// on or off. With several companies no set speaks for another company at
// once, before anything is read, whether the reload works or not (#2717).
func (s *Service) CompaniesChanged(ctx context.Context, multi bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if multi {
		s.lib.SeparateCompanies()
	}
	return s.reloadLocked(ctx)
}

// Behind reports whether calls miss a change of the recordings, because
// reading them failed. It tries again first, so the state ends by itself.
func (s *Service) Behind(ctx context.Context) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.behind {
		if err := s.reloadLocked(ctx); err != nil {
			logging.Logf("media", "WARN: %v", err)
		}
	}
	return s.behind
}

func (s *Service) reloadLocked(ctx context.Context) error {
	err := s.readRecordings(ctx)
	s.behind = err != nil
	return err
}

func (s *Service) readRecordings(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `SELECT set_id, language, sound_id, folder FROM prompt_recordings`)
	if err != nil {
		return fmt.Errorf("media: read the recordings: %w", err)
	}
	defer rows.Close()
	m := map[prompts.CustomKey]string{}
	for rows.Next() {
		var k prompts.CustomKey
		var folder string
		if err := rows.Scan(&k.Set, &k.Language, &k.Sound, &folder); err != nil {
			return err
		}
		m[k] = filepath.Join(s.dir, filepath.FromSlash(folder), "sound")
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	list, _, err := announcements.List(ctx, s.db, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		return fmt.Errorf("media: read the announcements: %w", err)
	}
	own := make(map[string]prompts.Announcement, len(list))
	for _, a := range list {
		files := map[string]string{}
		for _, r := range a.Recordings {
			files[r.Language] = filepath.Join(s.dir, filepath.FromSlash(r.Folder), "sound")
		}
		own[idText(a.ID)] = prompts.Announcement{DepartmentID: idText(a.DepartmentID), Files: files}
	}
	sets, err := s.readSets(ctx)
	if err != nil {
		return fmt.Errorf("media: read the prompt sets: %w", err)
	}
	s.lib.SetRecordings(m, sets)
	s.lib.SetAnnouncements(own)
	return nil
}

// readSets reads which prompt set speaks for whom.
func (s *Service) readSets(ctx context.Context) (prompts.Sets, error) {
	sets := prompts.Sets{Departments: map[string]int64{}, Extensions: map[string]int64{}, Owners: map[int64]string{}}
	var err error
	if sets.MultiCompany, err = access.MultiCompany(ctx, s.db); err != nil {
		return sets, err
	}
	if sets.Standard, err = DefaultSet(ctx, s.db); err != nil {
		return sets, err
	}
	each := func(query string, add func(id, other int64)) error {
		rows, err := s.db.Query(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, other int64
			if err := rows.Scan(&id, &other); err != nil {
				return err
			}
			add(id, other)
		}
		return rows.Err()
	}
	if err := each(`SELECT id, department_id FROM prompt_sets`, func(id, dept int64) { sets.Owners[id] = idText(dept) }); err != nil {
		return sets, err
	}
	if err := each(`SELECT id, prompt_set_id FROM departments WHERE prompt_set_id IS NOT NULL`,
		func(id, set int64) { sets.Departments[idText(id)] = set }); err != nil {
		return sets, err
	}
	return sets, each(`SELECT id, prompt_set_id FROM extensions WHERE prompt_set_id IS NOT NULL`,
		func(id, set int64) { sets.Extensions[idText(id)] = set })
}

// linkMusic points moh/default at the default music pack's folder, or
// fills it with a chime when there is no music pack, so Asterisk always
// has a class with a file (#79).
func (s *Service) linkMusic() error {
	target := s.MusicOnHoldDir()
	var music *pack.Installed
	for _, p := range s.lib.Music() {
		if p.Manifest.Name == DefaultMusic {
			music = p
		}
	}
	if music != nil {
		rel, err := filepath.Rel(filepath.Dir(target), filepath.Join(music.Dir, music.Manifest.SoundDir()))
		if err != nil {
			return err
		}
		if have, err := os.Readlink(target); err == nil && have == rel {
			return nil
		}
		tmp := target + ".new"
		_ = os.Remove(tmp)
		if err := os.Symlink(rel, tmp); err != nil {
			return err
		}
		if st, err := os.Lstat(target); err == nil && st.IsDir() {
			if err := os.RemoveAll(target); err != nil {
				return err
			}
		}
		return os.Rename(tmp, target)
	}
	if st, err := os.Lstat(target); err == nil && st.Mode()&os.ModeSymlink != 0 {
		if _, err := os.Stat(target); err == nil {
			return nil // a link to a pack that is still there
		}
		_ = os.Remove(target)
	}
	if err := mkdir(target); err != nil {
		return err
	}
	logging.Logf("media", "WARN: no %s sound pack: music on hold plays a chime", DefaultMusic)
	for f, b := range audio.Encode(Chime()).Files {
		path := filepath.Join(target, "chime."+f)
		if old, err := os.ReadFile(path); err == nil && string(old) == string(b) {
			continue
		}
		if err := os.WriteFile(path, b, 0o640); err != nil {
			return err
		}
	}
	return nil
}

// Chime is twenty seconds of soft bell-like notes, the music on hold of
// a server without a music pack.
func Chime() audio.Signal {
	const rate = 16000
	notes := []float64{523.25, 659.25, 783.99, 659.25, 587.33, 698.46, 880.00, 698.46}
	out := make([]float64, 20*rate)
	for i := range out {
		t := float64(i) / rate
		n := int(t / 1.25)
		start := float64(n) * 1.25
		f := notes[n%len(notes)]
		env := math.Exp(-(t - start) * 2.2)
		out[i] = 0.25 * env * (math.Sin(2*math.Pi*f*(t-start)) + 0.3*math.Sin(4*math.Pi*f*(t-start)))
	}
	audio.Fade(out, rate, 200)
	return audio.Normalize(audio.Signal{Rate: rate, Samples: out}, -26, UploadCeilingDBFS)
}

// sweep removes recording folders no row names: left by a failed upload or
// by a prompt set that was deleted.
func (s *Service) sweep(ctx context.Context) error {
	// After a restore they stay for a while (#2801)
	if _, held, err := found.Held(ctx, s.db, time.Now()); err != nil || held {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	keep, err := s.named(ctx)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, CustomDir))
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		// A hidden one is the folder's marker (copies.Marker)
		if !keep[e.Name()] && !strings.HasPrefix(e.Name(), ".") {
			errs = append(errs, os.RemoveAll(filepath.Join(s.dir, CustomDir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// named are the recording folders the rows name.
func (s *Service) named(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT folder FROM prompt_recordings UNION ALL SELECT folder FROM announcement_recordings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keep := map[string]bool{}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		keep[filepath.Base(f)] = true
	}
	return keep, rows.Err()
}

// Converted is an upload turned into the formats Asterisk plays.
type Converted struct {
	Encoded audio.Encoded
	// Ext is the original's extension, "wav" or "mp3", and Type its media
	// type.
	Ext, Type string
}

// Errors of Convert.
var (
	ErrUploadFormat = errors.New("media: not a WAV or MP3 file this server reads")
	ErrUploadLong   = errors.New("media: the recording is too long")
	ErrUploadSilent = errors.New("media: the recording is silent")
)

// convertRate is the highest rate Convert writes (G.722 and .sln16).
const convertRate = 16000

// converting lets one conversion run at a time: the longest upload holds
// a few hundred MB while it is converted, and the server's calls must not
// run out of memory because several arrive at once.
var converting = make(chan struct{}, 1)

// OneConversion waits until no other upload is converted and returns the
// function that ends this one. Every conversion of an upload takes it:
// Convert, and hold music's own (package music). A request that ends
// while it waits, as a cancelled upload does, stops waiting with the
// context's error and converts nothing (#2536).
func OneConversion(ctx context.Context) (done func(), err error) {
	select {
	case converting <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-converting
		return nil, err
	}
	return func() { <-converting }, nil
}

// Convert reads an upload, WAV or MP3 by its content, trims the silence at
// both ends, sets its loudness to the prompts' and encodes every format.
// Everything happens in Go (package audio): the server needs no outside
// tool, and a file that does not read is refused before anything is
// written. One conversion runs at a time; the others wait, until their
// context ends.
func Convert(ctx context.Context, data []byte) (Converted, error) {
	var c Converted
	done, err := OneConversion(ctx)
	if err != nil {
		return c, err
	}
	defer done()
	switch {
	case audio.IsWAV(data):
		c.Ext, c.Type = "wav", "audio/wav"
	case audio.IsMP3(data):
		c.Ext, c.Type = "mp3", "audio/mpeg"
	default:
		return c, ErrUploadFormat
	}
	sig, err := audio.Read(data, MaxUploadDuration)
	switch {
	case errors.Is(err, audio.ErrTooLong):
		return c, ErrUploadLong
	case errors.Is(err, audio.ErrEmpty):
		return c, ErrUploadSilent
	case err != nil:
		return c, fmt.Errorf("%w: %v", ErrUploadFormat, err)
	}
	if sig.Rate > convertRate {
		// Nothing above 16 kHz is written: the rest of the work runs on a
		// third of a 48 kHz upload's samples.
		sig = audio.Resample(sig, convertRate)
	}
	sig = audio.Trim(sig, -55, 50, 150)
	if sig.DurationMS() < 40 {
		return c, ErrUploadSilent
	}
	c.Encoded = audio.Encode(audio.Normalize(sig, UploadLUFS, UploadCeilingDBFS))
	return c, nil
}

// ErrFilesAway refuses an upload while the drive with the recordings of
// prompts and announcements is away: the drive would cover it once it is back.
var ErrFilesAway = errors.New("media: the drive with the recordings of prompts is away")

// filesMarkedKey remembers in server_config that the folder has its marker
// (copies.Here).
const filesMarkedKey = "prompts.files_marked"

// FilesAway reports whether the uploaded recordings are not where the server
// keeps them, as on a drive that is not mounted.
func (s *Service) FilesAway(ctx context.Context) (bool, error) {
	here, err := s.filesHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) filesHere(ctx context.Context, mark bool) (bool, error) {
	if s.dir == "" || s.db == nil {
		return true, nil
	}
	return copies.HereQuery(ctx, s.db, filesMarkedKey, filepath.Join(s.dir, CustomDir), mark, time.Now(),
		`SELECT folder FROM (SELECT folder, created_at FROM prompt_recordings UNION ALL SELECT folder, created_at FROM announcement_recordings) x WHERE folder <> '' ORDER BY created_at, folder LIMIT ?`,
		func(scan func(...any) error) (string, error) {
			var folder string
			err := scan(&folder)
			return filepath.Join(s.dir, filepath.FromSlash(folder)), err
		})
}

// WriteRecording writes a converted upload and its original into a new
// folder and returns the folder's name relative to the media folder
// (custom/<token>). The caller stores it with the row, and removes the
// folder with RemoveFolder when the row cannot be stored. While the drive with
// the recordings is away it is ErrFilesAway.
func (s *Service) WriteRecording(ctx context.Context, c Converted, original []byte) (string, error) {
	if here, err := s.filesHere(ctx, true); err != nil {
		return "", err
	} else if !here {
		return "", ErrFilesAway
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	rel := CustomDir + "/" + hex.EncodeToString(b[:])
	dir := filepath.Join(s.dir, filepath.FromSlash(rel))
	if err := mkdir(dir); err != nil {
		return "", err
	}
	for f, data := range c.Encoded.Files {
		if err := os.WriteFile(filepath.Join(dir, "sound."+f), data, 0o640); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "original."+c.Ext), original, 0o640); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return rel, nil
}

// RemoveFolder removes a recording's folder by the name the row holds.
func (s *Service) RemoveFolder(rel string) error {
	if rel == "" || !strings.HasPrefix(rel, CustomDir+"/") || strings.Contains(rel, "..") {
		return fmt.Errorf("media: %q is no recording folder", rel)
	}
	return os.RemoveAll(filepath.Join(s.dir, filepath.FromSlash(rel)))
}

// ReadFile reads a file of a sound by its path without extension, which
// must lie inside the media folder.
func (s *Service) ReadFile(path, ext string) ([]byte, error) {
	rel, err := filepath.Rel(s.dir, path)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("media: %s is outside the media folder", path)
	}
	return os.ReadFile(path + "." + ext)
}

// ReadRecording reads a file of a recording by the folder its row holds.
func (s *Service) ReadRecording(rel, ext string) ([]byte, error) {
	if !strings.HasPrefix(rel, CustomDir+"/") {
		return nil, fmt.Errorf("media: %q is no recording folder", rel)
	}
	return s.ReadFile(filepath.Join(s.dir, filepath.FromSlash(rel), "sound"), ext)
}

// Original reads the upload a recording was made from.
func (s *Service) Original(rel, ext string) ([]byte, error) {
	if !strings.HasPrefix(rel, CustomDir+"/") || strings.Contains(rel, "..") {
		return nil, fmt.Errorf("media: %q is no recording folder", rel)
	}
	return os.ReadFile(filepath.Join(s.dir, filepath.FromSlash(rel), "original."+ext))
}

// Changed reloads the custom recordings after a change was committed.
func (s *Service) Changed(ctx context.Context) {
	if err := s.Reload(ctx); err != nil {
		logging.Logf("media", "ERROR: %v", err)
	}
}
