package queues

import (
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// PromptPlayer is the Announcer of the server: it plays the queue's prompts
// from the prompt catalogue's sound packs and recordings (package
// prompts), in the queue's language, then the server's, then English.
type PromptPlayer struct {
	Library *prompts.Library
	// Language gives the server's default language, read for each prompt.
	Language func() string
}

// Play plays the prompts as one playback, in the language the caller
// chose (a menu's language key, a call flow's language step), else the
// queue's (language), else the server's. A number value becomes a number
// the language says; Key becomes the prompt's "key".
func (p PromptPlayer) Play(c *engine.Call, leg *engine.Leg, language string, list ...Prompt) (asterisk.PlaybackID, error) {
	player := prompts.Player{Library: p.Library, Languages: prompts.Languages(c.StringValue(engine.ValueLanguage), language, "", p.Language())}
	// An agent's login codes belong to no queue: they speak as the agent's
	// own phone does
	player.Department, player.Extension = c.DepartmentID(), c.Record().From.ExtensionID
	for _, pr := range list {
		if pr.Department != "" {
			player.Department, player.Extension, player.Set = pr.Department, "", pr.Set
			player.Company = c.CompanyOf(pr.Department)
		}
	}
	return player.Play(c, leg, Items(list...)...)
}

// Items turns the queue's prompts into the items of the prompt resolver.
func Items(list ...Prompt) []prompts.Item {
	items := make([]prompts.Item, 0, len(list))
	for _, pr := range list {
		var vars map[string]prompts.Value
		if len(pr.Vars) > 0 || pr.Key != "" {
			vars = map[string]prompts.Value{}
		}
		for k, v := range pr.Vars {
			vars[k] = prompts.Number(v)
		}
		if pr.Key != "" {
			vars["key"] = prompts.Key(pr.Key)
		}
		items = append(items, prompts.Say(pr.ID, vars))
	}
	return items
}
