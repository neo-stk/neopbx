package callflows

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// CatalogueEnv is the check's view of the real prompt catalogue.
func catalogueEnv(t *testing.T) Env {
	t.Helper()
	cat, err := prompts.Load()
	if err != nil {
		t.Fatal(err)
	}
	return Env{Prompt: PromptsOf(cat), Providers: []string{"phonebook"}}
}

// leftToChoose is what each ready-made flow leaves to the person: the
// check names these at the step and nothing else.
var leftToChoose = map[string][]string{
	"after_hours":       {"mail to"},
	"closed_hours":      {"hours schedule_id", "team destination", "mail to"},
	"holiday":           {"hours schedule_id", "team destination"},
	"queue_callback":    {"call_back extension_id", "queue destination"},
	"customer_lookup":   {"known destination", "front_desk destination"},
	"survey_after_call": {"team destination"},
	"recording_consent": {"team destination"},
}

func TestReadyMadeFlowsCheckCleanButForWhatThePersonChooses(t *testing.T) {
	env := catalogueEnv(t)
	for _, tpl := range Templates() {
		_, fs := Check(tpl.Document, env)
		var left []string
		for _, f := range fs {
			switch {
			case f.Code == FindSecret:
			case f.Code == FindNoTTS && f.Severity == SeverityWarning:
				// The survey speaks by text to speech, which this check's server has not
			case f.Code == FindRequired && f.Severity == SeverityError:
				left = append(left, f.NodeID+" "+f.Field)
			default:
				t.Errorf("%s: %s", tpl.ID, show([]Finding{f}))
			}
		}
		if want := leftToChoose[tpl.ID]; strings.Join(left, ", ") != strings.Join(want, ", ") {
			t.Errorf("%s leaves %q to choose, want %q", tpl.ID, left, want)
		}
	}
}

// Every ready-made flow and every flow of the sample company reads back
// as the same document: the designer opens them as they are and saves
// them unchanged.
func TestReadyMadeFlowsReadBackUnchanged(t *testing.T) {
	for _, tpl := range Templates() {
		raw := tpl.Document.JSON()
		back, err := ParseDocument(raw)
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		if got := back.JSON(); string(got) != string(raw) {
			t.Errorf("%s changes when read back:\n%s\n%s", tpl.ID, raw, got)
		}
	}
}

func TestEveryFlowPromptIsInTheCatalogue(t *testing.T) {
	env := catalogueEnv(t)
	for _, k := range []string{"flow.not_available", "general.invalid_choice", "flow.say_number", "flow.enter_digits"} {
		if _, ok := env.Prompt(k); !ok {
			t.Errorf("%s is not in the catalogue", k)
		}
	}
}
