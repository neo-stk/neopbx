package voicemail

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// A caller who chose a language before the box (a call flow's language
// step, a menu's language key) hears the box's prompts in it, not in the
// box's own language (#1020).
func TestACallerWhoChoseALanguageHearsTheBoxInIt(t *testing.T) {
	src := forwarding.NewMemorySource()
	var dests *engine.Destinations
	h := newHarnessWith(t, func(c *engine.Config) {
		dests = c.Destinations
		// A step before the box that switches the caller to German
		dests.Register("german", engine.ResolverFunc(func(call *engine.Call, ref engine.Ref) (engine.Application, error) {
			call.SetValue(engine.ValueLanguage, "de")
			return dests.Application(call, engine.Ref{Kind: KindVoicemail, ID: ref.ID})
		}))
	}, src)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	st := forwarding.DefaultState(idText(bob.id))
	p := st.Profile(forwarding.Available)
	p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "german", ID: idText(h.box(bob).ID)}
	st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(st)
	a1.Dial("202")
	h.advance(21 * time.Second)
	if !h.played("/packs/de/") {
		t.Fatalf("the box spoke no German: %v", h.ast.Actions())
	}
	if h.played("/packs/en/") {
		t.Errorf("the box spoke English to a caller who chose German: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.advance(2 * time.Second)
}
