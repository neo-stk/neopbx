package prompts

import (
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Refusals is the engine's Announcements: the prompts a refused call plays
// to its caller before it ends (engine.Call.Refuse, #276), from the sound
// packs and recordings, in the call's language, then its department's,
// then the server's, then English. It answers from memory.
type Refusals struct {
	Library *Library
	// DepartmentLanguage is a department's language, "" for none; nil
	// skips it.
	DepartmentLanguage func(departmentID int64) string
	// ServerLanguage gives the server's default language, read for each prompt.
	ServerLanguage func() string
}

var _ engine.Announcements = Refusals{}

// Media resolves the prompt; nil when it does not resolve, so the call
// ends at once.
func (r Refusals) Media(c *engine.Call, prompt string) []string {
	if r.Library == nil {
		return nil
	}
	dept := ""
	if r.DepartmentLanguage != nil {
		if id, err := strconv.ParseInt(c.Record().DepartmentID, 10, 64); err == nil {
			dept = r.DepartmentLanguage(id)
		}
	}
	p := Player{Library: r.Library, Languages: Languages(c.StringValue(engine.ValueLanguage), "", dept, r.ServerLanguage()),
		Department: c.Record().DepartmentID, Extension: c.Record().From.ExtensionID}
	media, err := p.Media(Say(prompt, nil))
	if err != nil {
		c.Logger().Warn("the prompt of a refusal does not resolve", "prompt", prompt, "err", err)
		return nil
	}
	return media
}
