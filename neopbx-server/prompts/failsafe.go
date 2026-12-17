package prompts

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The prompts the failsafe dialplan plays (#232).
const (
	PromptFailsafe = "emergency.failsafe"
	PromptNoRoute  = "emergency.no_route"
)

// FailsafePart writes the failsafe's prompts into Asterisk's
// configuration (astconf.FailsafeSounds): the sound files of the server's
// language (an admin's recording first, then the installed pack, then
// English), resolved as calls hear them. The failsafe runs without the
// server, so it plays the files of the last apply; a change of the packs
// or recordings applies the configuration again (Library.OnChange).
type FailsafePart struct {
	Library *Library
	// Language is the server's default language.
	Language string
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
// it does not resolve to sound files alone (a tone, a missing sound).
func (p FailsafePart) files(key string) []string {
	player := Player{Library: p.Library, Languages: Languages("", "", "", p.Language)}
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
		out = append(out, path)
	}
	return out
}
