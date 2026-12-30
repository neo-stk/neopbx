package widget

import (
	"errors"
	"testing"
)

// A look without the newer members (a client that does not know them, a
// widget kept before #617) gets their defaults; unknown values are refused.
func TestALookKeepsTheDefaultsOfItsNewerMembers(t *testing.T) {
	w := New()
	w.Name, w.DepartmentID = "Fernhill IT", "1"
	w.Look.AgentPicture, w.Look.Font, w.Look.Animation = "", "", ""
	if err := w.Check(); err != nil || w.Look != DefaultLook() {
		t.Errorf("%v: %+v", err, w.Look)
	}
	for _, change := range []func(*Look){
		func(l *Look) { l.AgentPicture = "yes" },
		func(l *Look) { l.Font = "https://fonts.example/x.css" },
		func(l *Look) { l.Animation = "bounce" },
	} {
		w := New()
		w.Name, w.DepartmentID = "Fernhill IT", "1"
		change(&w.Look)
		if err := w.Check(); !errors.Is(err, ErrLookInvalid) {
			t.Errorf("%+v: %v", w.Look, err)
		}
	}
}
