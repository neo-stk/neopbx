package callflows

import (
	"encoding/json"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

// What a menu has that a flow made from it leaves out (FromMenu). The
// console names each in the reader's language.
const (
	LeftRecording    = "recording"     // an uploaded greeting: the flow says the greeting's prompt
	LeftDirectDial   = "direct_dial"   // dialling an extension during the menu
	LeftLanguageRule = "language_rule" // the language by the caller's number
	LeftGreeting     = "greeting"      // a greeting of another language: the flow says the default one
	LeftByName       = "by_name"       // a key that dials by name: it says goodbye
	LeftPromptSet    = "prompt_set"    // the menu's prompt set: the flow speaks with the default set and the sound packs
	LeftBack         = "back"          // a key that went back to the menu before: it says goodbye
)

// FromMenu makes a flow that does what a menu does: its office hours with
// their destinations, its default greeting with what each option says, its
// keys with their destinations, repeating, hanging up and languages, and
// where calls go when no key or only wrong keys come. It answers what the
// flow leaves out, so the console can say so.
func FromMenu(m ivr.Menu) (Document, []string) {
	b := &menuBuilder{doc: Document{Format: Format, Version: FormatVersion, Variables: []Variable{}, Limits: DefaultLimits,
		Nodes: []Node{}, Edges: []Edge{}, Language: m.Language}}
	var left []string
	note := func(what string) {
		if !slices.Contains(left, what) {
			left = append(left, what)
		}
	}
	b.node("start", TypeStart, 40, StartConfig{})
	// The flow says the menu's greeting for every language, else its first
	var greeting *ivr.Greeting
	for i := range m.Greetings {
		if m.Greetings[i].Language == "" || greeting == nil {
			greeting = &m.Greetings[i]
		}
	}
	if len(m.Greetings) > 1 {
		note(LeftGreeting)
	}
	var prompts []Item
	if greeting != nil {
		if greeting.HasRecording {
			note(LeftRecording)
		}
		if greeting.Prompt != "" {
			prompts = append(prompts, Item{Prompt: greeting.Prompt})
		}
	}
	keys := []string{}
	for _, o := range m.Options {
		if o.Prompt != "" {
			// "For sales, press {key}." says the option's key
			item := Item{Prompt: o.Prompt, Vars: map[string]string{"key": "'" + o.Key + "'"}}
			if _, own := announcements.ParseKey(o.Prompt); own {
				item.Vars = nil // an announcement names no key
			}
			prompts = append(prompts, item)
		}
		keys = append(keys, o.Key)
	}
	if m.DirectDial {
		note(LeftDirectDial)
	}
	if m.PromptSetID != "" {
		note(LeftPromptSet)
	}
	if len(m.LanguageRules) > 0 {
		note(LeftLanguageRule)
	}
	b.node("menu", TypeMenu, 360, MenuConfig{Prompts: prompts, Options: keys, TimeoutSeconds: m.TimeoutSeconds,
		Repeats: m.Repeats, MaxInvalid: m.MaxInvalid})
	if m.ScheduleID != "" {
		b.node("hours", TypeOfficeHours, 200, OfficeHoursConfig{ScheduleID: m.ScheduleID})
		b.edge("start", "next", "hours")
		b.edge("hours", "open", "menu")
		closed := "menu"
		if m.ClosedDestination != nil {
			closed = b.transfer("closed", m.ClosedDestination)
		}
		b.edge("hours", "closed", closed)
		for _, s := range []struct {
			port string
			dest *calling.Destination
		}{{"break", m.BreakDestination}, {"holiday", m.HolidayDestination}} {
			if s.dest == nil {
				b.edge("hours", s.port, closed)
				continue
			}
			b.edge("hours", s.port, b.transfer(s.port, s.dest))
		}
	} else {
		b.edge("start", "next", "menu")
	}
	for _, o := range m.Options {
		switch o.Action {
		case ivr.ActionDestination:
			if o.Destination == nil {
				b.edge("menu", o.Key, b.bye())
				continue
			}
			b.edge("menu", o.Key, b.transfer("key_"+keyID(o.Key), o.Destination))
		case ivr.ActionRepeat:
			b.edge("menu", o.Key, "menu")
		case ivr.ActionLanguage:
			id := "lang_" + keyID(o.Key)
			b.node(id, TypeSetLanguage, 520, SetLanguageConfig{Language: o.Language})
			b.edge("menu", o.Key, id)
			if o.Destination != nil {
				b.edge(id, "next", b.transfer("after_"+id, o.Destination))
			} else {
				b.edge(id, "next", "menu")
			}
		case ivr.ActionDialByName:
			note(LeftByName)
			b.edge("menu", o.Key, b.bye())
		case ivr.ActionBack:
			note(LeftBack)
			b.edge("menu", o.Key, b.bye())
		default:
			b.edge("menu", o.Key, b.bye())
		}
	}
	for _, s := range []struct {
		port, says string
		dest       *calling.Destination
	}{{"timeout", "general.no_choice", m.TimeoutDestination}, {"invalid", "general.too_many_attempts", m.InvalidDestination}} {
		if s.dest == nil {
			// The menu says why it ends the call, then hangs up
			id := "end_" + s.port
			b.node(id, TypeDisconnect, 840, DisconnectConfig{Prompts: []Item{{Prompt: s.says}}})
			b.edge("menu", s.port, id)
			continue
		}
		b.edge("menu", s.port, b.transfer(s.port, s.dest))
	}
	return b.doc, left
}

// keyID is a key as a node id: * and # are no id characters.
func keyID(k string) string {
	switch k {
	case "*":
		return "star"
	case "#":
		return "hash"
	}
	return k
}

type menuBuilder struct {
	doc  Document
	x    map[int]int
	byes bool
}

func (b *menuBuilder) node(id, typ string, y int, cfg any) {
	if b.x == nil {
		b.x = map[int]int{}
	}
	raw, _ := json.Marshal(cfg)
	b.doc.Nodes = append(b.doc.Nodes, Node{ID: id, Type: typ, X: 40 + b.x[y], Y: y, Config: raw})
	b.x[y] += 280
}

func (b *menuBuilder) edge(from, port, to string) {
	b.doc.Edges = append(b.doc.Edges, Edge{From: from, Port: port, To: to})
}

// transfer adds a step that puts the call through to a destination.
func (b *menuBuilder) transfer(id string, d *calling.Destination) string {
	dest := *d
	b.node("to_"+id, TypeTransfer, 680, TransferConfig{Target: "destination", Destination: &dest})
	return "to_" + id
}

// bye is the one step that says goodbye and hangs up.
func (b *menuBuilder) bye() string {
	if !b.byes {
		b.byes = true
		b.node("goodbye", TypeDisconnect, 840, DisconnectConfig{Prompts: []Item{{Prompt: "general.goodbye"}}})
	}
	return "goodbye"
}
