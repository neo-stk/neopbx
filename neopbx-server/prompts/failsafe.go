package prompts

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The prompts the failsafe dialplan plays (#232).
const (
	PromptFailsafe = "emergency.failsafe"
	PromptNoRoute  = "emergency.no_route"
)

// FailsafeMaxLength is how long a failsafe prompt may play: a refused call
// hears all of it before it ends, and a recording can run for minutes.
const FailsafeMaxLength = time.Minute

// FailsafePart writes the failsafe's prompts into Asterisk's
// configuration (astconf.FailsafeSounds): the sound files of the server's
// language (an admin's recording first, then the installed pack, then
// English), resolved as calls hear them. The failsafe runs without the
// server, so it plays the files of the last apply; a change of the packs
// or recordings applies the configuration again (Library.OnChange).
type FailsafePart struct {
	Library *Library
	// Language gives the server's default language, read at each apply.
	Language func() string
	// Log gets a prompt left out (nil: slog.Default).
	Log *slog.Logger
}

var _ pbx.Part = FailsafePart{}

// Fill sets the sounds; a prompt that does not resolve leaves its list
// empty, and the failsafe refuses without it, as before.
func (p FailsafePart) Fill(_ context.Context, m *pbx.Model) error {
	if p.Library == nil {
		return nil
	}
	m.Asterisk.Emergency.Sounds.Refused = p.files(PromptFailsafe)
	m.Asterisk.Emergency.Sounds.NoRoute = p.files(PromptNoRoute)
	return nil
}

// files are the absolute paths, without extension, of a prompt; nil when
// it does not resolve to sound files alone (a tone, a missing sound), or
// when the failsafe cannot play one of them (astconf.FailsafeSoundOK, a
// media folder with a + or @ in its path): Asterisk's configuration
// refuses such a path, and one prompt must never stop every apply.
func (p FailsafePart) files(key string) []string {
	player := Player{Library: p.Library, Languages: Languages("", "", "", p.Language())}
	media, err := player.Media(Say(key, nil))
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(media))
	for _, m := range media {
		path, ok := strings.CutPrefix(m, "sound:")
		if !ok || !filepath.IsAbs(path) {
			return nil
		}
		if !astconf.FailsafeSoundOK(path) {
			p.log().Warn("the failsafe plays no prompt: Asterisk cannot take the path of its sound file", "prompt", key, "path", path)
			return nil
		}
		out = append(out, path)
	}
	if len(out) > astconf.MaxFailsafeSounds {
		p.log().Warn("the failsafe plays no prompt: it has too many sound files", "prompt", key, "files", len(out), "max", astconf.MaxFailsafeSounds)
		return nil
	}
	var total time.Duration
	for _, m := range media {
		l, ok := p.length(m)
		if !ok {
			p.log().Warn("the failsafe plays no prompt: the length of a sound file is unknown", "prompt", key, "path", strings.TrimPrefix(m, "sound:"))
			return nil
		}
		total += l
	}
	if total > FailsafeMaxLength {
		p.log().Warn("the failsafe plays no prompt: it is too long", "prompt", key, "length", total, "max", FailsafeMaxLength)
		return nil
	}
	return out
}

// length is how long a sound plays: by its pack's manifest, or a
// recording's by its G.711 file (8000 bytes a second).
func (p FailsafePart) length(media string) (time.Duration, bool) {
	if l, ok := p.Library.Length(media); ok {
		return l, true
	}
	fi, err := os.Stat(strings.TrimPrefix(media, "sound:") + ".ulaw")
	if err != nil || !fi.Mode().IsRegular() {
		return 0, false
	}
	return time.Duration(fi.Size()) * time.Second / 8000, true
}

func (p FailsafePart) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}
